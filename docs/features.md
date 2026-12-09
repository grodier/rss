# Features

How each feature works across packages, and where to start reading.
Read [architecture.md](architecture.md) first for the overall shape and the glossary.
Each section has the flow (only what no single file shows), a few entry points in the order a request or job reaches them, and where the reasons are in [decisions.md](decisions.md).
UI copy, markup, helpers and tests are in the code; follow the calls from the entry points.

## Accounts and sessions

Signup needs a single-use invite, made in the admin (from the waitlist or by hand), and no page links to it: people arrive through the invite email's link.
Signing up redeems the invite in the user's transaction, follows the sites the reader named on the waitlist, and deletes their waitlist entry.
On login or signup `startSession` renews the session token and creates a `user_sessions` row for the device; every later request loads that row with its user (and their theme, layout and features) in one query.
Email confirmation is soft: nothing requires it yet except sharing a timeline.
Password reset and email change send one-time links (see "Email links" in architecture.md); a change of email goes to the new address.
Handlers that send email call `s.sendEmail`, which renders `internal/ui/emails/<name>.tmpl` and queues it in the outbox for the mail runner; account emails both servers send (confirmation, reset, deletion notice) are made by `internal/accounts`.
Deleting an account cascades to everything personal and keeps the shared feeds and articles.

**Start at:**
1. `internal/server/router.go`: the session group and the `requireAuthentication` group.
2. `internal/server/user.go` (signup, login, `startSession`) and `middleware.go` (`authenticate`).
3. `internal/server/settings.go`, `confirm.go`, `password_reset.go` and `email_change.go`.
4. `internal/server/email.go` (`sendEmail`), `internal/accounts`, then `internal/mail`.

**Why:** "Security" and "Accounts" in decisions.md.

## Waitlist

The logged-out home page is the landing page and hosts the waitlist form.
Joining stores an entry and emails a link that confirms it; the same token, which never expires, also leaves the list, so every later email can carry it.
The admin invites confirmed entries in waves, checked against the email provider's daily and monthly limits less a reserve for account emails, inside a transaction with an advisory lock so two waves can't both fit in the same room.
An entry whose invite expired or was revoked counts as waiting again; the admin's tabs are conditions on the invite, not a column.
Entries' named sites can be sent to the seed list.

**Start at:**
1. `internal/server/home.go` and `waitlist.go`.
2. `internal/psql/waitlist.go`, `invites.go` (`SendWave`) and `emails.go` (`Usage`).
3. `internal/admin/waitlist.go` and `invites.go`.

**Why:** "Waitlist and invites" in decisions.md.

## Discover, site lookups and discovery

Discover shows the catalog by section with no query, and is the whole app's search with one: the reader's subscriptions, their saved articles and known sites, ranked together.
Live search fetches the same page as the reader types and swaps in its results; without JavaScript the form submits.
When the query is a website address (or a handle, which `discovery.ParseInput` turns into its profile's address), the results offer Look up, which posts to `/lookups`.

A lookup is keyed by site key and cached: `LookupRepository.Request` returns the key's lookup, re-queuing it when its result is older than its time-to-live.
The handler waits up to 3 s for it, then redirects to the site page, or to the lookup's page, which polls itself until it finishes.
A lookup worker runs `Discoverer.Discover`: fetch the address; if it's a feed, that's the result; else read the page's feed links and try the usual paths, and when it was the site's home page also record the newsletter its sign-up form offers.
`DiscoveryRepository.Save` stores the site, its feeds and their first articles.
A YouTube video's link is resolved to its channel in the POST (the only fetch outside a worker), so the lookup is keyed as the channel's.
Addresses on the app's own site are never looked up.

The seed list (`seed_sites`) names sites to look up before anyone searches for them, at a lower priority than readers' lookups; Discover's catalog (`discover_feeds`) is the feeds an admin picked, by section, and both are edited only in the admin.
A site's page is where a reader picks which of its feeds to follow.

**Start at:**
1. `internal/server/discover.go` and `discover_search.go`, then `internal/psql/search.go` and `discover.go`.
2. `internal/server/lookups.go`, `internal/psql/lookups.go` and `internal/lookup`.
3. `internal/discovery` (`Discover`, `ParseInput`, `SiteKey`, and `platforms.go`, one entry per shared host), then `internal/psql/discoveries.go` (`Save`).
4. `internal/server/sites.go`.

**Why:** "Feed discovery" in decisions.md, and "OPML import" for where import is offered.

## Feed ingestion and background refresh

Three things fetch a feed's articles: discovery (the first save), the Refresh button, and the refresh workers.
Each fetch is a conditional GET with the stored validators, and its outcome schedules the next:

- **2xx feed:** `ingest.Articles` turns items into articles (identity by ID, else URL, else a hash), and `SaveFetch` stores the feed, the articles and the next fetch in one transaction.
  The interval follows the feed's posting rate (about four fetches per expected article, 15 minutes to an hour); a save that suggests the feed outran its file schedules a catch-up sooner.
- **304:** recorded, rescheduled.
- **410:** marked gone, never fetched again until a lookup finds it.
- **Anything else:** exponential backoff up to 24 hours, longer if `Retry-After` says so.

A feed without subscribers isn't due for at least a day, whatever the outcome; the repository applies that, so the refresher doesn't need to know who follows.
The workers claim due feeds that have a subscriber, a pending refresh request from a feed page, or a place in Discover's catalog.
New articles get their timeline position as they're saved (see "Reading"), and those missing an image, title or excerpt are queued for enrichment.

**Start at:**
1. `internal/refresh` and `ClaimDue` in `internal/psql/feeds.go`.
2. `internal/ingest` (`Refresher.Refresh`, `Articles`, `schedule.go`).
3. `internal/psql/feeds.go` (`SaveFetch`) and `saveArticles` in `articles.go`.

**Why:** "Feed ingestion" in decisions.md.

## Subscriptions

Follow subscribes the reader and, as a new subscription, gives the feed's recent posts the reader's own positions (see "Reading").
A subscription can carry the reader's name for the feed (empty means the feed's title, so a retitled feed still updates).
Unsubscribing keeps the reader's positions for the feed, so following again finds its posts where they were.
Export writes every subscription as OPML, tags as folders if asked.
Import uploads an OPML file: `opml.Parse` reads every feed at any depth, the import's rows are queued, and the import runner finds or discovers each feed like a lookup, subscribes the reader and adds tags from folders; the import's page polls itself for progress.

