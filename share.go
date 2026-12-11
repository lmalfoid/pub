package main

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-via/via"
	"github.com/go-via/via/h"

	"github.com/lmalfoid/pub/internal/book"
)

// Link previews and canonical URLs. PageMeta gets no ctx, so a page that
// shares records its origin in OnInit.

// origins is SITE_ORIGIN split on commas; the first is the main one.
var origins []string

// originOf is the request's origin when SITE_ORIGIN lists it, else the main
// one; with SITE_ORIGIN unset (local runs), the request's own http origin.
func originOf(ctx *via.Ctx) string { return originFor(ctx.Request().Host) }

func originFor(host string) string {
	host = strings.ToLower(host)
	if len(origins) == 0 {
		return "http://" + host
	}
	if o := "https://" + host; slices.Contains(origins, o) {
		return o
	}
	return origins[0]
}

// shared adds the canonical URL and the Open Graph and Twitter card tags. OG
// title, description and url default from m's Title, Description, Canonical.
func shared(m via.Meta, origin, path string) via.Meta {
	if origin == "" {
		return m
	}
	m.Canonical = origin + path
	m.OG = map[string]string{
		"type":         "website",
		"site_name":    siteName,
		"image":        origin + "/static/og.png", // 1200×630: the cover and title
		"image:width":  "1200",
		"image:height": "630",
		"image:alt":    bookTitle + ", " + series + " Book " + volume,
	}
	m.Twitter = map[string]string{"card": "summary_large_image"}
	return m
}

// robots keeps crawlers off /me (a reader's own code) and /notes (author
// only), and points them at the sitemap.
func robots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	fmt.Fprintf(w, "User-agent: *\nDisallow: /me\nDisallow: /notes\n\nSitemap: %s/sitemap.xml\n", originFor(r.Host))
}

// sitemap lists the library and every exported chapter, the pages worth
// finding, with their stamped updated dates.
func sitemap(w http.ResponseWriter, r *http.Request) {
	o := originFor(r.Host)
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	fmt.Fprint(w, `<?xml version="1.0" encoding="UTF-8"?>`+"\n"+`<urlset xmlns="http://www.sitemaps.org/schemas/sitemap/0.9">`+"\n")
	fmt.Fprintf(w, "<url><loc>%s/</loc><lastmod>%s</lastmod></url>\n", o, lastUpdate().Format(time.DateOnly))
	for i, c := range chapters {
		fmt.Fprintf(w, "<url><loc>%s%s</loc><lastmod>%s</lastmod></url>\n", o, chapterHref(c.N), chapterDates[i].Updated.Format(time.DateOnly))
	}
	fmt.Fprint(w, "</urlset>\n")
}

// opening is the chapter's first words, cut at a word under max runes, for
// its meta description: a search result shows the prose, not a word count.
func opening(c book.Chapter, max int) string {
	var b strings.Builder
	for _, s := range c.Scenes {
		for _, bl := range s.Blocks {
			for _, p := range bl.Paras {
				for _, r := range p.Runs {
					for _, w := range strings.Fields(r.Text) {
						if b.Len() > 0 {
							w = " " + w
						}
						if len([]rune(b.String()+w)) > max-1 {
							return b.String() + "…"
						}
						b.WriteString(w)
					}
				}
			}
		}
	}
	return b.String()
}

// Schema.org microdata: via renders no <script>, so no JSON-LD; search
// engines read these attributes the same way.
var itemscope = h.RawAttr("itemscope", "")

func itemtype(t string) h.H       { return h.RawAttr("itemtype", "https://schema.org/"+t) }
func prop(name string) h.H        { return h.RawAttr("itemprop", name) }
func metaProp(name, v string) h.H { return h.El("meta", prop(name), h.RawAttr("content", v)) }
func linkProp(name, href string) h.H {
	return h.El("link", prop(name), h.Href(href))
}

// bookFacts are the Book's properties that the page doesn't show as text.
func bookFacts() []h.H {
	return []h.H{
		metaProp("name", bookTitle),
		linkProp("url", "/"),
		linkProp("image", "/static/og.png"),
		metaProp("genre", "Fan fiction"),
		metaProp("inLanguage", "en"),
		h.Span(h.Class("md"), prop("author"), itemscope, itemtype("Person"), metaProp("name", author)),
		h.Span(h.Class("md"), prop("isBasedOn"), itemscope, itemtype("CreativeWork"), metaProp("name", "Harry Potter")),
		h.Span(h.Class("md"), prop("isPartOf"), itemscope, itemtype("BookSeries"), metaProp("name", series)),
		metaProp("bookEdition", "Book "+volume),
	}
}
