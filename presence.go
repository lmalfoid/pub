package main

import (
	"fmt"
	"sort"
	"strings"
	"sync"

	"github.com/go-via/via"
	"github.com/go-via/via/h"
	"github.com/go-via/via/on"
	"github.com/go-via/via/topic"

	"github.com/lmalfoid/pub/internal/names"
)

// Site-wide presence: who is here and where. A reader counts once however
// many tabs and browsers they have open (topic.NumSubs counts tabs), so
// readers are keyed by reader key (readerKey).
var (
	presMu   sync.Mutex
	tabs     = map[string]int{}    // reader key → open live tabs
	whereOf  = map[string]string{} // reader key → page of their latest tab
	presence = topic.New[Here]()
)

// Here is what every open tab is told on each join or leave.
type Here struct {
	Readers []Reader // sorted by name
}

type Reader struct {
	Key   string // reader key: lets a tab find itself
	Name  string
	Where string
}

// maxWhere bounds whereOf; past it, entries of readers with no open tab go.
const maxWhere = 10_000

// hereLocked builds the snapshot; presMu must be held.
func hereLocked() Here {
	var rs []Reader
	for k := range tabs {
		rs = append(rs, Reader{Key: k, Name: names.For(k), Where: whereOf[k]})
	}
	sort.Slice(rs, func(i, j int) bool { return rs[i].Name < rs[j].Name })
	return Here{Readers: rs}
}

func currentHere() Here {
	presMu.Lock()
	defer presMu.Unlock()
	return hereLocked()
}

// arrive names the reader and, when where is set, records their page.
func arrive(key, where string) string {
	presMu.Lock()
	defer presMu.Unlock()
	if len(whereOf) >= maxWhere {
		for id := range whereOf {
			if tabs[id] == 0 {
				delete(whereOf, id)
			}
		}
	}
	if where != "" {
		whereOf[key] = where
	}
	return names.For(key)
}

// join and leave publish under presMu, as via's presence demo does, so
// publishes reach tabs in order and the last one a tab sees is current.
func join(key string) {
	presMu.Lock()
	defer presMu.Unlock()
	tabs[key]++
	presence.Publish(hereLocked())
}

func leave(key string) {
	presMu.Lock()
	defer presMu.Unlock()
	if tabs[key]--; tabs[key] <= 0 {
		delete(tabs, key)
		go leftAll(key) // off presMu: it writes the database
	}
	presence.Publish(hereLocked())
}

// whereLabel names a page for the "Here now" list.
func whereLabel(path string) string {
	switch {
	case path == "/":
		return "contents"
	case strings.Contains(path, "/ch/"):
		_, n, _ := strings.Cut(path, "/ch/")
		return "Ch. " + n
	case strings.Contains(path, "/heat/"):
		return "heatmap"
	}
	return strings.TrimPrefix(path, "/")
}

// Presence is the page's one live unit: the "reading now" pill and the
// "Here now" panel it opens. Readers is server-held State, so it reaches the
// browser as rendered HTML over the SSE stream, never as a client signal.
// Track subscribes before OnConnect runs, so this tab's own join is not missed.
type Presence struct {
	Readers via.State[Here]
	name    string
	me      string // readerKey of this session
	open    bool   // panel shown; per tab, kept on the live instance
}

// panelRows caps the list; the rest show as "+ N more".
const panelRows = 5

func (p *Presence) OnInit(ctx *via.Ctx) error {
	p.Readers.Track(ctx, presence, currentHere)
	// Read the key here: Ensure returns "" inside push handlers. A bot gets
	// "" and is neither named nor counted.
	key := ensureReader(ctx)
	if key == "" {
		return nil
	}
	p.me = key
	// OnInit also runs on the stream's connect (/ch/2/_via/sse) and on
	// actions (/ch/2/_via/a/…); the page path is whatever precedes /_via/.
	where := ""
	if page, _, _ := strings.Cut(ctx.Request().URL.Path, "/_via/"); page != "" {
		where = whereLabel(page)
	}
	p.name = arrive(key, where)
	// OnConnect/OnDispose run only for a real stream, so a crawler's GET,
	// which never connects, is not counted.
	ctx.OnConnect(func() { join(key) })
	ctx.OnDispose(func() { leave(key) })
	return nil
}

func (p *Presence) Toggle(*via.Ctx) { p.open = !p.open }

func (p *Presence) View() h.H {
	rs := p.Readers.Get().Readers
	n := max(len(rs), 1) // the GET renders before this tab has joined
	return h.Div(h.Class("live"),
		h.Button(h.Type("button"), h.Class("pill"), on.Click(p.Toggle),
			h.Aria("expanded", fmt.Sprint(p.open)), h.Aria("controls", "here-now"),
			h.Span(h.Class("dot"), h.Aria("hidden", "true")),
			h.Span(h.Str(n), h.Span(h.Class("lbl"), h.Str(" reading now"))),
		),
		via.When(p.name != "", func() h.H {
			return h.A(h.Class("me"), h.Href("/me"), h.Str("you are "), h.El("b", h.Str(p.name)))
		}),
		via.When(p.open, func() h.H { return p.panel(rs) }),
	)
}

// panel lists this reader first, then the others by name.
func (p *Presence) panel(rs []Reader) h.H {
	var list, others []Reader
	for _, r := range rs {
		if r.Key == p.me {
			list = append(list, r)
		} else {
			others = append(others, r)
		}
	}
	list = append(list, others...)
	more := 0
	if len(list) > panelRows {
		more, list = len(list)-panelRows, list[:panelRows]
	}
	return h.Div(h.ID("here-now"), h.Class("herenow"),
		h.Div(h.Class("hn-title"), h.Str("Here now")),
		via.Each(list, func(r Reader) h.H {
			name, cls := r.Name, "hn-name"
			if r.Key == p.me {
				name, cls = r.Name+" (you)", "hn-name you"
			}
			return h.Div(h.Class("hn-row"), h.Span(h.Class(cls), h.Str(name)), h.Span(h.Class("hn-where"), h.Str(r.Where)))
		}),
		via.When(more > 0, func() h.H { return h.Div(h.Class("hn-more"), h.Str(fmt.Sprintf("+ %d more", more))) }),
	)
}

// Now is the library card's "N reading now": the same count as the pill,
// tracked on its own so the plain Library root never re-renders on a join.
type Now struct {
	Readers via.State[Here]
}

func (n *Now) OnInit(ctx *via.Ctx) error {
	n.Readers.Track(ctx, presence, currentHere)
	return nil
}

func (n *Now) View() h.H {
	c := max(len(n.Readers.Get().Readers), 1) // as Presence: the GET renders before this tab joins
	return h.Span(h.Class("now"), h.Str(fmt.Sprintf("%d reading now", c)))
}
