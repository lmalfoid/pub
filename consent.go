package main

import (
	"net/url"
	"strings"

	"github.com/go-via/via"
	"github.com/go-via/via/h"
	"github.com/go-via/via/on"
)

// Prefs is the session's one stored value (Session.Put replaces it whole).
type Prefs struct {
	Consent string `json:"consent,omitempty"` // "", "yes" or "no"
	Reader  string `json:"reader,omitempty"`  // reader key a code restored; "" = hash of the session ID
	Started bool   `json:"started,omitempty"` // opened a chapter: the library's intro is for those who haven't
	Last    int    `json:"last,omitempty"`    // chapter last opened: the library's "Continue"
	Size    string `json:"size,omitempty"`    // text size: "", "s" or "l" (look.go)
	Theme   string `json:"theme,omitempty"`   // "", "sepia" or "light"
	Far     int    `json:"far,omitempty"`     // furthest chapter opened: the notes' spoiler guard
	Author  bool   `json:"author,omitempty"`  // redeemed AUTHOR_CODE on /me
	Replies int64  `json:"replies,omitempty"` // newest reply to this reader's notes seen on /me
	Push    string `json:"push,omitempty"`    // this browser's push endpoint, while new-chapter alerts are on
}

func prefs(ctx *via.Ctx) Prefs {
	p, _ := ctx.Session().Get[Prefs]()
	return p
}

// tracking reports whether this reader agreed to reading metrics.
func tracking(ctx *via.Ctx) bool { return prefs(ctx).Consent == "yes" }

// Consent is the non-blocking bar asking for reading metrics. It is always
// rendered as a Child; the bar itself sits inside a When, so the Child's key
// never moves.
type Consent struct {
	choice string
}

func (c *Consent) OnInit(ctx *via.Ctx) error {
	c.choice = prefs(ctx).Consent
	return nil
}

// Accept reloads the page so the server renders it with tracking on.
func (c *Consent) Accept(ctx *via.Ctx) {
	if isBot(ctx.Request()) {
		return
	}
	ctx.Session().Ensure()
	p := prefs(ctx)
	p.Consent = "yes"
	ctx.Session().Put(p)
	ctx.Redirect(pagePath(ctx))
}

// Decline only hides the bar: nothing on the page changes.
func (c *Consent) Decline(ctx *via.Ctx) {
	if isBot(ctx.Request()) {
		return
	}
	ctx.Session().Ensure()
	p := prefs(ctx)
	p.Consent = "no"
	ctx.Session().Put(p)
	c.choice = "no"
}

func (c *Consent) View() h.H {
	return h.Div(via.When(c.choice == "", func() h.H {
		return h.Aside(h.Class("consent"), h.Aria("label", "Reading metrics"),
			h.P(h.Str("May I record how far you read and how long you stay on each paragraph? It shows me what to cut. No name, no tracking off this site. Reactions work either way. "),
				h.A(h.Href("/privacy"), h.Str("Details"))),
			h.Div(h.Class("choices"),
				h.Button(h.Type("button"), on.Click(c.Accept), h.Str("Yes")),
				h.Button(h.Type("button"), on.Click(c.Decline), h.Str("No thanks")),
			),
		)
	}))
}

// pagePath is the page the action came from. Action requests post to
// /_via/…, so the page is read from the same-origin Referer.
func pagePath(ctx *via.Ctx) string {
	u, err := url.Parse(ctx.Request().Referer())
	if err != nil || u.Host != ctx.Request().Host || !strings.HasPrefix(u.Path, "/") || strings.HasPrefix(u.Path, "/_via/") {
		return "/"
	}
	return u.Path
}
