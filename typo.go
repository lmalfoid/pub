package main

import (
	"slices"
	"strings"
	"unicode"

	"github.com/lmalfoid/pub/internal/book"
)

// The manuscript is typed with straight quotes; the site sets them curly.
// It runs once on the loaded chapters, not in the export, because a
// paragraph's ID hashes its source text: changing the text in content/ would
// orphan every reaction.

// smarten curls the quotes of every paragraph in cs in place.
func smarten(cs []book.Chapter) {
	for ci := range cs {
		for si := range cs[ci].Scenes {
			for bi := range cs[ci].Scenes[si].Blocks {
				for _, p := range cs[ci].Scenes[si].Blocks[bi].Paras {
					smartenRuns(p.Runs)
				}
			}
		}
	}
}

// elisions open with an apostrophe, not an opening quote.
var elisions = []string{"em", "til", "tis", "twas", "cause", "n", "ere", "ow"}

// smartenRuns curls quotes across a paragraph's runs, since a quote can open
// in one run and close in the next (an italic word ending a line of speech).
func smartenRuns(runs []book.Run) {
	prev := ' ' // the paragraph starts as if after a space
	for i := range runs {
		src := []rune(strings.ReplaceAll(runs[i].Text, "...", "…"))
		var b strings.Builder
		for j, r := range src {
			next := ' '
			if j+1 < len(src) {
				next = src[j+1]
			} else if i+1 < len(runs) && runs[i+1].Text != "" {
				next = []rune(runs[i+1].Text)[0]
			}
			// After a dash the next rune decides: "These were—" closes,
			// —"No" opens.
			open := unicode.IsSpace(prev) || strings.ContainsRune("([‘“", prev) ||
				(strings.ContainsRune("—–", prev) && !unicode.IsSpace(next))
			switch r {
			case '"':
				if open {
					r = '“'
				} else {
					r = '”'
				}
			case '\'':
				if open && unicode.IsLetter(next) && !elided(src[j+1:]) {
					r = '‘'
				} else {
					r = '’' // apostrophe, closing quote, or '98
				}
			}
			b.WriteRune(r)
			prev = r
		}
		runs[i].Text = b.String()
	}
}

// elided reports whether rest starts with an elided word ('em, 'n'). It
// sees only the current run, which may hold no letters at all.
func elided(rest []rune) bool {
	f := strings.FieldsFunc(string(rest), func(r rune) bool { return !unicode.IsLetter(r) })
	return len(f) > 0 && slices.Contains(elisions, strings.ToLower(f[0]))
}

// letterRole names a paragraph's part in a quoted block (a letter): a short
// first line ending in a comma is the salutation, a short last line the
// signature. Anything else is body.
func letterRole(ps []book.Para, i int) string {
	text := func(p book.Para) string {
		var b strings.Builder
		for _, r := range p.Runs {
			b.WriteString(r.Text)
		}
		return strings.TrimSpace(b.String())
	}
	t := text(ps[i])
	switch {
	case len(ps) < 2:
		return ""
	case i == 0 && len([]rune(t)) <= 40 && strings.HasSuffix(t, ","):
		return "salutation"
	case i == len(ps)-1 && len([]rune(t)) <= 30:
		return "signoff"
	}
	return ""
}
