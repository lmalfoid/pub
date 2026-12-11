package store

import (
	"path/filepath"
	"testing"
	"time"
)

func TestPushSubs(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	now := time.Unix(1, 0)
	for i := range MaxPushPerReader + 1 {
		ok, err := s.Subscribe(PushSub{Endpoint: string(rune('a' + i)), P256dh: "k", Auth: "a", Reader: "r"}, now)
		must(t, err)
		if ok != (i < MaxPushPerReader) {
			t.Fatalf("sub %d: ok = %v", i, ok)
		}
	}
	if ok, _ := s.Subscribe(PushSub{Endpoint: "a", P256dh: "k2", Auth: "a", Reader: "r"}, now); !ok {
		t.Fatal("refreshing a stored endpoint must pass the cap")
	}
	must(t, s.Unsubscribe("a", "someone else"))
	must(t, s.Unsubscribe("b", ""))
	subs, err := s.PushSubs()
	must(t, err)
	if len(subs) != MaxPushPerReader-1 || subs[0].Endpoint != "a" || subs[0].P256dh != "k2" {
		t.Fatalf("subs = %+v", subs)
	}
}
