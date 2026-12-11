package main

import (
	"context"
	"log/slog"
	"strings"
	"time"
	"unicode"
)

// The word filter deletes notes with profanity or sexual language. It runs as
// a fixed job (filterEvery) over every live reader note, so a change to
// the lists also clears notes posted before it. Words match whole, after
// lowercasing, undoing digit/symbol swaps (5h1t) and stretched letters
// (fuuuck, 3+ in a row), and joining spaced-out letters (f u c k), so "Scunthorpe",
// "cocktail" and "assassin" pass. Harry Potter's own swearing (bloody, git,
// bugger, arse, damn, bastard) is not listed: readers quote it.
const filterEvery = 5 * time.Minute

var (
	// exact words, by category
	filterWords = map[string][]string{
		"profanity": {"cunt", "cunts", "twat", "twats", "wanker", "wankers", "bitch", "bitches", "bitchy",
			"asshole", "assholes", "arsehole", "arseholes", "dickhead", "dickheads", "bullshit", "horseshit",
			"motherfucker", "motherfuckers", "wank", "wanks", "wanking", "wanked", "shit", "shits", "shitty", "shithead", "shitting", "bollocks"},
		"sexual": {"porn", "porno", "porny", "cum", "cumming", "cumshot", "jizz", "dildo", "dildos",
			"blowjob", "blowjobs", "handjob", "handjobs", "orgasm", "orgasms", "boner", "horny",
			"penis", "penises", "vagina", "vaginas", "clit", "clitoris", "pussy", "cock",
			"tits", "titties", "boobs", "nudes", "slut", "sluts", "slutty", "whore", "whores",
			"shag", "shagging", "shagged", "anal", "fellatio", "cunnilingus", "threesome", "erection"},
	}
	// word starts: every word beginning so, by category
	filterStarts = map[string][]string{
		"profanity": {"fuck", "motherfuck", "shithead"},
		"sexual":    {"masturbat", "pornograph", "cocksuck", "deepthroat"},
	}
	filterExact     = map[string]string{} // word → rule
	filterStretched = map[string]string{} // word with letter runs squeezed → rule, for stretched words only
)

func init() {
	for cat, ws := range filterWords {
		for _, w := range ws {
			filterExact[w] = cat + ": " + w
			filterStretched[collapse(w)] = cat + ": " + w
		}
	}
}

// leet undoes the usual digit and symbol swaps.
var leet = strings.NewReplacer("0", "o", "1", "i", "3", "e", "4", "a", "5", "s", "7", "t", "@", "a", "$", "s", "!", "i")

// collapse squeezes runs of one letter to one: "fuuuck" → "fuck".
func collapse(w string) string {
	var b strings.Builder
	var last rune
	for _, r := range w {
		if r != last {
			b.WriteRune(r)
		}
		last = r
	}
	return b.String()
}

// offending returns the rule a note's text breaks, or "".
func offending(text string) string {
	words := strings.FieldsFunc(leet.Replace(strings.ToLower(text)), func(r rune) bool { return !unicode.IsLetter(r) })
	// f u c k → fuck: runs of single letters count as one word too.
	var joined []string
	for i := 0; i < len(words); {
		j := i
		for j < len(words) && len([]rune(words[j])) == 1 {
			j++
		}
		if j-i >= 3 {
			joined = append(joined, strings.Join(words[i:j], ""))
		}
		if j == i {
			j++
		}
		i = j
	}
	for _, w := range append(words, joined...) {
		if rule := match(w, filterExact, func(s string) string { return s }); rule != "" {
			return rule
		}
		// Squeezed forms only for visibly stretched words: "bobs" is not "boobs".
		if stretched(w) {
			if rule := match(collapse(w), filterStretched, collapse); rule != "" {
				return rule
			}
		}
	}
	return ""
}

// match checks one word form against the exact words and the word starts
// (each start passed through form, so a squeezed word meets squeezed starts).
func match(w string, exact map[string]string, form func(string) string) string {
	if rule, ok := exact[w]; ok {
		return rule
	}
	for cat, starts := range filterStarts {
		for _, s := range starts {
			if strings.HasPrefix(w, form(s)) {
				return cat + ": " + s + "…"
			}
		}
	}
	return ""
}

// stretched reports whether a letter repeats 3+ times in a row ("fuuuck").
func stretched(w string) bool {
	rs := []rune(w)
	for i := 2; i < len(rs); i++ {
		if rs[i] == rs[i-1] && rs[i] == rs[i-2] {
			return true
		}
	}
	return false
}

// filterNotes deletes every live reader note that offends, and refreshes the
// chapters it changed.
func filterNotes(now time.Time) {
	ns, err := db.Filterable()
	if err != nil {
		slog.Error("filter: read", "err", err)
		return
	}
	changed := map[int]bool{}
	for _, n := range ns {
		rule := offending(n.Body)
		if rule == "" {
			continue
		}
		if err := db.RemoveNote(n.ID, rule, now); err != nil {
			slog.Error("filter: remove", "note", n.ID, "err", err)
			continue
		}
		slog.Info("filter: removed note", "note", n.ID, "ch", n.Ch, "rule", rule)
		changed[n.Ch] = true
	}
	for ch := range changed {
		bumpNotes(ch)
	}
}

// runFilter runs filterNotes now and every filterEvery until ctx ends.
func runFilter(ctx context.Context) {
	filterNotes(time.Now())
	t := time.NewTicker(filterEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			filterNotes(now)
		}
	}
}
