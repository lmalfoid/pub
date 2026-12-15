package main

import (
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/go-via/via"
	"github.com/go-via/via/h"
	"github.com/go-via/via/on"

	"github.com/lmalfoid/pub/internal/book"
	"github.com/lmalfoid/pub/internal/store"
)

const (
	bookTitle = "The Heritage Circle"
	series    = "L. Malfoy" // the series; each book is one volume of it
	volume    = "I"
	siteName  = "L. Malfoy"
	tagline   = "A Harry Potter fan fiction series"
	author    = "lmalfoid"
	// blurb is the library card's two or three lines; empty hides the paragraph.
	blurb = "Eight years after Sectumsempra cut her open on a bathroom floor, an even deadlier version of the curse is killing the Aurors closing in on the Heritage Circle. Lucretia Malfoy must choose. She can stay silent and watch them die in her hands, or tell Harry Potter what she knows and lose everything she has left. The closer Potter comes, the harder the silence."
)

// tags are the fandom terms readers search for (AO3's tag names), shown under
// the author. Premise and genre only: nothing a chapter has yet to reveal.
var tags = []string{"Harry Potter", "Malfoid", "Female Draco Malfoy", "Post-war", "Political thriller", "Slow burn", "Morally grey"}

// assets is constant: via derives the CSP from it and panics if it varies.
var assets = via.Assets{Styles: []via.Style{{Href: "/static/site.css"}}}

var numWords = []string{"Zero", "One", "Two", "Three", "Four", "Five", "Six", "Seven", "Eight", "Nine", "Ten",
	"Eleven", "Twelve", "Thirteen", "Fourteen", "Fifteen", "Sixteen", "Seventeen", "Eighteen", "Nineteen", "Twenty",
	"Twenty-one", "Twenty-two", "Twenty-three", "Twenty-four", "Twenty-five", "Twenty-six", "Twenty-seven",
	"Twenty-eight", "Twenty-nine", "Thirty"}

func chapterLabel(n int) string {
	if n < len(numWords) {
		return "Chapter " + numWords[n]
	}
	return "Chapter " + strconv.Itoa(n)
}

// bookSlug prefixes the book's paths (/heritage-circle/ch/1), so later
// books in the series get their own.
const bookSlug = "heritage-circle"

func chapterHref(n int) string { return "/" + bookSlug + "/ch/" + strconv.Itoa(n) }

// top takes the rendered presence child: via.Child's argument must be a field
// selector on the page (l.Presence), not a copy passed in.
// It is the same on every page; chapter navigation lives in dock.
func top(live h.H) h.H {
	return h.Header(h.Class("top"),
		h.A(h.Class("brand"), h.Href("/"), h.Aria("label", siteName+", library"),
			h.Img(h.Src("/static/logo.svg"), h.Alt("")),
			h.Span(h.Class("words"),
				h.Span(h.Class("name"), h.Str("L. MALFOY")),
				h.Span(h.Class("series"), h.Str(tagline)),
			),
		),
		live,
	)
}

// dock is the reading bar fixed to the bottom of chapter and heatmap pages:
// progress (consented readers only), the phone chapter menu, the book and
// chapter (the book hidden under 900px, where the bar is full), prev/next,
// and tools (the Look settings on chapter pages). progress and tools may be
// nil.
func dock(ch book.Chapter, progress, tools h.H) h.H {
	kids := []h.H{h.Class("dock")}
	if progress != nil {
		kids = append(kids, progress)
	}
	bar := []h.H{h.Class("bar"), contents(ch.N),
		h.Span(h.Class("where"),
			h.Span(h.Class("title"),
				h.Img(h.Src("/static/oak-seal-clear.svg"), h.Alt("")),
				h.Em(h.Str(bookTitle)), h.Str(" · ")),
			h.Str(fmt.Sprintf("Ch. %d · %s", ch.N, ch.Title))),
		chnav(ch.N)}
	tail := []h.H{h.Class("tail")}
	if tools != nil {
		tail = append(tail, tools)
	}
	bar = append(bar, h.Div(tail...))
	return h.Div(append(kids, h.Div(bar...))...)
}

