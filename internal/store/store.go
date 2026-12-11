// Package store is the site's SQLite file: reactions, consented reading
// metrics, via sessions, reader codes, chapter dates and notes.
package store

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite" // pure Go: no cgo, so the binary cross-builds as-is
)

type Store struct{ DB *sql.DB }

const schema = `
CREATE TABLE IF NOT EXISTS reactions (
	para_id    TEXT    NOT NULL,           -- book.Para.ID: chapter + hash of the paragraph text
	kind       TEXT    NOT NULL CHECK (kind IN ('heart', 'lost')),
	session    TEXT    NOT NULL,           -- hash of the via session ID, never the raw ID
	created_at INTEGER NOT NULL,           -- unix seconds
	PRIMARY KEY (para_id, kind, session)
);
CREATE INDEX IF NOT EXISTS reactions_by_session ON reactions (session, para_id);

-- Written only for readers who consented. The last paragraph a reader reached
-- is the seen row latest in chapter order.
CREATE TABLE IF NOT EXISTS reads (
	session    TEXT    NOT NULL,
	para_id    TEXT    NOT NULL,
	first_seen INTEGER NOT NULL,           -- unix seconds
	dwell_ms   INTEGER NOT NULL DEFAULT 0, -- total time in view
	PRIMARY KEY (session, para_id)
);
`

func Open(path string) (*Store, error) {
	// WAL lets the heatmap read while reactions write; busy_timeout waits out
	// short write locks instead of failing.
	db, err := sql.Open("sqlite", "file:"+path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1) // one writer; SQLite serialises writes anyway
	if _, err := db.Exec(schema + sessionSchema + codeSchema + chapterSchema + noteSchema + pushSchema); err != nil {
		db.Close()
		return nil, fmt.Errorf("schema: %w", err)
	}
	return &Store{DB: db}, nil
}

func (s *Store) Close() error { return s.DB.Close() }

// Kinds of reaction. Readers rarely tap "dislike"; "lost" says what to revise.
const (
	Heart = "heart"
	Lost  = "lost"
)

// Reader turns a session ID into the key stored with reactions, so the
// database never holds a live session token.
func Reader(sessionID string) string {
	sum := sha256.Sum256([]byte("lmalfoid-reader:" + sessionID))
	return hex.EncodeToString(sum[:12])
}

// Toggle flips one reaction and reports whether it is now on.
func (s *Store) Toggle(paraID, kind, reader string) (bool, error) {
	if kind != Heart && kind != Lost {
		return false, fmt.Errorf("kind %q", kind)
	}
	res, err := s.DB.Exec(`DELETE FROM reactions WHERE para_id = ? AND kind = ? AND session = ?`, paraID, kind, reader)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n > 0 {
		return false, nil
	}
	// ON CONFLICT: a second tap racing this one already inserted it.
	_, err = s.DB.Exec(`INSERT INTO reactions (para_id, kind, session, created_at) VALUES (?, ?, ?, ?) ON CONFLICT DO NOTHING`,
		paraID, kind, reader, time.Now().Unix())
	return err == nil, err
}

// Mine returns this reader's reactions in one chapter, keyed "paraID kind".
// chapterPrefix is the "NN-" that starts every para ID of the chapter.
func (s *Store) Mine(chapterPrefix, reader string) (map[string]bool, error) {
	rows, err := s.DB.Query(`SELECT para_id, kind FROM reactions WHERE session = ? AND substr(para_id, 1, ?) = ?`,
		reader, len(chapterPrefix), chapterPrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var id, kind string
		if err := rows.Scan(&id, &kind); err != nil {
			return nil, err
		}
		out[id+" "+kind] = true
	}
	return out, rows.Err()
}

// Seen records that a reader reached a paragraph; the first time sticks.
func (s *Store) Seen(reader, paraID string) error {
	_, err := s.DB.Exec(`INSERT INTO reads (session, para_id, first_seen) VALUES (?, ?, ?)
		ON CONFLICT (session, para_id) DO NOTHING`, reader, paraID, time.Now().Unix())
	return err
}

