# Architecture

How the app fits together.
[features.md](features.md) walks through each feature's code, [decisions.md](decisions.md) has the reasons behind it, and [conventions.md](conventions.md) has the conventions to follow when changing it.

## What the app does

A reader finds websites by searching.
If a site isn't known yet, they *look it up*: the app finds the feeds the site publishes and shows them on a site page.
They subscribe to feeds, and the app fetches those feeds in the background.
Their home page is a timeline of the articles in their subscriptions, newest arrivals first; opening an article shows its text and marks it read.

## Glossary

- **Site:** a website, identified by its *site key*, the lowercase host without `www.` (`example.com` for `https://www.Example.com/blog`), followed on a host shared by many sites by the path that names the site (`medium.com/@alice`, `youtube.com/channel/UC…`; `discovery.SiteKey`).
  Its *root* (`discovery.SiteRoot`) is its home page, or on a shared host the page that names it.
- **Feed:** an RSS, Atom or JSON Feed document.
  It belongs to the site it was first discovered from, unless that's a shared host's own site (`medium.com`) and a lookup finds it under a site with a path on that host.
- **Owned feed:** a feed that belongs to one reader (`feeds.owner_id`, `rss.Feed.IsOwned`), private to them and never fetched as a feed; its kind (`feeds.kind`) says how its articles arrive: newsletters (`kind = 'newsletter'`, made from the reader's mail) and Clippings (`kind = 'clippings'`, the articles the reader clips, one per reader) (see "Owned feeds are private" under "Data model").
- **Lookup:** a background job that finds a site's feeds.
  Its row is also the cached result for that site key, and records whether it ran on the site's root (`home_page`).
- **Article:** one item of a feed.
  The UI calls it a *post* where it's about what a site or feed publishes, and an *article* where it's about your reading (see "Design" in decisions.md).
  The same story in two feeds is two articles, *copies* matched by `canonical_url` (the article's URL without tracking parameters).
- **Timeline position** (`timeline_at`): where an article sits in timelines, set once when it's first saved: for *news* (new items on a later save), its published date, but never below the later of the feed's previous fetch and 6 hours back (`rss.NewsWindow`), with news dated earlier spread above that floor and undated news at the save time; for *backlog* (older items, including every item on a feed's first save or on a save after two days without a fetch attempt, where undated ones get spaced-out positions at least a day back), its published date.
- **Reader's position** (`timeline_entries.timeline_at`): where an article sits in one reader's timelines instead of its timeline position, for news that arrived while they were looking and a newly followed feed's recent posts, raised above what they've seen and set once (see "The reader's position" in features.md).
- **Subscription:** a user following a feed.
  Subscriptions decide what's in the user's timeline and which feeds are refreshed in the background.
- **Read:** the user opened the article, or clicked through to the original, or did either for a copy of it.
- **Refresh request:** a feed page view asking the workers to fetch a stale feed soon.

## The process

There are two binaries, `www` (`cmd/www`), the reader, and `admin` (`cmd/admin`), the admin site (below), and one Postgres database.
Inside the `www` process run twelve long-lived components, all stopped by one context (the request metrics by their own, after the server has drained):

- The **HTTP server** (`internal/server`) handles requests and reads and writes the database through the `internal/psql` repositories.
  Its Refresh button calls `ingest.Refresher` directly.
- The **refresh runner** (`internal/refresh`) claims due feeds and hands each to `ingest.Refresher`, which fetches the feed and saves the outcome.
- The **lookup runner** (`internal/lookup`) claims pending lookups, runs `discovery.Discoverer` to find the site's feeds, and saves them with `psql.DiscoveryRepository`.
- The **import runner** (`internal/importer`) claims the feeds of uploaded OPML files one at a time, finds or discovers each like the lookup runner, subscribes the import's user and adds the row's tags.
- The **site icon runner** (`internal/siteicon`) checks sites' home pages for a usable icon, or on a shared host the author's own picture, and stores it in `site_icons`.
- The **enrich runner** (`internal/enrich`) fetches the web pages of new articles missing an image, title or excerpt, and stores their Open Graph values in the article's `page_*` columns; for a clipping, it also extracts the page's article as its content.
- The **mail runner** (`internal/mail`, `mail.Runner`) sends the emails the server queues in the `emails` outbox.
- The **newsletter runner** (`internal/newsletter`, `newsletter.Runner`), only with `-newsletter-domain` set, turns the emails `POST /inbound/email` stores in `inbound_emails` into newsletter feeds' articles.
- The **request metrics** (`metrics.Requests`) count the requests the server reports in memory and write them to `request_metrics` once a minute.
- The **job metrics** (`metrics.Jobs`) count the jobs the runners above report, by runner and outcome, in memory and write them to `job_metrics` once a minute.
- The **runtime sampler** (`metrics.Runtime`) writes the process's memory, goroutines, GC pauses and connection pool to `runtime_metrics` once a minute.
- The **server error log** (`metrics.ErrorLog`) writes the 500s and panics the server reports to `server_errors`, one at a time, from a buffer.
- The **metrics housekeeper** (`metrics.Housekeeper`) rolls up and deletes old metrics and real-user views, and deletes all but the newest 1,000 server errors, every hour.

`ingest`, `discovery`, `siteicon` and `enrich` make every outbound request through `internal/fetch`; so does the admin's Refresh now, through `ingest`.

`cmd/www/main.go` (`run`) hands `www migrate` and `www rekey` to their own functions (below).
Otherwise it parses the configuration (`parseConfig` in `config.go`: each flag, or else its `RSS_` environment variable, set by `cli.SetFlagsFromEnv`, or else its default) and builds the slog logger on stdout (`cli.NewLogger`: JSON in production, text otherwise).
`cmd/www/application.go` (`Application.Run`) wires everything: it opens the database, builds one `fetch.Client` (plus one capped at 256 KiB for icon downloads) and one `ingest.Refresher` (shared by the Refresh button and the workers), the repositories, the scs session manager and the server, then starts the runners next to `Server.Serve`.
On SIGINT or SIGTERM, or when any component fails, the context is canceled: the server drains requests for up to 30 seconds, the workers stop, and only then is the database closed.
Only `cmd/www` and `cmd/admin` handle signals.

`www migrate` (`cmd/www/migrate.go`) applies the migrations embedded in the binary (`migrations.FS`) with `psql.Migrate`, then re-keys the stored sites when the site-key rules changed (`SiteRepository.Rekey`, see "Discover, site lookups and discovery" in features.md), and exits; `www rekey` runs only the re-key.
It runs before new code goes live, never at startup.
`Migrate` applies the migrations the database doesn't have yet, with goose, and never wipes anything; CI refuses a PR that changes a migration already on `main`.


`admin` (`cmd/admin/main.go`, `run`) is the admin site's server, `admin` or `admin serve` (`serve.go`), and its command-line tools; an unknown subcommand prints the usage and exits 2.
Its flags are read like `www`'s (`parseConfig` in `cmd/admin/config.go`, through `internal/cli`), and it opens its own small pool on the same database (`-db-max-open-conns`, 3 by default).
Inside it run two components, the HTTP server (`internal/admin`), on port 4001, and, when `-app-internal-url` is set, the pinger (`admin.Pinger`, see "Background work"); it runs none of `www`'s workers.
For the feeds page's Refresh now it builds its own `fetch.Client` and `ingest.Refresher`, as `www` does, so the admin fetches feeds only through `internal/fetch`.
The invites and account emails it sends (a reader's page's actions) are queued in the shared `emails` outbox, with links to `-app-url` (the reader), and `www`'s mail runner sends them; `-mail-daily-limit`, `-mail-monthly-limit` and `-mail-reserve` are the email provider's limits it checks invites against, and account emails are what that reserve keeps room for.
On SIGINT or SIGTERM the server drains requests for up to 30 seconds and the pinger stops, then the database is closed.
It refuses to start in production without `-secret-key`, the key admins' TOTP secrets are sealed with; in development it makes one for the run, with a warning.
`admin enroll` (`cmd/admin/enroll.go`) enrolls an admin, the only way one is made (see "Admin" in features.md).
`admin create-user` (`cmd/admin/create_user.go`) creates a reader's account with the password on the first line of stdin, with the same checks as signup; it's for local development (`make db/seed`).
`admin send-test-email` (`cmd/admin/send_test_email.go`) renders the `test` email and sends it with `www`'s mail flags (`cli.Mail`, shared with `www`'s configuration), without opening the database, to check the mail settings (locally against Mailpit, in production against Resend).

## Packages

| Package | Role | Depends on |
| --- | --- | --- |
| `cmd/www` | Flags, wiring, signal handling, the `migrate` and `rekey` commands | everything below |
| `cmd/admin` | The admin's flags, wiring and signal handling, its `serve`, `enroll`, `create-user` and `send-test-email` commands, and the QR code `enroll` draws | `admin`, `cli`, `fetch`, `ingest`, `mail`, `psql`, `rss`, `ui`, `validator` |
| `internal/admin` | The admin site: router, middleware, handlers, templates, its login (TOTP, sealed secrets, recovery codes) and enrolling, the waitlist's waves of invites, the users list and a reader's page (account facts and counts only) with its actions (resending the confirmation, marking it confirmed, a reset link, logging out everywhere and deleting), the feeds and sites lists and pages, the seed list's and Discover's catalog's pages, adding sites to the seed list in bulk, pasted or from waitlist entries' answers, and picking Discover's feeds a page of sites at a time, the queues page (failures grouped by error, retried or deleted one at a time or a group at a time), the email page (the outbox, retrying or canceling a pending email, and queuing a test email), the web performance pages (the whole site and a route), the service and endpoints pages, and the pinger that checks `www`'s availability | `accounts`, `assets`, `chart`, `clientip`, `discovery`, `httpserve`, `ingest`, `mail`, `metrics`, `ratelimit`, `render`, `rss`, `password`, `seed`, `token`, `validator`, `ui`, `web` |
| `internal/admin/chart` | The admin's charts, line charts and histograms, drawn as SVG on the server (the `chart` template function) | `metrics` |
| `internal/admin/render` | Reads `www`'s CPU, memory, instance count and deploys from Render's API for the service page and the deploy markers of the endpoints pages and a route's web performance page, cached for a minute | (none) |
| `internal/cli` | What the commands share: flags from `RSS_` environment variables, the logger, the mail flags and their sender | `mail` |
| `internal/server` | Router, middleware, handlers, templates, rate limits | `rss`, `ui`, `web`, `accounts`, `assets`, `clientip`, `httpserve`, `validator`, `sanitize`, `mail`, `metrics`, `token`, `opml`, `discovery`, `ingest`; `feedparse`, `fetch`, `enrich` and `textcut` for the debug inspectors; `psql` for interface checks only |
| `internal/psql` | Repositories: plain SQL, driver errors mapped to `rss` errors; `Migrate` | `rss`, `mail`, `metrics` and `seed` (types), `password`, `textcut`, `ingest` (a clipping's canonical URL) |
| `internal/lookup` | Lookup queue workers | `discovery`, `ingest`, `rss` |
| `internal/seed` | Parses the lists of sites the admin pastes into the seed list, one address per line with an optional section hint, saying what each line will do | `discovery`, `rss` |
| `internal/importer` | OPML import queue workers | `discovery`, `lookup`, `rss` |
| `internal/opml` | Read the feeds listed in an OPML file, with their folders | — |
| `internal/newsletter` | Reads a received email (`Parse`) and decides, with no database: Cloudflare's verdict on its sender (`Authenticate`), the key of the feed it belongs to (`Sender`), what kind of mail it is (`Classify`), and whether it was sent to the reader's newsletter address or forwarded from their inbox (`ToReader`); and what it becomes, for the store to carry out (`Decide`): the feed's key, title and fields, and the article, with its view-online link, first real image and excerpt; and `Runner`, which claims the waiting emails from its `Store` (`psql.InboundRepository`), judges each and has the store save it | `rss`, `textcut`, `ingest` (the canonical URL and excerpt length) |
| `internal/refresh` | Feed refresh workers | `ingest`, `rss` |
| `internal/siteicon` | Site icon workers | `discovery`, `feedparse`, `fetch`, `rss` |
| `internal/enrich` | Article enrichment workers, and the readability extractor of clippings' articles (`Extract`) | `discovery`, `fetch`, `ingest`, `rss` |
| `internal/ingest` | Fetch a feed, turn items into articles, schedule the next fetch | `fetch`, `feedparse`, `rss` |
| `internal/discovery` | Normalize user input, find a site's feeds, read pages' tags, decode pages to UTF-8 (`DecodePage`) | `fetch`, `feedparse`, `textcut` |
| `internal/feedparse` | Recognize and parse RSS, Atom and JSON Feed (via gofeed) | — |
| `internal/fetch` | The only outbound HTTP client for user-influenced URLs | — |
| `internal/mail` | Render emails, queue them in the outbox, send them over SMTP or to the log | `rss` |
| `internal/accounts` | Make the account emails `www` and the admin both send (a confirmation link, a reset link, the notice that an account was deleted), each link with its token; the caller stores and queues them | `mail`, `rss`, `token` |
| `internal/metrics` | Count requests and background jobs and sample the runtime once a minute; keep recent server errors; roll up and delete old metrics and real-user views (`RUMBounds`); the real-user thresholds (`RUMThresholds`) and percentiles from histogram buckets (`Percentile`) | `rss` |
| `internal/sanitize` | Make article HTML safe to render (bluemonday), and read its outline; clean email HTML into article content first for newsletters (`Email`), and read an email's preheader and tell its tracking pixels (`Preheader`, `IsTrackingPixel`) | `textcut` |
| `internal/password` | Argon2id hashing, after NFKC normalization | — |
| `internal/lint` | Tests only: the conventions no linter can check (no inline styles or scripts in templates and one page group per page, `template.HTML` only where markup is built, justified Go and npm dependencies, no session links, no issue numbers or doc pointers in comments), each failure saying what to do; the rest are linters (below) | — |
| `internal/textcut` | Cut untrusted text to a size in bytes as valid UTF-8 without NUL bytes, which Postgres text refuses (`Bytes`) | — |
| `internal/token` | Random tokens for share links (`Random`) and email links (`New`, `Hash`) | — |
| `internal/rss` | Domain types (`Feed`, `Article`, `Site`, …) and sentinel errors | — |
| `internal/ui` | Embedded page templates (the reader's and the admin's), email templates and the web app manifest | — |
| `internal/assets` | Read a frontend build's Vite manifest: page groups' tags, files' URLs, serving `/static` | — |
| `internal/clientip` | The client's address behind `-proxy-hops` reverse proxies, and its rate-limit key | — |
| `internal/httpserve` | The HTTP plumbing both servers share behind their thin methods (serving, rendering, forms, the request log), plus the open-redirect check (`SafeReturnPath`), the 405's `Allow` (`AllowedMethods`) and the healthcheck's body (`Health`); headers, error pages and panics stay in each server | `clientip` |
| `internal/ratelimit` | Both servers' in-memory fixed-window rate limiters, and the response to a denied request | — |
| `internal/validator` | Form validation helpers and the rules for new passwords | — |
| `migrations` | The goose SQL migrations, embedded (`FS`) | — |
| `web` | The frontend's npm project; its Go package embeds the builds (`App`, what the reader's `/static` serves, and `Admin`, the admin's) | — |

Consumers define the interfaces they need, and only `cmd/www` and `cmd/admin` build the concrete types.
The server's store interfaces (`FeedStore`, `ArticleStore`, …) and the `Services` struct that holds them are in `internal/server/server.go`, with compile-time checks that the `psql` repositories satisfy them.
`lookup`, `importer`, `refresh`, `siteicon`, `enrich`, `ingest` and `discovery` each declare their own small interfaces (`Store`, `Fetcher`, `Saver`, …).
That's what lets every package be tested with fakes (see Testing).

Third-party modules and what they're for (adding another needs a one-line reason in `internal/lint`'s `goDeps`, which `TestGoDependenciesJustified` checks):

| Module | Used for |
| --- | --- |
| `go-chi/chi` | Router: route groups, URL parameters, `GetHead` |
| `alexedwards/scs` (+ `postgresstore`) | Sessions, stored in the `sessions` table |
| `lib/pq` | Postgres driver; `pq.Error` codes are mapped to `rss` errors |
| `pressly/goose` | Applying the migrations (`psql.Migrate`) |
| `go-playground/form` | Decoding POST forms into structs |
| `mmcdole/gofeed` | Parsing RSS, Atom and JSON Feed (`internal/feedparse`) |
| `microcosm-cc/bluemonday` | The HTML allowlist in `internal/sanitize` |
| `codeberg.org/readeck/go-readability/v2` | Finding the article in a clipping's web page (`enrich.Extract`); a Go port of Mozilla's Readability.js |
| `golang.org/x/net/html` | Reading HTML pages and rewriting article HTML; its `charset` package decodes OPML files in legacy encodings |
| `golang.org/x/crypto/argon2` | Password hashing |
| `golang.org/x/text/unicode/norm` | NFKC-normalizing passwords |
| `honnef.co/go/tools` | `staticcheck`, as a `go tool`; `staticcheck.conf` adds ST1000, a doc comment on every package |

golangci-lint isn't a module dependency: `make lint/go` and CI run a pinned version with `go run …@v2.15.0`, with only `depguard` and `forbidigo` enabled (`.golangci.yml`), for the project's own rules on imports and calls (signals only in `cmd/`, slog, no `http.NotFound`, `writeJSON` only for the healthcheck, no clock-named test rows, no testify).

The frontend's npm devDependencies (`web/package.json`) are Vite, which builds the JavaScript and CSS, TypeScript, which checks the modules' types (`tsc --noEmit`; Vite strips the types when it builds), Prettier, which formats the sources, oxlint, which refuses `any` in the TypeScript (typescript-eslint doesn't support TypeScript 7), Stylelint, which keeps colors and radii on the tokens in `tokens.css`, and Vitest with happy-dom, which tests the modules; they run only at build time and in CI.
Its one dependency, pinned to an exact version, is the only npm code that reaches the browser: `web-vitals`, which measures the real-user metrics' Core Web Vitals (`rum.ts`, below; why under "Observability" in decisions.md).

## HTTP

**Middleware**, outermost first (`internal/server/router.go`):

1. `logRequest`: one log line per request with status, size and duration.
2. `recordRequest`: counts the request in the request metrics (`Services.Metrics`) by its chi route pattern, after the handlers return; a request that never reached a route is `(unmatched)`: 404s, 405s, and the responses of the middleware before routing (`CrossOriginProtection`'s 403s, canonical-host redirects).
3. `serverTiming`: when an HTML response's headers are written, adds `Server-Timing: app;dur=<ms>`, the server's time so far.
4. `recoverPanic`: a panic becomes the 500 page.
5. `redirectToCanonicalHost`: in production, a request for any host but `-base-url`'s gets a 308 to the same path and query there, except `/healthcheck`, which Render calls on the service's internal address.
6. `http.CrossOriginProtection`: rejects cross-origin non-GET browser requests (`Sec-Fetch-Site` / `Origin`) with the 403 page.
   There are no CSRF tokens.
7. `commonHeaders`: the CSP (see "Security measures"), `nosniff`, `X-Frame-Options: deny`, `Referrer-Policy`, and HSTS in production.
8. `middleware.GetHead`: HEAD is served by the GET handler, upkeep side effects included.

Both servers' `logRequest` is `httpserve.LogRequests`, and both answer a 405 with an `Allow` header from `httpserve.AllowedMethods`, as chi sets none when a custom 405 handler is installed.
The admin's middleware (`internal/admin/router.go`) is the same chain without `recordRequest`, `serverTiming` and `redirectToCanonicalHost`, and with its own `commonHeaders` (see "Security measures"); `/static/*` and `/healthcheck` need no session; every other route loads it (scs's `LoadAndSave`, then `authenticate`), and all but the login's (`/login`, `/login/code`, `/logout`) need a logged-in admin (`requireAuthentication`), as do destructive actions' recent code (`requireRecentCode`).

Then the reader's routes are split into groups.
`/static/*`, `/manifest.webmanifest`, `/sites/{id}/icon`, `/healthcheck`, `/rum`, `/privacy`, `/terms` and the shared timeline routes have no session.
All other routes load the session (`sessionManager.LoadAndSave`) and `authenticate` (see "Accounts and sessions" in features.md).
Routes in the `requireAuthentication` group redirect anonymous users to `/login`, and `privateCache` keeps their responses, and `/`'s, out of every cache: `Cache-Control: no-store` on navigations, and `private, no-cache` on a script's requests (`Sec-Fetch-Mode` present and not `navigate`: fetches and beacons), since Chrome drops a page from its back/forward cache when a script it ran got a `no-store` response.
Routes under `/debug/` are a group inside it with `requireDebug`, which answers 404 unless debug mode is on (see "Debug mode" in features.md).
The routes email links open (`/signup`, `/confirm-email`, `/email-change`, `/waitlist/confirm`, `/waitlist/leave` and `/password/reset`, GET and POST) are a group with `emailLink`, which sends `Referrer-Policy: no-referrer` (instead of `commonHeaders`') and `Cache-Control: no-store` on every response, so the token in their URL or page stays out of Referer headers and caches.

**Routes** (the handler is the route's name in `router.go`; features.md has the flows):

| Route | Login | What it does |
| --- | --- | --- |
| `GET /healthcheck` | no | JSON status, database reachability, environment and build version, for health checks |
| `POST /rum` | no | The real-user beacon from `rum.ts`: one page view's metrics, stored in `rum_views` under its path's route pattern; always 204 |
| `POST /inbound/email` | no; signed by the mail adapter | An email for a reader's newsletter address, stored in `inbound_emails`; status only (see "Inbound email" under Security measures) |
| `GET /static/*` | no | The built frontend (`web.App`): hashed files under `assets/` and public files with their current `?v=` are cached for a year, others revalidated; an outdated entry's hashed name gets the current file |
| `GET /manifest.webmanifest` | no | The web app manifest (`manifestHandler`), cached for a day |
| `GET /sites/{id}/icon` | no | A site's stored icon; 404 when it has none |
| `GET /privacy`, `GET /terms` | no | Privacy policy, terms of use |
| `GET /shared/{token}` | no | A shared timeline's landing page |
| `GET /shared/{token}/feed.atom` | no | A shared timeline's Atom feed |
| `GET /` | no | Landing page, with the waitlist form; when logged in, the start tab (the visit's, from the `tab` cookie, else the first) under the tab row; never cached (`privateCache`, as for the logged-in routes) |
| `GET, POST /signup` | no | Sign up with an invite (`?invite=<token>`); without a usable one, a page saying why |
| `GET, POST /login`, `POST /logout` | no | |
| `GET, POST /confirm-email` | no | A confirmation link's page, and confirming |
| `GET /confirm-email/done` | no | Static "email address confirmed" page for anyone but the confirmed account |
| `GET, POST /email-change` | no | A change-email link's page, and changing |
| `POST /waitlist`, `GET /waitlist/joined` | no | Join the waitlist (a logged-in user is sent to `/`), and "check your email" |
| `GET, POST /waitlist/confirm`, `GET, POST /waitlist/leave` | no | A waitlist link's page, and confirming or leaving |
| `GET, POST /password/forgot`, `GET /password/forgot/sent` | no | Ask for a reset link |
| `GET, POST /password/reset` | no | A reset link's page, and setting the password |
| `GET /.well-known/change-password` | no | 302 to `/settings/password`, for password managers |
| `GET /saved` | yes | Saved articles, with `?q=` search |
| `GET /clip` | yes | Clip a link: with `?url=` (and `title`), the article and whether the reader has it; else a form for an address |
| `POST /clippings` | yes | Add a link to the reader's Clippings (`save=1` saves it too), then 303 to `/clip?url=`, or to a local `return_to` (`/clippings`' Add a link) |
| `GET /clippings` | yes | The reader's Clippings, newest clipped first, with Add a link; `before` pages |
| `GET /feeds` | yes | My feeds; `sort=updated` and the search `q` |
| `GET /feeds/{id}` | yes | Feed page; queues a refresh if the feed is stale; the reader's Clippings is a 303 to `/clippings` |
| `POST /feeds/{id}/refresh`, `/subscribe`, `/unsubscribe` | yes | Refresh now; subscribe; unsubscribe (a subscription with a name or tags redirects to `/unfollow` unless `confirm=true`) |
| `GET /feeds/{id}/unfollow` | yes | The confirmation before unfollowing a subscription with a name or tags |
| `GET, POST /feeds/{id}/edit` | yes | Edit subscription: name and tags (and Unfollow) |
| `GET, POST /tags` | yes | Tags, and making one |
| `GET /tags/{id}`; `POST /tags/{id}/feeds`, `/rename`, `/delete` | yes | A tag's page, and changing it |
| `POST /timelines/order` | yes | The whole tab order, posted by `reorder.ts` after a drag or a move (204) |
| `GET, POST /timelines`, `GET /timelines/new` | yes | Timelines, and making one (`?preset=`, `?tag=`) |
| `GET /timelines/all` | yes | Home at its own address, since `/` may show another tab |
| `GET /timelines/{id}`, `GET, POST /timelines/{id}/edit` | yes | A custom timeline, and editing it |
| `POST /timelines/{id}/delete`, `/move` | yes | Delete; move up or down in tab order (`/timelines/all/move` moves Home) |
| `GET /timelines/{id}/share` | yes | A timeline's share page |
| `POST /timelines/{id}/share`, `/unshare`, `/share/new-link` | yes | Sharing (needs a confirmed email) |
| `POST /timeline/seen` | yes | "You were here" beacon: the newest position seen, and on which timeline (`all` or its ID); 204 |
| `GET /articles/{id}` | yes | Article page; records the read |
| `POST /articles/{id}/read` | yes | Click-through ping; 204 |
| `POST /articles/{id}/image-failed` | yes | Beacon from `image-fallback.ts` when the article's feed image fails to load; queues its page for enrichment the first time; 204 |
| `POST /articles/{id}/save`, `/unsave`, `/star`, `/unstar` | yes | Save and Star buttons |
| `GET /sites/{id}` | yes | A site: its feeds, with their facts and Follow, and its recent posts |
| `GET /discover` | yes | Discover: the catalog's sections and an import offer or progress, or with `?q=` the whole app's search (the reader's feeds, their saved articles and sites to follow, in tabs by `?scope=`; with `&host=`, the sites on one shared host) |
| `GET /discover/sections/{slug}`, `/discover/sections/{slug}/posts` | yes | A Discover section's page: its Feeds tab (every catalog feed in it) and its Recent posts tab (their articles, paged) |
| `POST /lookups`, `GET /lookups/{id}` | yes | Queue a site lookup; its status page |
| `GET /settings` | yes | The Settings home: the account and the other categories |
| `GET /settings/account`, `/reading`, `/data`, `/help` | yes | Settings' category pages |
| `POST /settings/reading` | yes | Save the reading preferences (the theme and the article layout) |
| `GET, POST /settings/name`, `/password`, `/email`, `/delete` | yes | Account's one-form pages |
| `POST /settings/log-out-others`, `/settings/debug` | yes | Log out other devices; turn debug mode on or off |
| `GET /settings/export`, `GET /settings/subscriptions.opml` | yes | OPML export |
| `GET, POST /settings/import`, `GET /settings/imports/{id}` | yes | OPML import, and an import's progress |
| `GET /settings/newsletters`, `POST /settings/newsletters/address` | yes, and `requireFeature` (newsletters and `-newsletter-domain`; else 404) | Settings › Newsletters: the reader's address; get it, or a new one; and their held mail |
| `GET /settings/newsletters/held/{id}`, `POST …/held/{id}/done`, `…/confirm`, `…/follow`, `…/block` | yes, and `requireFeature` | A held email (`held_emails`, the reader's own, else 404); `done` is Dismiss, `confirm` records Confirm and redirects to the email's stored link (in a new tab), `follow` makes and follows the sender's feed, `block` blocks the sender |
| `POST /sites/{id}/newsletter/signup` | yes, and `requireFeature` | Sign up on a site's newsletter row: records the press (`newsletter_signups`) and redirects to the site's stored sign-up page (in a new tab), with no Referer; 404 for a site without a newsletter |
| `POST /settings/newsletters/notice/hide` | yes, and `requireFeature` | ✕ on Home's notice: hides the waiting confirmations from it until another arrives |
| `GET /settings/newsletters/blocked`, `POST /settings/newsletters/blocked/unblock` | yes, and `requireFeature` | Blocked senders (`newsletter_blocks`) with Unblock, and unfollowed newsletters with Follow again (`POST /feeds/{id}/subscribe`) |
| `POST /confirm-email/resend` | yes | Email a new confirmation link |
| `POST /debug/feeds/{id}/inspect`, `/debug/articles/{id}/inspect-page`, `/debug/sites/{id}/discover` | yes | Debug inspectors; save nothing |

**Rendering** (`internal/server/html.go`): at startup every `templates/*.html` page is parsed together with all of `templates/partials/*.html` into one template per page (`httpserve.ParseTemplates`, as the admin does with its own).
`renderHTML` executes into a buffer first (`httpserve.RenderHTML`), so a template error becomes a clean 500 instead of half a page.
Template functions: `asset` (a static file's URL with a content hash), `avatar`, `avatarTone`, `monogram` and `debugPanel`.
Logged-in pages pass a `navData` (from `s.nav`) as their `Nav` field for the `app-nav` partial.
Errors are HTML pages via `errorHTML` (`errors.go`); JSON is only for `/healthcheck`.

**Timeouts:** the server's `ReadTimeout` is 5 s and `WriteTimeout` 10 s, so handlers that wait on slow work bound it below that: the Refresh button gives a fetch 8 s, and `POST /lookups` waits at most 3 s before redirecting to the status page.
Inspectors are the exception: `extendWriteDeadline` moves their response's write deadline to 35 s from when they start.

## Data model

The schema is `migrations/*.sql` applied in order (`00001_init.sql`, then one migration per change; see "Schema changes" in [conventions.md](conventions.md)), and their comments describe the columns.
This section covers what the comments don't: how tables are used together.

```
users ──< subscriptions >── feeds ──< articles ──< reads >── users
                              │          │
                              │          ├──< saves >── users
                              │          ├──< stars >── users
                              │          └──< enrich_jobs
                              ├── discover_feeds (one row per feed in Discover's catalog) >── discover_sections
                              ├── discover_skips (one row per feed skipped on the picking page)
                              │
                            sites ──< lookups (site_id, once found)
                              ├──< site_icons
                              └── site_newsletters (one row per site whose home page has a newsletter sign-up form)

users ──  timeline_marks (one row per user, once reported)
users ──< timeline_lines (one per timeline seen: Home's with no timeline_id) >── timelines
users ──< timeline_entries >── articles (feed_id, no foreign key)
users ──< tags
subscriptions ──< subscription_tags >── tags
users ──< timelines ──< timeline_tags (>── tags) / timeline_feeds (>── subscriptions)
users ──< imports ──< import_feeds (feed_id, once known)
users ──< user_sessions
users ──< user_tokens
users ──< user_features (one row per feature a reader has beyond the base app)
users ──< newsletter_addresses (one current, and the retired ones still receiving)
newsletter_addresses ──< inbound_emails (received emails waiting for the newsletter runner)
users ──< held_emails (mail held for the reader: confirmations, Gmail's forwarding confirmation, other mail)
users ──< newsletter_signups >── sites (the reader's latest press of Sign up on a site's newsletter row)
users ──< newsletter_blocks (senders whose mail is dropped)
users ──< feeds (owner_id: a reader's owned feeds, each kind on its internal site; newsletters on host "newsletters")
waitlist (no foreign keys: an entry is an address, not an account)
waitlist ──< invites >── users   (both nullable: the entry it was sent to, the account made with it)

admins ──< admin_recovery_codes   (apart from users: an admin is never a reader)
admins ──< admin_audit   (admin_id nullable: none for a failed password or a command, and kept, with the email, when the admin is deleted)
admins ──< seed_sites   (added_by nullable, cleared when the admin is deleted; site_key matches lookups.site_key, no foreign key)
discover_sections ──< seed_sites   (section_id: the entry's section hint, nullable, cleared when the section is deleted)
admins ──< discover_skips   (skipped_by nullable, cleared when the admin is deleted)
admin_sessions (the admin's scs sessions, apart from the reader's sessions)

sessions (scs's table: session data keyed by token, no foreign keys)
emails   (the outbox: no foreign keys)
email_daily_counts   (emails queued per UTC day, for the admin's sending limits)
request_metrics, job_metrics, runtime_metrics, server_errors, rum_views, rum_daily (written by each www instance, read by the admin; no foreign keys)
availability_checks   (written by the admin's pinger; no foreign keys)
site_key_rules   (one row: the site-key rules version whose re-key last finished; no foreign keys)
```

- **Tables that are also queues** keep their claim state in their own columns, and a due time doubles as the claim's lease: `feeds.next_fetch_at`, `sites.icon_next_check_at`, `enrich_jobs.next_attempt_at`, `emails.next_attempt_at`; `lookups` and `import_feeds` use a `status` column instead (see "Background work").
- **Columns marked internal** (`feeds.last_error`, `lookups.error`, `import_feeds.error`, `enrich_jobs.last_error`, `emails.last_error`) are never shown to users, except in debug panels and the admin (its feed pages, its queues page and its email page); `server_errors.message` and `feeds.categories` are shown only in the admin.
- **`articles`:** `timeline_at` is set once on insert and never updated.
  The feed's own `image_url`, `title` and `excerpt` are overwritten by every changed fetch; the `page_*` columns are written only by enrichment, so the two never mix.
  `image_failed_at` belongs to `image_url`: set by a reader's browser reporting it failed, and cleared when a fetch changes it.
- **Copies:** reads, saves and stars belong to one article, but every copy (same non-empty `canonical_url`) counts, matched at query time.
  Ingest flags copies (`articles.has_copies`, set by `saveArticles` and never cleared), and timelines check for an earlier copy only on flagged rows.
- **`timeline_marks`** is written only by the timeline's beacon (`MarkSeen`) and read by every timeline page that isn't starred-only (`TimelineLine`), for whether a new visit has started, and at ingest and on subscribe, to set the reader's own positions (`timeline_entries`); its positions compare with the reader's positions (a row's, else `articles.timeline_at`), with no foreign key to an article.
- **`timeline_lines`** holds each timeline's own "You were here" line, one row per timeline the user has had on screen (Home's with a NULL `timeline_id`, unique with `NULLS NOT DISTINCT`): `MarkSeen` upserts the reported timeline's row in the transaction that updates `timeline_marks`, after checking the timeline is the user's, and a new visit moves every row's `divider_at` to its `seen_up_to`; `TimelineLine` reads it joined to the user's `timeline_marks` row.
  Only the line is per timeline: ingest and trimming use `timeline_marks`.
- **`timeline_entries`** holds each reader's own position for news that arrived in a feed they follow while they were looking, and for a feed's recent posts when they follow it: `saveArticles` writes rows for inserted articles, for each follower whose `timeline_marks.seen_at` is within `rss.NewsWindow`, and `SubscriptionRepository.Subscribe` for the feed's articles positioned within `rss.NewsWindow`; both raise the shared `timeline_at` above the reader's `seen_up_to` (`raisePositions`).
  `Subscribe` also writes a row for each of the new feed's copies that would otherwise take an entry of the reader's down to the copy's date (`keepCopiesInPlace`).
  Rows are inserted or deleted, never updated, and a row is never below the article's `timeline_at`, so deleting one is always safe; `feed_id` copies the article's feed so timelines can join a row to the reader's subscription to it.
  `Unsubscribe` keeps the reader's rows for the feed, so following it again finds its posts where they were.
  `MarkSeen` trims a reader's rows at the start of each visit, in the transaction that updates their `timeline_marks` row (see "You were here" in features.md).
  Every timeline that isn't starred-only or shared reads them (`ListTimeline`): an entry is at the reader's row's position when there is one, else at `timeline_at`, and rows of feeds the reader no longer follows are left out by a join with `subscriptions`.
- **`site_newsletters`** is written only by `DiscoveryRepository.Save` for a lookup or import that read the site's home page (`discovery.Result.HomePage`): it saves the sign-up form `discovery.ParsePage` found there, or deletes the row when there was none; a lookup of a feed or another page never saw the form, so it leaves the row alone.
  Only site pages read it, for readers with newsletters (`siteNewsletter`).
- **`seed_sites`:** the seed list, one row per site key, the admin's intent; how it went is the `lookups` row with the same site key, joined by key with no foreign key, since an entry can be listed before it's looked up and a lookup outlives its entry.
  Its `section_id` is a hint for the section of the site's feeds, which never puts them in Discover's catalog itself, and `source` is where the uploader said the entry came from.
- **`discover_feeds`:** Discover's catalog, the same for every reader, one row per picked feed with its section's ID.
  Only the admin writes it, recording each change in `admin_audit` in the same transaction; deleting a feed deletes its row.
  `discover_skips` holds the feeds an admin left out of the catalog on the picking page, so it stops offering them; unskipping deletes the row, and so does putting the feed in the catalog (`setDiscoverSection`), each recorded in `admin_audit`.
  `discover_sections` is the list of sections, in `position` order; code never names one, so renaming or adding a section is a row change, and a section with feeds under it can't be deleted.
  `DiscoverRepository.Sections` reads it for each reader on each visit, leaving out the feeds they follow with a `NOT EXISTS` on `subscriptions`; nothing per reader is stored.
- **Per-user names:** a subscription's `title` is the user's name for the feed (`''` uses the feed's); per-user list queries select it in place of `feeds.title` (`subscriptionTitle`).
- **Ownership by composite foreign keys:** `subscription_tags`, `timeline_tags` and `timeline_feeds` reference `(id, user_id)` pairs, so a subscription can only carry its own user's tags and a timeline can only name its own user's tags and subscriptions, and repositories need no ownership check for them.
  `tags.name` and `users.email` are `citext`, so unique ignoring case.
- **Caps** checked in the repositories: 100 tags (`MaxTags`) and 20 timelines (`MaxTimelines`) per user.
- **Metrics:** each instance writes its own `request_metrics` and `job_metrics` minute rows (named by host name) and `runtime_metrics` rows; the hourly rollup sums every instance's minute rows of an hour into one row per route, method and status class, or per runner and outcome, with `instance` `''`.
  The rollup starts after the newest hourly row and inserts with `ON CONFLICT DO NOTHING`, so every instance runs it and an hour is rolled up once; it only takes whole hours, since an hour that has rows is never rolled up again.
- **Real-user metrics:** `rum_views` gets a row per beacon, with no user, IP address or URL; the daily rollup counts each whole UTC day's views into one `rum_daily` row per route, device, browser and metric, with its views in the metric's `metrics.RUMBounds` buckets, so the 30 days of views and 13 months of days answer the same percentiles.
  Like the hourly rollup, it starts after the newest day rolled up, inserts with `ON CONFLICT DO NOTHING` and takes whole days only; a view counts for each metric it reported.
  The admin's Service page reads `availability_checks` (uptime as the share of ok checks, and incidents as runs of failed checks between ok ones) and `runtime_metrics`, stepping the minute rows in Go: across instances, memory, goroutines and GC pause take the highest at each minute and connections the sum.
  The admin's Web performance pages read `rum_views` up to 30 days back, with exact percentiles, and `rum_daily` beyond, with `metrics.Percentile` over the summed buckets; a group's views from `rum_daily` are the most any of its metrics counted, per day, route, device and browser.
  A route's page reads its distributions from the same buckets (counting raw views into them as the rollup does), and only `rum_views` has its LCP elements, interaction targets, navigation types and transfer sizes; a route's endpoints page links to it when `rum_views` has a view of that GET route in the period, since only pages send beacons and both tables name routes by the same chi pattern.
- **`server_errors`** is capped by count, not age: every instance's housekeeper keeps the newest 1,000 (`Trim`), so a quiet month keeps its errors and a burst can't grow the table past an hour's worth.
- **`waitlist`:** one row per address (`citext`), with one link token's hash that both confirms the entry and leaves the list; joining again while unconfirmed replaces the row's details and hash in the same `INSERT … ON CONFLICT`, and a confirmed row is left alone.
  An entry counts once `confirmed_at` is set; leaving deletes the row.
  Its `sections`, like `users.sections`, is an array of `discover_sections` IDs, so it has no foreign key: whatever reads it joins to the sections that still exist, in their order.
  Nothing joins it to `users`: the join handler checks for an account by address before inserting, and signing up deletes the account's entry.
- **`invites`:** one row per invite, with its token's hash; `email` is set for a bound invite and must be the signup's address.
  Redeeming is one `UPDATE … WHERE` the invite is unredeemed, unrevoked and unexpired, in the same transaction as the user's insert, so an invite makes at most one account and a failed signup leaves it usable.
  Deleting its waitlist entry or its account clears `waitlist_id` or `user_id` and keeps the row, for the admin's history.
  Resending a bound invite replaces its `token_hash` and `expires_at` in place, so it keeps its wave and history and the old link stops working.
  A waitlist entry is waiting while it has no pending invite (unredeemed, unrevoked, unexpired), so one whose invite expired or was revoked can be invited again; the admin's tabs are conditions on that (`waitlistTabs` in `internal/psql/waitlist.go`), not a column.
- **`newsletter_addresses`:** a reader's address for newsletters is `local_part@<-newsletter-domain>`; a partial unique index allows one current address (`retired_at IS NULL`) per reader, and `local_part` is unique across all of them, retired ones included, ignoring case. Get a new address retires the current one, which keeps receiving for 30 days (`rss.NewsletterRetiredFor`).
- **`inbound_emails`:** a row per email `POST /inbound/email` accepted, with the raw message (at most 5 MiB) and its SHA-256, waiting for the newsletter runner; a unique `(address_id, digest)` refuses a second copy of an email while the first waits (a replay).
  `InboundRepository.Store` locks the reader's `users` row, then sums the bytes waiting across all their addresses before inserting, so two emails at once can't both fit under the 50 MiB cap (`rss.InboundPendingMaxBytes`).
  `ResolveAddress` takes a current address, or one retired within `rss.NewsletterRetiredFor`, and checks the reader's `user_features` row in the same query.
  The newsletter runner claims a row with its reader's ID and account address and the address's local part in one statement (`ClaimInbound`), and deletes it once processed (`DeleteInbound`); `next_attempt_at` is both when it's due and the claim's lease.
- **`held_emails`:** mail held for the reader instead of their timeline (#833), with what Follow sender needs to make its article; other mail is kept 30 days (`rss.HeldOtherFor`), confirmations and Gmail's forwarding confirmation 14 (`rss.HeldConfirmationFor`), until done (`done_at`). A confirmation records when Confirm was pressed (`opened_at`), which leaves it waiting for `rss.HeldOpenedFor` (a day), and when ✕ hid it from Home's notice (`notice_hidden_at`), #847. The lists (`HeldEmails`, `WaitingConfirmations`) leave out the bodies (`heldListColumns`), which only a held email's page shows. There's no sweeper: `SaveNewsletter` deletes the reader's done and expired rows when it processes their next email (`deleteExpiredHeld`), and the page leaves them out (`heldLive`). A unique `(user_id, external_id)` holds an email processed twice once.
- **`newsletter_signups`:** a reader's latest press of Sign up on a site's newsletter row (#902), which counts for `rss.NewsletterSignupFor` (a day): `RecentSignups` makes a matching confirmation expected on Home and My feeds and, with `SignupFeed`, says on the site's page where the sign-up stands. There's no sweeper: `SaveNewsletter` deletes the reader's older rows when it processes their next email (`deleteExpiredSignups`). For `SignupFeed`, `deleteExpiredHeld` keeps a confirmation a day once done.
- **`newsletter_blocks`:** a reader's blocked senders, by sender key (`feeds.sender`'s), only for verified senders without a feed; their mail is dropped before any other rule but a hand-forward.
- **Saving a received email** (#886) is two steps, so the rules that protect readers are tested without a database: `newsletter.Decide` judges the email and returns an `rss.NewsletterDecision`, and `InboundRepository.SaveNewsletter` carries it out, without importing `internal/newsletter`.
  `Decide` drops mail from the app or without a From (`failed_auth`), and marks mail failing authentication, Gmail's forwarding confirmation and mail from the reader's own address that isn't a hand-forward to be held whatever the reader's feeds (`HoldNow`); a hand-forward counts only with DMARC passing for the reader's address (`Classify`).
  Otherwise it decides the feed's key (`feeds.sender`, unique per owner), whether the email may start a feed (a newsletter or a hand-forward, never a confirmation), the feed's title and fields, the article, and how to hold it (`rss.NewsletterHold`: a confirmation with its link, or other mail, with the reason).
  `SaveNewsletter`, in one transaction with a key-share lock on the reader's `users` row (so the account isn't deleted under it), deletes the reader's expired held mail, then drops mail from a blocked sender (`blocked`), holds `HoldNow` mail (`failed_auth` when unverified, else `held`), adds the article to the reader's feed for that key, or drops it (`muted`) when they've unfollowed it, holds a confirmation when none of the reader's newsletter feeds has a sender address with its `rss.ConfirmKey` (the organizational domain, or the address on a shared sending domain, compared in Go, as Postgres has no public suffix list), starts the feed when the decision allows, or holds it as other mail (`held`).
  An article from a sender marks the reader's held confirmations with its `ConfirmKey` done. A hand-forward gets through a block of the sender it names.
  A new feed is inserted with `ON CONFLICT (owner_id, sender) DO NOTHING` and selected again, so two first emails at once make one feed; its subscription is inserted directly, since a new newsletter feed has nothing to place and is never enriched.
  The feed's newsletter fields follow its latest email that isn't a hand-forward (the schema's comments say which); its unsubscribe fields come only from mail sent to the reader's address (`ToReader`), and mail forwarded from their inbox marks it forwarded instead.
  The article is saved with `savePlacedArticles(…, placeAsNews)`: at the time received, as news, never backlog, whatever `staleFeedAfter` would say of a feed that gets an issue a week; a view-online link an earlier issue of the feed already has is dropped, so issues never collapse into each other as copies.
- **Owned feeds are private:** a feed with an `owner_id` is that reader's owned feed, an ordinary `feeds` row so subscriptions, tags, timelines, reads, saves and stars work unchanged, which no one else may see; its `kind` says what it is, a newsletter or a reader's Clippings, and a CHECK ties it to the owner (`feeds_owned_kind`: owned if and only if not `web`).
  Each check asks one of two questions: whether a feed is owned (`rss.Feed.IsOwned`, `owner_id IS NOT NULL`), for privacy, fetching it as a feed, lists across readers and its internal site; or whether it's a newsletter (`rss.Feed.IsNewsletter`, `kind = 'newsletter'`), for fetching its articles' links and for its sender, Reply, unsubscribing, held mail and newsletter copy.
  Each kind belongs to one internal site (`rss.IsInternalSite`, `rss.InternalSiteHostsSQL` in SQL), made by a migration: every newsletter feed's is host `newsletters` (`rss.NewsletterSiteHost`), and its URL is `newsletter:<feed id>`; every Clippings feed's is host `clippings` (`rss.ClippingsSiteHost`), and its URL is `clippings:<owner id>`; `discovery.ParseInput` refuses both.
  Another reader can't reach one by ID: `FeedRepository.GetVisible` and `ArticleRepository.GetVisible` return `rss.ErrNoRecord` for it, and every reader route that takes a feed or article ID loads it through them (the server's `visibleFeed` and `visibleArticle`), so the feed and article pages, follow, unfollow, edit, read, save, star and image-failed are 404s.
  It's never fetched as a feed: `feedDue` (background refresh and the Overview's count) and `RequestRefresh` leave it out, `ingest.Refresher` refuses it (`ErrOwned`), and so do the Refresh button and the feed's debug inspector, its owner's included; enrichment and the page inspector never fetch a newsletter's links (`enrichWanted`, `queueEnrichBacklog`), since they're personal and fetching one can count as an open or a click, while a clipping's page is fetched, which is the point of clipping it.
  An internal site is never fetched, checked or listed: `siteIconDue` leaves it out, `upsertSite` refuses its host, and discovery refuses a host that keys to a single label (`validHost`, as `www.newsletters` would), so the web can't produce one; Discover's search and the admin's site list leave them out, and their pages, the discovery inspector and the admin's site page and actions are 404s.
  The admin never sees an owned feed (`AdminFeedRepository.Feed` is `rss.ErrNoRecord`, so its page and every action are 404s, and `ListFeeds`, `CountFeeds` and the picking page, `adminPickCandidate` and `adminPickSkipped`, leave them out) and can't put one in Discover's catalog or skip it (`setDiscoverSection`, `SavePicks`), and `ArticleDebug` leaves out other readers' copies.
  No list or search across readers shows one, wherever it is, since nothing in the schema keeps them on an internal site (#846): Discover's search never matches a site through one or lists one (`SearchRepository.Search`), sign-up matching leaves them and the internal site out, since its title is "Newsletters" (`MatchForSignup`), site pages and the admin's site page and counts leave them out (`ListBySite`, `SiteFeedFacts`, `AdminFeedRepository.Site`), and a shared timeline, its Atom feed and starred-shared never show their articles, even their owner's own, nor let an owned feed's copy collapse a public article away (`sharedSubscriptions`, `sharedStarred`, `sharedCopy`).
  The OPML export leaves out the reader's own (`exportOPMLHandler`), since their URLs (a newsletter's `newsletter:`, Clippings' `clippings:`) mean nothing to another reader.
  Any new path that reaches feeds or articles across readers must refuse them too, with a test.
- **`user_features`:** a row means the reader has the feature; revoking deletes it, so the admin's audit log (`user.feature_grant`, `user.feature_revoke`) is the history, and `source` says who granted it (an admin now; billing later).
  Only the admin writes it (`AdminUserRepository.SetFeature`), and revoking deletes nothing the feature made.
- **`email_daily_counts`:** one row per UTC day with how many emails were queued, because the outbox deletes finished emails after 7 days and a month can't be counted from `emails`; `enqueue` inserts the email and increments its day in one statement, so the two never disagree.
  `EmailRepository.Usage` counts the last 24 hours from `emails` (plus anything still pending) and the month from this table; rows are never deleted (one a day).
- **No sweepers:** `authenticate` deletes an idle `user_sessions` row when it sees it and login deletes the user's idle rows; `TokenRepository.Create` and the admin's `AdminUserRepository.SendLink` delete the user's expired tokens first; the mail runner deletes finished emails after 7 days; scs deletes expired sessions.

Deleting a site cascades to its feeds and their articles, `discover_feeds` rows, subscriptions, reads, saves and enrich jobs, and to its `site_icons`, `site_newsletters` and `newsletter_signups` rows, and clears `lookups.site_id` and `import_feeds.feed_id`; deleting an article deletes its saves, stars, reads, enrich job and `timeline_entries` rows; deleting a user cascades to their subscriptions, reads, `timeline_marks` row, `timeline_lines` and `timeline_entries` rows, saves, stars, tags, timelines, imports (and their `import_feeds`), `user_sessions`, `user_tokens`, `user_features`, `newsletter_addresses`, `newsletter_signups` and newsletter feeds (`feeds.owner_id`, and with them their articles), and leaves their `emails`.
Deleting a subscription (unsubscribing) deletes its name, its `subscription_tags` and its `timeline_feeds` rows, so subscribing again starts clean, except for the reader's `timeline_entries` rows for the feed, which stay until a visit trims them; deleting a tag removes it from subscriptions and timelines; deleting a timeline deletes its `timeline_tags`, `timeline_feeds` and `timeline_lines` rows.
Nothing else deletes sites, feeds or articles yet: they stay even when no one subscribes to them anymore.

One table isn't in the migrations: goose's `goose_db_version`, the versions applied.

## Background work

The runners follow the same pattern: N worker goroutines (`-import-workers`, default 6; `-lookup-workers`, `-refresh-workers`, default 2; `-icon-workers`, `-enrich-workers`, `-mail-workers`, `-newsletter-workers`, default 1; 0 turns a runner off, and the newsletter runner runs only with `-newsletter-domain`) loop claiming one job at a time from a Postgres table with `FOR UPDATE SKIP LOCKED`, so several instances can run side by side.
When nothing is claimable a worker sleeps for a poll interval.
Each job gets a timeout; its outcome is recorded with a fresh short context, so a job that timed out still records its failure.
On shutdown, lookups, imports, refreshes, icon checks and enrichment jobs record nothing and are retried later; the mail runner instead finishes the email it's sending (within its timeout) and records the result, since an aborted send can still be delivered, and the newsletter runner finishes the email it's saving, one short transaction.
With `-mail-workers 0` the process queues emails without sending them (and logs that at startup); another instance's runner sends them.

| | Lookups (`internal/lookup`) | Imports (`internal/importer`) | Feed refresh (`internal/refresh`) | Site icons (`internal/siteicon`) | Enrichment (`internal/enrich`) | Email (`mail.Runner`) | Newsletters (`newsletter.Runner`) |
| --- | --- | --- | --- | --- | --- | --- | --- |
| Queue | `lookups` rows with `status = 'pending'`, readers' first (`priority` 0), then the seed list's (1) | `import_feeds` rows with `status = 'pending'`, oldest import first, then by position | `feeds` with `next_fetch_at <= now()`, not gone, and subscribed, requested or in Discover's catalog (`discover_feeds`) | `sites` with `icon_next_check_at <= now()` that are new (`icon_checked_at IS NULL`) or have a subscribed feed | `enrich_jobs` with `next_attempt_at <= now()` whose article's feed is followed or in Discover's catalog (the only feeds with jobs, #708), by `priority` then `next_attempt_at` | `emails` that are pending and due (`next_attempt_at <= now()`) | `inbound_emails` that are due (`next_attempt_at <= now()`, `inboundDue`) |
| Claim | `ClaimNext`: set `running` | `ClaimNext`: set `running` and count the attempt | `ClaimDue`: move `next_fetch_at` 5 min ahead (the lease); requested feeds first | `ClaimIconCheck`: move `icon_next_check_at` 5 min ahead (the lease) | `ClaimNext`: move `next_attempt_at` 2 min ahead (the lease) and count the attempt | `ClaimNext`: move `next_attempt_at` 2 min ahead (the lease) and count the attempt | `ClaimInbound`: move `next_attempt_at` 2 min ahead (the lease) and count the attempt, with the reader's account address and the address's local part |
| Poll when idle | 500 ms | 1 s | 15 s | 5 s | 5 s | 10 s, and woken (`Runner.Wake`) when this process queues an email | 5 s |
| Job timeout | 30 s | 30 s | 30 s | 30 s | 20 s | 30 s (SMTP: 10 s, `SMTPSender.Timeout`) | 30 s |
| Crashed job | `ResetStale` every minute: running for over 2 min → pending, failed after 3 attempts | `ResetStale` every minute: running for over 2 min → pending, failed (`unreachable`) after 3 attempts | The lease runs out and the feed is due again | The lease runs out and the site is due again | The lease runs out and the job is due again | The lease runs out and the email is due again | The lease runs out and the email is due again |
| Work | `discovery.Discoverer`, then `DiscoveryRepository.Save` | `FeedRepository.GetByURL`, else (or if gone) discovery and `DiscoveryRepository.Save`; then `SubscriptionRepository.Subscribe` | `ingest.Refresher.Refresh` | `Runner.check`: home page, `discovery.ParsePage` icons, downloads; then `SaveIcon`, `KeepIcon` or `RemoveIcon` | `Runner.attempt`: the article's page, `discovery.ParsePage`; then `SavePage`, `Retry` or `GiveUp` | `Sender.Send` | `Runner.handle`: `Parse`, `Decide`, `InboundRepository.SaveNewsletter`; then `DeleteInbound`, or `FailInbound` |
| Metrics (`runner`: outcomes) | `lookup`: `found`, `none` (no feeds), `failed` | `import`: `subscribed`, `already_subscribed`, `failed` (the row's status) | `refresh`: `saved`, `not_modified` (304), `gone` (410), `failed` (a panic too) | `icon`: `saved`, `kept`, `removed`, `failed` (a panic, or an outcome that couldn't be recorded, too) | `enrich`: `saved`, `retry`, `gave_up`; a panic or an outcome that couldn't be recorded is a `retry`, as the lease retries it | `mail`: `sent`, `retry`, `gave_up` | `newsletter`: the `rss.Outcome` saving returned (`newsletter`, `held`, `failed_auth`, `muted`; `muted` too for a reader who has gone), or `failed` (unreadable, not saved, or a panic) |

Retry schedules for feeds, icons and enrichment are in their sections of [features.md](features.md).
A failed email is retried after 1, 2, 4, … minutes (`retryDelay`, capped at an hour) and marked `failed` after 8 attempts.
Delivery is at least once: a crash between sending and recording the result sends the email again.
Every hour the mail runner deletes sent and failed emails older than 7 days (`DeleteFinished`).
A received email that fails is retried on the same schedule, with no last attempt; each failure also deletes the failed emails received over 7 days ago (`FailInbound`), so there's no sweeper.
Its `last_error`, which the admin shows (#842), never quotes the email: a message `Parse` can't read gets a fixed message, since `net/mail`'s error quotes the header line, and a database error keeps only its SQLSTATE (`failureMessage`).
A processed email is deleted whatever its outcome; one that couldn't be deleted is processed again when its lease runs out, and its article, identified by its Message-ID, isn't added twice.

Each runner reports every job it finishes to its `Metrics` (a `JobObserver`, `metrics.Jobs` in `www`; nil reports nothing) with its outcome, in the Metrics row above, and how long it took.
A job interrupted by shutdown isn't reported, as it's retried; the Refresh button's fetch isn't either: it's a request, counted with the others.
The server reports each signed `POST /inbound/email` as runner `inbound`'s job, with outcome `accepted` (a replay too), `unknown_address`, `no_access`, `too_big`, `rate_limited` or `bad_signature`; with the endpoint off it reports nothing.

The metrics components (`internal/metrics`) claim nothing: every instance runs them.
`metrics.Requests` writes at the start of each minute the counts of the minutes that have ended, keyed by the minute each request finished in, and once more on shutdown, after the server has drained its requests and the runners have stopped; a failed write is logged and its counts dropped.
`metrics.Jobs` does the same with the runners' jobs, keyed by the minute each finished in, runner and outcome.
`metrics.Runtime` writes one sample at the end of each minute, stamped with that minute; its GC pause p99 covers the minute.
`metrics.ErrorLog.Record` never blocks a response: it queues the error in a buffer of 100, dropping it with a warning when the buffer is full, and `Run` writes each with a 2-second timeout, logging and dropping one that fails (the database may be why the request failed).
`metrics.Housekeeper` runs at startup and then hourly: it trims `server_errors` to the newest 1,000 (`Trim`), rolls request and job minute rows older than 2 hours into hourly rows (`RollUp`), then deletes minute rows older than 7 days, runtime rows older than 30 and hourly rows older than 90 (`DeleteBefore`); if the rollup fails it deletes no metrics.
It does the same for the real-user views, with `psql.RUMRepository`: it rolls each UTC day that ended over an hour ago into daily rows, then deletes views older than 30 days and daily rows older than 13 months, and deletes no views by age if their rollup fails.
Whether or not the rollup worked, it then keeps only the newest 500,000 views (`Trim`), so a flood of beacons can't fill the disk.

The admin's own background job is the pinger (`admin.Pinger`, started by `admin serve` when `-app-internal-url` is set); the only other is the session store's cleanup of expired `admin_sessions` every 5 minutes.
Every minute it sends `GET /healthcheck` to `www` over Render's private network, with 5 seconds to answer, and records the outcome in `availability_checks` (`psql.AvailabilityRepository`): ok when the body's status is `available`, the body's status otherwise, or `timeout` or `error` (refused, not a 200, or not a healthcheck's JSON) with no latency.
A check cut short by shutdown isn't recorded; a failed write is logged and the check dropped.
It logs when `www` stops answering `available` and when it does again, not every failed minute.
At startup and every hour it deletes checks older than 90 days (`DeleteBefore`).
The admin runs one instance, so nothing coordinates the checks; during a deploy's overlap two instances may both check for a few seconds.

## Outbound HTTP

All requests to URLs a user can influence (websites to look up, feeds and the pages they point to, articles' web pages, clipped pages, newsletters' unsubscribe URLs) go through `fetch.Client` (`internal/fetch`):

- only `http` and `https`, no credentials in URLs, at most 5 redirects, each re-checked;
- a dialer check on the resolved IP of every connection, which blocks loopback, private, link-local, multicast and other special ranges and so also defeats DNS rebinding;
- 10 s for the whole request, bodies capped at 5 MiB, no environment proxy;
- a fixed `User-Agent` and `Accept`.

`fetch.Transient` says which of `Get`'s errors may not last (anything but its refusals: a body too large, a blocked address, a scheme other than `http` or `https`, too many redirects), so the icon and enrichment runners retry only those.

Site icons are downloaded through their own `fetch.Client`, with bodies capped at 256 KiB (`siteicon.MaxBytes`); the home page they're found on goes through the shared one.

`POST /lookups` can make one request through the shared `fetch.Client` (`Services.Fetcher`) before it queues the lookup: YouTube's oEmbed endpoint, to resolve a video's link to its channel (`discovery.Owner`), within 2 s (`ownerTimeout`).

Unfollowing a newsletter can make the app's one POST (`fetch.Client.PostForm`): RFC 8058's one-click unsubscribe to the newsletter's unsubscribe URL, through the shared `fetch.Client` (`Services.Fetcher`), synchronously in the request, within 10 s (`unsubscribeTimeout`, with the response's write deadline extended past the server's `WriteTimeout`, as the inspectors do), with the same checks but no redirects followed (a 3xx is answered as a failure; a context flag tells the client's `checkRedirect`, which every request shares, to stop); a failure is logged with the URL's host only, since the URL identifies the reader.

Inspectors (debug mode) fetch through the shared `fetch.Client` too (`Services.Fetcher`), synchronously in the request, with a 30 s budget (`inspectTimeout`) and an extended write deadline; they save nothing.

The admin's Refresh now (`feedRefreshHandler`) fetches a feed through its own `fetch.Client`, with the same rules, within 8 s.

`fetch.Options.AllowPrivate` turns the address check off for tests that use `httptest` servers; `cmd/www` never sets it.

Email goes over SMTP (`internal/mail`) to the configured provider, a fixed host from the configuration that no user can influence, so it doesn't go through `internal/fetch`.
The admin's service page reads `www`'s CPU, memory and deploys from Render's API (and the endpoints pages and a route's web performance page its deploys) (`internal/admin/render`, `https://api.render.com`), a fixed host with the service ID from the configuration, so it doesn't go through `internal/fetch` either: a 10-second timeout per request, answers read up to 4 MiB and cached for a minute, and the API key only in a header.
The admin's pinger requests `www`'s `/healthcheck` at `-app-internal-url`, also a fixed host from the configuration, with its own client: no environment proxy, a new connection per check, no redirects, answers read up to 64 KiB; `AvailabilityRepository.Record` keeps 100 bytes of the answer's status and version (`textcut.Bytes`).

## Security measures

Where each protection lives.
The reasons are in [decisions.md](decisions.md); the rules for writing code that keeps them (GET handlers, article HTML) are in [conventions.md](conventions.md), and `internal/lint` checks the ones a test can (inline scripts, `template.HTML`).

- **Cross-site requests:** `CrossOriginProtection` in the middleware (see HTTP); there are no CSRF tokens.
- **HTTPS and one host:** in production, `redirectToCanonicalHost` sends every other host (the old `rss.georgerodier.com`, the `onrender.com` URL) to `-base-url`'s, and `commonHeaders` sends `Strict-Transport-Security: max-age=31536000` on the canonical host's responses only, without `includeSubDomains` or preload.
  Render redirects HTTP to HTTPS.
- **Untrusted HTML:** `sanitize.HTML` (see "Reading" in features.md).
  A newsletter's HTML goes through `sanitize.Email` instead, whose email pass runs first: it keeps only absolute `http(s)` URLs (and `mailto:` links), since with no base a relative link would point inside the app, and it removes tracking pixels, so senders don't learn when an email was opened.
  The CSP is `default-src 'self'; img-src 'self' https:; frame-src https://www.youtube-nocookie.com https://player.vimeo.com`: no inline scripts or styles, images from any `https:` host.
  `http:` image URLs would be blocked, so `CardImageURL` and `sanitize.HTML` rewrite them to `https:` when rendering; the database keeps the publisher's URLs.
  YouTube and Vimeo iframes become click-to-play previews; the players load only from the two `frame-src` hosts, sandboxed, with URLs `video-embeds.ts` builds from the validated video ID.
  X's and Bluesky's embeds (their blockquotes and their iframes) become a post card built from the article's own markup; nothing loads from either, and the post's link is built from its validated parts.
  Every other iframe becomes a link.
- **The admin** (`internal/admin`, `commonHeaders`) sends its own headers on every response: `Content-Security-Policy: default-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'`, `Referrer-Policy: no-referrer`, `Cache-Control: no-store` (static files set their own), `nosniff`, `X-Frame-Options: deny`, and HSTS in production.
  It's on its own origin (`admin.paperround.app`), so `CrossOriginProtection` refuses form posts from the reader's pages, which are same-site but not same-origin.
- **Admin access** (#573, `infra/access.tf`): Cloudflare Access in front of `admin.paperround.app` lets only the owner's Cloudflare account in (its login and second factor), for 24 hours, before any request reaches the admin; only `/healthcheck` is let through.
  The service's `onrender.com` subdomain is disabled, so Access can't be bypassed, and the admin's own login is still the real gate.
  Admin commands run from the service's Shell in Render's dashboard, behind Render's own login.
- **The admin's login** (`internal/admin/login.go`): admins are their own accounts (`admins`), never readers, enrolled only from the command line (`admin enroll`), and log in with a password, then a second factor.
  Both steps give one generic error each ("That email and password don't match an admin.", "That code didn't work."), and the password is verified against a dummy hash for an unknown email, so neither the page nor its timing says which emails are admins'.
  The password step renews the session token and marks the admin pending for 5 minutes; the code step renews it again and logs in.
  Recovery codes (10, `xxxx-xxxx` from 40 random bits each) are stored as SHA-256 hashes and deleted when used.
  `admin_sessions` holds the admin's scs sessions, which end after 30 minutes idle and 12 hours at most; the cookie is `__Host-admin_session` (`Secure`, `HttpOnly`, `SameSite=Strict`, `Path=/`) in production and `admin_session` without `Secure` locally.
  `admin enroll -reset` deletes every admin session, so one on a lost device ends.
  `requireRecentCode` asks for a code again before a destructive action when the session's last one is over 10 minutes old: deleting a reader's account (`/users/{id}/delete`, its page and its form).
- **The admin's audit log** (`admin_audit`; `internal/admin/audit.go`, `internal/psql/audit.go`): every admin action that changes something, from the web or the command line, and every login, failed login and logout, with the admin, the client IP (web), the target and the fields it changed before and after.
  A change and its row are written in one transaction, inside the repository method that makes the change, which takes who did it (`rss.AuditActor`) and records what it changed, so a change is never made without its record; a login isn't completed without its row either.
  The app only inserts rows, and the page shows their values as escaped text.
  A destructive action also needs the target's name typed (`confirmDestructive`), on top of `requireRecentCode`.
- **The admin's second factor** (`internal/admin`): TOTP (RFC 6238, standard library only) in `totp.go`, whose `Verify` accepts one step of drift either way, compares in constant time and never accepts a step at or before the last one used, so each code works once.
  TOTP secrets are stored sealed (`seal.go`: AES-256-GCM, a random nonce prepended to each ciphertext) under a 32-byte key that only the admin service's environment holds, so a database leak alone gives no working secrets.
- **Site icons:** served from our own domain (`siteIconHandler`), so pages never load them from the site.
  Only the raster types the icon runner stores (PNG, JPEG, GIF, ICO) are served, with their stored `Content-Type`, `nosniff`, and `Content-Security-Policy: default-src 'none'; sandbox` in place of the page CSP.
- **Outbound requests:** `internal/fetch` (see Outbound HTTP).
- **Sessions:** scs, stored in Postgres; the token is renewed on login and logout; the reader's cookies are `SameSite=Lax`, and `Secure` with `-env production` (the admin's are above).
- **The `tab` cookie** remembers the tab a reader was on for a visit (`rss.VisitGap`), so `/` can return to it; it's a cookie rather than a session value because sessions are stored in Postgres and it's set on every timeline page. It's `HttpOnly`, `SameSite=Lax`, `Secure` like the session cookie, and checked against the reader's tabs on every use.
  Each login is a `user_sessions` row: it ends after 90 days unused (`rss.SessionIdleTimeout`) and at most a year after login (scs's `Lifetime`), and logging out deletes it.
- **Passwords:** Argon2id with OWASP's minimum parameters (`internal/password`); at most `GOMAXPROCS` hashes run at once and the rest wait.
  `Hash` and `Verify` normalize the password to Unicode NFKC first.
  Every new password (`validator.CheckNewPassword`) is 8 to 256 characters, isn't the account's email and isn't on the common-password list (`internal/validator/common_passwords.txt`: the NCSC's 100,000 most common passwords from Have I Been Pwned, via SecLists, kept to 8 characters or more; lookups are case-insensitive).
- **Email:** `SMTPSender` (`internal/mail`) uses implicit TLS on port 465 and otherwise requires STARTTLS, except to `localhost` or `127.0.0.1` (`requireTLS`), and rejects a line break in the recipient or subject.
  Links in emails are built from `-base-url` (`App.URL`), never from a request's `Host` header.
  With `-env production`, the app refuses to start without its SMTP and mail settings, so one-time links never fall through to `LogSender`, which writes them to the logs.
  An email's bodies are cleared once it's sent or given up on (`MarkSent`, `GiveUp`), and the mail runner logs an email's `id`, never its address or body.
- **Email links:** tokens are 32 random bytes (`internal/token`); `user_tokens` stores only their SHA-256, so a database leak gives no working links.
  A token works once, until it expires, and (except `change_email`) only while the account's email is still the address it was sent to.
  Opening a link shows a page with a button and only the POST uses the token, so mail scanners that open links can't use it.
  Every response of a link's route, GET and POST, is served with `Referrer-Policy: no-referrer` and `Cache-Control: no-store` (`emailLink`), since the token is in its URL or page.
  Signup invites (`invites.token_hash`) are stored the same way, work once and expire, and `/signup` is one of those routes; the form posts the token back in a hidden field.
  Waitlist links follow the same pattern with one difference: the entry's token (`waitlist.token_hash`) doesn't expire and isn't used up, since the leave link must work in every later email; joining again while unconfirmed replaces it, and so does sending the entry an invite, whose email carries the new leave link (the entry is confirmed, so its old link only left the list).
- **Waitlist bots:** the form has a honeypot field, hidden from people and the keyboard; a request that fills it gets the "check your email" page and nothing is stored or sent, and the rest are capped per IP (`waitlistLimiter`) and by the outbox's per-address cap.
- **Shared timelines:** their routes are public (no session, no login) and reachable only by the share token: 32 random bytes from `token.Random`, stored as is, so the owner's settings can show the link again.
  A malformed token is a 404 before any query.
  The page and feed send `X-Robots-Tag: noindex` (the page also has a robots meta tag) and name no owner; feed entries carry only titles, links, dates, excerpts and each feed's own title.
  Their absolute URLs are built from `-base-url`, never the `Host` header.
  Sharing and New link need a confirmed email.
  Discovery refuses addresses on `-base-url`'s site (`Discoverer.AppSiteKey`), and search and lookups don't offer them, so a shared link looked up or imported never becomes a feed every account can find.
- **Form bodies:** `decodePostForm` caps them at 64 KiB (`httpserve.MaxFormBytes`, in both servers; the admin's seed list paste and picking page have larger caps of their own, through `decodePostFormLimit`); over the cap is a 413 and an unparseable body a 400, both HTML error pages from `formErrorResponse`.
- **OPML uploads:** `settingsImportFormHandler` is a multipart form with its own cap: the body is limited to 1 MiB (`maxImportBytes`) plus 64 KiB for the multipart headers, and the file itself to 1 MiB; over either is a 413 that re-renders the form.
  A file may list up to 1,000 feeds (`maxImportFeeds`); the stored filename is its base name, at most 255 bytes.
- **Inbound email** (`inboundEmailHandler`, `internal/server/inbound.go`): mail comes in through `POST /inbound/email` from an adapter, Cloudflare Email Routing's Worker (`infra/email-worker/worker.ts`), with the raw RFC 5322 message as the body and the recipient in `X-Inbound-To`, a header so readers' addresses stay out of the request log.
  `X-Inbound-Signature` is `t=<unix seconds>,v1=<hex HMAC-SHA256 of t + "\n" + to + "\n" + body>`, keyed with `-inbound-secret`; the handler checks the headers and that `t` is within 5 minutes before reading the body, then reads at most 5 MiB (`rss.InboundMaxBytes`, within the server's 5 s `ReadTimeout`) and compares MACs with `hmac.Equal`.
  The recipient is lowercased, must be at `-newsletter-domain`, and loses a `+tag`; with either setting empty, every request is a 404, and with `-env production` the app refuses to start with `-newsletter-domain` and no `-inbound-secret`.
  The answer is a status, the contract the adapter implements: 202 stored, or a replay of an email still waiting; 404 an unknown address, one retired over 30 days ago, a reader without newsletters, or the endpoint off; 413 over 5 MiB; 429 over a limit below or 50 MiB waiting for the reader; 401 a bad or stale signature; 5xx anything else, which the sender retries.
  The Worker answers the sender during delivery, so we never send bounces: it accepts on 202, rejects on 404 and 413, which Cloudflare answers with a permanent refusal (`555 5.7.1` and the Worker's text), and throws on anything else, which Cloudflare answers with a temporary failure.
  Before posting it rejects recipients outside `-newsletter-domain`, envelope senders at `paperround.app` or its subdomains, and messages over 5 MiB, and it posts to the canonical host, so `redirectToCanonicalHost` never redirects it.
  It loads no session; `CrossOriginProtection` lets it through, as the adapter sends no `Origin` or `Sec-Fetch-Site`.
  The message is only stored, never parsed in the request.
- **Rate limits** (`internal/ratelimit`, with `clientip.RateLimitKey` for IPs): in-memory fixed windows, per process.

  | Limiter | Key | Limit |
  | --- | --- | --- |
  | `loginLimiter` | client IP (IPv6 by /64) | 20 per 10 min |
  | `loginFailureLimiter` | submitted email | 10 failed logins per 15 min |
  | `signupLimiter` | client IP (IPv6 by /64) | 10 per hour |
  | `waitlistLimiter` | client IP (IPv6 by /64) | 10 waitlist joins per hour |
  | `lookupLimiter` | user | 10 per 10 min |
  | `refreshLimiter` | user | 10 per 10 min |
  | `clipLimiter` | user | 30 clippings per 10 min (each costs a page fetch) |
  | `importLimiter` | user | 5 OPML imports per hour |
  | `passwordChangeLimiter` | user | 10 per 10 min |
  | `confirmResendLimiter` | user | 3 confirmation emails (Resend) per hour |
  | `resetIPLimiter` | client IP (IPv6 by /64) | 10 password reset requests per hour |
  | `resetEmailLimiter` | submitted email | 3 password reset requests per hour |
  | `deleteAccountLimiter` | user | 10 per 10 min |
  | `emailChangeLimiter` | user | 5 email change requests per hour |
  | `rumLimiter` | client IP (IPv6 by /64) | 120 real-user beacons per 10 min; the rest are dropped, still with a 204 |
  | `rumTotalLimiter` | every client together | 600 real-user beacons per minute, checked after `rumLimiter`; the rest are dropped, still with a 204 |
  | `inboundAddressLimiter` | newsletter address | 100 received emails per hour, then 429 |
  | `inboundReaderLimiter` | user | 300 received emails per hour across their current and retired addresses, then 429 |
  | admin `loginLimiter` | client IP (IPv6 by /64) | 10 admin login attempts per 15 min, both steps together |
  | admin `codeFailureLimiter` | admin | 5 wrong codes per 15 min |

  The outbox also caps emails per address, across processes: `EmailRepository.Enqueue` queues about 20 to one address (ignoring case) per hour and returns `rss.ErrTooManyEmails` past that, which `sendEmail` logs as a warning.
  The admin's waves of invites are checked against the email provider's limits, less a reserve for account emails (`MailLimits.Available`), inside the transaction that sends them, which takes an advisory lock so two waves can't both fit in the same room (`InviteRepository.SendWave`).
  It counts, then inserts, so simultaneous requests can slightly exceed 20.

- **Client IP:** `clientip.FromRequest` (`internal/clientip`), which both servers' `clientIP` call through `httpserve.ClientIP`, is the only code that reads `RemoteAddr`.
  With `-proxy-hops` N above 0 it reads `X-Forwarded-For` instead, taking the entry N places from the right, and falls back to `RemoteAddr` when the header is missing, has fewer than N entries, or that entry doesn't parse.
  If that entry isn't a public address, each server logs a warning once per process (`httpserve.ClientIP`).
- **Internal errors** (the internal columns, Go errors) go to the logs, never to pages, except debug panels.
  `serverErrorHTML` and `serverErrorJSON` also store the errors behind 500s and panics in `server_errors`, by route pattern, never the URL, so no IDs or tokens are kept; only the admin shows them.
- **Real-user beacons** carry no identifiers (see "Observability" in decisions.md): `POST /rum` loads no session and sets no cookie, `rumHandler` keeps the route pattern its path resolves to (the router's `Find`, through the request's route context), dropping the path and any beacon whose path is no page, and of the User-Agent only the browser's family and major version.
  Every other field is a number, cut to its range (outside it, NULL), or one of a fixed set, a host name, a tag or `data-*` name, or up to 3 short lowercase names of why a Back or Forward wasn't restored from the back/forward cache, else empty, so a beacon can't carry free text; `CrossOriginProtection` lets only same-origin pages post it.
  It's capped per client IP (`rumLimiter`), for every client together (`rumTotalLimiter`), and in rows by the housekeeper (`Trim`); why under "Observability" in decisions.md.
- **Debug mode:** only accounts listed in `-debug-emails` can turn it on (empty, the default, turns it off for everyone), and both checks run on every request.
  Its panels show internal details to those accounts only, as escaped text, and only read.

## Frontend

Templates, CSS and JavaScript follow [conventions.md](conventions.md); oxlint, Stylelint, `internal/lint` and `web/*_test.go` check the mechanical ones.
Beyond those:

- **Static files** are built by Vite from the npm project in `web/` (`make assets`; `web/vite.config.ts`) into `web/dist/app`, embedded by package `web` and served at `/static/`.
  The admin's frontend (`web/admin`) is a second build, with the same rules, into `web/dist/admin` (`web/vite.admin.config.ts`; both configs come from `frontend` in `vite.config.ts`, and `npm run build` runs both), served at the admin's `/static/`; it imports `web/shared` and copies the reader's public files, for the logo and favicons.
  Vite bundles and minifies every entry in `app/entries/` and every sheet in `app/styles/` (with the partials it imports, inlined in its order), splits the modules two entries share into chunks (`assets/chunks/`), writes them and the fonts they link under `assets/` with a content hash in their names, rewrites the stylesheets' `url()`s to those names, and lists every built file in `.vite/manifest.json`, with each script's imported chunks and CSS.
  At startup each server reads its build's manifest and hashes every other file (`assets.Load` in `internal/assets`); pages link their stylesheets and scripts through their page group (below), and the `asset` template function links any other source path through the manifest (`shared/fonts/newsreader.woff2` → `/static/assets/newsreader-<hash>.woff2`) and a public file, copied as-is from `web/app/public`, with `?v=<hash>`, so a changed file gets a new URL and can be cached for a year.
  Every response carries an `ETag` of its content; a public file without its current `?v=` gets `Cache-Control: no-cache`, so it's revalidated rather than kept.
  During a deploy Render runs the old and new versions side by side, so a request for an outdated hashed name of an entry or a sheet (`assets/reading-<old hash>.js`, `assets/base-<old hash>.css`) gets the current file, uncached; any other missing file is a 404.
  That includes an outdated chunk (`assets/chunks/…`): only a page that loaded an old entry from its cache in that window misses it, and it loses its enhancements but still works without them.
  Besides the CSS and JavaScript, they're the logo and favicons (`web/app/public/img/`) and the self-hosted fonts (`web/shared/fonts/`: Bricolage Grotesque for headlines and Newsreader for reading, with their licences); every page links the favicons through `partials/head.html`.
  The fonts load with `font-display: swap`, so text first shows in a size-matched fallback face (`"Bricolage Grotesque Fallback"`, `"Newsreader Fallback"` in `web/shared/styles/fonts.css`: local Arial and Georgia scaled to the web fonts' widths and line metrics, named right after the web font in `--font-display` and `--font-reading`), and the swap barely moves it; the comment above them says how their numbers are computed.
  So the fonts don't wait for the stylesheet, `app-head` preloads Bricolage on every page and the `reading-font` partial preloads Newsreader (never the italic) on the pages with reading text on their first screen; both preload the font's built URL through `asset`, the one `base.css`'s `url()` names (`TestFontPreloadsMatchCSS`), as otherwise it downloads twice.
  The landing page and Log in draw the logo inline instead (`partials/logo.html`), so its sun can rise when they load; change it together with `img/logo.svg` (`TestInlineLogoMatchesFile` checks their shapes match).
  The install icons (`img/icon-192.png`, `img/icon-512.png`, `img/apple-touch-icon.png`) are rendered from `img/app-icon.svg`, whose comment says how to regenerate them.
- **The web app manifest** (`ui/manifest.webmanifest`) is embedded and served by its own handler, not from `/static`: Go's `mime` table has no `.webmanifest` type and the distroless image has no `/etc/mime.types`, so the file server would sniff it as `text/plain`.
  Pages are standalone, so each includes `app-head` (`partials/head.html`: icons, manifest link, `theme-color`); a test fails for a page without it.
  The manifest and the `theme-color` metas repeat `--bg`, as they can't read CSS custom properties: the manifest the light one, and `app-head` the user's theme's on logged-in pages (they pass it their navData), else a light and dark pair with `prefers-color-scheme` media queries.
- **Page groups** (#547): each page loads only the CSS and JavaScript of its group, named once in its head, `{{template "assets" "<group>"}}` (`partials/head.html`).
  A group is a sheet, `web/app/styles/<group>.css`, an entry, `web/app/entries/<group>.ts`, or both; an entry imports the modules its pages use and sets them up, and can import another group's sheet, which Vite lists as its CSS.
  The groups: `reading` (timelines, Saved, feeds, sites, articles, the debug inspectors), `discover` (Discover, a lookup), `section` (a Discover section's page: its Feeds and Recent posts tabs), `settings` (the Settings pages with no enhancement of their own, My feeds, tags, a subscription's edit page, New timeline and a timeline's share page), `timelines` (the Timelines page and the timeline form, with `settings.css`), `account` (the Settings pages with password fields, Import and an import's progress, and the unfollow confirmation, whose one-click unsubscribe can be slow, all with busy forms and `settings.css`), `solo` (logged-out pages, errors, the policies, a shared timeline) and `login` (Log in, Sign up and Reset password, with `solo.css`).
  Every group has an entry, since every page sends the real-user beacon: `solo` only sets up `rum.ts`, and every entry sets it up first.
  `assetTags` (`internal/server/static.go`, through `Assets.Tags` in `internal/assets`), built once per group at startup from the manifest, writes the head's tags in this order: stylesheets (`base.css`, the group's sheet, then the CSS the entry and its chunks list), a `<link rel="modulepreload">` for each chunk the entry imports, recursively (so they download alongside it rather than after it), then the entry's `<script type="module">`, each file once.
  Everything loads at once from the head: nothing is imported when a feature's markup is found, as an enhancement would then arrive a round trip late.
  An unknown group is an error, which fails the page's template; `TestPagesNameOneGroup` checks every page names one.
  `web/build_test.go` (`TestReadingBundleBudget`) holds the reading pages' JavaScript and CSS, gzipped, to a budget.
- **Stylesheets:** `web/app/styles/base.css`, on every page, imports the shared partials (`web/shared/styles`: the layer order, reset, fonts, tokens, and base elements, buttons, forms and messages), then the shell and avatars; each other sheet in `web/app/styles` imports the reader's partials (`web/app/styles/partials`, one per area) its pages use.
  Every partial wraps its rules in their cascade layer, and the partials have one order (in `base.css`'s comment), which every sheet imports them in, with `press.css` last: `base.css` followed by a group's sheet is the same cascade as one stylesheet of every partial would be, for the rules that match its pages, so a rule only moves with the partial it's in.
- **Press states** (#510): the last partial, `press.css`, holds the `:active` styles that give touch, mouse and keyboard presses feedback, since hover is limited to devices that hover.
  Colors apply always; the scales sit in the `prefers-reduced-motion: no-preference` block.
  The browser's tap highlight is turned off.
- **Themes:** `tokens.css` (`web/shared/styles`) defines the color tokens on `:root` (light, Paper's palette), then the dark values (Graphite) twice with the same content: under `@media (prefers-color-scheme: dark)` for a `:root` that didn't choose Light, and for `:root[data-theme="dark"]`.
  A logged-in page's `<html>` gets `data-theme="light"` or `"dark"` from the user's choice in Settings (`users.theme`, loaded with the session): each page opens with `<html lang="en"{{template "html-theme" .Nav}}>`, which writes `navData.Theme()`, nothing for System, and includes `{{template "app-head" .Nav}}`; a test fails for a page with the nav but without them.
  The dark values are written twice (system and chosen), and `web/css_test.go` fails if the two differ or a color token has no dark value.
  Both themes set the page behind the reading column (`--bg-page`) a shade darker than the column (`--bg`); pages without a column (`.solo`) and phones, where the column fills the screen, paint `--bg`.
- **Article layouts:** article rows have one markup (`partials/article_row.html`) and two layouts, Headlines and Cards, both drawn by `rows.css`.
  `html-theme` also writes `navData.Layout()` as `data-layout="cards"` when the user chose Cards (`users.layout`), and nothing for Headlines, which the rules select with `:root:not([data-layout="cards"])`; so a page that doesn't know the user gets Headlines.
  Rules without a layout selector are shared by both.
  In both, a row's `.article-card` holds only the link that opens the article; the source link, Follow and the actions are in `.article-foot` under it, and the authors in the kicker above it.
- **Shape:** corners come from three tokens in `tokens.css`: `--radius` (frames and pictures), `--radius-sm` (small things) and `--radius-control` (buttons, fields and other controls).
  The admin sets its own values for them (`web/admin/styles/partials/shell.css`), so the reader's shape isn't the admin's.
  Logged-out and error pages have no user, so they always follow the system.
- **Motion:** the easing curves and durations are tokens on `:root` in `tokens.css`, next to the colors, and every animation and moving transition is written inside `@media (prefers-reduced-motion: no-preference)`; `web/css_test.go` (`TestMotionIsOptIn`, over every partial) fails on motion outside it.
- **View transitions** (#513): navigating from page to page crossfades (`@view-transition` in `shell.css`, inside the reduced-motion opt-in), for links and form posts that redirect, but not reloads.
  The crossfade is the browser's own, which blends the two pages so that whatever is the same on both, the nav included, stays still; `shell.css` only sets its timing on `::view-transition-group(root)`, which the images inherit.
  Only the tab row's underline has a `view-transition-name` (see the tab row below): a named element is drawn from a snapshot during the transition, and the frosted bars' snapshots don't match them live, so they'd jump at the start and end.
  Back and Forward cut: `back-forward.ts` skips the transition for traverse navigations (see below), so it never plays after a browser's own swipe-back animation.
- **Back and Forward** (#773): Chrome restores logged-in pages from its back/forward cache although they're `no-store`, unless a cookie changed while the page was cached, a script on it got a `no-store` response, or it was cached for more than 3 minutes; Safari and Firefox load them again.
  So responses to a script's requests are `private, no-cache` (`privateCache`), the scripts' own `fetch`es ask for no copy (`cache: "no-store"`), and the `tab` cookie is set only on navigations, not on the pages infinite scroll and Home's polls fetch.
  A restored page carries on as one being shown again: `rum.ts` starts a `restore` view, `seen-beacon.ts` reports on `pageshow` and its heartbeat resumes, `back-forward.ts` skips the crossfade, and the busy and Save buttons are given back.
  Browsers without cross-document view transitions, and readers who ask for less motion, navigate with a plain cut; `html` reserves the scrollbar gutter so the column doesn't shift between short and long pages.
- **The nav** (`partials/nav.html`, `app-nav`) has four section links (Home, Saved, My feeds, Search) and an account entry (the user's letter avatar, labelled Settings).
  Wide screens put it in a rail, medium screens show icons only, phones put it in a top bar.
  Log out is a button on the Settings home.
- **Avatars:** sites and feeds have rounded-square avatars (`partials/avatar.html`): the site's icon on a white tile, else its letter on its tint.
  People's avatars (the nav, Settings) stay circles.
- **Empty states** (#757): a page with nothing to show yet renders the `empty-state` partial (`partials/empty_state.html`), built in the template by `emptyState` (`internal/server/html.go`) from its icon, lead, line and actions, and styled by `empty.css`; an empty list that's secondary to its page stays a quiet `<p class="empty">`.
- **The tab row** (`partials/timeline_tabs.html`) heads Home and each custom timeline in place of the page's visible heading (the `<h1>` is visually hidden).
  It's a `nav` of links with `aria-current`, not ARIA tabs, and shows no counts.
  The current tab's underline is its own element, `.tab-indicator` (`aria-hidden`), named `tab-indicator` for view transitions (#521): between two tab pages the browser moves it from the old tab to the new one apart from the page's crossfade, and to or from a page without the row it fades with the page.
  `timeline-tabs.css` moves it on `--ease-out` and stretches and squashes the new snapshot about its middle (`tab-indicator-stretch`).
  When the script (`timeline-tabs.ts`) has loaded before the new page's first render (it's deferred, so on a slow device it may not have), its `pagereveal` listener replaces that with an elastic move: two springs, one per edge, as keyframes on `::view-transition-group(tab-indicator)`.
  The row starts scrolled just enough to show the current tab before the first render, with no script (`scroll-initial-target` and `scroll-snap-align: end` on it, the row's scroll padding keeping it clear of the fade), so a transition never captures the new tab out of view.
  `timeline-tabs.ts` puts the row back where the reader left it on the previous tab page (its `scrollLeft`, saved to `sessionStorage` in `pageswap` for the URL being opened), but only before the row is first seen (in `pagereveal` during a transition, else when nothing has been painted), and scrolls the current tab into view where `scroll-initial-target` isn't supported; on the page being left it unnames an underline scrolled out of the row (`data-unnamed`), whose unclipped snapshot would slide in from outside it.
- **The enhancements** are TypeScript modules, one per enhancement, set up in order by the entries of the page groups whose pages use them (`web/app/entries`, above); those another site could reuse are in `web/shared/lib`, the reader's in `web/app/features`.
  Each exports a setup function (`init`, or one that takes a root, like `localizeTimes`, for rows added later) and runs nothing on import.
  There are twenty-seven, each hooked onto server-rendered markup or page events: the real-user metrics (`rum.ts`, `setupRUM`, on every page: `web-vitals` reports every change to LCP, INP, CLS, FCP and TTFB, and the first time the page is hidden it sends them with the navigation entry's timings and coarse context to `POST /rum` with `navigator.sendBeacon`, once per view, a page restored from the back/forward cache being a new one, and a Back or Forward that loaded the page again with Chrome's reasons it wasn't restored; see "Observability" in features.md), local times (`local-times.ts`, `<time data-local>`), read pings (`read-pings.ts`, `<a ping>` → `navigator.sendBeacon`; with `initReadMarks`, a click or middle click on a row's title or source link, delegated on `document`, gives the row `.read` and the hidden " (read)" the template renders for a read row), Back and Forward without a view transition (`back-forward.ts`; the page being left skips it in `pageswap` when `activation.navigationType` is `traverse`, which runs whenever the script has loaded, so it needn't block rendering; where there's no activation, a page restored from the back/forward cache skips it in `pagereveal`), Save, Star and Follow buttons (`save-star.ts`, `form[data-toggle]`, posted with `fetch`, which doesn't follow redirects; success is a `204`, and on anything else, a redirect included, the form submits normally, its button `aria-disabled` while the page loads and given back on `pageshow` from the back/forward cache; Save and Star flip at once, setting `data-just-toggled` on a button turned on, which `rows.css` animates, and send one `keepalive` request at a time per button until the state the reader last pressed is the one a `204` confirmed, going back to that confirmed state on a failure, and sending a press still waiting at once when the page is hidden (`pagehide` or `visibilitychange`), then once more after the running request; Follow waits for the `204`, `aria-disabled` while its request runs, after which a list's Follow (`data-follow-once`) is replaced by the "✓ Following" link it holds hidden), Share buttons (`share.ts`, `button[data-share-url]`, rendered hidden and shown by the script; the share sheet, else the clipboard), Copy buttons on an article's code blocks (`code-copy.ts`, `.article-body pre` and `template[data-code-copy]`, cloned into each block's bar where the Clipboard API works), Copy buttons beside a shared timeline's links (`copy-field.ts`, `button[data-copy]` naming a read-only input in a `.copy-field`, rendered hidden and shown where the Clipboard API works; a failed copy selects the input's link, and focusing one selects it, with or without the buttons; all three show a copy's outcome with `copied.ts`'s `showCopied`, styled by `copied.css`), busy forms (`busy-forms.ts`, `form[data-busy]`: the slow forms post normally, and their button is `aria-disabled` at once, takes its `data-busy-label` and ignores further submits, then shows a spinner and announces the label after `--delay-busy`, except that a `data-busy-spinner-only` button keeps its own label and only announces its busy label, its page's styles putting the spinner over the label (Look up's, in `search.css`); restored on `pageshow` from the back/forward cache), video embeds (`video-embeds.ts`, `figure.embed[data-embed]`), the article's contents list (`contents.ts`, `nav[data-contents]`: on `scroll` and `resize`, at most once a frame and only from 80rem, where the list shows, it reads the headings' positions and sets `aria-current` on the section being read and `data-open` on its top-level item), broken images (`image-fallback.ts`, `.article-image`, `.reader-image` and `.article-body img`: on `error`, listened for on `document` in the capture phase since it doesn't bubble, an image tries its `data-fallback-src`, then is removed with what only held it, and one with `data-image-failed` first sends a beacon there; images that failed before the script ran are found by `decode()`), the "You were here" beacon (`seen-beacon.ts`, `.article-list[data-seen-up-to]` → `navigator.sendBeacon` when the page is first shown and each time it's hidden), "You were here" drawing itself in (`divider-draw.ts`, `.timeline-divider`: an `IntersectionObserver` sets `data-draw` from `pending` to `play` the first time half of it is in view, unless reduced motion is on), infinite scroll (`infinite-scroll.ts`, `.pager a[rel=next]`, appending rows and the `.timeline-divider`, and Home's `.timeline-end` from its last page; the list is `aria-busy` while a page loads, the pager's `data-state` says whether it's loading, busy after `--delay-busy` or failed (after 20 s at most), and a failure's `.pager-error` and Try again retry in place), Home while its feeds are fetched (`home-fetching.ts`, `[data-home-fetching]`: with `pollSelf`, every 3 s for about a minute, fetching Home's own address, then swaps in the rows and announces them), a clipping's article page while its page is fetched (`clip-fetching.ts`, `[data-clip-fetching]`: with `pollSelf`, every 2 s for about half a minute, then reloads once the page no longer says it's getting it), live search (`live-search.ts`, `form[data-live-search]`: as the reader types, it fetches `/discover?q=…`, swaps in its `[data-search-results]` and announces its `data-announce`), My feeds' search (`feeds-filter.ts`, `form[data-feeds-filter]`: as the reader types, it hides the `li[data-filter]` rows that don't contain the query, with nothing fetched, and announces how many match), search boxes' clear button (`search-clear.ts`, `a[data-search-clear]` in a `.search-field`: shown while the box has text; it, or Escape, empties the box and sends an `input` event where the page updates as you type, and otherwise follows its link to the page without the query), recent searches (`recent-searches.ts`, `[data-recent-query]` and `template[data-recent-template]`: Discover's last 5 queries, kept in `localStorage` only and shown in place of the results while the box is focused and empty; the logged-out pages clear them), lookup and import status (`lookup-status.ts` and `import-status.ts`, `[data-lookup-poll]` and `[data-import-poll]`, sharing `pollSelf` from `poll-self.ts` with `home-fetching.ts`: the page fetches itself every 2 s while visible, with the meta refresh in `<noscript>`; the lookup page follows a redirect to the site page with `location.replace`, and swaps in and announces a failure or "No feeds"; the import page inserts new rows and groups by `data-position` without replacing any, updates its progress line silently, and announces only the finish), the tab row (`timeline-tabs.ts`: its scroll, and the underline's move between tabs, above), the timeline form's live summary and feed filter boxes (`timeline-form.ts`, `form[data-timeline-form]`), reordering on `/timelines` (`reorder.ts`, `ul[data-reorder]`: drag handles and in-place move buttons, posting the order to `/timelines/order`; rows glide into place on springs with the Web Animations API, not a view transition, and a drag scrolls the page near its edges), and a show/hide toggle on every password input (`password-toggle.ts`).
  The polite live region they announce in is `announce.ts`'s, and `--delay-busy` is read once by `busy-delay.ts`.
  Each module's behavior is tested in its `*.test.ts` (see Testing); `internal/server/scroll_test.go` pins the markup the modules rely on, and `discover_test.go` (`TestLiveSearchMarkup`) live search's.

## Testing

Server and DB test conventions are in [conventions.md](conventions.md).
The other packages test against fakes of their own interfaces, and use `httptest` servers with `fetch.Options{AllowPrivate: true}` where real HTTP matters (`fetch`, `discovery`, `ingest`).
The frontend's modules are tested with Vitest in happy-dom (`make test/web`), each in a `*.test.ts` next to it, through the markup hooks the server renders, with `fetch`, timers and the browser APIs happy-dom lacks (`sendBeacon`, the Clipboard API) faked; `isolate()` in `web/shared/test/setup.ts` gives each test fresh modules and removes the listeners it added.
happy-dom has no layout, view transitions, Navigation API or Web Animations, so the tab underline's move, dragging and the page transitions are checked by hand, and only their springs (`spring`, `at`) are tested.
Where a module mirrors Go, Go is the spec: `TestTimelineSummaryFixture` writes the timeline form's summary for a table of form states to `web/app/features/testdata/timeline-summary.json` (with `-update`; it fails when the file is stale), and `timeline-form.test.ts` checks `timeline-form.ts` gives the same.
The inbound email Worker (`infra/email-worker`) is tested the same way in its own npm project (`make test/email-worker`), in Node rather than happy-dom: `worker.test.ts` drives `email()` with a fake message and a faked `fetch`, through each of the endpoint's statuses and each refusal, and checks its signatures against `testdata/inbound-signature.json`, which `TestInboundSignatureFixture` writes from `inboundMAC`.
What Cloudflare itself does (the SMTP answers, deferral on a throw, the headers it adds) is checked by the test sends in `infra/README.md`.
`tools/loadseed` (`make db/loadseed`, dev only, not in the `www` binary) seeds a development database at realistic scale and times the `psql` reading methods themselves, printing their plans from `auto_explain`, on a connection set up as the app's (`psql.NewConnector`).

## Deployment

Production runs on Render since #214.
Why this setup is under "Deployment" in [decisions.md](decisions.md).
What runs where, and how to operate it, is in [`infra/README.md`](../infra/README.md) (the runbook) and the Terraform in `infra/`; this section is the overview.

- **Images.** The `Dockerfile` builds the frontend in a Node stage (the version in `web/.node-version`), then `www` and `admin` as static binaries, embedding it, with the commit SHA as `version` (reported by `/healthcheck`); neither image has Node.
  Its default target is `www`'s image, `gcr.io/distroless/static-debian12:nonroot` with `/www`; its `admin` target is the admin's, Alpine with `/admin` and a non-root user with a shell, for Render's Shell (#573).
  `deploy/backup` is the nightly backup's image: `pg_dump` streamed to the R2 bucket `rss-backups`.
  CI's `image` job builds all three on every event (the admin's from the same build as `www`'s), and on `main` pushes them to GHCR (`:sha-<sha>` and `:main`) with build provenance; PRs never push.
- **Infrastructure** (`infra/`, one Terraform root module, state in the R2 bucket `rss-tfstate`): a Postgres 17 database reachable only from Render's private network, the `rss` web service (pre-deploy `/www migrate`, health check `/healthcheck`: Render reads its status code, which is always 200, and the uptime monitor reads its `status`), the `rss-admin` web service (the admin, on `admin.paperround.app`, with no `www` workers and at most 3 database connections), the `rss-backup` cron job, the backup bucket's lifecycle rules, the DNS records in Cloudflare, the Cloudflare Access applications in front of the admin, and inbound email (`infra/email.tf`): Email Routing on the newsletter domain, whose catch-all rule runs the `rss-inbound-email` Worker, the start of inbound mail's path (see "Inbound email" under Security measures).
  Values that change outside Terraform (the images, the debug accounts, the SMTP password, the admin's secret key, the inbound secret) are in `ignore_changes`, and the Worker's `INBOUND_SECRET` is kept on its uploads (`keep_bindings`).
- **Workflows** (`.github/workflows`): `ci.yml` (checks, including the email Worker's, images, then `deploy.yml` on `main`); `deploy.yml` deploys an image by digest and checks `/healthcheck` reports its SHA, then deploys the backup image to the `rss-backup` cron job and the admin's image to `rss-admin` (checking its `/healthcheck` too) by digest (also run by hand to roll back); `infra.yml` builds the email Worker, then plans `infra/` changes on PRs and applies them on `main` after the owner approves; `infra-unlock.yml`, run by hand with the owner's approval, releases a state lock a killed run left behind.
  All Render, R2 and Cloudflare values are repository secrets, read only on `main`, by hand, or on PRs from branches in this repository; none uses `pull_request_target`.
- **Edge** (#541): Render's Cloudflare edge terminates TLS and serves HTTP/2 and HTTP/3 (`h3` seen in DevTools), compresses responses (Brotli, when the client accepts it), and caches `/static` files ("Common static files", set in Render's dashboard), purging them on every successful deploy.
  Pages and `/sites/{id}/icon` aren't cached there.
  Checks and the setting: "Edge caching" in [`infra/README.md`](../infra/README.md).
- **Dependabot** (`.github/dependabot.yml`) proposes weekly updates for Go modules, the frontend's npm packages (Vite and Vitest in one PR), GitHub Actions, the base images and the Terraform providers, except new Go releases for the build image and new Postgres majors for the backup image.