// contents is the dock's chapter menu on phones: a native <details>, so it
// opens without a script or a server round trip. Desktop hides it.
func contents(at int) h.H {
	return h.El("details", h.Class("contents"),
		h.El("summary", h.Aria("label", "Contents"),
			h.El("svg", h.RawAttr("viewBox", "0 0 24 24"), h.Aria("hidden", "true"),
				h.El("path", h.RawAttr("d", "M4 6h16M4 12h16M4 18h10")))),
		h.Nav(h.Class("menu"), h.Aria("label", "Chapters"),
			h.A(h.Href("/"), h.Str("Contents")),
			via.Each(chapters, func(c book.Chapter) h.H {
				cls := ""
				if c.N == at {
					cls = "at"
				}
				return h.A(h.Class(cls), h.Href(chapterHref(c.N)),
					h.Span(h.Class("n"), h.Str(c.N)), h.Span(h.Str(c.Title)))
			}),
		),
	)
}

// chnav is "‹ prev · Ch. n of N · next ›"; an end with no chapter is greyed.
func chnav(n int) h.H {
	_, hasPrev := chapterByN(n - 1)
	_, hasNext := chapterByN(n + 1)
	link := func(ok bool, to int, cls, label string) h.H {
		if !ok {
			return h.Span(h.Class("off "+cls), h.Str(label))
		}
		return h.A(h.Class(cls), h.Href(chapterHref(to)), h.Str(label))
	}
	return h.Nav(h.Class("chnav"), h.Aria("label", "Chapters"),
		link(hasPrev, n-1, "prev", "‹ prev"),
		h.Span(h.Class("at"), h.Str(fmt.Sprintf("Ch. %d of %d", n, len(chapters)))),
		link(hasNext, n+1, "next", "next ›"),
	)
}

// words counts a chapter's words, for "N words · about M min".
func words(c book.Chapter) int {
	n := 0
	for _, p := range paras(c) {
		for _, r := range p.Runs {
			n += len(strings.Fields(r.Text))
		}
	}
	return n
}

// paras lists a chapter's paragraphs in reading order, letters included.
func paras(c book.Chapter) []book.Para {
	var ps []book.Para
	for _, s := range c.Scenes {
		for _, b := range s.Blocks {
			ps = append(ps, b.Paras...)
		}
	}
	return ps
}

// paraOrder maps each paragraph ID to its position in the chapter.
func paraOrder(c book.Chapter) map[string]int {
	order := map[string]int{}
	for i, p := range paras(c) {
		order[p.ID] = i
	}
	return order
}

// thousands formats 60320 as "60,320".
func thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func footer() h.H {
	return h.Footer(
		h.P(h.Str("© 2026 lmalfoid · "), h.A(h.Href("/privacy"), h.Str("Privacy")), h.Str(" · "), h.A(h.Href("/me"), h.Str("Reader code"))),
		h.P(h.Str("Harry Potter and its characters, places and names belong to J.K. Rowling and Warner Bros. This is non-commercial fan fiction, not endorsed by them.")),
		h.P(h.Str("Drafted and revised with the help of AI tools.")),
	)
}

// Library lists the book and its exported chapters.
type Library struct {
	Presence Presence
	Now      Now
	Consent  Consent
	origin   string // originOf the request, for PageMeta
	intro    bool   // no chapter opened yet (crawlers included): show the intro
	cont     string // "Continue" href: the last chapter, at the furthest paragraph if tracked
	contN    int
	look     string             // lookClass
	replies  int                // unseen replies to this reader's notes
	reader   string             // readerKey: alerts need one
	pushOn   bool               // this browser has new-chapter alerts on
	pushMsg  string             // result of the last alert action
	PushSub  via.Signal[string] // PushSubscription JSON from push.js: only the browser knows it
}

func (l *Library) OnInit(ctx *via.Ctx) error {
	l.origin = originOf(ctx)
	p := prefs(ctx)
	l.intro, l.look = !p.Started, lookClass(ctx)
	l.reader, l.pushOn = ensureReader(ctx), p.Push != "" // Presence makes the session anyway; this gets it on the first visit too
	if l.reader != "" {
		_, l.replies = replies(l.reader, p.Replies)
	}
	if ch, ok := chapterByN(p.Last); ok {
		l.cont, l.contN = chapterHref(ch.N), ch.N
		if k := readerKey(ctx); k != "" && p.Consent == "yes" {
			if id, _ := furthest(ch, paraOrder(ch), k); id != "" {
				l.cont += "#p-" + id
			}
		}
	}
	return nil
}

