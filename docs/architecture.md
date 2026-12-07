# Architecture

How the app fits together: the parts no single package shows.
Each package's doc comment says what it's for, the schema's comments what each column means, and `internal/server/router.go` lists the routes and middleware.
[features.md](features.md) follows each feature across packages, [decisions.md](decisions.md) has the reasons, and [conventions.md](conventions.md) the rules for changing it.

## What the app does

A reader finds websites by searching.
If a site isn't known yet, they *look it up*: the app finds the feeds the site publishes and shows them on a site page.
They subscribe to feeds, and the app fetches those feeds in the background.
Their home page is a timeline of the articles in their subscriptions, newest arrivals first; opening an article shows its text and marks it read.

## Glossary

- **Site:** a website, identified by its *site key*, the lowercase host without `www.`, followed on a host shared by many sites by the path that names the site (`medium.com/@alice`; `discovery.SiteKey`).
  Its *root* is its home page, or on a shared host the page that names it.
- **Feed:** an RSS, Atom or JSON Feed document, belonging to the site it was first discovered from.
- **Owned feed:** a feed that belongs to one reader (`feeds.owner_id`), private to them and never fetched as a feed: their newsletters (`kind = 'newsletter'`) and their Clippings (`kind = 'clippings'`, one per reader).
- **Lookup:** a background job that finds a site's feeds; its row is also the cached result for that site key.
- **Article:** one item of a feed.
  The UI calls it a *post* where it's about what a site publishes, and an *article* where it's about your reading.
  The same story in two feeds is two articles, *copies* matched by `canonical_url` (the URL without tracking parameters).
- **Timeline position** (`articles.timeline_at`): where an article sits in timelines, set once when it's first saved (see "Reading" in features.md).
- **Reader's position** (`timeline_entries.timeline_at`): one reader's own position for an article, used instead of the shared one, so news that arrives while they're looking lands above what they've seen.
- **Subscription:** a user following a feed; subscriptions decide what's in timelines and which feeds are refreshed.
- **Read:** the user opened the article, clicked through to the original, or did either for a copy of it.

## The process

Two binaries share one Postgres database: `www` (`cmd/www`), the reader, and `admin` (`cmd/admin`), the admin site.

`www` runs the HTTP server (`internal/server`) and, under one context, the background runners: refresh, lookups, imports, site icons, enrichment, mail, newsletters (only with `-newsletter-domain`), and the metrics components.
`cmd/www/application.go` wires them: one `fetch.Client` and one `ingest.Refresher` shared by the Refresh button and the workers, the `internal/psql` repositories, the session manager and the server.
On SIGINT or SIGTERM, or when any component fails, the context is canceled: the server drains for up to 30 seconds, the workers stop, and only then is the database closed.
Only `cmd/www` and `cmd/admin` handle signals.

`www migrate` applies the embedded goose migrations, then re-keys stored sites if the site-key rules changed, and exits; it runs as Render's pre-deploy step, never at startup.

`admin` runs its own HTTP server (`internal/admin`) with a small pool on the same database, and, with `-app-internal-url`, the pinger; it runs none of `www`'s workers.
Its emails (invites, account links) go into the shared `emails` outbox, and `www`'s mail runner sends them.
Its other subcommands (`enroll`, `create-user`, `send-test-email`) are listed in its usage.

Consumers define the interfaces they need, and only the two commands build concrete types: the server's store interfaces and `Services` are in `internal/server/server.go`, with compile-time checks that the repositories satisfy them, and each runner declares its own small `Store`/`Fetcher`.
That's what lets every package be tested with fakes.

## Data invariants

The schema's comments describe each table; these are the rules that span tables or code.

- **Queues are tables.** A job's claim state lives in its own row, and a due time doubles as the claim's lease (`feeds.next_fetch_at`, `sites.icon_next_check_at`, `enrich_jobs.next_attempt_at`, `emails.next_attempt_at`, `inbound_emails.next_attempt_at`); `lookups` and `import_feeds` use a `status` column, reset by `ResetStale`.
- **Internal columns** (`*.last_error`, `lookups.error`, `import_feeds.error`) are never shown to readers, only in debug panels and the admin.
- **Positions are set once.** `articles.timeline_at` is written on insert and never updated; `timeline_entries` rows are inserted or deleted, never updated, and never below the article's `timeline_at`, so deleting one is always safe.
  That's what lets timelines page with a keyset cursor and never move a row between pages.
