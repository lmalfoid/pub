package names

import "testing"

func TestFor(t *testing.T) {
	if For("abc") != For("abc") {
		t.Fatal("same key, different names")
	}
	seen := map[string]bool{}
	for _, k := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		seen[For(k)] = true
	}
	if len(seen) < 4 {
		t.Fatalf("8 keys gave only %d names", len(seen))
	}
}
