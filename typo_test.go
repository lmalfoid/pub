package main

import (
	"testing"

	"github.com/lmalfoid/pub/internal/book"
)

func TestSmartenRuns(t *testing.T) {
	for _, c := range []struct {
		in   []string
		want string
	}{
		{[]string{`"Miss Malfoy. I'm here."`}, `“Miss Malfoy. I’m here.”`},
		{[]string{`"Look at me, please. `, `Legilimens`, `."`}, `“Look at me, please. Legilimens.”`},
		{[]string{`He said, "It's 'quiet' here," and left.`}, `He said, “It’s ‘quiet’ here,” and left.`},
		{[]string{`Summer of '98, rock 'n' roll, give 'em it.`}, `Summer of ’98, rock ’n’ roll, give ’em it.`},
		{[]string{`"These were—" She stopped... "No."`}, `“These were—” She stopped… “No.”`},
		{[]string{`the Malfoys' cellar`}, `the Malfoys’ cellar`},
		{[]string{`She said '`, `quiet`, `'.`}, `She said ‘quiet’.`}, // a quote ending its run: no panic
	} {
		runs := make([]book.Run, len(c.in))
		for i, s := range c.in {
			runs[i].Text = s
		}
		smartenRuns(runs)
		got := ""
		for _, r := range runs {
			got += r.Text
		}
		if got != c.want {
			t.Errorf("smartenRuns(%q)\n got %s\nwant %s", c.in, got, c.want)
		}
	}
}

func TestLetterRole(t *testing.T) {
	p := func(s string) book.Para { return book.Para{Runs: []book.Run{{Text: s}}} }
	letter := []book.Para{p("My dear Lucretia,"), p("I was in the gallery for your hearing."), p("A.S.")}
	for i, want := range []string{"salutation", "", "signoff"} {
		if got := letterRole(letter, i); got != want {
			t.Errorf("letterRole(%d) = %q, want %q", i, got, want)
		}
	}
	if got := letterRole([]book.Para{p("Short.")}, 0); got != "" {
		t.Errorf("one-paragraph quote got role %q", got)
	}
}

func TestWholeWords(t *testing.T) {
	text := "He comes in fast, like a man who has been told to search"
	for q, want := range map[string]string{
		"He comes in fast, like a man w": "He comes in fast, like a man who",
		"omes in":                        "comes in",
		"fast, like":                     "fast, like",
		"nowhere":                        "nowhere",
	} {
		if got := wholeWords(text, q); got != want {
			t.Errorf("wholeWords(%q) = %q, want %q", q, got, want)
		}
	}
}