// intro tells a new visitor what the site is, what their reading does here,
// and what it costs them.
func intro() h.H {
	return h.Section(h.Class("intro"), h.Aria("label", "About these books"),
		h.P(h.Class("lead"), h.El("strong", h.Str("The "+series+" books.")),
			h.Str(" A series of Harry Potter novels, posted as they’re written. Book "+volume+", "),
			h.Em(h.Str(bookTitle)), h.Str(", is going up now, chapter by chapter. There is no fixed release schedule. Visit regularly to check for a new chapter.")),
		h.Ul(
			h.Li(h.El("strong", h.Str("Your reading shapes them.")),
				h.Str("Tap ♥ on a paragraph that lands and “lost me” where you drift. Revisions follow what readers mark; "),
				h.A(h.Href(heatHref(1, "hearts")), h.Str("the heatmap")), h.Str(" shows it.")),
			h.Li(h.El("strong", h.Str("Talk in the margin.")),
				h.Str("Select words in a paragraph to leave a note. Other readers can reply, and the note becomes a thread; replies to yours wait on "),
				h.A(h.Href("/me"), h.Str("your page")), h.Str(". Notes from further into the book stay hidden until you get there.")),
			h.Li(h.El("strong", h.Str("No account.")),
				h.Str("You get a random name and nothing else is asked. "),
				h.A(h.Href("/privacy"), h.Str("What is kept")), h.Str(".")),
			h.Li(h.El("strong", h.Str("Read anywhere.")),
				h.Str("Add the site to your home screen and the books read offline.")),
		),
	)
}

func (l *Library) PageMeta() via.Meta {
	desc := blurb
	if desc == "" {
		desc = bookTitle + ", a Harry Potter fan fiction, as working drafts."
	}
	// The book's name and genre lead: they are what people search for.
	return withLook(shared(via.Meta{Title: bookTitle + " · " + series + ", Book " + volume + " · a Harry Potter fan fiction", Lang: "en", Assets: assets, Description: desc}, l.origin, "/"), l.look)
}

func (l *Library) View() h.H {
	total := 0
	for _, c := range chapters {
		total += words(c)
	}
	chs := "chapters"
	if len(chapters) == 1 {
		chs = "chapter"
	}
	return h.Div(h.Class("page"),
		top(via.Child(l.Presence)),
		h.Main(h.Class("library"),
			via.When(l.intro, intro),
			via.When(l.replies > 0, func() h.H {
				s := "replies"
				if l.replies == 1 {
					s = "reply"
				}
				return h.P(h.Class("replies-alert"), h.A(h.Href("/me#replies"), h.Str(fmt.Sprintf("%d new %s to your notes →", l.replies, s))))
			}),
			h.Div(h.Class("books"), h.Article(append([]h.H{h.Class("book"), itemscope, itemtype("Book")}, append(bookFacts(),
				h.A(h.Class("cover"), h.Href(chapterHref(1)), h.Aria("label", bookTitle),
					h.Span(
						h.Span(h.Class("vol"), h.Str(series)),
						h.Span(h.Class("t"),
							h.Span(h.Class("and"), h.Str("The")),
							h.Span(h.Class("t1"), h.Str("Heritage Circle")),
						),
						sealImg(),
					),
				),
				h.Div(h.Class("about"),
					h.H1(h.Span(h.Class("a"), h.Str(series+" · Book "+volume)), h.Span(h.Class("b"), h.Str(bookTitle))),
					h.Ul(h.Class("tags"), h.Aria("label", "Tags"), via.Each(tags, func(t string) h.H {
						return h.Li(prop("keywords"), h.Str(t))
					})),
					via.When(blurb != "", func() h.H { return h.P(h.Class("blurb"), prop("description"), h.Str(blurb)) }),
					h.Div(h.Class("meta"),
						h.Span(h.Str(fmt.Sprintf("%d %s", len(chapters), chs))),
						h.Span(h.Str(thousands(total)+" words")),
						via.Child(l.Now),
					),
					h.Div(h.Class("actions"),
						via.When(l.cont == "", func() h.H { return h.A(h.Class("btn"), h.Href(chapterHref(1)), h.Str("Start reading")) }),
						via.When(l.cont != "", func() h.H {
							return h.A(h.Class("btn"), h.Href(l.cont), h.Str(fmt.Sprintf("Continue · Ch. %d", l.contN)))
						}),
						h.A(h.Class("btn ghost"), h.Href(heatHref(1, "hearts")), h.Str("Heatmap")),
					),
					l.pushBox(),
				),
				// portrait: Lucretia on the ward, beside the cover below 1000px; wide screens show .rail-portrait instead (site.css)
				h.Img(h.Class("portrait"), h.Src("/static/lucretia.jpg"), h.Alt("Lucretia Malfoy in lime-green Healer's robes"), h.Width(560), h.Height(840)),
			)...)...)),
			h.H2(h.Class("toc-h"), h.Str("Chapters")),
			h.Ol(h.Class("toc"), via.Each(chapters, func(c book.Chapter) h.H {
				return h.Li(h.A(h.Href(chapterHref(c.N)),
					h.Span(h.Class("n"), h.Str(c.N)),
					h.Span(h.Str(c.Title)),
				))
			})),
			// rail-portraits: wide screens only, Harry left of main and Lucretia right (site.css)
			h.Div(h.Class("rail-portrait left"), h.Aria("hidden", "true"), h.Img(h.Src("/static/potter.jpg"), h.Alt(""))),
			h.Div(h.Class("rail-portrait"), h.Aria("hidden", "true"), h.Img(h.Src("/static/lucretia.jpg"), h.Alt(""))),
		),
		footer(),
		via.Child(l.Consent),
	)
}

