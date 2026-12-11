package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/lmalfoid/pub/internal/book"
	"github.com/lmalfoid/pub/internal/store"
)

// chapterDates[n-1] are chapter n's dates, stamped at startup (stampChapters).
var chapterDates []store.Dates

// stampChapters records each exported chapter in the database, so a new one
// gets today as its publish date and a revised one a new updated date.
// It returns the newest chapter seen for the first time (0 if none): the
// one to announce.
func stampChapters(db *store.Store, now time.Time) (fresh int, err error) {
	chapterDates = make([]store.Dates, len(chapters))
	for i, c := range chapters {
		d, err := db.Stamp(c.N, hex.EncodeToString(chapterSum(c)), now)
		if err != nil {
			return 0, err
		}
		chapterDates[i] = d
		if d.Published.Unix() == now.Unix() {
			fresh = c.N
		}
	}
	return fresh, nil
}

// lastUpdate is the newest chapter's updated date: the book's.
func lastUpdate() time.Time {
	var t time.Time
	for _, d := range chapterDates {
		if d.Updated.After(t) {
			t = d.Updated
		}
	}
	return t
}

type atomLink struct {
	Rel  string `xml:"rel,attr,omitempty"`
	Href string `xml:"href,attr"`
}

type atomEntry struct {
	Title     string   `xml:"title"`
	Link      atomLink `xml:"link"`
	ID        string   `xml:"id"`
	Published string   `xml:"published"`
	Updated   string   `xml:"updated"`
	Summary   string   `xml:"summary"`
}

type atomFeed struct {
	XMLName  xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	Title    string      `xml:"title"`
	Subtitle string      `xml:"subtitle,omitempty"`
	Links    []atomLink  `xml:"link"`
	ID       string      `xml:"id"`
	Updated  string      `xml:"updated"`
	Author   string      `xml:"author>name"`
	Entries  []atomEntry `xml:"entry"`
}

// feedID is fixed, not the request's origin: a feed reader must see one
// feed whichever host it was found on.
const feedID = "tag:lmalfoid.com,2026:"

// feed is the Atom feed of chapters, newest first, so readers can follow
// new chapters.
func feed(w http.ResponseWriter, r *http.Request) {
	o := originFor(r.Host)
	f := atomFeed{
		Title:    bookTitle,
		Subtitle: blurb,
		Links:    []atomLink{{Rel: "self", Href: o + "/feed.xml"}, {Rel: "alternate", Href: o + "/"}},
		ID:       feedID + "book",
		Updated:  lastUpdate().Format(time.RFC3339),
		Author:   author,
	}
	for i, c := range slices.Backward(chapters) {
		d := chapterDates[i]
		f.Entries = append(f.Entries, atomEntry{
			Title:     chapterLabel(c.N) + ": " + c.Title,
			Link:      atomLink{Rel: "alternate", Href: o + chapterHref(c.N)},
			ID:        feedID + "ch/" + strconv.Itoa(c.N),
			Published: d.Published.Format(time.RFC3339),
			Updated:   d.Updated.Format(time.RFC3339),
			Summary:   opening(c, 300),
		})
	}
	w.Header().Set("Content-Type", "application/atom+xml; charset=utf-8")
	w.Write([]byte(xml.Header))
	enc := xml.NewEncoder(w)
	enc.Indent("", "  ")
	if err := enc.Encode(f); err != nil {
		slog.Error("feed", "err", err)
	}
}

// chapterSum hashes what a reader sees of a chapter: its title, scene titles
// and paragraph IDs (which hash the text). It dates revisions (stampChapters)
// and versions the offline cache (buildSW).
func chapterSum(c book.Chapter) []byte {
	sum := sha256.New()
	sum.Write([]byte(c.Title))
	for _, s := range c.Scenes {
		sum.Write([]byte("\n# " + s.Title))
		for _, b := range s.Blocks {
			for _, p := range b.Paras {
				sum.Write([]byte("\n" + p.ID))
			}
		}
	}
	return sum.Sum(nil)
}
