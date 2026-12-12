# L. Malfoy

Reader site for *Lucretia Malfoy and the Heritage Circle*, a Harry Potter fan fiction posted as working drafts. Go + [via](https://github.com/go-via/via), SQLite, Caddy in front.

## Run locally

    go run ./cmd/export -src ../lucretia-malfoy.md -upto 2   # chapters 1..N → content/ (required)
    go run .                                                # http://127.0.0.1:8080

Needs Go 1.27. `content/` and `static/` are embedded, so re-export and rebuild to publish a chapter. Only chapters up to `-upto` are exported.

## Layout

- `main.go`: mux (`/static/`, `/healthz`, via at `/`), env config, shutdown.
- `pages.go`: Library `/`, chapter `/{bookSlug}/ch/{n}` (old `/ch/{n}` and `/heat/…` paths 301 to their slugged forms), `/privacy`.
- `heat.go`: heatmap `/{bookSlug}/heat/{n}/{metric}` (hearts, lost, dropoff, dwell).
- `me.go`, `reader.go`: `/me` reader codes; reader key and bot filter.
- `presence.go`: site-wide "N reading now", one count per reader, names derived from the reader key.
- `share.go`: search and sharing: canonical URL, link-preview tags (`static/og.png`, 1200×630), schema.org microdata (Book, Chapter; via renders no `<script>`, so no JSON-LD), chapter descriptions from their opening words, robots.txt and sitemap.xml. Origins come from `SITE_ORIGIN` (comma-separated, main first): lmalfoid.com; the old lmalfoid.go-via.dev redirects to it in Caddy.
- `feed.go`: Atom feed `/feed.xml`. Chapter dates live in the `chapters` table: published when a chapter first deploys, updated when its text changes; the sitemap and chapter microdata use them.
- `typo.go`: curly quotes, set at load on the in-memory text (paragraph IDs hash the source, so content/ keeps straight quotes); letter parts (salutation, signature) for quoted blocks.
- `offline.go`: installable and readable offline. `/sw.js` caches static files, the library, privacy and every chapter; navigations go network first, then the cached copy, marked `data-offline` so CSS hides the live parts. Manifest and icons in `static/`.
- Library intro (`intro()` in pages.go): shown until the session opens a chapter (`Prefs.Started`, set only on a real navigation, not the offline pre-fetch); crawlers always get it.
- `look.go`: reader settings (text size, dark/sepia/light) in `Prefs`, set as `<html>` classes by each page's PageMeta; the "Aa" menu on chapter pages. Library "Continue" goes to `Prefs.Last` (set on a real chapter open), at the furthest paragraph for consented readers.
- `filter.go`: every 5 min deletes notes with profanity or sexual words (whole words, leet/stretched/spaced forms; HP swearing allowed); the rule shows on `/notes`. Its writer still sees a removed note (no signal to game).
- Backups: `main.go` copies the database daily to `/var/lib/lmalfoid/backups` (14 kept); `deploy/pull-backup.sh [dir]` takes the newest off the host (run it from cron; the copy holds reader notes, keep it out of the repo).
- `deploy/notes.sh` saves every note as Markdown to `../.claude/reader-notes.md` (the binary's `notes` subcommand), for the writing process.
- `push.go` + `static/push.js` + `internal/webpush`: new-chapter alerts by Web Push (stdlib RFC 8291/8292, tested against the RFC's vector). The library's button subscribes the browser; a chapter seen for the first time on start is pushed to every subscription. Hosts allowlisted, 5 per reader, 20k total. `VAPID_KEY` in /etc/lmalfoid.env (install.sh).
- Reply alerts: the library shows "N new replies to your notes" (`Prefs.Replies`), `/me#replies` lists them and marks them seen.
- `notes.go` + `static/notes.js`: reader notes on selected words, public; a second reader's reply makes a thread. Spoiler guard (`Prefs.Far`), reports (3 hide), author moderation, `/notes` (author only). Author = redeem `AUTHOR_CODE` (/etc/lmalfoid.env) on /me. Live via the `NotesPulse` child.
- `internal/book`: manuscript parser; paragraph IDs hash the text, so a revised paragraph's reactions start at zero.
- `internal/store`: SQLite: reactions, reads, sessions (via's session store), reader codes, chapter dates, notes.
- `deploy/`: OpenRC service, Caddy block and installer for the go-via-web host (Alpine), which also serves go-via.dev.

## Deploy

Build a bundle and run the installer in one SSH session (the host's port 22 locks out after ~6 quick sessions):

    B=$(mktemp -d)
    go run ./cmd/export -src ../lucretia-malfoy.md -upto 2
    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -o $B/lmalfoid-pub .
    cp deploy/lmalfoid.initd deploy/install.sh $B/
    (cd $B && sha256sum lmalfoid-pub lmalfoid.initd > SHA256SUMS)
    tar -C $B -cz . | ssh go-via-web 'rm -rf stage/lmalfoid && mkdir -p stage/lmalfoid && tar -xz -C stage/lmalfoid && cd stage/lmalfoid && sh ./install.sh'

This bundle leaves the host's Caddy alone. Only when the Caddy block or build changes, add `deploy/Caddyfile` and/or a `caddy` build (see "Caddy") to `$B` and to `SHA256SUMS`; `install.sh` touches Caddy only for what the bundle carries.

`install.sh` keeps the old binary as `lmalfoid-pub.prev`, makes `/etc/lmalfoid.env` (`VIA_SESSION_KEY`, `AUTHOR_CODE`) once, and replaces the Caddy block (first comment line to `# end lmalfoid`) on each deploy, restoring `/etc/caddy/Caddyfile.pre-lmalfoid` if validation fails. The service listens on 127.0.0.1:8083 and logs to `/var/log/lmalfoid.log`.

Sessions live in the SQLite file (`sessions` table, 180-day sliding cookie) and survive restarts while `VIA_SESSION_KEY` stays the same. A reader's name is derived from their session, so it survives too.

## Caddy

The host's Caddy (`/usr/local/bin/caddy`, shared with go-via.dev) is a custom build; `install.sh` installs the bundled one when it differs, keeping `caddy.prev`, and restores both binary and Caddyfile if `checkconfig` fails. Build it with:

    CGO_ENABLED=0 GOOS=linux GOARCH=amd64 xcaddy build v2.11.7 \
      --with github.com/ueffel/caddy-brotli@v1.6.0 \
      --with github.com/mholt/caddy-ratelimit@v0.1.0 --output caddy

Rate limits live in `deploy/Caddyfile` (`rate_limit` zones: the whole site, actions per IP, requests per IP, page loads, and `/me` actions per IP, per cookie and in total). The app limits only note posts (`allowPost` in `notes.go`: action URLs are opaque, so Caddy can't tell them apart) and refuses sessions to bot user agents (`reader.go`).
