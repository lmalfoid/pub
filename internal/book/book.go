// Package book holds the exported chapters and parses the manuscript's
// markdown subset: # chapter, ## scene, paragraphs, > quotes, *em*, **strong**.
package book

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"
)

type Run struct {
	Text   string `json:"t"`
	Em     bool   `json:"em,omitempty"`
	Strong bool   `json:"strong,omitempty"`
}

// Para's ID hashes its source text, so a revised paragraph gets a new ID and
// its reactions start from zero.
type Para struct {
	ID   string `json:"id"`
	Runs []Run  `json:"runs"`
}

// Block is one plain paragraph, or a run of quoted paragraphs (a letter).
type Block struct {
	Quote bool   `json:"quote,omitempty"`
	Paras []Para `json:"paras"`
}

type Scene struct {
	Title  string  `json:"title"`
	Blocks []Block `json:"blocks"`
}

type Chapter struct {
	N      int     `json:"n"`
	Title  string  `json:"title"`
	Scenes []Scene `json:"scenes"`
}

var chapterRe = regexp.MustCompile(`^# Chapter [A-Za-z-]+: (.+)$`)

// Parse splits the manuscript into chapters, numbered in order.
func Parse(md string) ([]Chapter, error) {
	md = stripFrontMatter(md)
	var chs []Chapter
	var quote []Para
	var para []string
	cur := func() *Scene {
		if len(chs) == 0 {
			return nil
		}
		c := &chs[len(chs)-1]
		if len(c.Scenes) == 0 {
			c.Scenes = append(c.Scenes, Scene{})
		}
		return &c.Scenes[len(c.Scenes)-1]
	}
	flushQuote := func() {
		if len(quote) == 0 {
			return
		}
		if s := cur(); s != nil {
			s.Blocks = append(s.Blocks, Block{Quote: true, Paras: quote})
		}
		quote = nil
	}
	flushPara := func(isQuote bool) {
		if len(para) == 0 {
			return
		}
		p := newPara(strings.Join(para, " "))
		para = nil
		if isQuote {
			quote = append(quote, p)
			return
		}
		flushQuote()
		if s := cur(); s != nil {
			s.Blocks = append(s.Blocks, Block{Paras: []Para{p}})
		}
	}
	inQuote := false
	for i, line := range strings.Split(md, "\n") {
		t := strings.TrimRight(line, " \t")
		switch {
		case strings.HasPrefix(t, "# "):
			flushPara(inQuote)
			flushQuote()
			m := chapterRe.FindStringSubmatch(t)
			if m == nil {
				return nil, fmt.Errorf("line %d: chapter heading not \"# Chapter N: Title\": %q", i+1, t)
			}
			chs = append(chs, Chapter{N: len(chs) + 1, Title: m[1]})
			inQuote = false
		case strings.HasPrefix(t, "## "):
			flushPara(inQuote)
			flushQuote()
			if len(chs) == 0 {
				return nil, fmt.Errorf("line %d: scene before first chapter", i+1)
			}
			c := &chs[len(chs)-1]
			c.Scenes = append(c.Scenes, Scene{Title: strings.TrimPrefix(t, "## ")})
			inQuote = false
		case t == ">" || strings.HasPrefix(t, "> "):
			if !inQuote {
				flushPara(false)
			}
			inQuote = true
			if body := strings.TrimSpace(strings.TrimPrefix(t, ">")); body == "" {
				flushPara(true)
			} else {
				para = append(para, body)
			}
		case t == "":
			flushPara(inQuote)
			if inQuote {
				flushQuote()
				inQuote = false
			}
		default:
			if inQuote {
				flushPara(true)
				flushQuote()
				inQuote = false
			}
			para = append(para, strings.TrimSpace(t))
		}
	}
	flushPara(inQuote)
	flushQuote()
	for i := range chs {
		scopeIDs(&chs[i])
	}
	return chs, nil
}

// scopeIDs makes IDs unique per chapter: short lines ("Nothing.") repeat
// across the book, and their reactions must not pool. The k-th repeat of a
// text inside one chapter gets a -k suffix.
func scopeIDs(c *Chapter) {
	seen := map[string]int{}
	prefix := Prefix(c.N)
	for s := range c.Scenes {
		for b := range c.Scenes[s].Blocks {
			ps := c.Scenes[s].Blocks[b].Paras
			for p := range ps {
				id := ps[p].ID
				seen[id]++
				ps[p].ID = prefix + id
				if k := seen[id]; k > 1 {
					ps[p].ID += fmt.Sprintf("-%d", k)
				}
			}
		}
	}
}

func stripFrontMatter(md string) string {
	if !strings.HasPrefix(md, "---\n") {
		return md
	}
	if end := strings.Index(md[4:], "\n---\n"); end >= 0 {
		return md[4+end+5:]
	}
	return md
}

func newPara(src string) Para {
	sum := sha256.Sum256([]byte(src))
	return Para{ID: hex.EncodeToString(sum[:8]), Runs: inline(src)}
}

// inline handles **strong** and *em*; nesting is not used in the manuscript.
func inline(s string) []Run {
	var runs []Run
	var em, strong bool
	var b strings.Builder
	emit := func() {
		if b.Len() > 0 {
			runs = append(runs, Run{Text: b.String(), Em: em, Strong: strong})
			b.Reset()
		}
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '*' {
			b.WriteByte(s[i])
			continue
		}
		emit()
		if i+1 < len(s) && s[i+1] == '*' {
			strong = !strong
			i++
		} else {
			em = !em
		}
	}
	emit()
	return runs
}

// Load reads every chNN.json in dir, sorted by chapter number.
func Load(fsys fs.FS, dir string) ([]Chapter, error) {
	names, err := fs.Glob(fsys, dir+"/ch*.json")
	if err != nil {
		return nil, err
	}
	var chs []Chapter
	for _, n := range names {
		b, err := fs.ReadFile(fsys, n)
		if err != nil {
			return nil, err
		}
		var c Chapter
		if err := json.Unmarshal(b, &c); err != nil {
			return nil, fmt.Errorf("%s: %w", n, err)
		}
		chs = append(chs, c)
	}
	sort.Slice(chs, func(i, j int) bool { return chs[i].N < chs[j].N })
	return chs, nil
}

// Prefix starts every paragraph ID of chapter n; the store selects a
// chapter's rows by it.
func Prefix(n int) string { return fmt.Sprintf("%02d-", n) }
