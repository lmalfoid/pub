package main

import (
	"net/http"
	"regexp"

	"github.com/go-via/via"

	"github.com/lmalfoid/pub/internal/store"
)

// readerKey is who this session reads as: the key a reader code restored,
// else the hash of the session ID. "" for a bot or a session not yet made.
func readerKey(ctx *via.Ctx) string {
	if isBot(ctx.Request()) {
		return ""
	}
	if p := prefs(ctx); p.Reader != "" {
		return p.Reader
	}
	if sid := ctx.Session().ID(); sid != "" {
		return store.Reader(sid)
	}
	return ""
}

// ensureReader is readerKey, making the session first. A bot gets none, so a
// crawler's visits write nothing to the session table.
func ensureReader(ctx *via.Ctx) string {
	if isBot(ctx.Request()) {
		return ""
	}
	ctx.Session().Ensure()
	return readerKey(ctx)
}

// botUA matches crawlers, HTTP libraries and driven browsers that say so.
// They get the pages, but no session, name, reactions or reading metrics.
var botUA = regexp.MustCompile(`(?i)bot|crawl|spider|slurp|headless|python|curl|wget|httpclient|go-http|java/|okhttp|scrapy|phantom|selenium|puppeteer|playwright|externalhit|preview|monitor`)

func isBot(r *http.Request) bool {
	ua := r.UserAgent()
	return ua == "" || botUA.MatchString(ua)
}