- **Feed values and page values never mix.** A changed fetch overwrites `image_url`, `title` and `excerpt`; only enrichment writes the `page_*` columns.
- **Copies:** reads, saves and stars belong to one article, but every copy counts, matched at query time; ingest flags articles that have copies (`has_copies`, never cleared) so timelines only check flagged rows.
- **Ownership by composite foreign keys:** `subscription_tags`, `timeline_tags` and `timeline_feeds` reference `(id, user_id)` pairs, so a row can only join a user's own records and repositories need no ownership check for them.
- **Per-user names:** a subscription's `title` is the user's name for the feed (`''` uses the feed's); per-user lists select it in place of `feeds.title`.
- **Owned feeds are private.** An owned feed is an ordinary `feeds` row, so subscriptions, tags, timelines, reads, saves and stars work unchanged, but no one else may see it.
  A CHECK ties ownership to kind (owned if and only if not `web`), and each kind sits on an internal site (`newsletters`, `clippings`) that discovery can't produce and nothing fetches, checks or lists.
  Every reader route that takes a feed or article ID loads it through `visibleFeed`/`visibleArticle` (`GetVisible` in `internal/psql`), so another reader gets a 404.
  It's never fetched as a feed (`ingest.Refresher` refuses it); a newsletter's links are never fetched either, since fetching one can count as an open or a click, while a clipping's page is, which is the point of clipping it.
  No list or search across readers shows one: Discover's search, sign-up matching, site pages, shared timelines and their Atom feeds, the admin's lists and Discover's catalog all leave them out, and the OPML export leaves out the reader's own.
  Any new path that reaches feeds or articles across readers must refuse them too, with a test.
- **Saving a received email** is two steps, so the rules that protect readers are tested without a database: `newsletter.Decide` judges the email into an `rss.NewsletterDecision`, and `InboundRepository.SaveNewsletter` carries it out in one transaction without importing `internal/newsletter`.
- **Invites** are redeemed by one conditional `UPDATE` in the signup's transaction, so an invite makes at most one account and a failed signup leaves it usable.
- **Admin changes and their audit rows** are written in one transaction, inside the repository method that makes the change, which takes the actor; a change is never made without its record.
- **Caps** checked in the repositories: tags and timelines per user (`MaxTags`, `MaxTimelines`), bytes waiting per reader in `inbound_emails`, emails per address per hour in the outbox.
- **No sweepers.** Expiry is done where the rows are touched: `authenticate` deletes an idle session it sees, token creation deletes the user's expired tokens, saving a newsletter deletes the reader's expired held mail and signups, the mail runner deletes finished emails, and the metrics housekeeper rolls up and trims metrics.
- **Metrics rollups** start after the newest rolled-up period, take whole periods only and insert with `ON CONFLICT DO NOTHING`, so every instance runs them and each period is rolled up once.
- Nothing deletes sites, feeds or articles yet: they stay when no one subscribes to them.

## Background work

Each runner has N worker goroutines (a `-<runner>-workers` flag; 0 turns it off) that loop claiming one job at a time with `FOR UPDATE SKIP LOCKED`, so several instances can run side by side, and sleep for a poll interval when nothing is due.
Each job has a timeout; its outcome is recorded with a fresh short context, so a job that timed out still records its failure.
A crashed job comes back when its lease runs out (or `ResetStale` for the status queues).
On shutdown most runners record nothing and the job is retried; the mail runner finishes the email it's sending, since an aborted send can still be delivered, and the newsletter runner finishes its one short transaction.

| Runner | Claims | Does |
| --- | --- | --- |
| `refresh` | Due feeds that are subscribed, requested from a feed page, or in Discover's catalog | `ingest.Refresher.Refresh` |
| `lookup` | Pending lookups, readers' before the seed list's | `discovery.Discoverer`, then `DiscoveryRepository.Save` |
| `importer` | Pending OPML rows, oldest import first | Finds or discovers each feed, then subscribes |
| `siteicon` | Due sites that are new or have a subscribed feed | Finds and stores an icon |
| `enrich` | Due jobs whose feed is followed or in the catalog, and full articles a reader asked for | Fetches the article's page for what the feed lacked, or its text |
| `mail` | Due pending emails | Sends one; retried with backoff, at least once |
| `newsletter` | Due inbound emails | `Parse`, `Decide`, `SaveNewsletter`, then deletes the row |

Each runner reports each finished job to `metrics.Jobs` by runner and outcome; the outcomes are constants in each runner.
The metrics components (`internal/metrics`) claim nothing: every instance counts its own requests, jobs and runtime in memory and writes them each minute, and every instance's housekeeper rolls up and trims (see "Data invariants").

The admin's one background job is the pinger, which requests `www`'s `/healthcheck` over Render's private network every minute and records the outcome in `availability_checks`.

## Outbound HTTP

Every request to a URL a user can influence (sites, feeds, articles' pages, clipped pages, newsletters' unsubscribe URLs, YouTube's oEmbed) goes through `fetch.Client` (`internal/fetch`): only `http(s)`, every redirect re-checked, a dialer check on the resolved IP that blocks private and special ranges (and so DNS rebinding), a time limit, a body cap and no environment proxy.
`fetch.Options.AllowPrivate` is for tests with `httptest` servers only.
Requests that block a page (the inspectors, a one-click unsubscribe) extend the response's write deadline past the server's `WriteTimeout`.

Fixed hosts from the configuration (the SMTP provider, Render's API, the pinger's `www`) use their own clients, since no user can influence them.

## Security measures

Where each protection lives; the reasons are in decisions.md.

- **Cross-site requests:** `http.CrossOriginProtection` in both servers' middleware; there are no CSRF tokens.
  The admin is on its own origin, so it refuses form posts from the reader's pages.
- **Untrusted HTML:** article HTML only renders through `sanitize.HTML`, a newsletter's through `sanitize.Email` (which also drops relative URLs and tracking pixels).
  The CSP allows no inline scripts or styles; images from any `https:` host (`http:` image URLs are rewritten when rendering); frames only from YouTube's and Vimeo's privacy hosts, as click-to-play.
  Social embeds become cards built from the article's own markup; nothing loads from their hosts.
- **Site icons** are served from our own domain with their stored type, `nosniff` and a sandboxing CSP.
- **Admin access:** Cloudflare Access in front of the admin's host, its own `onrender.com` subdomain disabled; then the admin's own login, password then TOTP (secrets sealed under a key only the admin service holds), with generic errors and a dummy hash so neither content nor timing reveals which emails are admins', and a fresh code for destructive actions.
- **Sessions:** scs in Postgres, the token renewed on login and logout; each reader login is a `user_sessions` row that ends after 90 days unused.
- **Passwords:** Argon2id after NFKC normalization, at most `GOMAXPROCS` hashes at once; new ones are checked against a common-password list.
- **Email links:** tokens are random, stored only as SHA-256, used once and expire; opening one shows a page whose POST uses it, so mail scanners can't, and its responses are `no-referrer`, `no-store`.
  Links are built from `-base-url`, never the request's `Host`.
  Production refuses to start without SMTP settings, so links never fall through to the log sender.
- **Shared timelines** are reachable only by an unguessable token, `noindex`, and name no owner; discovery refuses the app's own site, so a shared link never becomes a public feed.
- **Bodies are capped:** forms, OPML uploads and inbound emails each have a size limit, over which the answer is 413.
- **Inbound email:** Cloudflare Email Routing's Worker (`infra/email-worker`) posts each raw message to `POST /inbound/email`, the recipient in a header so addresses stay out of the request log, signed with an HMAC over time, recipient and body (`-inbound-secret`), checked within 5 minutes and compared in constant time.
  The status is the contract with the Worker: 202 stored (or a replay), 404 unknown address or endpoint off, 413 too big, 429 over a limit, 401 bad signature, 5xx retry; the Worker turns 404 and 413 into permanent SMTP refusals and anything else into a temporary failure, so we never send bounces.
  The message is only stored in the request, never parsed.
- **Rate limits:** in-memory fixed windows per process (`internal/ratelimit`, IPv6 keyed by /64), each declared with its limit in `internal/server/server.go` (the admin's in `internal/admin`); the outbox's per-address cap holds across processes.
- **Client IP:** `clientip.FromRequest` is the only code that reads `RemoteAddr` or `X-Forwarded-For` (with `-proxy-hops`).
- **Internal errors** go to the logs and the admin's `server_errors` (by route pattern, never the URL), never to pages except debug panels.
- **Real-user beacons** carry no identifiers: no session, no cookie, the route pattern instead of the path, and only numbers or fixed values.
- **Debug mode:** only accounts in `-debug-emails`, checked on every request; its panels only read and show untrusted text escaped.

## Frontend

The npm project in `web/` builds two Vite outputs, the reader's (`web/dist/app`) and the admin's (`web/dist/admin`), which package `web` embeds; `internal/assets` reads each build's manifest at startup.

- **Page groups:** each page names one group in its head (`{{template "assets" "<group>"}}`): a sheet in `web/app/styles/`, an entry in `web/app/entries/`, or both; the head links `base.css`, the group's CSS, modulepreloads for its chunks, then the entry, all at once.
  Every entry sets up the real-user beacon first.
  `web/build_test.go` holds the reading pages to a gzipped budget.
- **Hashed URLs:** built files carry a content hash and are cached for a year; during a deploy's overlap, an old hashed entry or sheet name gets the current file, uncached.
- **Cascade:** every stylesheet partial wraps its rules in a cascade layer and is imported in one order (listed in `base.css`, `press.css` last), so `base.css` plus a group's sheet is the same cascade as one sheet of every partial.
- **Themes and layouts:** a logged-in page's `<html>` carries `data-theme` (Light, Dark, or nothing for System) and `data-layout` (`cards`, or nothing for Headlines) from the user's settings; `tokens.css` writes the dark values twice, for the system preference and the choice, and `web/css_test.go` checks they agree.
- **Motion** is opt-in: every animation sits inside `prefers-reduced-motion: no-preference` (`web/css_test.go` checks).
- **Back/forward cache:** Chrome restores logged-in pages, so scripts' fetches ask for no copy, their responses are `private, no-cache`, and cookies change only on navigations; restored pages restart what they need on `pageshow`.
- **Enhancements:** one TypeScript module per enhancement, hooked onto server-rendered `data-*` markup; reusable ones in `web/shared/lib`, the reader's in `web/app/features`.

## Testing

Server and DB test conventions are in [conventions.md](conventions.md).
Other packages test against fakes of their own interfaces, with `httptest` servers and `AllowPrivate` where real HTTP matters.
Frontend modules are tested with Vitest in happy-dom, next to each module; layout, view transitions and dragging are checked by hand.
Where TypeScript mirrors Go, a Go test writes the fixture both check (the timeline form's summary, the inbound signature).
`tools/loadseed` seeds a development database at realistic scale and times the reading queries.

## Deployment

Production runs on Render; the runbook is [`infra/README.md`](../infra/README.md) and the Terraform in `infra/`.

- **Images:** one `Dockerfile` builds the frontend, then `www` (distroless) and `admin` (Alpine, for Render's Shell) from one build; `deploy/backup` is the nightly `pg_dump` to R2.
  CI builds them on every event and pushes them to GHCR only from `main`.
- **Infrastructure:** one Terraform root module: the database (private network only), the `rss` and `rss-admin` services, the backup cron job, Cloudflare DNS and Access, and Email Routing with the inbound Worker.
- **Workflows:** `ci.yml` runs the checks, builds the images and, on `main`, calls `deploy.yml`, which deploys by digest and checks `/healthcheck` reports the commit; `infra.yml` plans on PRs and applies on `main` after approval.
- **Edge:** Render's Cloudflare edge terminates TLS, compresses, and caches `/static` only.