**Start at:**
1. `internal/server/feeds.go` (follow, unfollow, My feeds, subscription edit).
2. `internal/psql/subscriptions.go` (`Subscribe`).
3. Export: `exportOPMLHandler` in `internal/server/settings.go`.
4. Import: `internal/server/import.go`, `internal/opml`, `internal/psql/imports.go`, then `internal/importer`.

**Why:** "Subscriptions" and "Accounts" in decisions.md.

## Newsletters

Newsletters are for readers granted the feature in the admin, and only while `-newsletter-domain` is set; the routes answer 404 to anyone else.
A reader gets an address at that domain; getting a new one retires the old, which keeps receiving for 30 days.
The app never mails an address at that domain (validation refuses one), since the domain refuses the app's own mail.

Mail arrives at Cloudflare Email Routing, whose Worker signs the raw message and posts it to `POST /inbound/email` (see "Inbound email" in architecture.md).
The handler checks the signature, resolves the reader's address, checks the limits, stores the raw message and answers 202; it never parses it.
The newsletter runner claims each stored email, `Parse`s it, `Decide`s what it is with no database (authentication from Cloudflare's own `Authentication-Results`, checked before anything else so a forged email can't pose as a forward or a confirmation), and `SaveNewsletter` carries out the decision, then deletes the row whatever the outcome.
So a newsletter arrives in Home within seconds, as news, in an owned feed keyed by its sender, which the reader can rename, tag, read, save and star like any feed.
Everything else is held for the reader on Settings › Newsletters, never in the timeline: confirmations with their link (unless a newsletter from that sender already arrived), mail that failed authentication, and other mail, which the reader can follow, dismiss or block.
Waiting confirmations also show as a notice on Home and in My feeds.
A newsletter's article renders through `sanitize.Email`, which flattens layout tables into one column, drops tracking pixels and relative URLs and sets the footer apart.
Unfollowing a newsletter can send its one-click unsubscribe, the app's only outbound POST.
A site whose home page offers a newsletter sign-up shows it on its page, and a confirmation arriving after the reader signed up there is shown as expected.
When a newsletter's issues turn out to be a web feed's posts (2 of its latest 3 share a canonical URL with that one feed's articles), its articles and feed page offer Follow the feed instead, which follows the feed, unsubscribes where it can and unfollows the newsletter, or Keep the emails; its matched articles get Share back, with the public post's URL.

**Start at:**
1. `internal/server/newsletters.go` (`requireFeature`) and `internal/psql/newsletters.go`.
2. `infra/email-worker/worker.ts`, `internal/server/inbound.go` and `internal/psql/inbound.go`.
3. `internal/newsletter` (`Runner.handle`, `Decide`), with its fixtures in `testdata`, and `internal/psql/newsletter_save.go` (`SaveNewsletter`).
4. Held mail: `internal/server/held_emails.go`, `waiting.go` and `internal/psql/held_emails.go`.
5. `internal/sanitize/email.go`, with a made-up email per platform in `testdata/email`.
6. Unsubscribing: `unsubscribeNewsletter` in `internal/server/feeds.go` and `fetch.Client.PostForm`.
7. The feed offer: `matchSameAsFeed` in `internal/psql/newsletter_save.go`, `newsletter.PostURL`, `internal/server/feed_offer.go` and `FollowInstead` in `internal/psql/subscriptions.go`.

**Why:** "Newsletters" in decisions.md.

## Clippings

A reader clips any web article into Clippings, their own owned feed, from `/clip?url=…` (or its form).
The page writes nothing; it shows the article and whether the reader already has it, matched by canonical URL in their Clippings or in a feed they follow.
Adding makes the reader's Clippings feed and subscription on the first clip, then saves the article as news at the top of the timeline, and queues its page for enrichment ahead of everything else.
Enrichment fetches the page, takes its title and image, and for a clipping only extracts the article with readability as its content; a page with no article keeps its description and link.
Until then its article page says it's being fetched and polls itself.
A clipping is named by the site its address keys to, not by Clippings; the Clippings feed can't be unfollowed or renamed, and its feed page redirects to `/clippings`.
A clipping's article page can remove it ("Remove from Clippings", `POST /articles/{id}/remove`), which deletes the article and, by cascade, the reader's save and star of it, its timeline entry and its enrichment job; one that's saved or starred goes to a confirmation (`GET /articles/{id}/remove`) first, which posts what it said goes.
The delete checks against what was posted, after locking the article's row (`ClippingRepository.Remove`), so a save or star made meanwhile in another tab sends the reader to the confirmation again rather than being lost unannounced.
Only a save or star on the clipping itself counts (`ClippingRepository.Marks`): one made on a copy in another feed stays with that copy.
Its read moves to a copy in a feed, one the reader follows first, if there is one, since a read counts for every copy.

**Start at:**
1. `internal/server/clippings.go`.
2. `internal/psql/clippings.go` (`Add`, `Find`, `Remove`) and `savePlacedArticles` in `articles.go`.
3. `SavePage` in `internal/psql/enrich.go` and `internal/enrich/extract.go`.
4. A clipping's source: `clipSource` and `fillSources` in `internal/server/rows.go`.

**Why:** "Clippings" in decisions.md.

A web feed's article that looks like a summary offers Load full article: its POST queues the article's page on the same enrichment queue, as a full article job, and the job extracts the page's article into `full_articles`, shared by every reader, which the article page shows in place of the feed's text (unless it has little more than the feed's, `addsLittle`); until then the end of the text says it's being fetched and the page polls itself, like a clipping's.

**Start at:** `articleLoadFullHandler` and `summaryOnly` in `internal/server/articles.go`, then `LoadFullArticle` and `FullArticle` in `internal/psql/articles.go` and `endEnrichJob` in `internal/psql/enrich.go`.

## Tags

Tags group a reader's subscriptions; they're set from a tag's page or a subscription's edit page.
Composite foreign keys keep a subscription's tags its own user's (see "Data invariants" in architecture.md).
Timelines that include a tag read `subscription_tags` on every page, so they stay current as tags change.

**Start at:**
1. `internal/server/tags.go`, and the subscription edit handlers in `internal/server/feeds.go`.
2. `internal/psql/tags.go`.

**Why:** "Stars and tags" under "Filtering and timelines" in decisions.md.

## Timelines

Home and each custom timeline are tabs, in the reader's order.
A custom timeline is a filter over the reader's subscriptions (`rss.TimelineFilter`); its words match whole words in the title and excerpt, never the full content.
Home is the zero `rss.Timeline`, and every timeline renders through `renderTimeline` (see "Reading").
The `tab` cookie remembers the tab a reader was on for a visit, so `/` returns to it.
A custom timeline can be shared as an Atom feed with a landing page at the same link (needing a confirmed email); its public routes are outside the session group and never show owned feeds' articles.

**Start at:**
1. `internal/server/home.go` (`renderTimeline`) and `timelines.go`.
2. `internal/psql/timelines.go`, then `timelineWhere`, `ListTimeline` and `ListShared` in `articles.go`.
3. `internal/server/shared.go`.

**Why:** "Timelines" and "Sharing" under "Filtering and timelines" in decisions.md.

## Reading

**Timeline.** A timeline is one list in position order, newest first, paged by a keyset cursor on `(position, id)`.
Each entry sits at the reader's own position when they have one, else at its shared `timeline_at`.
`ListTimeline` merges two queries: the reader's `timeline_entries` rows, and each subscribed feed's newest articles without such a row, bounded below by the last of the first when they fill the page, so each feed's scan is short.
Copies collapse into the earliest, checked only on rows ingest flagged `has_copies`; "Also in" lists the other feeds that carry it.
List queries never load an article's content.

**Timeline position.** `timelineAt` sets `timeline_at` once when an article is first saved.
*News* (new items on a later save) goes by its date but never below a floor, the later of the feed's previous fetch and `rss.NewsWindow` (6 hours) back, so it lands near the top.
*Backlog* (every item of a first save, or a save after two days without a fetch attempt) goes at its published date, with undated items spread out below, so an imported archive doesn't flood the top.

**The reader's position.** A reader who has looked within `rss.NewsWindow` gets their own `timeline_entries` row for news arriving in a feed they follow, and a new subscription for the feed's recent posts, raised just above what they've last seen (`raisePositions`), so nothing new lands among what they've read.
A new feed's copies of entries they already have are kept in place (`keepCopiesInPlace`).

**"You were here."** A timeline's first page reports its newest position with a beacon when shown and hidden (and every 10 minutes while in use).
`MarkSeen` keeps the newest position reported, per reader and per timeline; a report after `rss.VisitGap` without one starts a new visit, which moves each timeline's line to where the previous visit ended and trims the reader's positions to a bounded number.
At render, the line goes above the first row at or below it, so above it is everything that arrived since the reader last looked at that timeline.

**Article page.** Opening an article records the read; clicking through from a row records it with a beacon.
Read, saved and starred state match every copy.
Rows and the article page show an article through accessors on `rss.Article` (`CardImageURL`, `DisplayTitle`, `DisplayExcerpt`), so every page agrees; the page's values from enrichment only fill gaps.
The body goes through `sanitize.HTML`, which also turns embeds into click-to-play previews or cards, keeps in-page links working, and returns the outline for the contents list.

**Saved and starred.** Save means keep and Star means good; both are toggles that post with `fetch` and fall back to the form, and both cover every copy.

**Home's empty state.** An empty Home means the reader follows nothing, or only feeds with no articles yet; while feeds are being fetched for the first time it polls itself, else it offers Discover and import.

**Start at:**
1. `internal/server/home.go` (`renderTimeline`, `fillDivider`, `timelineSeenHandler`) and `cursor.go`.
2. `internal/psql/articles.go` (`ListTimeline`, `timelineAt`, `saveArticles`) and `reads.go` (`MarkSeen`, `TimelineLine`).
3. `internal/server/articles.go` and `rows.go`; `internal/psql/saves.go`, `stars.go` and `marks.go`.
4. `internal/sanitize`.

**Why:** "Reading" and "Design" in decisions.md.

## Site icons

The icon runner checks a site's home page for an icon (on a shared host, the author's picture), downloads it through a client capped at 256 KiB, and stores it in `site_icons`; failures keep the old icon and retry later.
Icons are served from our own domain with their hash in the URL, so they can be cached for a year and pages never load them from the site.

**Start at:**
1. `internal/siteicon`.
2. `internal/psql/sites.go` (the icon methods).
3. `internal/server/sites.go` (`siteIconHandler`).

**Why:** "Design" in decisions.md.

## Installing the app

Every page includes `app-head`, which links the favicons, the web app manifest and a `theme-color`.
The manifest has its own handler, since the distroless image has no MIME type for `.webmanifest`.
Every install icon is rendered from `web/app/public/img/app-icon.svg`.

**Why:** "Mobile" in decisions.md.

## Article enrichment

Many feed items arrive without an image, title or text; enrichment fetches their web page in the background and stores what its meta tags say in the `page_*` columns.
Jobs exist only for *wanted* feeds, ones someone follows or in Discover's catalog: new articles get a job as they're saved (a first save only for its latest few), and the places that change follows and the catalog queue a feed's backlog when it becomes wanted and drop its jobs when it stops being, so a looked-up site nobody follows costs no fetches.
A feed image that fails in a reader's browser reports itself once, so the page's image can stand in.
Transient failures are retried twice, others given up at once; a newsletter's links are never fetched.

**Start at:**
1. `saveArticles`, `needsEnrichment` and `enrichCandidates` in `internal/psql/articles.go`.
2. `internal/psql/enrich.go` (`enrichWanted`, `queueEnrichBacklog`, `dropUnwantedEnrichJobs`).
3. `internal/enrich`.

**Why:** "Enrichment" in decisions.md.

## Debug mode

Debug mode is for the accounts in `-debug-emails` only, toggled per device in Settings and checked on every request, so removing an account turns it off at once.
It adds read-only panels of stored data to site, feed and article pages, a line per article row from columns the lists already load, and inspectors under `/debug/` that fetch a feed, an article's page or a site's discovery live and save nothing.
`articleProvenance` says where each shown value came from; its rules mirror the `rss.Article` accessors.

**Start at:**
1. `internal/server/debug.go`.
2. `internal/psql/debug.go`.
3. `internal/feedparse/inspect.go` and `internal/discovery/inspect.go`.

**Why:** "Debug mode" in decisions.md.

## Observability

`www` records its own metrics in Postgres for the admin: request counts by route pattern (`recordRequest`), job outcomes from every runner, runtime samples, and the errors behind 500s.
Every page sends a real-user beacon (`rum.ts`, Core Web Vitals and navigation timings) to `POST /rum` once per view; the handler keeps only the route pattern and fixed values.
The housekeeper rolls minute rows into hours and views into days, and trims everything by age or count; the admin's pinger records `www`'s availability.

**Start at:**
1. `internal/server/middleware.go` (`recordRequest`, `serverTiming`), `errors.go` and `rum.go`.
2. `internal/metrics`.
3. `internal/psql/metrics.go` and `rum.go`.
4. `web/app/features/rum.ts`.

**Why:** "Observability" in decisions.md.

## Admin

The admin is a second binary with its own server on its own origin, for the owner only; it reads the reader's database, figures across every reader and never one reader's reading.
Every page but the login's needs an admin logged in with a password and a TOTP code; admins are enrolled only from the command line (`admin enroll`).
Every action that changes something, and every login, is written to `admin_audit` in the same transaction as the change (see "Data invariants" in architecture.md); destructive actions also need a recent code and the target's name typed.
Its pages and their entry points:

- **Overview:** counts, queue backlogs and job outcomes. `internal/admin/home.go`, `internal/psql/admin_overview.go`.
- **Feeds and sites:** failing, gone and stale feeds; refreshing, resetting backoff, re-running a lookup or an icon check; putting a feed in Discover's catalog. `internal/admin/feeds.go`, `sites.go`, `internal/psql/admin_feeds.go`.
- **Users:** a reader's account facts and counts (never their reading: `TestUserPageHoldsNoReading`), resending links, logging out everywhere, the newsletter feature, deleting. `internal/admin/users.go`, `user_actions.go`, `internal/psql/admin_users.go`.
- **Waitlist and invites:** see "Waitlist".
- **Seed list and Discover's catalog:** pasted lists parsed by `internal/seed`, each entry's lookup, and picking feeds a page of sites at a time. `internal/admin/seed.go`, `seed_add.go`, `catalog.go`, `pick.go`.
- **Queues:** failures grouped by normalized error, retried or deleted by group. `internal/admin/queues.go`.
- **Email:** the outbox (never bodies, which can carry one-time links), usage against the provider's limits, retry and cancel. `internal/admin/email.go`.
- **Web performance, Service health, Endpoints:** the real-user metrics, availability with Render's instance figures, and request metrics by route, drawn as server-side SVG charts (`internal/admin/chart`). `internal/admin/webperf.go`, `service.go`, `endpoints.go`.
- **Audit log:** `internal/admin/audit.go`.

**Start at:**
1. `cmd/admin/main.go` and `serve.go`.
2. `internal/admin/router.go`, `middleware.go` and `login.go`.

**Why:** "Admin" in decisions.md.

## Adding a feature

The usual path for a new page or action, following [conventions.md](conventions.md):

1. **Schema:** a new migration (`make db/migrations/new name=<name>`).
2. **Domain type:** in `internal/rss`, with a sentinel error in `errors.go` if handlers need to tell a case apart.
3. **Repository:** a method in `internal/psql` with a DB test.
4. **Interface:** the method on the store interface in `internal/server/server.go` (or a new interface, `Services` field, compile-time check and wiring in `cmd/www/application.go`), and a function field on the fake in `fakes_test.go`.
5. **Handler and route:** a method on `*Server`, registered in `router.go`.
6. **Template:** a page in `internal/ui/templates`, shared parts in `partials/`.
7. **Tests:** handler tests with fakes, DB tests for the repository.