// ChapterPage renders /{bookSlug}/ch/{n}. Each paragraph has ♥ and "lost me" toggles,
// bound on the page: a click re-renders the page and Datastar morphs it.
type ChapterPage struct {
	Presence Presence
	Consent  Consent
	ch       book.Chapter
	reader   string          // readerKey of the session; "" if none
	mine     map[string]bool // this reader's reactions, keyed "paraID kind"
	counts   map[string]int  // everyone's reactions, keyed "paraID kind"
	track    bool            // reader agreed to reading metrics
	order    map[string]int  // paraOrder(ch)
	furthest int             // paragraphs up to and including the furthest one reached; 0 if none
	origin   string          // originOf the request, for PageMeta
	look     string          // lookClass
	Look     Look
	// Notes (notes.go). The page is plain (a live page can't hold the live
	// Presence), so each action gets a fresh instance: the tab's note state
	// rides in signals bound in noteBridge, which every action posts back.
	Sel       via.Signal[string] // "paraID|words" from notes.js
	Open      via.Signal[string] // paragraph whose notes are shown
	Draft     via.Signal[string] // "paraID|words" of the note being written
	Reply     via.Signal[string] // ID of the note being replied to
	Body      via.Signal[string] // the open form's text
	Pulse     NotesPulse
	threads   map[string][]thread
	reported  map[int64]bool
	noteVer   int64 // notesVer at load: notes.js refreshes when the Pulse passes it
	noteMsg   string
	refreshed bool // set by Refresh (notes.go)
	author    bool
	reach     int // furthest chapter this reader opened, this one included
}

func (c *ChapterPage) OnInit(ctx *via.Ctx) error {
	n := ctx.Param[int]("n") // a non-numeric segment is already a 404
	ch, ok := chapterByN(n)
	if !ok {
		return via.ErrNotFound
	}
	c.ch = ch
	c.origin = originOf(ctx)
	c.order = paraOrder(ch)
	c.reader = ensureReader(ctx)
	// Only a real page open counts: the offline worker pre-fetches every
	// chapter (Sec-Fetch-Mode: same-origin), and OnInit also runs on actions.
	c.look = lookClass(ctx)
	p := prefs(ctx)
	if c.reader != "" && (!p.Started || p.Last != ch.N || p.Far < ch.N) && ctx.Request().Header.Get("Sec-Fetch-Mode") == "navigate" {
		p.Started, p.Last, p.Far = true, ch.N, max(p.Far, ch.N)
		ctx.Session().Put(p)
	}
	c.track = tracking(ctx)
	c.author, c.reach = p.Author, max(p.Far, p.Last, ch.N)
	c.loadMine()
	c.loadNotes()
	return nil
}

