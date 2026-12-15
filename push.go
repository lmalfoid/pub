package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/go-via/via"
	"github.com/go-via/via/h"
	"github.com/go-via/via/on"

	"github.com/lmalfoid/pub/internal/store"
	"github.com/lmalfoid/pub/internal/webpush"
)

// New-chapter alerts by Web Push: no account, no email. A reader turns them on
// from the library (static/push.js asks the browser for a subscription and
// hands it to SavePush); a chapter that appears for the first time on start
// is announced to every subscription. VAPID_KEY (made by install.sh) signs
// the requests; without it the button is not shown.
var vapid *webpush.VAPID

// pushSub is what PushSubscription.toJSON() gives.
type pushSub struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// SavePush stores the subscription push.js put in PushSub.
func (l *Library) SavePush(ctx *via.Ctx) {
	raw := l.PushSub.Get()
	l.PushSub.Set("")
	k := readerKey(ctx)
	var s pushSub
	if vapid == nil || k == "" || len(raw) > 2048 || json.Unmarshal([]byte(raw), &s) != nil ||
		!webpush.Allowed(s.Endpoint) || s.Keys.P256dh == "" || s.Keys.Auth == "" {
		l.pushMsg = "That browser’s alert service isn’t one this site can reach."
		return
	}
	ok, err := db.Subscribe(store.PushSub{Endpoint: s.Endpoint, P256dh: s.Keys.P256dh, Auth: s.Keys.Auth, Reader: k}, time.Now())
	if err != nil {
		slog.Error("push: subscribe", "err", err)
	}
	if !ok {
		l.pushMsg = "Alerts couldn’t be turned on. Try again later."
		return
	}
	p := prefs(ctx)
	p.Push = s.Endpoint
	ctx.Session().Put(p)
	l.pushOn = true
}

// StopPush forgets this browser's subscription.
func (l *Library) StopPush(ctx *via.Ctx) {
	p := prefs(ctx)
	if p.Push != "" {
		if err := db.Unsubscribe(p.Push, readerKey(ctx)); err != nil {
			slog.Error("push: unsubscribe", "err", err)
		}
	}
	p.Push = ""
	ctx.Session().Put(p)
	l.pushOn = false
}

// pushBox is the library's alert switch. The bridge input and the SavePush
// button are hidden; push.js fills one and clicks the other.
func (l *Library) pushBox() h.H {
	if vapid == nil || l.reader == "" {
		return h.Span()
	}
	return h.Div(h.Class("push"),
		via.When(!l.pushOn, func() h.H {
			return h.Button(h.ID("push-on"), h.Type("button"), h.Class("btn ghost"), h.RawAttr("data-key", vapid.Public),
				h.Str("Alert me to new chapters"))
		}),
		via.When(l.pushOn, func() h.H {
			return h.P(h.Class("push-state"), h.Str("This browser hears of new chapters. "),
				h.Button(h.Type("button"), h.Class("linkish"), on.Click(l.StopPush), h.Str("Stop")))
		}),
		via.When(l.pushMsg != "", func() h.H { return h.P(h.Class("push-state"), h.Str(l.pushMsg)) }),
		h.Div(h.Class("note-bridge"), h.Aria("hidden", "true"),
			h.Input(h.ID("push-sub"), h.Type("text"), h.TabIndex(-1), l.PushSub.Bind()),
			h.Button(h.ID("push-save"), h.Type("button"), h.TabIndex(-1), on.Click(l.SavePush), h.Str("Save")),
			// StopPush is bound here too: via authorises it against a render that
			// may not show the Stop link.
			h.Button(h.Type("button"), h.TabIndex(-1), on.Click(l.StopPush), h.Str("Stop")),
		),
	)
}

// announce pushes chapter n to every subscription.
func announce(n int) {
	ch, ok := chapterByN(n)
	if vapid == nil || !ok {
		return
	}
	subs, err := db.PushSubs()
	if err != nil {
		slog.Error("push: subs", "err", err)
		return
	}
	sent, gone, failed := push(subs, fmt.Sprintf("%s: %s", chapterLabel(n), ch.Title), "New in "+bookTitle+".", chapterHref(n))
	slog.Info("push: announced", "chapter", n, "sent", sent, "gone", gone, "failed", failed)
}

// push sends one alert to subs, a few at a time, and drops the ones the push
// service says are gone.
func push(subs []store.PushSub, title, body, href string) (sent, gone, failed int) {
	payload, _ := json.Marshal(map[string]string{"title": title, "body": body, "url": href})
	contact := "https://lmalfoid.com"
	if len(origins) > 0 {
		contact = origins[0]
	}
	client := &http.Client{Timeout: 15 * time.Second}
	var wg sync.WaitGroup
	var mu sync.Mutex
	sem := make(chan struct{}, 4)
	for _, s := range subs {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer func() { <-sem; wg.Done() }()
			err := vapid.Send(context.Background(), client, s.Endpoint, s.P256dh, s.Auth, payload, contact, 72*time.Hour)
			if errors.Is(err, webpush.ErrGone) {
				if err := db.Unsubscribe(s.Endpoint, ""); err != nil {
					slog.Error("push: drop", "err", err)
				}
			} else if err != nil {
				slog.Warn("push: send", "err", err)
			}
			mu.Lock()
			defer mu.Unlock()
			switch {
			case errors.Is(err, webpush.ErrGone):
				gone++
			case err != nil:
				failed++
			default:
				sent++
			}
		}()
	}
	wg.Wait()
	return sent, gone, failed
}

// TestPush sends the author a test alert on this browser, to check delivery.
func (m *MePage) TestPush(ctx *via.Ctx) {
	p := prefs(ctx)
	if !p.Author || vapid == nil {
		return
	}
	m.note = "Turn on alerts from the library first, in this browser."
	if p.Push == "" {
		return
	}
	subs, err := db.PushSubs()
	if err != nil {
		slog.Error("push: subs", "err", err)
		return
	}
	for _, s := range subs {
		if s.Endpoint == p.Push {
			sent, gone, _ := push([]store.PushSub{s}, "Test alert", "Alerts reach this browser.", "/me")
			switch {
			case sent == 1:
				m.note = "Test alert sent."
			case gone == 1:
				m.note = "The browser’s push service says this subscription is gone. Turn alerts on again."
			default:
				m.note = "The push service refused the alert; the server log has why."
			}
			return
		}
	}
}
