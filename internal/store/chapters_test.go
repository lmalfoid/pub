package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestStamp(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	t0 := time.Unix(1000, 0).UTC()
	t1, t2 := t0.Add(time.Hour), t0.Add(2*time.Hour)

	for _, c := range []struct {
		hash     string
		at       time.Time
		pub, upd time.Time
	}{
		{"a", t0, t0, t0}, // new
		{"a", t1, t0, t0}, // same text: nothing moves
		{"b", t2, t0, t2}, // revised: updated moves, published stays
	} {
		d, err := s.Stamp(1, c.hash, c.at)
		if err != nil || !d.Published.Equal(c.pub) || !d.Updated.Equal(c.upd) {
			t.Fatalf("Stamp(%q, %v) = %+v, %v; want %v %v", c.hash, c.at, d, err, c.pub, c.upd)
		}
	}
}
