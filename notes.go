package main

import (
	"crypto/subtle"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/go-via/via"
	"github.com/go-via/via/h"
	"github.com/go-via/via/on"
	"github.com/go-via/via/topic"

	"github.com/lmalfoid/pub/internal/book"
	"github.com/lmalfoid/pub/internal/names"
	"github.com/lmalfoid/pub/internal/store"
)

// Reader notes on highlighted words. A reader selects words in one paragraph
// (static/notes.js hands the selection to the Start action: only the browser
// knows it), writes a note, and every reader sees the words highlighted.
// Once a second reader replies, the note shows as a thread. A note written
// by someone further into the book is withheld from readers behind them.

// Live notes. Each chapter has a version, bumped on every note change; the
// live NotesPulse child shows it, and notes.js runs the page's Refresh action
// when it passes the version the page rendered with. Via has no way for a
// child to re-render its page, hence the browser step.
var (
	verMu    sync.Mutex
	chVer    = map[int]int64{}
	beat     int64
	noteBeat = topic.New[int64]()
)

func bumpNotes(ch int) {
	verMu.Lock()
	defer verMu.Unlock()
	chVer[ch]++
	beat++
	noteBeat.Publish(beat)
}

func notesVer(ch int) int64 {
	verMu.Lock()
	defer verMu.Unlock()
	return chVer[ch]
}

func currentBeat() int64 {
	verMu.Lock()
	defer verMu.Unlock()
	return beat
}

// NotesPulse is the chapter's notes version, kept live for notes.js.
type NotesPulse struct {
	Beat via.State[int64]
	ch   int
}

func (n *NotesPulse) OnInit(ctx *via.Ctx) error {
	n.Beat.Track(ctx, noteBeat, currentBeat)
	// OnInit also runs on the stream's connect (…/ch/2/_via/sse).
	_, rest, _ := strings.Cut(ctx.Request().URL.Path, "/ch/")
	digits, _, _ := strings.Cut(rest, "/")
	n.ch, _ = strconv.Atoi(digits)
	return nil
}

func (n *NotesPulse) View() h.H {
	_ = n.Beat.Get() // any publish re-renders; the markup changes only for this chapter
	return h.Span(h.ID("notes-ver"), h.Class("md"), h.RawAttr("data-v", strconv.FormatInt(notesVer(n.ch), 10)))
}

// Refresh re-renders the page with the latest notes. OnInit already loaded
// them, so via's before/after renders would match and it would answer 204:
// the refreshed mark makes the after-render differ, and the patch is sent.
func (c *ChapterPage) Refresh(*via.Ctx) { c.refreshed = true }

const (
	noteMax  = 500 // runes per note
	quoteMin = 2   // runes of quoted text
	quoteMax = 300
)

// Posting limits. Via's action URLs carry opaque IDs, so Caddy can't single
// out note posts; the app counts them per reader and per client address.
const (
	postWindow    = 15 * time.Minute
	postsByReader = 8
	postsByAddr   = 30 // shared networks
)

var (
	postMu sync.Mutex
	posts  = map[string][]time.Time{}
)

// allowPost records a post against every key, or none when one is at its limit.
func allowPost(now time.Time, keys map[string]int) bool {
	postMu.Lock()
	defer postMu.Unlock()
	for k, limit := range keys {
		ts := posts[k]
		for len(ts) > 0 && now.Sub(ts[0]) > postWindow {
			ts = ts[1:]
		}
		posts[k] = ts
		if len(ts) >= limit {
			return false
		}
	}
	for k := range keys {
		posts[k] = append(posts[k], now)
	}
	if len(posts) > 10_000 { // drop idle keys
		for k, ts := range posts {
			if len(ts) == 0 || now.Sub(ts[len(ts)-1]) > postWindow {
				delete(posts, k)
			}
		}
	}
	return true
}

// clientAddr is the visitor's address: Caddy sets X-Forwarded-For to it and
// the app listens only on loopback.
func clientAddr(r *http.Request) string {
	if f, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ","); f != "" {
		return strings.TrimSpace(f)
	}
	host, _, _ := net.SplitHostPort(r.RemoteAddr)
	return host
}

// thread is a note and its replies, placed on the paragraph holding its words.
type thread struct {
	root    store.Note
	replies []store.Note
	people  int // distinct writers among the notes shown
}

