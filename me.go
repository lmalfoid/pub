package main

import (
	"fmt"
	"log/slog"

	"github.com/go-via/via"
	"github.com/go-via/via/h"
	"github.com/go-via/via/on"

	"github.com/lmalfoid/pub/internal/names"
	"github.com/lmalfoid/pub/internal/store"
)

// MePage is /me: the reader's name, a code to save, and a form to bring an
// earlier reader back with their code. Its only actions are MakeCode, Redeem
// and SignOut (no presence pill, no consent bar), so Caddy's rate limit on
// /me/_via/a/* covers exactly those (deploy/Caddyfile).
type MePage struct {
	look string // lookClass
	// Typed is a signal because only the browser knows what was typed.
	Typed   via.Signal[string]
	name    string
	code    string // shown once, right after it is made; never stored readable
	note    string // result of the last action
	author  bool
	replies []store.Note // recent replies to this reader's notes
	seen    int64        // Prefs.Replies before this visit: newer replies are marked new
	reach   int          // furthest chapter opened: later readers' replies stay withheld
}

// SignOut drops the author flag; the reader name stays.
func (m *MePage) SignOut(ctx *via.Ctx) {
	p := prefs(ctx)
	p.Author = false
	ctx.Session().Put(p)
	ctx.Redirect("/me")
}

func (m *MePage) PageMeta() via.Meta {
	return withLook(via.Meta{Title: "Your reader code · " + siteName, Lang: "en", Assets: assets, Robots: "noindex"}, m.look)
}

func (m *MePage) OnInit(ctx *via.Ctx) error {
	m.look = lookClass(ctx)
	p := prefs(ctx)
	m.author, m.seen, m.reach = p.Author, p.Replies, max(p.Far, p.Last)
	if k := ensureReader(ctx); k != "" {
		m.name = names.For(k)
		m.replies, _ = replies(k, p.Replies)
		// A real visit marks them seen; OnInit also runs on this page's actions.
		if len(m.replies) > 0 && m.replies[0].ID > p.Replies && ctx.Request().Header.Get("Sec-Fetch-Mode") == "navigate" {
			p.Replies = m.replies[0].ID
			ctx.Session().Put(p)
		}
	}
	return nil
}

// MakeCode shows a new code and cancels the reader's earlier one.
func (m *MePage) MakeCode(ctx *via.Ctx) {
	k := readerKey(ctx)
	if k == "" {
		return
	}
	c, err := db.NewCode(k)
	if err != nil {
		slog.Error("codes: new", "err", err)
		m.note = "Something went wrong. Try again."
		return
	}
	m.code, m.note = c, ""
}

// Redeem makes this browser read as the reader the code belongs to. The
// session ID rotates after, as after any login.
func (m *MePage) Redeem(ctx *via.Ctx) {
	if ctx.Session().ID() == "" || isBot(ctx.Request()) {
		return
	}
	if isAuthorCode(m.Typed.Get()) {
		p := prefs(ctx)
		if p.Reader == "" {
			p.Reader = readerKey(ctx) // Rotate changes the session ID the key hashes
		}
		p.Author = true
		ctx.Session().Put(p)
		ctx.Session().Rotate()
		ctx.Redirect("/me")
		return
	}
	k, ok, err := db.Redeem(m.Typed.Get())
	if err != nil {
		slog.Error("codes: redeem", "err", err)
		m.note = "Something went wrong. Try again."
		return
	}
	if !ok {
		m.note = "That code doesn't match a reader."
		return
	}
	p := prefs(ctx)
	p.Reader = k
	ctx.Session().Put(p)
	ctx.Session().Rotate()
	ctx.Redirect("/me")
}

func (m *MePage) View() h.H {
	return h.Div(h.Class("page"),
		top(nil, h.Span()),
		h.Main(h.Class("prose me-page"),
			h.H1(h.Str("Your reader code")),
			via.When(m.name != "", func() h.H {
				return h.P(h.Str("You are "), h.Strong(h.Class("you"), h.Str(m.name)), h.Str(". This browser remembers you for up to 180 days."))
			}),
			via.When(m.author, func() h.H {
				return h.Div(h.Class("author-box"),
					h.P(h.Str("This browser is signed in as the author: your notes show as "), h.Strong(h.Str(author)), h.Str(", and you can hide any note. "),
						h.A(h.Href("/notes"), h.Str("All notes →"))),
					h.Button(h.Type("button"), h.Class("btn ghost"), on.Click(m.SignOut), h.Str("Sign out as author")),
					via.When(vapid != nil, func() h.H {
						return h.Button(h.Type("button"), h.Class("btn ghost"), on.Click(m.TestPush), h.Str("Send a test alert"))
					}),
				)
			}),
			via.When(len(m.replies) > 0, m.repliesList),
			h.H2(h.Str("Save a code")),
			h.P(h.Str("A code brings back your name, reactions and reading progress in another browser, or here after the cookie is gone. Anyone with it can react as you. Making a new code cancels the old one.")),
			via.When(m.code != "", func() h.H {
				return h.Div(h.Class("code-shown"),
					h.El("output", h.Class("code"), h.Str(m.code)),
					h.P(h.Class("hint"), h.Str("Copy it now: it is shown only once.")),
				)
			}),
			h.Button(h.Type("button"), h.Class("btn"), on.Click(m.MakeCode), h.Str("Make a code")),
			h.H2(h.Str("Have a code?")),
			h.Form(h.Class("redeem"), on.Submit(m.Redeem),
				h.Label(h.For("code-in"), h.Str("Reader code")),
				h.Input(h.ID("code-in"), h.Type("text"), m.Typed.Bind(), h.AutoComplete("off"),
					h.RawAttr("autocapitalize", "characters"), h.RawAttr("spellcheck", "false"),
					h.MaxLength(48), h.Placeholder("XXXX-XXXX-XXXX"), h.Required(true)),
				h.Button(h.Type("submit"), h.Class("btn ghost"), h.Str("Use code")),
			),
			via.When(m.note != "", func() h.H { return h.P(h.Class("note"), h.Aria("live", "polite"), h.Str(m.note)) }),
			// Caddy answers a 429 past its limit, which shows as no change here.
			h.P(h.Class("note"), h.Str("Ten tries per 15 minutes. If nothing happens, wait and try again.")),
		),
		footer(),
	)
}

// repliesList shows recent replies to this reader's notes, the unseen ones
// marked, each linked to its paragraph. A reply from further into the book
// is withheld, as on the chapter page.
func (m *MePage) repliesList() h.H {
	return h.Section(h.ID("replies"), h.Class("replies"),
		h.H2(h.Str("Replies to your notes")),
		via.Each(m.replies, func(n store.Note) h.H {
			who := names.For(n.Reader)
			if n.Author {
				who = author + " · author"
			}
			body := n.Body
			if n.Reach > m.reach && !n.Author {
				body = fmt.Sprintf("Written by a reader who had read to %s. It shows once you get there.", chapterLabel(n.Reach))
			}
			return h.Div(h.Class("reply-item"),
				h.Div(h.Class("nhead"),
					via.When(n.ID > m.seen, func() h.H { return h.Span(h.Class("new"), h.Str("new")) }),
					h.Span(h.Class("nwho"), h.Str(who)),
					h.Str(n.At.Format("2 Jan")+" · "+chapterLabel(n.Ch)),
				),
				h.Blockquote(h.Class("nq"), h.A(h.Href(chapterHref(n.Ch)+"#p-"+n.Para), h.Str(n.Quote))),
				h.P(h.Class("nbody"), h.Str(body)),
			)
		}),
	)
}