// OnReload runs after an action; without it via answers 204 and the
// buttons keep their pre-click state.
func (c *ChapterPage) OnReload(*via.Ctx) error {
	c.loadMine()
	c.loadNotes()
	return nil
}

func (c *ChapterPage) loadMine() {
	c.mine, c.counts, c.furthest = nil, nil, 0
	if db != nil {
		n, err := db.Counts(book.Prefix(c.ch.N))
		if err != nil {
			slog.Error("reactions: counts", "err", err)
		}
		c.counts = n
	}
	if c.reader == "" || db == nil {
		return
	}
	m, err := db.Mine(book.Prefix(c.ch.N), c.reader)
	if err != nil {
		slog.Error("reactions: read", "err", err)
		return
	}
	c.mine = m
	if !c.track {
		return
	}
	// Seen re-renders the page, so the bar moves as the reader does.
	_, c.furthest = furthest(c.ch, c.order, c.reader)
}

// furthest is the furthest paragraph of ch this reader reached, and how many
// paragraphs that is (0 if none).
func furthest(ch book.Chapter, order map[string]int, reader string) (id string, n int) {
	ids, err := db.Reached(book.Prefix(ch.N), reader)
	if err != nil {
		slog.Error("reading: reached", "err", err)
	}
	for _, x := range ids {
		if i, ok := order[x]; ok && i+1 > n {
			id, n = x, i+1
		}
	}
	return id, n
}

func (c *ChapterPage) Heart(ctx *via.Ctx, paraID string) { c.toggle(ctx, paraID, store.Heart) }
func (c *ChapterPage) Lost(ctx *via.Ctx, paraID string)  { c.toggle(ctx, paraID, store.Lost) }

// Seen and Left fire when a paragraph is half in view and when it drops
// below half. Both are bound only when the reader consented; the consent
// check here covers a choice changed in another tab.
func (c *ChapterPage) Seen(ctx *via.Ctx, paraID string) {
	if k := readerKey(ctx); k != "" && tracking(ctx) {
		seen(k, paraID)
	}
}

func (c *ChapterPage) Left(ctx *via.Ctx, paraID string) {
	if k := readerKey(ctx); k != "" && tracking(ctx) {
		left(k, paraID)
	}
}

// toggle trusts paraID: via dispatches only arguments this render bound.
func (c *ChapterPage) toggle(ctx *via.Ctx, paraID, kind string) {
	k := readerKey(ctx)
	if k == "" {
		return
	}
	if _, err := db.Toggle(paraID, kind, k); err != nil {
		slog.Error("reactions: toggle", "err", err)
	}
	markHeat()
}

func (c *ChapterPage) PageMeta() via.Meta {
	title := siteName
	if c.ch.N > 0 {
		// Chapter title first (tabs cut the end), then the book's name, which
		// is what a search for it matches.
		title = c.ch.Title + " · " + chapterLabel(c.ch.N) + " · " + bookTitle
	}
	desc := opening(c.ch, 155)
	return withLook(shared(via.Meta{Title: title, Lang: "en", Assets: assets, Description: desc}, c.origin, chapterHref(c.ch.N)), c.look)
}

func (c *ChapterPage) View() h.H {
	w := words(c.ch)
	next, hasNext := chapterByN(c.ch.N + 1)
	return h.Div(h.Class("page"),
		top(via.Child(c.Presence)),
		h.Main(h.Article(h.Class("chapter"), itemscope, itemtype("Chapter"),
			metaProp("position", fmt.Sprint(c.ch.N)),
			metaProp("datePublished", chapterDates[c.ch.N-1].Published.Format(time.DateOnly)),
			metaProp("dateModified", chapterDates[c.ch.N-1].Updated.Format(time.DateOnly)),
			h.Span(append([]h.H{h.Class("md"), prop("isPartOf"), itemscope, itemtype("Book")}, bookFacts()...)...),
			h.Div(h.Class("head"),
				h.Span(h.Class("kicker"), h.Str(chapterLabel(c.ch.N))),
				h.H1(prop("name"), h.Str(c.ch.Title)),
			),
			via.Each(c.ch.Scenes, c.scene),
			h.Div(h.Class("fleuron"), h.Aria("hidden", "true"), h.Str("· · ·")),
			h.P(h.Class("heatlink"), h.A(h.Href(heatHref(c.ch.N, "hearts")), h.Str("See what readers did with this chapter →"))),
			h.Div(h.Class("end"),
				h.Span(h.Class("meta"), h.Str(fmt.Sprintf("%s words · about %d min", thousands(w), max(1, (w+125)/250)))),
				via.When(hasNext, func() h.H {
					return h.A(h.Class("btn"), h.Href(chapterHref(next.N)), h.Str(chapterLabel(next.N)+": "+next.Title+" ›"))
				}),
			),
		)),
		footer(),
		dock(c.ch, c.progressOrNil(), via.Child(c.Look)),
		via.When(c.reader != "", c.noteBridge),
		via.Child(c.Pulse),
		via.Child(c.Consent),
	)
}

