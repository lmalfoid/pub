# pub

- UI follows via's native model: state lives on the server, View renders it,
  actions (`on.*` + `on.Bind`) change it, and live updates come from
  topic/Listen. Maximize server rendering; add a client signal only when the
  server can't know the value (e.g. a scroll position), and say why in a comment.
- Never ship `.claude/`, `plan-sealed.md` or any `*-sealed*` file here: only
  exported chapter content goes public (`cmd/export -upto N`).
- Deploy target and steps: README "Deploy". Host notes: `~/Personal/projects/go-via/CLAUDE.md`.

## via patterns (v0.10.0)

- Push to many tabs: a package-level `topic.New[T]()`; the unit holds a
  `via.State[T]` kept current with `Track(ctx, topic, load)` in OnInit and
  rendered with `Display()`. Each publish re-renders only that live unit per
  tab and sends nothing when the markup is unchanged. One session only: publish
  events carrying the session ID and drop the others in a Listen handler.
- Rows (paragraphs) bind actions on the plain root with `on.Bind(c.Method, id)`;
  a click re-renders the root and the live Presence child is skipped
  (`data-ignore-morph`). Rows can't be Children.
- Consent (consent.go): a plain Child on every page, always rendered, `via.When`
  inside its View; choice in `ctx.Session().Put(Prefs{})`. Yes redirects to the
  Referer path so the page re-renders with tracking on.
- Reading metrics (reading.go), consented readers only: Datastar's bundled
  `data-on-intersect__half` (and `__half__exit`) re-dispatch DOM events that
  `on.Event(…, on.Bind(c.Seen, id))` binds; the server times the gap. Seen
  waits 1 s in view and Left follows only a Seen (`watch` in pages.go), so a
  fast scroll posts nothing. A reader's last tab closing (Presence leave)
  closes their open paragraphs.
- Progress bar (consented readers): a `<progress>` whose value is the furthest
  paragraph in `reads`; each Seen re-renders the page, so it moves with no
  client code. `<progress>` because a div's width would need an inline style.
- Caddy compresses every response, so via's WithPageCompression stays off.
- Sessions: `store.Sessions` is via's SessionStore (with SaveIf) on the same
  SQLite file; TTL 180 days. Names come from `names.For(readerKey)`,
  never stored, so they survive restarts with the session.
- Reader key: `readerKey(ctx)` = `Prefs.Reader` (set by redeeming a code on
  /me) else `store.Reader(sid)`. Use it, never `store.Reader(sid)` directly.
  Bots (`isBot`, by user agent) get no session; usechrome is HeadlessChrome,
  so it counts as a bot: test the human path through a Caddy that rewrites
  User-Agent (`header_up User-Agent …`).
- Rate limits are Caddy's (deploy/Caddyfile, README "Caddy"), not the app's.