// Reached returns the paragraphs of one chapter a reader has seen.
func (s *Store) Reached(chapterPrefix, reader string) ([]string, error) {
	rows, err := s.DB.Query(`SELECT para_id FROM reads WHERE session = ? AND substr(para_id, 1, ?) = ?`,
		reader, len(chapterPrefix), chapterPrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// AddDwell adds time a paragraph spent in view.
func (s *Store) AddDwell(reader, paraID string, d time.Duration) error {
	_, err := s.DB.Exec(`INSERT INTO reads (session, para_id, first_seen, dwell_ms) VALUES (?, ?, ?, ?)
		ON CONFLICT (session, para_id) DO UPDATE SET dwell_ms = dwell_ms + excluded.dwell_ms`,
		reader, paraID, time.Now().Unix(), d.Milliseconds())
	return err
}

// ParaStat is one paragraph's numbers for the heatmap.
type ParaStat struct {
	Hearts, Lost int   // reactions, from every reader
	Notes        int   // notes and replies readers can see, by the paragraph they were written on
	Reached      int   // consenting readers who saw it
	Dropped      int   // consenting readers for whom it is the furthest point
	DwellMs      int64 // total time in view across readers
}

// Stats returns per-paragraph numbers for one chapter and how many
// consenting readers opened it. order maps para ID → position in the
// chapter; drop-off is each reader's furthest paragraph, so the chapter's
// last paragraph counts finishers, not drop-off, and is left out.
func (s *Store) Stats(chapterPrefix string, order map[string]int) (map[string]*ParaStat, int, error) {
	out := map[string]*ParaStat{}
	stat := func(id string) *ParaStat {
		if out[id] == nil {
			out[id] = &ParaStat{}
		}
		return out[id]
	}
	n := len(chapterPrefix)
	counts, err := s.Counts(chapterPrefix)
	if err != nil {
		return nil, 0, err
	}
	for k, c := range counts {
		id, kind, _ := strings.Cut(k, " ")
		if kind == Heart {
			stat(id).Hearts = c
		} else {
			stat(id).Lost = c
		}
	}
	// Visible as Note.Visible defines it.
	nrows, err := s.DB.Query(`SELECT para_id, count(*) FROM notes n WHERE substr(para_id, 1, ?) = ?
		AND (state = 'kept' OR (state = '' AND (SELECT count(*) FROM note_reports r WHERE r.note = n.id) < ?))
		GROUP BY para_id`, n, chapterPrefix, ReportsToHide)
	if err != nil {
		return nil, 0, err
	}
	for nrows.Next() {
		var id string
		var c int
		if err := nrows.Scan(&id, &c); err != nil {
			nrows.Close()
			return nil, 0, err
		}
		stat(id).Notes = c
	}
	nrows.Close()

	rows, err := s.DB.Query(`SELECT session, para_id, dwell_ms FROM reads WHERE substr(para_id, 1, ?) = ?`, n, chapterPrefix)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	furthest := map[string]string{} // session → para ID
	last := -1
	for _, i := range order {
		last = max(last, i)
	}
	for rows.Next() {
		var sess, id string
		var ms int64
		if err := rows.Scan(&sess, &id, &ms); err != nil {
			return nil, 0, err
		}
		i, ok := order[id]
		if !ok { // text revised since: old IDs keep their rows but leave the map
			continue
		}
		st := stat(id)
		st.Reached++
		st.DwellMs += ms
		if f, ok := furthest[sess]; !ok || order[f] < i {
			furthest[sess] = id
		}
	}
	for _, id := range furthest {
		if order[id] != last {
			stat(id).Dropped++
		}
	}
	return out, len(furthest), rows.Err()
}

// Counts returns every paragraph's reaction totals in one chapter, keyed
// "paraID kind".
func (s *Store) Counts(chapterPrefix string) (map[string]int, error) {
	rows, err := s.DB.Query(`SELECT para_id, kind, count(*) FROM reactions WHERE substr(para_id, 1, ?) = ? GROUP BY para_id, kind`,
		len(chapterPrefix), chapterPrefix)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id, kind string
		var n int
		if err := rows.Scan(&id, &kind, &n); err != nil {
			return nil, err
		}
		out[id+" "+kind] = n
	}
	return out, rows.Err()
}