func (t thread) isThread() bool { return t.people >= 2 }

// draft is the note being written; replyTo the note being answered.
func (c *ChapterPage) draft() (para, quote string) {
	para, quote, _ = strings.Cut(c.Draft.Get(), "|")
	return para, quote
}

func (c *ChapterPage) replyTo() int64 {
	id, _ := strconv.ParseInt(c.Reply.Get(), 10, 64)
	return id
}

func (c *ChapterPage) clearForm() {
	c.Draft.Set("")
	c.Reply.Set("")
	c.Body.Set("")
}

// quoteOK reports whether words are a quotable run of paragraph id's text.
func (c *ChapterPage) quoteOK(id, words string) bool {
	n := utf8.RuneCountInString(words)
	if n < quoteMin || n > quoteMax {
		return false
	}
	p, ok := c.paraByID(id)
	return ok && strings.Contains(paraText(p), words)
}

// paraText is a paragraph's plain text, as the browser's selection reads it.
func paraText(p book.Para) string {
	var b strings.Builder
	for _, r := range p.Runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

func squash(s string) string { return strings.Join(strings.Fields(s), " ") }

// wholeWords widens q, found in text, to the words it cuts into.
func wholeWords(text, q string) string {
	i := strings.Index(text, q)
	if i < 0 || q == "" {
		return q
	}
	isWord := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '’' }
	a, b := i, i+len(q)
	for a > 0 {
		r, n := utf8.DecodeLastRuneInString(text[:a])
		if !isWord(r) {
			break
		}
		a -= n
	}
	for b < len(text) {
		r, n := utf8.DecodeRuneInString(text[b:])
		if !isWord(r) {
			break
		}
		b += n
	}
	return text[a:b]
}

// shows reports whether this viewer sees note n at all. A note the word
// filter removed stays visible to its writer alone, so the filter gives no
// signal to game.
func (c *ChapterPage) shows(n store.Note) bool {
	if n.State == store.Deleted {
		return n.Removed != "" && c.reader != "" && n.Reader == c.reader
	}
	return n.Visible() || c.author
}

// withheld reports whether n's text would spoil a chapter this viewer hasn't opened.
func (c *ChapterPage) withheld(n store.Note) bool {
	return n.Reach > c.reach && !n.Author && !c.author && n.Reader != c.reader
}

// loadNotes groups the chapter's notes into threads on the paragraph that
// holds their words now: the paragraph they were written on, or, after a
// revision changed its ID, the first paragraph still holding the words.
func (c *ChapterPage) loadNotes() {
	c.threads = nil
	c.noteVer = notesVer(c.ch.N) // before the read: a change during it refreshes again
	if db == nil {
		return
	}
	ns, err := db.Notes(c.ch.N)
	if err != nil {
		slog.Error("notes: read", "err", err)
		return
	}
	place := placer(c.ch)
	byID := map[int64]*thread{}
	var roots []int64
	where := map[int64]string{}
	for _, n := range ns {
		if n.Root == 0 {
			byID[n.ID] = &thread{root: n}
			roots = append(roots, n.ID)
			where[n.ID] = place(n)
		} else if t := byID[n.Root]; t != nil && c.shows(n) {
			t.replies = append(t.replies, n)
		}
	}
	c.threads = map[string][]thread{}
	for _, id := range roots {
		t := byID[id]
		if where[id] == "" || (!c.shows(t.root) && len(t.replies) == 0) {
			continue
		}
		if !t.root.Visible() && !c.author && t.root.State != store.Deleted {
			continue // a hidden note hides its thread
		}
		seen := map[string]bool{}
		if c.shows(t.root) {
			seen[t.root.Reader] = true
		}
		for _, r := range t.replies {
			seen[r.Reader] = true
		}
		t.people = len(seen)
		c.threads[where[id]] = append(c.threads[where[id]], *t)
	}
	if c.reader != "" {
		m, err := db.Reported(c.reader)
		if err != nil {
			slog.Error("notes: reported", "err", err)
		}
		c.reported = m
	}
}

// OpenNotes shows a paragraph's notes; ToggleNotes also hides them.
func (c *ChapterPage) OpenNotes(_ *via.Ctx, paraID string) { c.Open.Set(paraID) }