// progressOrNil is the progress bar for consented readers, nil otherwise.
func (c *ChapterPage) progressOrNil() h.H {
	if !c.track {
		return nil
	}
	return c.progress()
}

// progress is the board's 3px bar: how far into the chapter this reader has
// got, by the furthest paragraph reached. A <progress> element, not a styled
// div, because the width needs no inline style.
func (c *ChapterPage) progress() h.H {
	return h.El("progress", h.Class("progress"),
		h.RawAttr("max", strconv.Itoa(len(c.order))), h.RawAttr("value", strconv.Itoa(c.furthest)),
		h.Aria("label", "How far you have read"))
}

func (c *ChapterPage) scene(s book.Scene) h.H {
	return h.Section(
		// The ## title is a working label; readers see only blank space (hidden on a chapter's first scene in CSS).
		via.When(s.Title != "", func() h.H { return h.P(h.Class("break"), h.Aria("hidden", "true")) }),
		h.Div(h.Class("paras"), via.Each(s.Blocks, c.block)),
	)
}

func (c *ChapterPage) block(b book.Block) h.H {
	if b.Quote { // a letter or note: set as paper, salutation and signature placed
		kids := []h.H{h.Class("letter")}
		for i, p := range b.Paras {
			kids = append(kids, c.paraAs(p, letterRole(b.Paras, i)))
		}
		return h.Blockquote(kids...)
	}
	return via.Each(b.Paras, c.para)
}

func (c *ChapterPage) para(p book.Para) h.H { return c.paraAs(p, "") }

// paraAs renders one paragraph; role is an extra class ("salutation", …).
// Its id is the reaction key: it changes when the paragraph text does.
func (c *ChapterPage) paraAs(p book.Para, role string) h.H {
	cls := "para"
	if role != "" {
		cls += " " + role
	}
	kids := []h.H{h.ID("p-" + p.ID)}
	if c.track {
		kids = append(kids, watch(p.ID, c.Seen, c.Left)...)
	}
	return h.Div(append(kids, h.Class(cls), h.TabIndex(-1),
		h.P(c.noteRuns(p)),
		h.Div(h.Class("rail"),
			c.button(p.ID, store.Heart, heartIcon(), "Heart this paragraph", c.Heart),
			c.button(p.ID, store.Lost, h.Span(h.Str("lost me")), "", c.Lost),
			c.noteButton(p.ID),
		),
		// Rendered closed where notes exist: via authorises an action against a
		// render made without the browser's signals, so their buttons must exist
		// whether or not Open names this paragraph.
		via.When(c.Open.Get() == p.ID || len(c.threads[p.ID]) > 0, func() h.H { return c.notesPanel(p.ID) }),
	)...)
}

// button's aria may be "" when the label already says what it does.
func (c *ChapterPage) button(paraID, kind string, label h.H, aria string, fn func(*via.Ctx, string)) h.H {
	pressed := c.mine[paraID+" "+kind]
	cls := kind
	if pressed {
		cls += " on"
	}
	// The count is everyone's, 0 included, as on the design board.
	count := strconv.Itoa(c.counts[paraID+" "+kind])
	kids := []h.H{h.Type("button"), h.Class(cls), h.Aria("pressed", strconv.FormatBool(pressed)),
		on.Click(on.Bind(fn, paraID)), label, h.Span(h.Class("n"), h.Str(count))}
	if aria != "" {
		kids = append(kids, h.Aria("label", aria))
	}
	return h.Button(kids...)
}

