package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestBackup(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	must(t, s.Seen(Reader("a"), "01-a"))
	day := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	for i := range 4 {
		if _, err := s.Backup(filepath.Join(dir, "b"), day.AddDate(0, 0, i), 3); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := filepath.Glob(filepath.Join(dir, "b", "pub-*.db"))
	if len(got) != 3 || filepath.Base(got[0]) != "pub-2026-12-02.db" {
		t.Fatalf("kept %v", got)
	}
	b, err := Open(got[2])
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	if ids, err := b.Reached("01-", Reader("a")); err != nil || len(ids) != 1 {
		t.Fatalf("backup lost data: %v, %v", ids, err)
	}
}
