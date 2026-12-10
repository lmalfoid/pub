package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestCodes(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	first, err := s.NewCode("r1")
	if err != nil || len(first) != 14 {
		t.Fatalf("NewCode = %q, %v", first, err)
	}
	// Typed loosely: lower case, no dashes, O for 0 and l for 1.
	loose := strings.ToLower(strings.ReplaceAll(first, "-", " "))
	loose = strings.NewReplacer("0", "o", "1", "l").Replace(loose)
	if r, ok, err := s.Redeem(loose); !ok || err != nil || r != "r1" {
		t.Fatalf("Redeem(%q) = %q, %v, %v", loose, r, ok, err)
	}
	second, _ := s.NewCode("r1")
	if _, ok, _ := s.Redeem(first); ok {
		t.Fatal("old code still works after a new one")
	}
	if r, ok, _ := s.Redeem(second); !ok || r != "r1" {
		t.Fatal("new code refused")
	}
	for _, bad := range []string{"", "short", "UUUU-UUUU-UUUU", "0000-0000-0000-0"} {
		if _, ok, _ := s.Redeem(bad); ok {
			t.Fatalf("Redeem(%q) matched", bad)
		}
	}
}