// sealImg is the cover's emblem: an oak seal (static/oak-seal.svg; the oak is
// Fox-Davies' 1909 heraldic woodcut, public domain), drawn in the cover's
// green; the cover is dark in every theme. The dock uses oak-seal-clear.svg,
// the same seal without its backing disc, so the bar shows through.
func sealImg() h.H {
	return h.Img(h.Class("seal"), h.Src("/static/oak-seal.svg"), h.Alt(""))
}

// heartIcon is the board's heart; CSS fills it when pressed.
func heartIcon() h.H {
	return h.El("svg", h.RawAttr("viewBox", "0 0 24 24"), h.Aria("hidden", "true"),
		h.El("path", h.RawAttr("d", "M12 20s-7-4.4-7-10a4 4 0 0 1 7-2.6A4 4 0 0 1 19 10c0 5.6-7 10-7 10z")))
}

// watch reports a paragraph entering and leaving view. Datastar's
// on-intersect has no server binding of its own, so it re-dispatches as DOM
// events that on.Event binds to actions: no signal, no script file.
func watch(paraID string, seenFn, leftFn func(*via.Ctx, string)) []h.H {
	return []h.H{
		// Seen waits until the paragraph has been half in view for 1 s; Left
		// fires only after a Seen. A fast scroll sends nothing: one reader's
		// scroll once sent 278 actions/s and froze the host (12 Dec 2026).
		// Recorded dwell starts 1 s late.
		h.Data("on-intersect__half", "el._t = setTimeout(() => { el._t = 0; el._v = 1; el.dispatchEvent(new Event('seen')) }, 1000)"),
		h.Data("on-intersect__half__exit", "el._t ? (clearTimeout(el._t), el._t = 0) : el._v && (el._v = 0, el.dispatchEvent(new Event('left')))"),
		on.Event("seen", on.Bind(seenFn, paraID)),
		on.Event("left", on.Bind(leftFn, paraID)),
	}
}

func run(r book.Run) h.H {
	switch {
	case r.Strong && r.Em:
		return h.Strong(h.Em(h.Str(r.Text)))
	case r.Strong:
		return h.Strong(h.Str(r.Text))
	case r.Em:
		return h.Em(h.Str(r.Text))
	}
	return h.Str(r.Text)
}

// Privacy is a plain page; it states what the site stores today.
type Privacy struct {
	Presence Presence
	Consent  Consent
	look     string
}

func (p *Privacy) OnInit(ctx *via.Ctx) error {
	p.look = lookClass(ctx)
	return nil
}

func (p *Privacy) PageMeta() via.Meta {
	return withLook(via.Meta{Title: "Privacy · " + siteName, Lang: "en", Assets: assets}, p.look)
}

func (p *Privacy) View() h.H {
	return h.Div(h.Class("page"),
		top(via.Child(p.Presence)),
		h.Main(h.Class("prose"),
			h.H1(h.Str("Privacy")),
			h.P(h.Str("This site sets one cookie, a random session ID. It counts each reader once and gives you an anonymous name. Against it the site keeps your answer below, your text size and theme, and which chapters you opened. It expires within 180 days of your last visit.")),
			h.P(h.Str("Reactions (♥ and \"lost me\") are stored against the paragraph and a one-way hash of the session ID.")),
			h.P(h.Str("If you say yes to reading metrics, the site also records which paragraphs you reached and how long each was on screen, against the same hash. It is used only to revise the book. Say no and nothing of the kind is recorded.")),
			h.P(h.Str("Notes you leave on highlighted words are public. They show under your reader name with the words they quote, the date and the furthest chapter you had opened (so they stay hidden from readers behind you). Replies are notes too, shown in a thread under the note they answer. They are stored against the same hash. Delete one and nobody sees it again; three reports from other readers hide it.")),
			h.P(h.Str("If you make a reader code, the site stores only a one-way hash of it, next to the hash above. Requests are rate-limited by IP address; addresses are not stored.")),
			h.P(h.Str("No analytics services, no third-party scripts, no fonts or files from other servers.")),
		),
		footer(),
		via.Child(p.Consent),
	)
}