func (c *ChapterPage) ToggleNotes(_ *via.Ctx, paraID string) {
	if c.Open.Get() == paraID {
		c.Open.Set("")
		c.clearForm()
		return
	}
	c.Open.Set(paraID)
}

// Start opens a note on the words notes.js put in Sel ("paraID|words").
func (c *ChapterPage) Start(*via.Ctx) {
	if c.reader == "" {
		return
	}
	id, q, _ := strings.Cut(c.Sel.Get(), "|")
	p, ok := c.paraByID(id)
	if !ok {
		return
	}
	q = wholeWords(paraText(p), squash(q))
	c.Open.Set(id)
	c.clearForm() // a form open elsewhere would hide the message below
	if !c.quoteOK(id, q) {
		c.noteMsg = "Select a few words within one paragraph."
		return
	}
	c.Draft.Set(id + "|" + q)
}

func (c *ChapterPage) paraByID(id string) (book.Para, bool) {
	for _, p := range paras(c.ch) {
		if p.ID == id {
			return p, true
		}
	}
	return book.Para{}, false
}

func (c *ChapterPage) ReplyTo(_ *via.Ctx, id int64) {
	c.clearForm()
	c.Reply.Set(strconv.FormatInt(id, 10))
}

func (c *ChapterPage) CancelNote(*via.Ctx) { c.clearForm() }

// Post saves the open note or reply.
func (c *ChapterPage) Post(ctx *via.Ctx) {
	dp, dq := c.draft()
	rid := c.replyTo()
	// Draft and Reply come from the browser: checked again here.
	if c.reader == "" || (rid == 0 && !c.quoteOK(dp, dq)) {
		return
	}
	body := strings.TrimSpace(c.Body.Get())
	if body == "" {
		return
	}
	if utf8.RuneCountInString(body) > noteMax {
		c.noteMsg = fmt.Sprintf("Keep it under %d characters.", noteMax)
		return
	}
	n := store.Note{Ch: c.ch.N, Para: dp, Quote: dq, Reader: c.reader, Author: c.author,
		Reach: c.reach, Body: body, At: time.Now()}
	if c.author {
		n.Reach = c.ch.N // the author's notes are written not to spoil
	}
	if rid != 0 {
		root, ok, err := db.Note(rid)
		if err != nil || !ok || root.Root != 0 || root.Ch != c.ch.N || !c.shows(root) {
			return
		}
		n.Root, n.Para, n.Quote = root.ID, root.Para, root.Quote
	}
	if !c.author && !allowPost(n.At, map[string]int{"r " + c.reader: postsByReader, "a " + clientAddr(ctx.Request()): postsByAddr}) {
		c.noteMsg = "That's a lot of notes at once. Try again in a few minutes."
		return
	}
	if _, err := db.AddNote(n); err != nil {
		slog.Error("notes: add", "err", err)
		c.noteMsg = "Something went wrong. Try again."
		return
	}
	c.clearForm()
	bumpNotes(c.ch.N) // OnReload then loads the notes at the new version
}

// DeleteNote, ReportNote and the author's Hide/Keep/Restore trust id: via
// dispatches only arguments this render bound, and it bound each only where
// this viewer may use it. The store checks the writer again for deletes.
func (c *ChapterPage) DeleteNote(_ *via.Ctx, id int64) {
	if c.reader != "" {
		c.noteDone(db.DeleteNote(id, c.reader))
	}
}

func (c *ChapterPage) ReportNote(_ *via.Ctx, id int64) {
	if c.reader != "" {
		c.noteDone(db.Report(id, c.reader))
	}
}

func (c *ChapterPage) HideNote(_ *via.Ctx, id int64)    { c.moderate(id, store.Hidden) }
func (c *ChapterPage) KeepNote(_ *via.Ctx, id int64)    { c.moderate(id, store.Kept) }
func (c *ChapterPage) RestoreNote(_ *via.Ctx, id int64) { c.moderate(id, "") }

func (c *ChapterPage) moderate(id int64, state string) {
	if c.author {
		c.noteDone(db.SetNoteState(id, state))
	}
}

