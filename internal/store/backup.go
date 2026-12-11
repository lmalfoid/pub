package store

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"time"
)

// Backup writes a consistent copy of the database to dir as pub-YYYY-MM-DD.db
// (VACUUM INTO: no lock on readers, one file, no WAL) and keeps the newest
// keep copies. A copy for today already there is left as it is.
func (s *Store) Backup(dir string, now time.Time, keep int) (string, error) {
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", err
	}
	name := filepath.Join(dir, "pub-"+now.UTC().Format(time.DateOnly)+".db")
	if _, err := os.Stat(name); err == nil {
		return name, nil
	}
	if _, err := s.DB.Exec(`VACUUM INTO ?`, name); err != nil {
		return "", fmt.Errorf("vacuum into %s: %w", name, err)
	}
	old, err := filepath.Glob(filepath.Join(dir, "pub-*.db"))
	if err != nil {
		return name, err
	}
	slices.Sort(old) // dates sort as text
	for len(old) > keep {
		if err := os.Remove(old[0]); err != nil && !os.IsNotExist(err) {
			return name, err
		}
		old = old[1:]
	}
	return name, nil
}
