package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"sync"
)

// Offline reading: /sw.js is a service worker that caches the static files,
// the library and every chapter when installed, then serves navigations
// network first, falling back to the cached copy. Its cache name hashes the
// static files and the chapters, so a deploy that changes either makes the
// browser fetch a new worker, which re-caches and drops the old cache.
//
// A cached page says so (data-offline) and hides its live parts.
// Only navigations fall back to the cache. via's reconnect probe is a plain
// fetch of the page: served from cache it would read as "server back" and
// reload in a loop, so offline it fails as it should.

const swJS = `const V = %VERSION%;
const PAGES = %PAGES%;
const ASSETS = %ASSETS%;
const cacheable = p => p === "/" || p === "/privacy" || /^\/[a-z0-9-]+\/ch\/\d+$/.test(p);
self.addEventListener("install", e => e.waitUntil(caches.open(V).then(c =>
  c.addAll(ASSETS).then(() => Promise.all(PAGES.map(p =>
    fetch(p).then(r => r.ok && c.put(p, r)).catch(() => {}))))
).then(() => self.skipWaiting())));
self.addEventListener("activate", e => e.waitUntil(caches.keys().then(ks =>
  Promise.all(ks.filter(k => k !== V).map(k => caches.delete(k)))
).then(() => self.clients.claim())));
// New-chapter alerts (push.go): show the payload, open its chapter on click.
self.addEventListener("push", e => {
  const m = e.data ? e.data.json() : {};
  e.waitUntil(self.registration.showNotification(m.title || "New chapter", {
    body: m.body || "", icon: "/static/icon-192.png", data: {url: m.url || "/"}, tag: "chapter"}));
});
self.addEventListener("notificationclick", e => {
  e.notification.close();
  e.waitUntil(self.clients.openWindow(e.notification.data.url));
});
self.addEventListener("fetch", e => {
  const r = e.request, u = new URL(r.url);
  if (r.method !== "GET" || u.origin !== location.origin) return;
  if (r.mode === "navigate") {
    if (!cacheable(u.pathname)) return;
    // A cached copy is marked data-offline: site.css then hides what needs the
    // server (reactions, presence, consent, via's reconnect banner).
    const offline = m => m && m.text().then(t => new Response(t.replace("<html", "<html data-offline"),
      {headers: {"Content-Type": "text/html; charset=utf-8"}}));
    const cached = () => caches.match(u.pathname).then(m => m || caches.match("/")).then(offline);
    e.respondWith(fetch(r).then(res => {
      if (res.ok) { const cp = res.clone(); caches.open(V).then(c => c.put(u.pathname, cp)); }
      // 5xx: the app is down or restarting behind Caddy; the copy beats an error page.
      return res.status >= 500 ? cached().then(m => m || res) : res;
    }).catch(cached));
    return;
  }
  // Not /_via/datastar.js: without it an offline page is static HTML, with
  // no live parts to fail and no reconnect banner.
  if (!u.pathname.startsWith("/static/")) return;
  const put = res => { if (res.ok) { const cp = res.clone(); caches.open(V).then(c => c.put(r, cp)); } return res; };
  // Fonts never change under a name: cache first. CSS and the rest follow
  // the HTML, so network first: a page just deployed never meets old CSS.
  e.respondWith(u.pathname.startsWith("/static/fonts/")
    ? caches.match(r).then(m => m || fetch(r).then(put))
    : fetch(r).then(put).catch(() => caches.match(r)));
});
`

var (
	swOnce sync.Once
	swBody []byte
)

// buildSW fills swJS from the embedded files and the loaded chapters.
func buildSW() []byte {
	sum := sha256.New()
	sum.Write([]byte(swJS)) // a change to the worker itself also renames the cache
	var assets []string
	err := fs.WalkDir(files, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := files.ReadFile(p)
		if err != nil {
			return err
		}
		sum.Write(b)
		// og.png is for link previews, the licences for the repo: not reading.
		if ext := path.Ext(p); p != "static/og.png" && ext != ".txt" {
			assets = append(assets, "/"+p)
		}
		return nil
	})
	if err != nil {
		panic(err) // the files are embedded: a build fault
	}
	pages := []string{"/", "/privacy"}
	for _, c := range chapters {
		pages = append(pages, chapterHref(c.N))
		sum.Write(chapterSum(c))
	}
	js := func(v any) string { b, _ := json.Marshal(v); return string(b) }
	return []byte(strings.NewReplacer(
		"%VERSION%", js("lm-"+hex.EncodeToString(sum.Sum(nil))[:12]),
		"%PAGES%", js(pages),
		"%ASSETS%", js(assets),
	).Replace(swJS))
}

// serviceWorker serves /sw.js. At the root, so its scope is the whole site;
// no-cache, so a deploy reaches readers on their next visit.
func serviceWorker(w http.ResponseWriter, _ *http.Request) {
	swOnce.Do(func() { swBody = buildSW() })
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(swBody)
}