// noteDone tells every open page of the chapter; OnReload loads this one's.
func (c *ChapterPage) noteDone(err error) {
	if err != nil {
		slog.Error("notes: change", "err", err)
		return
	}
	bumpNotes(c.ch.N)
}

// noteRuns renders a paragraph's runs with its noted words marked. A mark
// opens the paragraph's notes; overlapping notes share one mark.
func (c *ChapterPage) noteRuns(p book.Para) h.H {
	ts := c.threads[p.ID]
	if len(ts) == 0 {
		return via.Each(p.Runs, run)
	}
	text := paraText(p)
	cover := make([]int8, len(text)) // 0 none, 1 note, 2 thread
	for _, t := range ts {
		if i := strings.Index(text, t.root.Quote); i >= 0 {
			v := int8(1)
			if t.isThread() {
				v = 2
			}
			for j := i; j < i+len(t.root.Quote); j++ {
				cover[j] = max(cover[j], v)
			}
		}
	}
	var out []h.H
	off := 0
	for _, r := range p.Runs {
		for a := 0; a < len(r.Text); {
			b, v := a, cover[off+a]
			for b < len(r.Text) && cover[off+b] == v {
				b++
			}
			seg := run(book.Run{Text: r.Text[a:b], Em: r.Em, Strong: r.Strong})
			if v > 0 {
				cls := "hl"
				if v == 2 {
					cls = "hl many"
				}
				seg = h.El("mark", h.Class(cls), on.Click(on.Bind(c.OpenNotes, p.ID)), seg)
			}
			out = append(out, seg)
			a = b
		}
		off += len(r.Text)
	}
	return via.Each(out, func(x h.H) h.H { return x })
}

// noteButton is the rail's count of a paragraph's notes; it opens them.
func (c *ChapterPage) noteButton(paraID string) h.H {
	n, open := len(c.threads[paraID]), c.Open.Get() == paraID
	if n == 0 && !open {
		return h.Span() // a note starts from selected words; the button only reopens
	}
	cls := "notes-btn"
	if n > 0 {
		cls += " has"
	}
	return h.Button(h.Type("button"), h.Class(cls), h.Aria("expanded", strconv.FormatBool(open)),
		h.Aria("controls", "notes-"+paraID), on.Click(on.Bind(c.ToggleNotes, paraID)),
		h.Span(h.Str("notes")), h.Span(h.Class("n"), h.Str(strconv.Itoa(n))))
}

// notesPanel lists a paragraph's notes under it, with the open form.
func (c *ChapterPage) notesPanel(paraID string) h.H {
	ts := c.threads[paraID]
	dp, dq := c.draft()
	cls := "notes"
	if c.Open.Get() != paraID {
		cls += " closed"
	}
	kids := []h.H{h.ID("notes-" + paraID), h.Class(cls)}
	if dp == paraID {
		kids = append(kids, h.Div(h.Class("thread new"),
			h.Blockquote(h.Class("nq"), h.Str(dq)),
			c.form("Your note", "Post note")))
	}
	for _, t := range ts {
		kids = append(kids, c.thread(t))
	}
	if len(ts) == 0 && dp != paraID {
		kids = append(kids, h.P(h.Class("hint"), h.Str("No notes here yet. Select words in the paragraph to leave one.")))
	}
	if c.noteMsg != "" && c.Open.Get() == paraID && dp == "" && c.replyTo() == 0 {
		kids = append(kids, h.P(h.Class("note-msg"), h.Aria("live", "polite"), h.Str(c.noteMsg)))
	}
	kids = append(kids, h.Button(h.Type("button"), h.Class("notes-close"), on.Click(on.Bind(c.ToggleNotes, paraID)), h.Str("Close")))
	return h.Div(kids...)
}

func (c *ChapterPage) thread(t thread) h.H {
	label := "Note"
	if t.isThread() {
		label = fmt.Sprintf("Thread · %d readers", t.people)
	}
	kids := []h.H{h.Class("thread"),
		h.Div(h.Class("nlabel"), h.Str(label)),
		h.Blockquote(h.Class("nq"), h.Str(t.root.Quote)),
	}
	if c.shows(t.root) {
		kids = append(kids, c.note(t.root))
	} else {
		kids = append(kids, h.P(h.Class("ngone"), h.Str("The first note was deleted.")))
	}
	for _, r := range t.replies {
		kids = append(kids, c.note(r))
	}
	switch {
	case c.replyTo() == t.root.ID:
		kids = append(kids, c.form("Your reply", "Post reply"))
	case c.reader != "":
		kids = append(kids, h.Button(h.Type("button"), h.Class("nact reply"), on.Click(on.Bind(c.ReplyTo, t.root.ID)), h.Str("Reply")))
	}
	return h.Article(kids...)
}

