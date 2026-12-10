package book

import "testing"

const sample = `---
title: "T"
---

# Chapter One: Probation

## The room

She reads *the Prophet* again.

> My dear Lucretia,
>
> **SIGNED**

Nothing.

# Chapter Two: Door

Nothing.

Nothing.
`

func TestParse(t *testing.T) {
	chs, err := Parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	if len(chs) != 2 || chs[0].Title != "Probation" || chs[1].N != 2 {
		t.Fatalf("chapters: %+v", chs)
	}
	s := chs[0].Scenes
	if len(s) != 1 || s[0].Title != "The room" || len(s[0].Blocks) != 3 {
		t.Fatalf("scenes: %+v", s)
	}
	if r := s[0].Blocks[0].Paras[0].Runs; len(r) != 3 || !r[1].Em || r[1].Text != "the Prophet" {
		t.Fatalf("em runs: %+v", r)
	}
	q := s[0].Blocks[1]
	if !q.Quote || len(q.Paras) != 2 || !q.Paras[1].Runs[0].Strong {
		t.Fatalf("quote: %+v", q)
	}
	// Chapter Two has no ## heading: its paragraphs sit in one untitled scene.
	ps := chs[1].Scenes[0].Blocks
	a, b := ps[0].Paras[0].ID, ps[1].Paras[0].ID
	if a == b || a[:3] != "02-" || b[len(b)-2:] != "-2" {
		t.Fatalf("repeat IDs: %q %q", a, b)
	}
	if chs[0].Scenes[0].Blocks[2].Paras[0].ID == a {
		t.Fatal("same text in two chapters shares an ID")
	}
}
