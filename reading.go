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

func seen(reader, paraID string) {
	readMu.Lock()
	inView[reader+" "+paraID] = time.Now()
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