func (c *ChapterPage) note(n store.Note) h.H {
	who, cls := names.For(n.Reader), "nwho"
	switch {
	case n.Author:
		who, cls = author, "nwho by-author"
	case n.Reader == c.reader:
		who += " (you)"
	}
	head := []h.H{h.Class("nhead"), h.Span(h.Class(cls), h.Str(who)),
		h.El("time", h.RawAttr("datetime", n.At.Format(time.RFC3339)), h.Str(n.At.Format("2 Jan")))}
	if n.Reach > c.ch.N && !n.Author {
		head = append(head, h.Span(h.Class("nreach"), h.Str("had read to "+chapterLabel(n.Reach))))
	}
	if c.author && n.State == store.Hidden {
		head = append(head, h.Span(h.Class("nflag"), h.Str("hidden")))
	}
	if c.author && n.Reports > 0 {
		head = append(head, h.Span(h.Class("nflag"), h.Str(fmt.Sprintf("reported ×%d", n.Reports))))
	}
	var body h.H
	if c.withheld(n) {
		body = h.P(h.Class("nbody withheld"), h.Str(fmt.Sprintf("Written by a reader who had read to %s. It shows once you get there.", chapterLabel(n.Reach))))
	} else {
		body = h.P(h.Class("nbody"), h.Str(n.Body))
	}
	var acts []h.H
	if n.Reader == c.reader && c.reader != "" {
		acts = append(acts, h.Button(h.Type("button"), h.Class("nact"), on.Click(on.Bind(c.DeleteNote, n.ID)), h.Str("Delete")))
	} else if c.reader != "" && !n.Author && !c.author {
		if c.reported[n.ID] {
			acts = append(acts, h.Span(h.Class("nact done"), h.Str("Reported")))
		} else {
			acts = append(acts, h.Button(h.Type("button"), h.Class("nact"), on.Click(on.Bind(c.ReportNote, n.ID)), h.Str("Report")))
		}
	}
	if c.author {
		if !n.Visible() {
			acts = append(acts, h.Button(h.Type("button"), h.Class("nact"), on.Click(on.Bind(c.KeepNote, n.ID)), h.Str("Show")))
		} else {
			acts = append(acts, h.Button(h.Type("button"), h.Class("nact"), on.Click(on.Bind(c.HideNote, n.ID)), h.Str("Hide")))
		}
		if n.State == store.Kept {
			acts = append(acts, h.Button(h.Type("button"), h.Class("nact"), on.Click(on.Bind(c.RestoreNote, n.ID)), h.Str("Let reports count")))
		}
	}
	return h.Div(h.Class("nitem"), h.Div(head...), body, h.Div(append([]h.H{h.Class("nacts")}, acts...)...))
}

// form is the one open note or reply form; Body holds what is typed, a
// signal because only the browser knows it until Post.
func (c *ChapterPage) form(label, submit string) h.H {
	return h.Form(h.Class("nform"), on.Submit(c.Post),
		h.Label(h.For("note-body"), h.Class("md"), h.Str(label)),
		h.Textarea(h.ID("note-body"), c.Body.Bind(), h.RawAttr("rows", "3"), h.MaxLength(noteMax),
			h.Placeholder(label+": what you thought, felt or couldn't follow"), h.Required(true), h.AutoFocus(true)),
		via.When(c.noteMsg != "", func() h.H { return h.P(h.Class("note-msg"), h.Aria("live", "polite"), h.Str(c.noteMsg)) }),
		h.Div(h.Class("nform-acts"),
			h.Button(h.Type("submit"), h.Class("btn"), h.Str(submit)),
			h.Button(h.Type("button"), h.Class("btn ghost"), on.Click(c.CancelNote), h.Str("Cancel")),
			h.Span(h.Class("nhint"), h.Str("Public, under your reader name.")),
		),
	)
}

