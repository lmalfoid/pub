package store

import "time"

// Reader notes on highlighted text. A note quotes words of one paragraph; its
// replies share its chapter, paragraph and quote, so a thread reads in one
// query. Notes are public: the reader key is stored to mark a writer's own
// notes, and shows only as the reader's generated name.
const noteSchema = `
CREATE TABLE IF NOT EXISTS notes (
	id      INTEGER PRIMARY KEY,
	root    INTEGER NOT NULL DEFAULT 0, -- 0 = starts a thread; else the note it replies to
	ch      INTEGER NOT NULL,
	para_id TEXT    NOT NULL,           -- book.Para.ID when written; a revision may move the words
	quote   TEXT    NOT NULL,
	reader  TEXT    NOT NULL,
	author  INTEGER NOT NULL DEFAULT 0, -- written by the site's author
	reach   INTEGER NOT NULL,           -- furthest chapter the writer had opened: the spoiler guard
	body    TEXT    NOT NULL,
	at      INTEGER NOT NULL,           -- unix seconds
	state   TEXT    NOT NULL DEFAULT '' CHECK (state IN ('', 'hidden', 'kept', 'deleted'))
);
CREATE INDEX IF NOT EXISTS notes_by_ch ON notes (ch, root, id);
-- Notes the word filter deleted, and the rule that matched (filter.go).
CREATE TABLE IF NOT EXISTS note_removals (
	note INTEGER PRIMARY KEY,
	rule TEXT    NOT NULL,
	at   INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS note_reports (
	note   INTEGER NOT NULL,
	reader TEXT    NOT NULL,
	PRIMARY KEY (note, reader)
);
`

// Note states: "" shown unless reported ReportsToHide times; hidden by the
// author; kept by the author (reports no longer hide it); deleted by its writer.
const (
	Hidden        = "hidden"
	Kept          = "kept"
	Deleted       = "deleted"
	ReportsToHide = 3
)

type Note struct {
	ID, Root    int64
	Ch          int
	Para, Quote string
	Reader      string
	Author      bool
	Reach       int
	Body        string
	At          time.Time
	State       string
	Reports     int
	Removed     string // rule the word filter matched; "" if it didn't delete the note
}

// Visible reports whether readers see the note.
func (n Note) Visible() bool {
	return n.State == Kept || (n.State == "" && n.Reports < ReportsToHide)
}

func (s *Store) AddNote(n Note) (int64, error) {
	r, err := s.DB.Exec(`INSERT INTO notes (root, ch, para_id, quote, reader, author, reach, body, at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		n.Root, n.Ch, n.Para, n.Quote, n.Reader, n.Author, n.Reach, n.Body, n.At.Unix())
	if err != nil {
		return 0, err
	}
	return r.LastInsertId()
}

// Note returns one note, deleted ones included.
func (s *Store) Note(id int64) (Note, bool, error) {
	ns, err := s.notes(`WHERE n.id = ?`, id)
	if err != nil || len(ns) == 0 {
		return Note{}, false, err
	}
	return ns[0], true, nil
}

// Notes returns chapter ch's notes, oldest first; ch 0 returns every chapter's.
func (s *Store) Notes(ch int) ([]Note, error) {
	if ch == 0 {
		return s.notes(`ORDER BY n.ch, n.id`)
	}
	return s.notes(`WHERE n.ch = ? ORDER BY n.id`, ch)
}

func (s *Store) notes(where string, args ...any) ([]Note, error) {
	rows, err := s.DB.Query(`SELECT n.id, n.root, n.ch, n.para_id, n.quote, n.reader, n.author, n.reach, n.body, n.at, n.state,
		(SELECT count(*) FROM note_reports r WHERE r.note = n.id),
		COALESCE((SELECT rule FROM note_removals m WHERE m.note = n.id), '') FROM notes n `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Note
	for rows.Next() {
		var n Note
		var at int64
		if err := rows.Scan(&n.ID, &n.Root, &n.Ch, &n.Para, &n.Quote, &n.Reader, &n.Author, &n.Reach, &n.Body, &at, &n.State, &n.Reports, &n.Removed); err != nil {
			return nil, err
		}
		n.At = time.Unix(at, 0).UTC()
		out = append(out, n)
	}
	return out, rows.Err()
}

// DeleteNote deletes a note only for the reader who wrote it.
func (s *Store) DeleteNote(id int64, reader string) error {
	_, err := s.DB.Exec(`UPDATE notes SET state = 'deleted' WHERE id = ? AND reader = ?`, id, reader)
	return err
}

// SetNoteState is the author's: Hidden, Kept, or "" to undo either.
func (s *Store) SetNoteState(id int64, state string) error {
	_, err := s.DB.Exec(`UPDATE notes SET state = ? WHERE id = ? AND state <> 'deleted'`, state, id)
	return err
}

// Report records one reader's report; a second report by the same reader is a no-op.
func (s *Store) Report(id int64, reader string) error {
	_, err := s.DB.Exec(`INSERT OR IGNORE INTO note_reports (note, reader) VALUES (?, ?)`, id, reader)
	return err
}

// Reported returns the notes this reader reported, so the button shows as done.
func (s *Store) Reported(reader string) (map[int64]bool, error) {
	rows, err := s.DB.Query(`SELECT note FROM note_reports WHERE reader = ?`, reader)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]bool{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

// Filterable returns the notes the word filter checks: not deleted, not kept,
// not the author's. It returns all of them each time, so a list change
// reaches old notes.
func (s *Store) Filterable() ([]Note, error) {
	return s.notes(`WHERE n.state IN ('', 'hidden') AND n.author = 0 ORDER BY n.id`)
}

// RemoveNote deletes a note for the word filter and records the rule. A note
// the author kept, or wrote, since the filter read it is left alone.
func (s *Store) RemoveNote(id int64, rule string, now time.Time) error {
	tx, err := s.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	res, err := tx.Exec(`UPDATE notes SET state = 'deleted' WHERE id = ? AND state IN ('', 'hidden') AND author = 0`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	if _, err := tx.Exec(`INSERT OR REPLACE INTO note_removals (note, rule, at) VALUES (?, ?, ?)`, id, rule, now.Unix()); err != nil {
		return err
	}
	return tx.Commit()
}

// RepliesTo returns the newest replies (up to limit) by other readers in
// threads this reader wrote in, deleted ones left out. Visible decides the rest.
func (s *Store) RepliesTo(reader string, limit int) ([]Note, error) {
	return s.notes(`WHERE n.root <> 0 AND n.reader <> ? AND n.state <> 'deleted'
		AND n.root IN (SELECT id FROM notes WHERE reader = ? AND root = 0 UNION SELECT root FROM notes WHERE reader = ? AND root <> 0)
		ORDER BY n.id DESC LIMIT ?`, reader, reader, reader, limit)
}
