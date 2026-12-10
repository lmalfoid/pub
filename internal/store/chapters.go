package store

import "time"

// The export carries no dates, so the server records them as it sees each
// chapter: published when it first appears, updated when its text changes.
const chapterSchema = `
CREATE TABLE IF NOT EXISTS chapters (
	n         INTEGER PRIMARY KEY,
	hash      TEXT    NOT NULL, -- of the chapter's title and paragraph IDs
	published INTEGER NOT NULL, -- unix seconds
	updated   INTEGER NOT NULL
);
`

type Dates struct{ Published, Updated time.Time }

// Stamp records chapter n with content hash h as seen at now and returns its
// dates: a new chapter gets now for both, a changed one a new Updated.
func (s *Store) Stamp(n int, h string, now time.Time) (Dates, error) {
	if _, err := s.DB.Exec(`INSERT INTO chapters (n, hash, published, updated) VALUES (?, ?, ?, ?)
		ON CONFLICT (n) DO UPDATE SET hash = excluded.hash, updated = excluded.updated
		WHERE hash <> excluded.hash`, n, h, now.Unix(), now.Unix()); err != nil {
		return Dates{}, err
	}
	var p, u int64
	if err := s.DB.QueryRow(`SELECT published, updated FROM chapters WHERE n = ?`, n).Scan(&p, &u); err != nil {
		return Dates{}, err
	}
	return Dates{time.Unix(p, 0).UTC(), time.Unix(u, 0).UTC()}, nil
}
