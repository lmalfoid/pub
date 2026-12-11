package store

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestSessions(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ss, ctx := Sessions{s.DB}, context.Background()

	if _, ok, err := ss.Load(ctx, "a"); ok || err != nil {
		t.Fatalf("Load unknown = %v, %v", ok, err)
	}
	if ok, err := ss.SaveIf(ctx, "a", []byte("1"), time.Hour, 0); !ok || err != nil {
		t.Fatalf("first SaveIf = %v, %v", ok, err)
	}
	if ok, _ := ss.SaveIf(ctx, "a", []byte("x"), time.Hour, 0); ok {
		t.Fatal("SaveIf(0) over a live session applied")
	}
	data, v, ok, err := ss.LoadVersion(ctx, "a")
	if !ok || err != nil || string(data) != "1" {
		t.Fatalf("LoadVersion = %q, %v, %v", data, ok, err)
	}
	if ok, _ := ss.SaveIf(ctx, "a", []byte("2"), time.Hour, v); !ok {
		t.Fatal("SaveIf at current version refused")
	}
	if ok, _ := ss.SaveIf(ctx, "a", []byte("x"), time.Hour, v); ok {
		t.Fatal("SaveIf at stale version applied")
	}
	if err := ss.Delete(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := ss.Load(ctx, "a"); ok {
		t.Fatal("Load after Delete found the session")
	}
	if ok, _ := ss.SaveIf(ctx, "a", []byte("3"), time.Hour, 0); !ok {
		t.Fatal("SaveIf(0) after Delete refused")
	}
	if _, v2, _, _ := ss.LoadVersion(ctx, "a"); v2 <= v {
		t.Fatalf("version went %d → %d; must only rise", v, v2)
	}
	if err := ss.Save(ctx, "b", []byte("b"), -time.Hour); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := ss.Load(ctx, "b"); ok {
		t.Fatal("Load returned an expired session")
	}
}

func TestSessionDeleteSurvivesSweep(t *testing.T) {
	s, err := Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	ss, ctx := Sessions{s.DB}, context.Background()
	if ok, err := ss.SaveIf(ctx, "a", []byte("1"), time.Hour, 0); !ok || err != nil {
		t.Fatalf("SaveIf = %v, %v", ok, err)
	}
	_, before, _, _ := ss.LoadVersion(ctx, "a")
	if err := ss.Delete(ctx, "a"); err != nil {
		t.Fatal(err)
	}
	if err := ss.Sweep(); err != nil {
		t.Fatal(err)
	}
	if _, _, ok, err := ss.LoadVersion(ctx, "a"); ok || err != nil {
		t.Fatalf("deleted session loads: %v, %v", ok, err)
	}
	if ok, err := ss.SaveIf(ctx, "a", []byte("2"), time.Hour, 0); !ok || err != nil {
		t.Fatalf("SaveIf after delete = %v, %v", ok, err)
	}
	if _, after, _, _ := ss.LoadVersion(ctx, "a"); after <= before {
		t.Fatalf("version reused: %d after %d", after, before)
	}
}
