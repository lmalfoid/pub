// Command pub serves the L. Malfoy reader site.
//
// Env:
//
//	ADDR             listen address (default 127.0.0.1:8080; Caddy sits in front)
//	SITE_ORIGIN      public origins, comma-separated, main one first, e.g.
//	                 https://example.org; sets the trusted origins, Secure
//	                 cookies and the origin of canonical and preview URLs.
//	                 Required in production.
//	VIA_SESSION_KEY  session signing key; without it sessions die on restart
//	                 (sessions themselves are kept in DB_PATH)
//	DB_PATH          SQLite file (default data/pub.db)
//	BACKUP_DIR       daily database copies, 14 kept (default backups/ beside DB_PATH)
//	VAPID_KEY        signs new-chapter push alerts (push.go); made by install.sh; unset hides the button
//	AUTHOR_CODE      redeemed on /me, makes the browser the author (notes.go); ignored under 24 characters
package main

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/go-via/via"

	"github.com/lmalfoid/pub/internal/book"
	"github.com/lmalfoid/pub/internal/store"
	"github.com/lmalfoid/pub/internal/webpush"
)

// Content and assets are embedded so a deploy is one file.
//
//go:embed static content
var files embed.FS

var (
	chapters []book.Chapter
	db       *store.Store
)

func chapterByN(n int) (book.Chapter, bool) {
	if n >= 1 && n <= len(chapters) && chapters[n-1].N == n {
		return chapters[n-1], true
	}
	return book.Chapter{}, false
}

func env(k, def string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return def
}

func version() string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, s := range bi.Settings {
			if s.Key == "vcs.revision" && len(s.Value) >= 7 {
				return s.Value[:7]
			}
		}
	}
	return "dev"
}

// sessionTTL bounds how long a reader may stay away and still be the same
// reader. via renews only once half is left, so a session can end ~90 days
// after the last visit. The privacy page states the 180.
const sessionTTL = 180 * 24 * time.Hour

// backups copies the database once a day (hourly checks: a restart can't
// skip a day, and a day's copy is made once). deploy/pull-backup.sh takes
// the newest off the host.
func backups(dir string) {
	for ; ; time.Sleep(time.Hour) {
		if _, err := db.Backup(dir, time.Now(), 14); err != nil {
			log.Printf("backup: %v", err)
		}
	}
}

func sweepSessions(s store.Sessions) {
	for range time.Tick(time.Hour) {
		if err := s.Sweep(); err != nil {
			log.Printf("sessions: sweep: %v", err)
		}
	}
}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "vapid-key" { // install.sh, once
		k, err := webpush.NewKey()
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(k)
		return
	}
	var err error
	if chapters, err = book.Load(files, "content"); err != nil {
		log.Fatal(err)
	}
	smarten(chapters)
	for i, c := range chapters {
		if c.N != i+1 { // chapterByN indexes by position
			log.Fatalf("content: chapter %d missing", i+1)
		}
	}

	dbPath := env("DB_PATH", "data/pub.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
		log.Fatal(err)
	}
	db, err = store.Open(dbPath)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	if len(os.Args) > 1 && os.Args[1] == "notes" { // deploy/notes.sh
		ns, err := db.Notes(0)
		if err != nil {
			log.Fatal(err)
		}
		writeNotesMD(os.Stdout, ns, time.Now())
		return
	}

	fresh, err := stampChapters(db, time.Now())
	if err != nil {
		log.Fatal(err)
	}
	if k := os.Getenv("VAPID_KEY"); k != "" {
		if vapid, err = webpush.ParseKey(k); err != nil {
			log.Fatalf("VAPID_KEY: %v", err)
		}
	}
	if fresh > 0 {
		go announce(fresh)
	}

	sessions := store.Sessions{DB: db.DB}
	go sweepSessions(sessions)
	go backups(env("BACKUP_DIR", filepath.Join(filepath.Dir(dbPath), "backups")))
	go runFilter(context.Background()) // the process exits on SIGTERM; nothing to drain
	opts := []via.Option{
		via.WithSessionStore(sessions),
		via.WithSessionTTL(sessionTTL),
		via.WithHead(via.Head{
			Lang: "en",
			// Without the viewport meta, phones lay the page out 980px wide.
			Raw: `<meta name="viewport" content="width=device-width, initial-scale=1">` +
				`<meta name="theme-color" content="#111614">` +
				`<link rel="icon" href="/static/logo.svg" type="image/svg+xml">` +
				`<link rel="alternate" type="application/atom+xml" title="` + bookTitle + `" href="/feed.xml">` +
				`<link rel="manifest" href="/static/manifest.webmanifest">` +
				`<link rel="apple-touch-icon" href="/static/icon-192.png">`,
			// pwa.js registers the offline worker (offline.go); notes.js runs reader
			// notes; push.js subscribes to new-chapter alerts (push.go).
			Assets: via.Assets{Scripts: []via.Script{{Src: "/static/pwa.js", Defer: true}, {Src: "/static/notes.js", Defer: true}, {Src: "/static/push.js", Defer: true}}},
		}),
	}
	for o := range strings.SplitSeq(os.Getenv("SITE_ORIGIN"), ",") {
		if o = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(o)), "/"); o != "" {
			origins = append(origins, o)
			opts = append(opts, via.WithTrustedOrigin(o))
		}
	}
	if len(origins) > 0 {
		opts = append(opts, via.WithSecureCookies())
	}
	vr := via.NewRouter(opts...)
	via.Mount(vr, "/", Library{})
	via.Mount(vr, "/"+bookSlug+"/ch/{n}", ChapterPage{})
	via.Mount(vr, "/privacy", Privacy{})
	via.Mount(vr, "/me", MePage{})
	via.Mount(vr, "/notes", NotesPage{})
	via.Mount(vr, "/"+bookSlug+"/heat/{n}/{metric}", HeatPage{})
	go heatLoop()

	static, _ := fs.Sub(files, "static")
	mux := http.NewServeMux()
	mux.Handle("GET /static/", staticHandler(static))
	mux.HandleFunc("GET /robots.txt", robots)
	mux.HandleFunc("GET /sitemap.xml", sitemap)
	mux.HandleFunc("GET /feed.xml", feed)
	mux.HandleFunc("GET /sw.js", serviceWorker)
	// Paths from before the book slug: shared links keep working.
	mux.HandleFunc("GET /ch/{n}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/"+bookSlug+"/ch/"+r.PathValue("n"), http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /heat/{n}/{metric}", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/"+bookSlug+"/heat/"+r.PathValue("n")+"/"+r.PathValue("metric"), http.StatusMovedPermanently)
	})
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Write([]byte("ok " + version() + "\n"))
	})
	mux.Handle("/", vr) // via serves /_via/datastar.js, so it owns the root

	srv := &http.Server{
		Addr:              env("ADDR", "127.0.0.1:8080"),
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
	}
	go func() {
		if err := srv.ListenAndServe(); !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()
	log.Printf("pub %s on %s, %d chapters", version(), srv.Addr, len(chapters))

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	vr.Shutdown(ctx) // first: open SSE streams would block srv.Shutdown
	srv.Shutdown(ctx)
}
