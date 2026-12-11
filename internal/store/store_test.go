package store

import (
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestToggleMine(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r, other := Reader("a"), Reader("b")

	for _, c := range []struct {
		para, kind, reader string
		want               bool
	}{
		{"01-aa", Heart, r, true},
		{"01-aa", Lost, r, true},
		{"01-aa", Heart, r, false}, // second tap undoes
		{"01-aa", Heart, other, true},
		{"02-bb", Heart, r, true},
	} {
		got, err := s.Toggle(c.para, c.kind, c.reader)
		if err != nil || got != c.want {
			t.Fatalf("Toggle(%v) = %v, %v; want %v", c, got, err, c.want)
		}
	}
	if _, err := s.Toggle("01-aa", "like", r); err == nil {
		t.Fatal("unknown kind accepted")
	}

	mine, err := s.Mine("01-", r)
	if err != nil {
		t.Fatal(err)
	}
	if len(mine) != 1 || !mine["01-aa lost"] {
		t.Fatalf("Mine = %v", mine)
	}
}

func TestReads(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r := Reader("a")
	if err := s.Seen(r, "01-aa"); err != nil {
		t.Fatal(err)
	}
	for _, ms := range []int64{1500, 500} {
		if err := s.AddDwell(r, "01-aa", time.Duration(ms)*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Seen(r, "01-aa"); err != nil { // a second visit keeps the dwell
		t.Fatal(err)
	}
	var dwell int64
	if err := s.DB.QueryRow(`SELECT dwell_ms FROM reads WHERE session = ? AND para_id = ?`, r, "01-aa").Scan(&dwell); err != nil || dwell != 2000 {
		t.Fatalf("dwell = %d, %v; want 2000", dwell, err)
	}
}

func TestStats(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	order := map[string]int{"01-a": 0, "01-b": 1, "01-c": 2}
	a, b := Reader("a"), Reader("b")
	for _, p := range []string{"01-a", "01-b"} { // a stops at b
		must(t, s.Seen(a, p))
	}
	for _, p := range []string{"01-a", "01-b", "01-c"} { // b finishes
		must(t, s.Seen(b, p))
	}
	must(t, s.Seen(a, "01-old")) // a revised paragraph: ignored
	_, err = s.AddNote(Note{Ch: 1, Para: "01-b", Quote: "q", Reader: a, Reach: 1, Body: "x", At: time.Unix(1, 0)})
	must(t, err)
	gone, err := s.AddNote(Note{Ch: 1, Para: "01-b", Quote: "q", Reader: a, Reach: 1, Body: "y", At: time.Unix(1, 0)})
	must(t, err)
	must(t, s.DeleteNote(gone, a))
	_, err = s.Toggle("01-b", Heart, a)
	must(t, err)
	st, readers, err := s.Stats("01-", order)
	if err != nil {
		t.Fatal(err)
	}
	if readers != 2 || st["01-a"].Reached != 2 || st["01-b"].Dropped != 1 || st["01-b"].Hearts != 1 {
		t.Fatalf("readers %d, a %+v, b %+v", readers, *st["01-a"], *st["01-b"])
	}
	if st["01-b"].Notes != 1 {
		t.Fatalf("b notes = %d, want 1 (a deleted note doesn't count)", st["01-b"].Notes)
	}
	if c := st["01-c"]; c.Reached != 1 || c.Dropped != 0 { // last paragraph counts finishers, not drop-off
		t.Fatalf("c %+v", *c)
	}
}

func TestReached(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	r := Reader("a")
	for _, id := range []string{"01-aa", "01-bb", "02-cc"} {
		if err := s.Seen(r, id); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Seen(Reader("b"), "01-dd"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Reached("01-", r)
	slices.Sort(got)
	if err != nil || !slices.Equal(got, []string{"01-aa", "01-bb"}) {
		t.Fatalf("Reached = %v, %v; want 01-aa and 01-bb", got, err)
	}
}

// must fails the test on a setup error, so it can't surface later as a
// misleading assertion.
func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
