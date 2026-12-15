package main

import (
	"fmt"
	"log/slog"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/go-via/via"
	"github.com/go-via/via/h"
	"github.com/go-via/via/topic"

	"github.com/lmalfoid/pub/internal/book"
	"github.com/lmalfoid/pub/internal/store"
)

// Heat changes arrive with every reaction and every paragraph read. They
// mark the map dirty; one publish every heatEvery re-renders open heatmaps,
// so a busy chapter costs viewers a frame per interval, not per event.
var (
	heatDirty atomic.Bool
	heatTopic = topic.New[struct{}]()
)

const heatEvery = 5 * time.Second

func markHeat() { heatDirty.Store(true) }

func heatLoop() {
	for range time.Tick(heatEvery) {
		if heatDirty.Swap(false) {
			heatTopic.Publish(struct{}{})
		}
	}
}

type metric struct {
	key, label string
	value      func(*store.ParaStat) float64 // shade source
	text       func(*store.ParaStat) string
}

func perReader(n, readers int) string {
	if readers == 0 {
		return strconv.Itoa(n)
	}
	return fmt.Sprintf("%d · %d%%", n, n*100/readers)
}

var metrics = []metric{
	{"hearts", "♥", func(s *store.ParaStat) float64 { return float64(s.Hearts) },
		func(s *store.ParaStat) string { return "♥ " + strconv.Itoa(s.Hearts) }},
	{"lost", "lost me", func(s *store.ParaStat) float64 { return float64(s.Lost) },
		func(s *store.ParaStat) string { return "lost " + strconv.Itoa(s.Lost) }},
	{"notes", "notes", func(s *store.ParaStat) float64 { return float64(s.Notes) },
		func(s *store.ParaStat) string { return "notes " + strconv.Itoa(s.Notes) }},
	{"dropoff", "stopped here", func(s *store.ParaStat) float64 {
		if s.Reached == 0 {
			return 0
		}
		return float64(s.Dropped) / float64(s.Reached)
	}, func(s *store.ParaStat) string { return "stopped " + perReader(s.Dropped, s.Reached) }},
	{"dwell", "time on screen", func(s *store.ParaStat) float64 {
		if s.Reached == 0 {
			return 0
		}
		return float64(s.DwellMs) / float64(s.Reached)
	}, func(s *store.ParaStat) string {
		if s.Reached == 0 {
			return "–"
		}
		return fmt.Sprintf("%.0fs avg", float64(s.DwellMs)/float64(s.Reached)/1000)
	}},
}

func metricByKey(k string) (metric, bool) {
	for _, m := range metrics {
		if m.key == k {
			return m, true
		}
	}
	return metric{}, false
}

// HeatPage is public: /{bookSlug}/heat/{n}/{metric}. The page is plain; the map is
// its live Child, so pushes re-render the map only.
type HeatPage struct {
	look     string // lookClass
	Presence Presence
	Consent  Consent
	Map      HeatMap
	ch       book.Chapter
	m        metric
}

func (p *HeatPage) OnInit(ctx *via.Ctx) error {
	p.look = lookClass(ctx)
	ch, m, ok := heatParams(ctx)
	if !ok {
		return via.ErrNotFound
	}
	p.ch, p.m = ch, m
	return nil
}

// heatParams reads the path; the map Child reads it too, since a Child's
// fields are not seeded from the parent's OnInit.
func heatParams(ctx *via.Ctx) (book.Chapter, metric, bool) {
	ch, ok := chapterByN(ctx.Param[int]("n"))
	if !ok {
		return book.Chapter{}, metric{}, false
	}
	m, ok := metricByKey(ctx.Param[string]("metric"))
	return ch, m, ok
}

func (p *HeatPage) PageMeta() via.Meta {
	title := "Heatmap · " + siteName
	if p.ch.N > 0 {
		title = "Heatmap: " + chapterLabel(p.ch.N) + " · " + siteName
	}
	// noindex: reaction counts, not the book; the chapters are what to find.
	return withLook(via.Meta{Title: title, Lang: "en", Assets: assets, Robots: "noindex"}, p.look)
}

func (p *HeatPage) View() h.H {
	return h.Div(h.Class("page"),
		top(via.Child(p.Presence)),
		h.Main(
			h.P(h.Class("kicker"), h.A(h.Href(chapterHref(p.ch.N)), h.Str("← "+chapterLabel(p.ch.N)+": "+p.ch.Title))),
			h.H1(h.Str("What readers did")),
			h.Nav(h.Class("metrics"), via.Each(metrics, func(m metric) h.H {
				cls := ""
				if m.key == p.m.key {
					cls = "on"
				}
				return h.A(h.Class(cls), h.Href(heatHref(p.ch.N, m.key)), h.Str(m.label))
			})),
			via.Child(p.Map),
		),
		footer(),
		via.When(p.ch.N > 0, func() h.H { return dock(p.ch, nil, nil) }),
		via.Child(p.Consent),
	)
}

func heatHref(n int, key string) string {
	return "/" + bookSlug + "/heat/" + strconv.Itoa(n) + "/" + key
}

// HeatMap is the live unit: the chapter text shaded by one metric.
type HeatMap struct {
	ch      book.Chapter
	m       metric
	stats   map[string]*store.ParaStat
	readers int
	top     float64 // highest shade value in the chapter, for scaling
}

func (hm *HeatMap) OnInit(ctx *via.Ctx) error {
	ch, m, ok := heatParams(ctx)
	if !ok {
		return via.ErrNotFound
	}
	hm.ch, hm.m = ch, m
	ctx.Listen(heatTopic, func(*via.Ctx, struct{}) { hm.load() })
	hm.load()
	return nil
}

func (hm *HeatMap) load() {
	order := paraOrder(hm.ch)
	stats, readers, err := db.Stats(book.Prefix(hm.ch.N), order)
	if err != nil {
		slog.Error("heat: stats", "err", err)
		return
	}
	hm.stats, hm.readers, hm.top = stats, readers, 0
	for _, s := range stats {
		hm.top = max(hm.top, hm.m.value(s))
	}
}

func readersNote(n int) string {
	who := strconv.Itoa(n) + " readers have"
	if n == 1 {
		who = "1 reader has"
	}
	return who + " shared reading data for this chapter. Under about 30, the shading is mostly noise."
}

func (hm *HeatMap) View() h.H {
	return h.Article(h.Class("chapter heat "+hm.m.key),
		h.P(h.Class("note"), h.Str(readersNote(hm.readers))),
		via.Each(hm.ch.Scenes, func(s book.Scene) h.H {
			return h.Section(
				via.When(s.Title != "", func() h.H { return h.P(h.Class("break"), h.Aria("hidden", "true")) }),
				via.Each(s.Blocks, func(b book.Block) h.H {
					if b.Quote {
						return h.Blockquote(via.Each(b.Paras, hm.para))
					}
					return via.Each(b.Paras, hm.para)
				}),
			)
		}),
	)
}

// para shades by bucket class (h0–h9): the CSP allows no inline styles.
func (hm *HeatMap) para(p book.Para) h.H {
	s := hm.stats[p.ID]
	if s == nil {
		s = &store.ParaStat{}
	}
	bucket := 0
	if hm.top > 0 {
		bucket = min(9, int(hm.m.value(s)/hm.top*9+0.5))
	}
	return h.P(h.ID("p-"+p.ID), h.Class("h"+strconv.Itoa(bucket)),
		via.Each(p.Runs, run),
		h.Span(h.Class("stat"), h.Str(hm.m.text(s))),
	)
}
