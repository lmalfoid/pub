package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestNotes(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Unix(1_800_000_000, 0)
	root, err := s.AddNote(Note{Ch: 2, Para: "02-a", Quote: "the words", Reader: "r1", Reach: 3, Body: "Why?", At: now})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddNote(Note{Root: root, Ch: 2, Para: "02-a", Quote: "the words", Reader: "r2", Reach: 2, Body: "Because.", At: now}); err != nil {
		t.Fatal(err)
	}
	ns, err := s.Notes(2)
	must(t, err)
	if len(ns) != 2 || ns[1].Root != root || !ns[0].Visible() {
		t.Fatalf("notes = %+v", ns)
	}
	// Only the writer deletes; others' delete is a no-op.
	must(t, s.DeleteNote(root, "r2"))
	if n, _, _ := s.Note(root); n.State != "" {
		t.Fatalf("r2 deleted r1's note")
	}
	// Reports hide at ReportsToHide, once per reader; Kept overrides.
	for _, r := range []string{"a", "a", "b", "c"} {
		must(t, s.Report(root, r))
	}
	if n, _, _ := s.Note(root); n.Reports != ReportsToHide || n.Visible() {
		t.Fatalf("after reports %+v", n)
	}
	must(t, s.SetNoteState(root, Kept))
	if n, _, _ := s.Note(root); !n.Visible() {
		t.Fatal("kept note hidden")
	}
	must(t, s.DeleteNote(root, "r1"))
	must(t, s.SetNoteState(root, ""))
	if n, _, _ := s.Note(root); n.State != Deleted {
		t.Fatalf("author undid a delete: %q", n.State)
	}
	if rs, err := s.RepliesTo("r1", 10); err != nil || len(rs) != 1 || rs[0].Reader != "r2" {
		t.Fatalf("RepliesTo(r1) = %+v, %v", rs, err)
	}
	if rs, _ := s.RepliesTo("r2", 10); len(rs) != 0 {
		t.Fatalf("RepliesTo(r2) lists r2's own reply: %+v", rs)
	}
	if m, _ := s.Reported("a"); !m[root] {
		t.Fatal("Reported missed a")
	}
}

func TestRemoveNote(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Unix(1_800_000_000, 0)
	a, _ := s.AddNote(Note{Ch: 1, Para: "01-a", Quote: "q", Reader: "r", Reach: 1, Body: "x", At: now})
	b, _ := s.AddNote(Note{Ch: 1, Para: "01-a", Quote: "q", Reader: "r", Reach: 1, Body: "y", At: now})
	s.AddNote(Note{Ch: 1, Para: "01-a", Quote: "q", Reader: "au", Author: true, Reach: 1, Body: "z", At: now})
	must(t, s.SetNoteState(b, Kept))
	if ns, _ := s.Filterable(); len(ns) != 1 || ns[0].ID != a {
		t.Fatalf("Filterable = %+v", ns)
	}
	if err := s.RemoveNote(a, "profanity: x", now); err != nil {
		t.Fatal(err)
	}
	if n, _, _ := s.Note(a); n.State != Deleted || n.Removed != "profanity: x" {
		t.Fatalf("after RemoveNote %+v", n)
	}
	if ns, _ := s.Filterable(); len(ns) != 0 {
		t.Fatalf("removed note still filterable")
	}
}