// noteBridge is where notes.js hands over a selection: it fills Sel and
// clicks the button. Hidden from readers and assistive tech.
func (c *ChapterPage) noteBridge() h.H {
	in := func(s *via.Signal[string], id string) h.H {
		return h.Input(h.ID(id), h.Type("text"), h.TabIndex(-1), s.Bind())
	}
	return h.Div(h.ID("note-bridge"), h.Class("note-bridge"), h.Aria("hidden", "true"),
		h.RawAttr("data-v", strconv.FormatInt(c.noteVer, 10)),
		via.When(c.refreshed, func() h.H { return h.RawAttr("data-refreshed", "") }),
		in(&c.Sel, "note-sel"), in(&c.Open, "note-open"), in(&c.Draft, "note-draft"), in(&c.Reply, "note-reply"),
		h.Button(h.ID("note-start"), h.Type("button"), h.TabIndex(-1), on.Click(c.Start), h.Str("Note")),
		h.Button(h.ID("note-refresh"), h.Type("button"), h.TabIndex(-1), on.Click(c.Refresh), h.Str("Refresh")),
		// Post and CancelNote also sit in forms that exist only while a signal
		// names one; binding them here lets via authorise them (see paraAs).
		h.Button(h.Type("button"), h.TabIndex(-1), on.Click(c.Post), h.Str("Post")),
		h.Button(h.Type("button"), h.TabIndex(-1), on.Click(c.CancelNote), h.Str("Cancel")),
	)
}

// authorCode is AUTHOR_CODE (from /etc/lmalfoid.env); redeeming it on /me
// signs the browser in as the author. Unset, nobody is.
var authorCode = os.Getenv("AUTHOR_CODE")

func isAuthorCode(typed string) bool {
	t := strings.TrimSpace(typed)
	return len(authorCode) >= 24 && subtle.ConstantTimeCompare([]byte(t), []byte(authorCode)) == 1
}

// NotesPage is /notes: every note by chapter, for the author only (others get
// a 404). Notes whose words a revision removed are listed here alone.
type NotesPage struct {
	look  string
	notes []store.Note
}

func (n *NotesPage) PageMeta() via.Meta {
	return withLook(via.Meta{Title: "Notes · " + siteName, Lang: "en", Assets: assets, Robots: "noindex"}, n.look)
}

func (n *NotesPage) OnInit(ctx *via.Ctx) error {
	if !prefs(ctx).Author {
		return via.ErrNotFound
	}
	n.look = lookClass(ctx)
	ns, err := db.Notes(0)
	if err != nil {
		return err
	}
	n.notes = ns
	return nil
}

func (n *NotesPage) View() h.H {
	var kids []h.H
	last := 0
	for _, x := range n.notes {
		if x.Ch != last {
			last = x.Ch
			kids = append(kids, h.H2(h.Str(chapterLabel(x.Ch))))
		}
		quote := h.Str(x.Quote) // linked while its chapter is still published
		if _, ok := chapterByN(x.Ch); ok {
			quote = h.A(h.Href(chapterHref(x.Ch)+"#p-"+x.Para), quote)
		}
		who := names.For(x.Reader)
		if x.Author {
			who = author
		}
		state := x.State
		if x.Removed != "" {
			state = "removed by filter (" + x.Removed + ")"
		}
		if x.Reports > 0 {
			state += fmt.Sprintf(" reported ×%d", x.Reports)
		}
		cls := "nall"
		if x.Root != 0 {
			cls += " reply"
		}
		kids = append(kids, h.Div(h.Class(cls),
			via.When(x.Root == 0, func() h.H { return h.Blockquote(h.Class("nq"), quote) }),
			h.Div(h.Class("nhead"), h.Span(h.Class("nwho"), h.Str(who)), h.Str(" · "+x.At.Format("2 Jan 15:04")),
				h.Str(fmt.Sprintf(" · read to Ch. %d", x.Reach)), h.Span(h.Class("nflag"), h.Str(state))),
			h.P(h.Class("nbody"), h.Str(x.Body)),
		))
	}
	if len(kids) == 0 {
		kids = append(kids, h.P(h.Str("No notes yet.")))
	}
	return h.Div(h.Class("page"),
		top(nil, h.Span()),
		h.Main(append([]h.H{h.Class("prose notes-page"), h.H1(h.Str("Reader notes"))}, kids...)...),
		footer(),
	)
}

