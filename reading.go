package main

import (
	"log/slog"
	"strings"
	"sync"
	"time"
)

// Reading metrics, recorded only for readers who said yes. The browser
// reports a paragraph entering and leaving view; the server times the gap.
var (
	readMu sync.Mutex
	inView = map[string]time.Time{} // reader + " " + paraID → when it came into view
)

// maxDwell caps one stretch in view, so a tab left open overnight doesn't
// count as a night spent on one paragraph.
const maxDwell = 10 * time.Minute

// maxInView bounds inView: a client that posts Seen but never opens the
// stream never calls left or leftAll.
const maxInView = 50_000

func seen(reader, paraID string) {
	readMu.Lock()
	k := reader + " " + paraID
	if _, ok := inView[k]; !ok { // a second tab must not restart the stretch
		inView[k] = time.Now()
	}
	if len(inView) > maxInView {
		cut := time.Now().Add(-maxDwell)
		for k, t := range inView {
			if t.Before(cut) {
				delete(inView, k)
			}
		}
	}
	readMu.Unlock()
	if err := db.Seen(reader, paraID); err != nil {
		slog.Error("reading: seen", "err", err)
	}
	markHeat()
}

func left(reader, paraID string) {
	readMu.Lock()
	k := reader + " " + paraID
	t, ok := inView[k]
	delete(inView, k)
	readMu.Unlock()
	if ok {
		addDwell(reader, paraID, time.Since(t))
	}
}

// leftAll closes every paragraph still in view for a reader whose last tab
// closed: the browser sends no "left" for a closing tab.
func leftAll(reader string) {
	now := time.Now()
	type open struct {
		para string
		d    time.Duration
	}
	var closed []open
	readMu.Lock()
	for k, t := range inView {
		if r, para, ok := strings.Cut(k, " "); ok && r == reader {
			closed = append(closed, open{para, now.Sub(t)})
			delete(inView, k)
		}
	}
	readMu.Unlock()
	for _, o := range closed {
		addDwell(reader, o.para, o.d)
	}
}

func addDwell(reader, paraID string, d time.Duration) {
	if err := db.AddDwell(reader, paraID, min(d, maxDwell)); err != nil {
		slog.Error("reading: dwell", "err", err)
	}
	markHeat()
}
