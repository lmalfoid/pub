package main

import (
	"strings"

	"github.com/go-via/via"
	"github.com/go-via/via/h"
	"github.com/go-via/via/on"
)

// Reader settings: text size and theme, kept in the session (Prefs) and set
// as classes on <html> by each page's PageMeta, so the first paint is right
// and no client code is needed. A change reloads the page (as Consent.Accept
// does): <html> is outside what an action re-renders.

var sizes = []struct{ v, label, aria string }{{"s", "A−", "Smaller text"}, {"", "A", "Default text size"}, {"l", "A+", "Larger text"}}
var themes = []struct{ v, label string }{{"", "Dark"}, {"sepia", "Sepia"}, {"light", "Light"}}

// lookClass is the <html> class for the session's settings, "" for defaults.
func lookClass(ctx *via.Ctx) string {
	p := prefs(ctx)
	var cs []string
	if p.Size != "" {
		cs = append(cs, "size-"+p.Size)
	}
	if p.Theme != "" {
		cs = append(cs, "theme-"+p.Theme)
	}
	return strings.Join(cs, " ")
}

// withLook adds the settings class to a page's meta.
func withLook(m via.Meta, class string) via.Meta {
	if class != "" {
		m.HTMLAttrs = append(m.HTMLAttrs, via.Attr{Name: "class", Value: class})
	}
	return m
}

// Look is the "Aa" menu on chapter pages: a native <details>, so it opens
// without client code.
type Look struct {
	size, theme string
}

func (l *Look) OnInit(ctx *via.Ctx) error {
	p := prefs(ctx)
	l.size, l.theme = p.Size, p.Theme
	return nil
}

// Set takes "size:<v>" or "theme:<v>"; via dispatches only arguments this
// render bound, so v is always one of sizes or themes.
func (l *Look) Set(ctx *via.Ctx, kv string) {
	if isBot(ctx.Request()) {
		return
	}
	ctx.Session().Ensure()
	p := prefs(ctx)
	k, v, _ := strings.Cut(kv, ":")
	switch k {
	case "size":
		p.Size = v
	case "theme":
		p.Theme = v
	}
	ctx.Session().Put(p)
	ctx.Redirect(pagePath(ctx))
}

func (l *Look) View() h.H {
	opt := func(kv, label, aria string, on_ bool) h.H {
		kids := []h.H{h.Type("button"), h.Aria("pressed", map[bool]string{true: "true", false: "false"}[on_]),
			on.Click(on.Bind(l.Set, kv)), h.Str(label)}
		if aria != "" {
			kids = append(kids, h.Aria("label", aria))
		}
		return h.Button(kids...)
	}
	var sz, th []h.H
	for _, s := range sizes {
		sz = append(sz, opt("size:"+s.v, s.label, s.aria, l.size == s.v))
	}
	for _, t := range themes {
		th = append(th, opt("theme:"+t.v, t.label, "", l.theme == t.v))
	}
	return h.El("details", h.Class("look"),
		h.El("summary", h.Aria("label", "Text settings"), h.Str("Aa")),
		h.Div(h.Class("look-panel"),
			h.Div(h.Class("look-row"), h.Span(h.Str("Size")), h.Div(sz...)),
			h.Div(h.Class("look-row"), h.Span(h.Str("Theme")), h.Div(th...)),
		),
	)
}