// placer finds the paragraph of ch that holds a note's words now: the one it
// was written on, or, after a revision changed that paragraph's ID, the first
// one still holding the words. "" means the words were revised away.
func placer(ch book.Chapter) func(store.Note) string {
	text := map[string]string{}
	var order []string
	for _, p := range paras(ch) {
		text[p.ID] = paraText(p)
		order = append(order, p.ID)
	}
	return func(n store.Note) string {
		if t, ok := text[n.Para]; ok && strings.Contains(t, n.Quote) {
			return n.Para
		}
		for _, id := range order {
			if strings.Contains(text[id], n.Quote) {
				return id
			}
		}
		return ""
	}
}

// writeNotesMD writes every note as Markdown for the writing process
// (deploy/notes.sh saves it as .claude/reader-notes.md): by chapter, then by
// paragraph in reading order, each thread with its replies. Removed, hidden
// and reported notes stay in, marked, since they are feedback too.
func writeNotesMD(w io.Writer, ns []store.Note, now time.Time) {
	type thread struct {
		root    store.Note
		replies []store.Note
	}
	byRoot := map[int64]*thread{}
	var roots []*thread
	for _, n := range ns {
		if n.Root == 0 {
			t := &thread{root: n}
			byRoot[n.ID] = t
			roots = append(roots, t)
		} else if t := byRoot[n.Root]; t != nil {
			t.replies = append(t.replies, n)
		}
	}
	line := func(n store.Note) string {
		who := names.For(n.Reader)
		if n.Author {
			who = author + " (author)"
		}
		var flags []string
		switch {
		case n.Removed != "":
			flags = append(flags, "removed by filter: "+n.Removed)
		case n.State == store.Deleted:
			flags = append(flags, "deleted by writer")
		case n.State == store.Hidden:
			flags = append(flags, "hidden")
		}
		if n.Reports > 0 {
			flags = append(flags, fmt.Sprintf("reported ×%d", n.Reports))
		}
		meta := fmt.Sprintf("%s, read to Ch. %d", n.At.Format("2 Jan"), n.Reach)
		if len(flags) > 0 {
			meta += "; " + strings.Join(flags, "; ")
		}
		return fmt.Sprintf("**%s** (%s): %s", who, meta, strings.Join(strings.Fields(n.Body), " "))
	}
	fmt.Fprintf(w, "# Reader notes\n\nExported %s: %d notes in %d threads. Written by readers of the published chapters; each > line quotes the words they selected.\n", now.UTC().Format(time.DateOnly), len(ns), len(roots))
	for _, ch := range chapters {
		place, order := placer(ch), paraOrder(ch)
		var here []*thread
		for _, t := range roots {
			if t.root.Ch == ch.N {
				here = append(here, t)
			}
		}
		if len(here) == 0 {
			continue
		}
		pos := func(t *thread) int {
			if id := place(t.root); id != "" {
				return order[id]
			}
			return len(order) // revised away: last
		}
		slices.SortStableFunc(here, func(a, b *thread) int { return pos(a) - pos(b) })
		fmt.Fprintf(w, "\n## %s: %s\n", chapterLabel(ch.N), ch.Title)
		for _, t := range here {
			where := "words since revised away"
			if p := pos(t); p < len(order) {
				where = fmt.Sprintf("¶ %d", p+1)
			}
			fmt.Fprintf(w, "\n### %s\n\n> %s\n\n- %s\n", where, t.root.Quote, line(t.root))
			for _, r := range t.replies {
				fmt.Fprintf(w, "  - %s\n", line(r))
			}
		}
	}
}

// replies returns the recent replies readers can see in threads this reader
// wrote in, newest first, and how many are newer than seen (Prefs.Replies).
func replies(reader string, seen int64) (rs []store.Note, unseen int) {
	all, err := db.RepliesTo(reader, 20)
	if err != nil {
		slog.Error("notes: replies", "err", err)
		return nil, 0
	}
	for _, n := range all {
		if !n.Visible() {
			continue
		}
		rs = append(rs, n)
		if n.ID > seen {
			unseen++
		}
	}
	return rs, unseen
}
