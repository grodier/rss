# Backlog

Work that has no GitHub issue yet, and the Performance watchlist.
What's planned, and in which order, is the [Roadmap 2 issue](https://github.com/grodier/rss/issues/770), which continues the full [Roadmap (#385)](https://github.com/grodier/rss/issues/385): their sub-issues are the filed work.
When an item here gets an issue, the planning work deletes it from this file and adds the issue to the Roadmap.
Items marked "needs planning" are too large or open-ended to hand to an agent as-is; plan them first and split them into issues.
How to keep this file up to date is under "Docs" in [conventions.md](conventions.md); decisions already made are in [decisions.md](decisions.md).

## Pre-alpha testing

What's needed, after deployment, before other people use the app on a public URL.
Running it locally for yourself needs none of this.

- [ ] **Review the privacy policy and terms** (`privacy.html`, `terms.html`, #269).
  They were drafted without legal review; they name Paper Round, run by George Rodier in the United States (last updated November 9, 2026).
  Before launch: name a business if one runs it; name a state for governing law (the terms only say "the United States"); check each section against what the app then does (processors, retention, the Settings features it mentions); have them reviewed; and bump "Last updated".

## Accounts

Deferred while planning account management (#270).
The decisions are under "Accounts" in decisions.md.

- [ ] **Logged-out-only routes in one middleware (needs the owner's call).**
  `loginHandler`, `signupHandler` and `waitlistJoinHandler` each send a logged-in reader home themselves, while `POST /login` and `POST /signup` don't.
  A middleware on those routes, like `requireAuthentication` the other way round, would do it in one place, but it changes behavior: the two POSTs would start redirecting a logged-in reader.
  Found by the second refactor review (#807–#810), which left it out of the behavior-neutral wave.
- [ ] **Passkeys.**
  Log in with Face ID, a fingerprint or a security key, with no password to make up at signup, and phishing-proof.
  Offered alongside the password form, since WebAuthn needs JavaScript.
  Needs a dependency (`go-webauthn/webauthn`) and a `passkeys` table (one user, many passkeys), and makes `users.hashed_password` nullable for passkey-only accounts.
  The best login upgrade once #254–#269 are in.
- [ ] **Sign in with Google or Apple (decide before production).**
  One-tap signup, but a third party learns who uses the app, linking accounts that share an email must only happen with confirmed addresses, and Apple charges a developer fee.
  If it's planned, revisit whether credentials move to their own table (the password hash stays on `users` for now).
- [ ] **Devices list.**
  Settings lists each logged-in device ("Firefox on macOS · active 3 days ago") with its own Log out, from `user_sessions` plus a device label taken from the User-Agent at login.
  No IP addresses or locations, which aren't kept outside the logs.
  Settings → Account only has "Log them out" for other devices so far.
- [ ] **Email typo suggestions.**
  "Did you mean gmail.com?" under the signup email field, for near-misses of common domains.
  Until then, the confirmation notice shows the address you typed.
- [ ] **Rehash passwords when the Argon2 parameters change.**
  On a successful login, hash the password again if its stored parameters are older than `password`'s current ones.
  Only matters once the parameters change.
- [ ] **Have I Been Pwned check.**
  Reject passwords found in breaches, with the k-anonymity range API (only the first 5 characters of the password's SHA-1 leave the server), on top of the common-password list (#256).
  A third-party call per new password; allow the password if the API is down.
- [ ] **Bounces and complaints.**
  Record hard bounces and spam complaints from the email provider's webhooks in a suppression table we own, skip those addresses in the outbox, and tell the user in the app that we couldn't deliver to their address.
  Needed before the move to SES.
- [ ] **Move email to Amazon SES.**
  When Resend's free tier (100 emails a day, 3,000 a month) gets tight or costs more than SES.
  Sending is SMTP (#259), so the app only changes configuration.
  The rest: request SES production access (it asks how bounces and complaints are handled; see above), verify the domain with DKIM, set a custom MAIL FROM domain, move DMARC on `_dmarc.paperround.app` from `p=none` to `quarantine` once its reports are clean, and check the result with mail-tester.com.
- [ ] **Support address on the new domain.**
  The support address stays `rss-support@georgerodier.com` after #389; moving it needs Email Routing on the new domain's zone.
- [ ] **Full data export.**
  A JSON file with your account, subscriptions, reading history and saved articles (#299), next to the OPML export.

## Plans and billing

- [ ] **Paid plans and billing (needs planning before launch).**
  What's free and what's paid, a payment provider (e.g. Stripe), what happens when a subscription lapses, and receipts and refunds.
  Limits that already exist (20 timelines, 1,000 feeds an import, how often feeds are fetched) may become plan limits, so plan this before features depend on them.
  Selling inside an iOS app means Apple's in-app purchase and its 15–30% cut, under rules that have been changing (linking out to pay on the web): one common pattern is to sell on the web and let the app only log in.
  Decide that with the native shell (under Mobile), and before pricing, since it changes the margins.
  The privacy policy and terms need updating for payments and the processor.

## Deployment

- [ ] **Upgrade `render-oss/render` once its digest fix ships.**
  Provider v1.9.1 can't update a service pinned by digest, which deploys always leave `rss` and `rss-backup` (since #386) on: it sends `ghcr.io/grodier/rss:<hex>` and Render refuses with "unable to fetch image with provided input" ([render-oss/terraform-provider-render#106](https://github.com/render-oss/terraform-provider-render/issues/106), fix in PR #109).
  The #254 apply hit it.
  When a release includes #109 (Dependabot opens the upgrade PR; check its changelog), upgrade, check that a plan changing the service applies without the workaround, and remove "Changing the web service or the backup job" from `infra/README.md`.
- [ ] **Drop the R2 lifecycle rules' `ignore_changes` once the Cloudflare provider is fixed.**
  Provider 5.28 reads back an empty condition for the transition a rule doesn't use, which no valid config can match ([cloudflare/terraform-provider-cloudflare#7338](https://github.com/cloudflare/terraform-provider-cloudflare/issues/7338), closed without a fix), so #387 ignores those transitions in `infra/backup.tf`.
  When a provider upgrade's changelog mentions `r2_bucket_lifecycle`, remove the `ignore_changes` and check that the plan is still clean.
- [ ] **PR preview environments.**
  Render preview environments need the Professional workspace (about $19 per user a month plus compute).
  Only from same-repo branches: never `pull_request_target` with fork code, since this repository is public.
- [ ] **Separate Postgres roles.**
  Give migrations their own role that owns the schema, and `www` and `admin` roles that can only read and write data.
  What's left of "Leaving pre-alpha" once #561 ends production resets.

## Security

- [ ] **Per-email login lockout.** #183 lets anyone keep a known email locked out of login for 15 minutes at a time by failing logins for it.
  That's accepted while users are a handful of known people, and from #265 a locked-out owner can still get in by resetting their password.
  Revisit before signup is open to strangers (e.g. key the limit on IP and email together, or slow down with backoff instead of refusing).
- [ ] **Bot protection on signup.**
  Before signup opens beyond invites, add a challenge (e.g. Cloudflare Turnstile, which needs a script and a CSP change) or another bot check.
  The waitlist form (#566) starts with a honeypot field and a per-IP limit; add the challenge there too if bots get through.
- [ ] **Rate limiter approach.**
  Evaluate whether the in-memory rate limiter (`internal/ratelimit`) is right long term.
  It resets on restart and isn't shared across instances.
  Before running more than one instance, or if limits need to survive restarts, compare options (e.g. Postgres-backed counters, a reverse-proxy/edge limit, Redis) and decide.
  No decision yet.

## Admin

The admin's later work, after the Admin Roadmap's waves (#560): most of it before signup opens to strangers.
Each gets an issue once wave 4 is under way, since using the admin will change the details.
The decisions are under "Admin" and "Observability" in decisions.md.

- [ ] **Suspend accounts and block addresses.**
  `users.disabled_at`, checked in `authenticate` (a suspended reader is logged out and can't log in), and refusing waitlist joins and signups from an address or domain.
- [ ] **Runtime settings.**
  A settings table the admin edits: signup open or closed, and debug mode's accounts, replacing `RSS_DEBUG_EMAILS` (no flag-or-setting fallback).
- [ ] **Pause a background runner from the admin** (after runtime settings): a setting each runner checks before claiming, so a bad deploy or a misbehaving host can be stopped without a redeploy.
- [ ] **An announcement banner for readers** (after runtime settings), set from the admin; a reader-facing change, so it has a design checkpoint.
- [ ] **Shared timelines:** list them with what each costs to serve (the shared feed's query is on the watchlist), and revoke a link for abuse.
- [ ] **Articles:** find one by ID or URL, re-enrich it, remove it for a takedown, and block a URL or host from ingestion.
- [ ] **Feed fixes:** change a feed's URL by hand (until permanent redirects are followed, under "Feed ingestion"), merge duplicates, pause a feed, delete one (showing its subscriber count), and a per-host view of feeds and failures.
- [ ] **Feed triage, optional:** more on a feed's admin page than its current state (#581 shows the last error, failures in a row and the fetch times), to consider if that isn't enough to decide a fix.
  Three parts, each useful alone:
  - the "Fetch history" under "Feed ingestion", shown as a timeline on the feed's admin page;
  - the reader's live feed inspector on the admin's feed page (the fetch, its status, headers and redirects, and what was parsed, saving nothing), which means moving it out of `internal/server` into a package both sites use;
  - failing feeds grouped by their error at the top of the Failing filter ("12 feeds: no such host"), like #582's groups for the other queues.
- [ ] **A model's suggestions for Discover's catalog** (from #649; after #712, once the owner has picked 200–300 feeds by hand).
  A button on the picking page sends a batch of sites (name, description, each candidate feed's title, categories from #713 and recent headlines; public data only) to a model, which answers per feed whether to pick it and under which section, with a probability; the page pre-fills them, and only an admin's Save puts a feed in the catalog.
  Choose the model with a bake-off on the owner's hand picks as the labeled set: Claude Haiku 5.5 with structured outputs limited to the site's feed IDs and the section IDs (about $0.10 and $0.50 per million input and output tokens, roughly $0.20 per 1,000 sites), against Jev, TypeSafe's decision model, which returns a probability per answer trained to be calibrated (about $0.04 per million input tokens, output free, through OpenRouter's alpha Decisions endpoint), with a larger model as the ceiling; then set the threshold below which a suggestion isn't pre-filled from the same data.
  Store each suggestion with its model, prompt version and probability, never overwrite an admin's choice, and audit runs (who, how many sites, tokens); calls go from the admin to one fixed API host, so `internal/fetch` (for user-influenced URLs) doesn't apply, and the key is an admin service secret like `-render-api-key`.
  Headlines are untrusted and can try to steer the model: constrained answers and the admin's review are the defense.
  Its watchlist entry, the calls' cost and rate per run, comes with the issue.
- [ ] **A sections page:** add, rename, reorder and delete Discover's sections from the admin, and merge one into another (move its feeds, then delete it); the decisions under "First run and discovery" already make renames free and refuse deleting a section with feeds, and waitlist and account answers ignore a dropped section's ID.
- [ ] **Several feeds of one site in one seed upload, and OPML files whose folders are sections** (from #649): curated lists often come as OPML with several feeds per site, but the lookup queue holds one row per site key, so #711 takes one line per site; this needs lookups (or the importer) to take several addresses of one site.
- [ ] **Delete or edit seed list entries** (from #649), if wanted: a seeded site is an ordinary site once found, so removing its entry only stops retries.
- [ ] **Database page:** table sizes, connections, `pg_stat_statements` if Render allows it, and EXPLAINs of the reading queries `tools/loadseed` measures.
- [ ] **Cleanup jobs, with a dry run first:** expired sessions and tokens, and accounts never confirmed and unused for 30 days after signup (only if they pile up).
- [ ] **Performance watchlist board:** each watchlist entry's signal, read live.
- [ ] **JavaScript errors through the real-user beacon**, counted per route and shown on its page.
- [ ] **Waitlist reminders:** remind people invited a week ago who haven't signed up, and extend an invite's expiry.
- [ ] **Admin login alerts and email previews:** an email on every new admin login, and every email template rendered with sample data.
- [ ] **Support extras:** change a reader's email on request (with the security email to the old address), and export a reader's data for them.
- [ ] **Passkeys for admins**, as an upgrade to TOTP (needs `go-webauthn`, like readers' passkeys under "Accounts").
- [ ] **Check Cloudflare Access's token in the admin** (after #573): middleware that verifies the `Cf-Access-Jwt-Assertion` header against the team's public keys (team `bold-frog-19d2`, in 1Password) and refuses requests without a valid one, as Cloudflare recommends, so a request that somehow skipped Access never reaches the login.
  Defense in depth: with the `onrender.com` subdomain disabled there's no known way around Access, and the admin's login is the real gate.

## Observability

- [ ] **Alerts.** Email the owner when p95 latency, the error rate or a queue's backlog passes a threshold; UptimeRobot already covers downtime.
- [ ] **Backup status.** The last R2 dump's time and size on the admin, which needs read access to the bucket from the admin service.
- [ ] **Real-user data quality.** Drop beacons from headless browsers and crawlers that run scripts (their User-Agents name `HeadlessChrome` or a bot), which count as Chrome today; the admin's web performance page (#578) keeps showing referrer hosts as text, never links, since anyone can post one.
- [ ] **A readout on the admin's charts.** Hovering or tapping a line chart shows the values at that time, as progressive JavaScript over the server's SVG; it would help most on the web performance page (#578), whose charts have no gridline per point.
- [ ] **CLS charts read flat.** A line chart's scale reaches its highest threshold, so CLS (poor at 0.25) around 0.04 draws nearly flat on the web performance page (#578); the scale could stop at the good threshold while the values stay under it.
- [ ] **A lab check in CI.** A Lighthouse run on a few pages, next to the real-user numbers, if regressions slip through before real users see them.

## Feed discovery

- [ ] **Decode site pages before reading them.**
  Lookups (`discovery`'s `discover.go`), site icons (`siteicon`) and the site inspector pass `ParsePage` the raw body, so a home page in a legacy encoding gives a garbled title and description, and invalid UTF-8, which Postgres refuses when the site is saved.
  #909 decodes pages for enrichment with `discovery.DecodePage`; these callers would do the same, each with a test of a Latin-1 page.
- [ ] **`appLinkMessage` to `lookups.go`.**
  It's defined in `internal/server/discover.go` but only `lookups.go` uses it; move it in the next PR that touches either.
  Found by the second refactor review (#807–#810).
- [ ] **Live updates for feed refreshes.**
  Update a feed page in place once the background refresh it requested (#137) finishes: the request is pending while `feeds.refresh_requested_at` is set.
  The lookup page's polling (#515) is the pattern, but polling the feed page itself would run `feedHandler`'s upkeep (queuing a refresh of a stale feed) on every poll, so this likely needs a small status endpoint: server work, deferred from #507.
  Progressive enhancement: pages keep working without JavaScript.
- [ ] **Logged-out access.**
  Let logged-out visitors search and view site and feed pages, to help people find the app.
  Keep lookups login-only.
  Discover (#633) and its section pages (#634) are the natural pages to open first.
- [ ] **Bring your web: the sites of people you follow elsewhere, and your bookmarks (needs planning).**
  From #450's prototypes: a Bluesky handle's follows through the public API (many handles are the person's own domain, so discovery can go straight to their site; Mastodon profiles carry website links too), and a browser bookmarks file, whose sites are looked up and offered ticked, like an import.
  Deferred because they help most once readers arrive from outside the owner's circle; both are lookups at scale (one per account followed or site bookmarked), and a bookmarks file is private, so it must be read and discarded.
- [ ] **Name → website suggestions.**
  For free-text queries ("the verge"), suggest likely websites ("Try theverge.com?") the user can click to look up.
  Don't fetch them automatically.
- [ ] **Fediverse handles through WebFinger.**
  #853 turns `@name@host` into `https://host/@name`, Mastodon's profile address, which other fediverse software doesn't always use; WebFinger (`/.well-known/webfinger?resource=acct:name@host`) gives the profile's real address.
  When readers' lookups of handles fail on servers that aren't Mastodon.
- [ ] **Fediverse software on any host: Lemmy, PeerTube, Forgejo and Gitea.**
  Their sites are paths on hosts of their own (a Lemmy community is `/c/name`, with its feed at `/feeds/c/name.xml`, checked on lemmy.world while planning #860; PeerTube has `/a/` and `/c/`; Forgejo and Gitea have GitHub's shape), so they'd key as one site per server.
  A path rule on every host would misfire (`/c/` is common on ordinary sites), so this needs a way to recognize the software first, such as NodeInfo (`/.well-known/nodeinfo`), and a key that can depend on it, which `SiteKey` (computed from the address alone) can't.
- [ ] **GitLab projects.**
  Subgroups make a project's path any depth (`gitlab.com/group/sub/project`), and its pages put `/-/` before their own paths; feeds include `/-/tags?format=atom` (checked while planning #860).
- [ ] **More Medium addresses: tags, `/p/<id>` links and `<name>.medium.com`.**
  Medium publishes tag feeds (`medium.com/feed/tag/<tag>`, 200 while planning #860), which could be Medium's own sites; `/p/<id>` short links redirect to a post (but answered servers 403 while planning); and an author can also be at `<name>.medium.com` (whose `/feed` answered 200), a separate site from `medium.com/@name` today.
  Check whether the two are always the same before keying one as the other.
- [ ] **Substack profiles.**
  `substack.com/@name` keys by the generic `@name` rule but lists no feed; the person's writing is on their publications (`<pub>.substack.com`, an ordinary site), which the profile page names.
  A rule like #852's could look up the publication instead.
- [ ] **Vimeo's channels and videos, and DEV's tags.**
  #856 covers Vimeo users and DEV authors only: `vimeo.com/channels/<name>` has its own feed (`/channels/<name>/videos/rss`), a video (`vimeo.com/<digits>`) could resolve to its user through Vimeo's oEmbed as #852 does for YouTube, and DEV publishes tag feeds (`/feed/tag/<tag>`).
- [ ] **Reddit from servers.**
  While planning #860, from a cloud server, `www.reddit.com/r/golang/.rss` answered 404 and `old.reddit.com/r/golang/.rss` redirected to a login page; Reddit's HTML page answered with a bot page.
  If production confirms it (failed fetches of Reddit feeds on the admin's feeds pages), either follow subreddits through Reddit's API (an OAuth app, with its terms and rate limits) or say so, as #854 does for platforms without feeds.
  Once fetching works: Reddit's items wrap every post in "submitted by /u/x [link] [comments]", which could become the linked article and a Comments link in the row's foot, and a subreddit's icon is in its `about.json`.
- [ ] **Icons for sites whose page refuses servers.**
  The icon worker (`siteicon.pictures`) reads the page's `og:image` and the feeds the page declares, so a site whose page answers 403 (Medium authors and publications, Letterboxd, from servers) gets no picture even when its feed has an `<image>`; fall back to the stored feeds' images.
  From #860.
- [ ] **"Also on": a person's other sites.**
  A site's home page often links its owner's other profiles with `rel="me"` (their YouTube channel, Mastodon account, newsletter), which a site page could offer to follow; Mastodon profiles verify such links.
  Worth it once readers follow people across platforms.
- [ ] **Add a feed by its address on a site's page.**
  A field by "Missing a feed?" on the site page, for a feed the site's home page doesn't link to, offered whatever the last lookup's age; today the reader pastes its address into Discover, whose Look up adds it to the site.
  Needs a design checkpoint; worth it if readers don't find Discover's route.
- [ ] **`<a href>` heuristics.**
  When a page has no `<link rel="alternate">`, look for links whose URL or text mentions RSS/Atom/feed before probing common paths.

## Feed ingestion

Each with when it pays off:

- [ ] **Fetch quiet feeds less often.**
  #456 fetches busy feeds sooner from their posting rate but keeps every other feed hourly; the same rate could stretch quiet ones up to a day (about four fetches per expected article, as for busy feeds).
  Worth it at a few thousand feeds, or when most fetches are 304s or find no new articles; the cost is that a quiet blog's rare post arrives hours later.
- [ ] **Permanent redirects (301/308).**
  Update `feeds.url`.
  Needs `fetch` to report the redirect chain, and a decision for the unique-URL collision when two feeds end up at the same URL (merge, or keep the old one).
  Redirects are already followed, so this can wait until moved feeds are a visible problem.
- [ ] **Give up on long-dead feeds.**
  E.g. stop after 30 days of consecutive failures and say so on the feed page.
  When dead feeds are a noticeable share of fetches.
- [ ] **Per-host politeness.**
  At most N concurrent fetches per host.
  When one host has many feeds (category feeds, platform hosts like Substack or Medium), or an import sends many to one host (a YouTube subscriptions import, #858).
- [ ] **Separate worker process or `-once` mode.**
  Run the background workers in their own process when fetching measurably slows web requests or should scale separately from web instances.
  On Render, that's the same image as a background worker service with the web service's workers set to 0 (`RSS_LOOKUP_WORKERS=0`, `RSS_REFRESH_WORKERS=0`), for about $7 more a month; a `cmd/worker` or `-role` flag is the alternative.
  On a scale-to-zero host, add a `-once` command that drains the due feeds, run by the platform's cron, rather than an HTTP endpoint.
- [ ] **WebSub (push).**
  Subscribe to hubs that feeds advertise for near-instant updates.
  Only when freshness matters more than it does now; needs a public callback URL.
- [ ] **Article retention (needs planning before launch).**
  Whether to delete old articles, and when.
  Read state doesn't drive it (the timeline isn't an inbox), so a time- or count-based rule works (e.g. keep 6 months, or the newest N per feed), with `reads` rows deleted along with their articles (`ON DELETE CASCADE`).
  Before launch, weigh deleting against keeping: storage and backup cost and the "Articles grow without bound" watchlist entry on one side; the value of a long article archive (search, history, business uses of the data) and its copyright and privacy implications on the other.
  Saved articles (#299) must survive whatever rule is chosen: deleting an article cascades to its `saves` rows.
  For scale: #388's seed takes about 1 KB per article on disk with `content` empty, so real full-text articles take several times that.
- [ ] **Image `media:content` in Atom and in `media:group`.**
  `itemImage` reads thumbnails at the top level and in a `media:group` (#334), but an image `media:content` only at an RSS item's top level, through gofeed's RSS translator (its Atom translator reads none).
  Reading them in both formats, grouped or not, would cover Media RSS feeds that declare no thumbnail.
  When such a feed turns up.
- [ ] **Fetch history.**
  Keep the last 20 or so fetch attempts per feed: time, status, duration, bytes, items, new and updated counts, and the error, but no bodies.
  Show them on the feed's admin page (see "Feed triage" under Admin), and perhaps in the reader's debug panel.
  It reverses debug mode's "Nothing new is stored" (#327–#330, "Debug mode" in decisions.md), which inspects live, and adds a write per fetch for the watchlist.
  Add this only if a problem comes and goes, so that a live fetch can't show it.
  Cap it per feed, since it's a table that grows with every fetch.

## Subscriptions

- [ ] **One-tap newsletter sign-up** (deferred while planning newsletters, #827–#838).
  On a site page whose newsletter was found (#836), a Sign up button that submits the reader's address to the platform's form for them (Substack, Buttondown, Ghost and Mailchimp take a plain POST), instead of copying the address and signing up on the publisher's page.
  Buttondown already skips double opt-in for known reader domains, so it would be instant there.
  Fragile: CAPTCHAs, platforms' terms and forms that change; plan it once copy-and-link has been used.
- [ ] **Learn which newsletters exist from received mail.**
  Many readers receiving one `List-Id` shows a newsletter exists even when its site has no sign-up form #836 recognizes.
  It's cross-user use ("Cross-user use (later)" under "Filtering and timelines" in decisions.md): aggregates above a minimum count only, never a private list (a school, an employer, a bank), and after a privacy policy update.
- [ ] **Email chrome that still reads as content** (#831's fixtures).
  Platform action rows (Substack's Like, Comment, Restack), sponsor blocks with no label of their own, and share buttons before the footer come through as ordinary links and paragraphs; the email pass has no general rule for them that wouldn't catch real links.
  Footer detection reads English words only, and an icon is known only by its width and height attributes, so a retina icon sized by CSS shows as a picture.
- [ ] **Pictures beside their text in newsletters** (rejected for now at #831's design checkpoint, option B).
  A thumbnail beside its blurb (link cards, sponsors, event teasers) is flattened into picture, then text; a side-by-side figure would keep the pairing, if testers' newsletters lean on it.
- [ ] **Merge two newsletter senders into one feed.**
  A newsletter that moves platform, or sends from two addresses, becomes a second feed (#886 keys by `List-Id`, else From); "Merge into…" on its feed page would move its articles and send its sender to the other feed.
  So does a hand-forward of a newsletter keyed by its `List-Id` (Substack's, say): the forwarded block gives only the sender's address, so it's keyed by that address (#886).
- [ ] **Newsletters on the Edit subscription page** (found building #832).
  It still says "From Newsletters" (the internal site's title) and shows the feed's `newsletter:<id>` URL, with no envelope, and its avatar takes the internal site's tint; it could say who sends it, as the feed page and the unfollow confirmation (#835) do.
- [ ] **Home's end line counts the newsletters' internal site** (found building #832).
  "That's everything from your 4 sites" counts the internal site once when the reader has newsletters (`SubscriptionRepository.Following`); it could leave it out, or say "4 sites and 3 newsletters", which is a wording decision.
- [ ] **More than one newsletter address per reader.**
  Extra named addresses or plus-addressing (`george.k7x2m9+news@…`), so a leak stays with one newsletter, as Feedbin offers; #827 gives one address that can be replaced.
  Many sign-up forms refuse `+`, so named addresses would come first.
- [ ] **Ask newsletter platforms to recognize our address domain** (once newsletters are past testing).
  Buttondown skips double opt-in for readers' domains (`feedb.in`, `feedly.email`, Readwise's, Matter's…) and asks to be told about missing ones; others may follow.
- [ ] **Re-look up Discover's catalog sites for their newsletters.**
  #836 records a site's newsletter when the site is next looked up, which only happens when someone asks; queueing a re-lookup of the catalog's sites at the seed list's priority would fill them in.
- [ ] **Newsletters in Discover's catalog.**
  Sites with a newsletter #836 found could be listed in Discover's sections as newsletters, with the same copy-and-sign-up row.
- [ ] **Unfollowing also takes the feed out of the reader's custom timelines, without saying so** (found in #752).
  `timeline_feeds` cascades from the subscription, so a timeline that names the feed loses it; the confirmation before unfollowing (#752) asks only about a name or tags, and a feed in a timeline but with neither unfollows at once.
  Decide whether being in a timeline counts as something lost (one more condition in `losesOnUnfollow`, and a line on the confirmation), and whether following again should put it back.
- [ ] **A Follow that fails after Discover's results were swapped out says nothing** (found in #775's review).
  On anything but a `204`, `save-star.ts` calls `form.submit()`, which does nothing on a form no longer in the page; live search (`live-search.ts`) and recent searches (`recent-searches.ts`) replace Discover's results, Follow forms included, as the reader types or focuses the box.
  So a Follow pressed after the session ended, followed by more typing before the redirect returns, neither follows nor shows Login.
  Fix: when `form.isConnected` is false, reload the page (or put the form back in the page to submit it).

## Reading

- [ ] **Reads that can't be lost with an article (needs planning).**
  A read is stored on one article row but counts for every copy with its canonical URL (`markedArticleIDs`), so deleting an article has to carry its read over to a copy by hand, as `ClippingRepository.Remove` does (#910), the one delete today.
  Keying reads on the canonical URL, or on a URL identity table, would make any future delete (pruning, an admin delete) safe without that step; saves and stars have the same shape.
  Found by #910's review.
- [ ] **One text helper in `internal/sanitize`.**
  `textOf` (`social.go`) and `textContent` (`sanitize.go`) both return the text under a node; keep one in `sanitize.go`.
  They differ only on a bare text node, which `textOf` returns and `textContent` doesn't, so check the post cards' callers before merging them.
  Found by the second refactor review (#807–#810); small enough to fold into the next PR that touches `sanitize`.
- [ ] **A Paper Round blog, followed by new accounts by default.**
  From #450: its welcome post replaces the pinned Getting started guide (#641), and occasional round-ups ("Five sites worth following this week") bring discovery into the timeline in the app's own medium.
  Needs someone to write it regularly, and a host outside the app's own site key, since discovery refuses links to the app (#471).
- [ ] **Give up a job whose outcome can't be recorded.**
  When `enrich.Runner.process` panics, or recording the outcome fails, nothing is recorded and the lease hands the job out again every 2 minutes, with no `MaxAttempts` limit, so a page that always fails that way is fetched forever.
  #909 removed the two causes found (undecoded pages Postgres refused, and a panic in extraction, which `Extract` now recovers from), but any other would loop.
  `ClaimNext` could delete a job already claimed `MaxAttempts` + 2 times, and log it; the other queues' runners (lookups, imports, site icons) should be checked for the same gap.
- [ ] **Enrich older articles (low priority).** #306 only enriches a feed's 20 newest articles on its first save, then new arrivals.
  A second, lowest-priority queue could work back through older articles that are missing an image, title or excerpt, when nothing else is waiting.
  Worth it once something reads the old archive: searching all articles, related articles, or saved articles from far back that look bare.
- [ ] **Authors from the article's web page.**
  Feeds that name no author could get one from enrichment (`article:author`, `<meta name="author">`, JSON-LD), stored apart from the feed's authors like the other page values.
  Only worth it if many articles turn out to name none ("Measure what articles carry", below).
- [ ] **Newer articles above an older page.**
  Back to a timeline (or a feed, a site, Saved) that's loaded again renders only the opened article's page, under "Back to newest", so the reader can't scroll up to where they came from.
  A "Newer articles" link at the top of an older page (its own cursor, toward the newest) that infinite scroll loads and inserts above, with scroll anchoring keeping the rows in view still, would make it one list again; without JavaScript it's a link to the newer page.
  Changes how older pages look, so it needs a design checkpoint (the link's words and place, and whether "Back to newest" stays beside it).
- [ ] **Restore pages from the back/forward cache in Safari and Firefox.**
  They never restore a `no-store` page, so on an iPhone every Back to a timeline loads it again with only one page of rows; restoring it would keep every page infinite scroll added and the exact scroll.
  Needs navigations sent `private, no-cache` instead of `no-store`, with `Clear-Site-Data` on logout so a shared device keeps no logged-in pages; "Back to a timeline is restored from the back/forward cache" under "Reading" in decisions.md has this waiting on how often Chrome restores (the admin's Back and Forward figures).
  Rejected for now: rebuilding the page ourselves (saving the pages loaded and the scroll in `sessionStorage`, fetching them all again on load), close to the navigation of our own that "Not a single-page app" in decisions.md rejects.
- [ ] **Load full article (on demand).**
  A "Load full article" button on the article page when the feed only sends a summary: a POST that fetches the page once, extracts the text readability-style (a dependency, as #909 adds), sanitizes it like feed HTML and keeps it on the article for every reader.
  Never automatic: it costs storage, extraction fails on paywalls and cookie walls, and storing publishers' full text is a copyright question for a public product.
  Needs a failure story ("Couldn't load the article; read it on {site}").
  Extracted text would need more clean-up than feed HTML: Defuddle, which obsidian-clipper uses, also standardizes footnotes, code blocks and math from many sites' markup and removes newsletter prompts (#718); #719–#721's steps in `sanitize` apply to it as to feeds.
  Clippings extract their text when clipped (#909), with `codeberg.org/readeck/go-readability/v2`; this would reuse that extractor (`enrich.Extract`) for feeds' articles, still only on demand.
- [ ] **Show a newsletter's original design.**
  #831 reads newsletters in Paper's typography only; a "Show original" view would put the email's own HTML in a sandboxed frame with its own CSP, for the few newsletters flattening breaks.
  It ignores the reader's theme, so only if testers ask for it.
- [ ] **Unwrap newsletters' tracked links.**
  Newsletter platforms (Mailchimp, Substack, beehiiv…) wrap every link in a click-tracking redirect; rewriting the known ones to their destination would stop senders seeing each click.
  The list of redirectors needs upkeep, and a wrong rewrite breaks a link.
- [ ] **Images embedded in newsletter emails.**
  #829 drops attachments, so an image referenced as `cid:` disappears; storing them needs somewhere for files (R2) and serving them from our domain.
  Only if newsletters with missing images turn up.
- [ ] **Footnotes in place.**
  Tapping a footnote number shows the note beside it, with the article's footnotes section still there to jump to, as obsidian-clipper's reader does (`initializeFootnotes`, #718); without JavaScript the in-page links #719 makes keep working.
  Needs the common formats recognized (Kramdown and Goldmark's `fn:N`, WordPress, Substack; Defuddle's `elements/footnotes.ts` covers about a dozen), and a quieter footnotes section, smaller under a rule, whose class the sanitizer drops today.
  A design checkpoint (a popover, or the note opening inline under the paragraph), after #719.
- [ ] **Tap an image to enlarge it.**
  Screenshots and diagrams are hard to read at the column's width on a phone; obsidian-clipper's reader opens an article's images, other than those already in a link, full screen with their caption and previous and next (#718).
  Here it would be a `<dialog>` the script adds over `.article-body img`, needing a design checkpoint; without JavaScript nothing changes.
- [ ] **Syntax highlighting in code blocks.**
  The sanitizer already names a block's language in `data-lang` on its `<pre>` (#722), from a fixed list, which a highlighter would map to its own names.
  obsidian-clipper highlights in the browser with highlight.js, a runtime library we'd have to justify (`npmDevDeps` and the runtime-dependency check in `internal/lint`); on the server (`alecthomas/chroma`) it adds to the cost of sanitizing on every view (see the watchlist).
  Worth it only if code-heavy feeds turn out to be common.
- [ ] **Contents: a setting to hide it.**
  #723's contents list sits beside the column on wide screens and takes some attention from the text; if readers want it gone, a Settings → Reading choice ("Contents beside articles: Show / Hide"), stored and rendered by the server like the theme and the layout, is preferred over a button on the list itself, which would need storage and its own design.
  Wait until the list has been read with for a while; zen mode (below) may make it unnecessary.
- [ ] **Contents on narrower screens.**
  #723 shows the contents list only from 80rem (1280 px), where the shell has room beside the column; phones, tablets and narrower windows get none.
  If it's missed there, a closed `Contents` disclosure above the text was the option weighed at #723's checkpoint.
- [ ] **Zen mode for reading.**
  A way to read an article with nothing but the text: no nav rail and no contents list beside it, for long reads.
  Needs a design checkpoint: how it's turned on and off (a button on the article page, a setting, or both), and whether it's remembered.
- [ ] **Dates for undated articles from their pages.**
  Enrichment could read a page's `article:published_time` and fill an undated article's `published_at`, so rows and feed pages show a date; its timeline position wouldn't move (it's set once), and many pages have no date.
  Deferred from #438, which places undated articles without one.
- [ ] **AI-assisted titles and summaries.**
  For untitled items, or alongside enrichment: heuristics over headings, URL path, images and text, or a model.
  Deferred from #306; only worth it if many articles are untitled ("Measure what articles carry", below).
- [ ] **More copies of one image recognized as the same.**
  `imageKey` treats URLs differing in scheme, `www.`, query or a WordPress size suffix as one image, and an image server's copies by the original their path names (#778), so a lead image isn't repeated when the content shows it anywhere.
  Image servers that name the original in the query instead (Next.js's `/_next/image?url=…&w=…`, `wsrv.nl/?url=…`, `image_uri=`) are worse than missed: dropping the query gives every image on such a site one key, so a content image hides a card image that's a different picture (noted in #778); keying them by their `url=` or `image_uri=` parameter would fix both.
  Smaller misses, if real examples turn up: an original encoded twice (`https%253A%252F%252F…`) or with its `//` collapsed (`/https:/host/…`), which #778 leaves as is, and size prefixes like Engadget's `l-intro-1794602643.jpg` for `intro-1794602643.jpg` (noted in #748, whose position rule covered the case seen).
  The prefix was left out because it encodes one site's naming, and a wrong match quietly hides a lead image that's a different picture, where a missed one only shows a duplicate.
- [ ] **Generic `og:image` detection.**
  Some sites use one fallback `og:image` (their logo) for every page, so enrichment (#306) would give every card the same picture.
  If that shows up, ignore a page image that a feed's recent articles share.
- [ ] **Measure what articles carry (run on production).**
  Production has real readers' articles now: run these once, record the numbers here, and use them to file or delete the items that wait on them (authors and titles above; the player, music embeds and social posts below).
  Untitled and authorless articles:
  ```sql
  SELECT count(*) FILTER (WHERE title = '') * 100.0 / count(*) AS untitled,
         count(*) FILTER (WHERE authors = '{}') * 100.0 / count(*) AS no_author
  FROM articles;
  ```
  Embedded iframes by host:
  ```sql
  SELECT substring(m[1] from '^(?:https?:)?//([^/?#]+)') AS host, count(DISTINCT id)
  FROM articles, regexp_matches(content || summary, '<iframe[^>]*\ssrc=["'']([^"'']+)', 'gi') AS m
  GROUP BY host ORDER BY 2 DESC;
  ```
  Embedded social posts (their markup arrives as a blockquote with a class):
  ```sql
  SELECT count(*) FILTER (WHERE content || summary ~* 'class="twitter-tweet') AS x,
         count(*) FILTER (WHERE content || summary ~* 'bluesky-embed') AS bluesky,
         count(*) FILTER (WHERE content || summary ~* 'mastodon-embed') AS mastodon,
         count(*) FILTER (WHERE content || summary ~* 'instagram-media') AS instagram
  FROM articles;
  ```
  Audio and video items:
  ```sql
  SELECT split_part(media_type, '/', 1) AS kind, count(*), count(DISTINCT feed_id) AS feeds
  FROM articles WHERE media_type <> '' GROUP BY 1;
  ```
  Use the embed and media numbers to order the next three items.
- [ ] **Podcasts as a kind in My feeds** (from #862).
  #862's kinds come from the site key, which can't tell a podcast; a feed whose recent items mostly have audio enclosures (#297 keeps their type) could be marked at ingest, making Podcasts a choice on My feeds.
  With the player below, or once readers follow podcasts.
- [ ] **Podcast and video player.**
  Keep the enclosure's URL, type and length (#297 only keeps the type), show the browser's own `<audio>` / `<video>` player on the article page, and an "Audio" or "Video" label on the card.
  Media loads from the publisher, so the CSP needs `media-src https:`.
- [ ] **Music embeds.**
  Spotify, SoundCloud and Bandcamp players as click-to-play previews, like YouTube and Vimeo (#296).
- [ ] **Embedded social posts.**
  Mastodon's embeds, as the post card X's (#698) and Bluesky's (#699) have, without loading their scripts.
- [ ] **Hide a YouTube channel's Shorts and premieres.**
  A channel's feed lists its Shorts (their links are `/shorts/ID`) and scheduled premieres alongside its videos; a per-subscription choice could leave them out of the timeline.
  Needs a design checkpoint (where the choice lives) and a subscription setting; worth it when readers follow channels that post many Shorts.
- [ ] **Bluesky posts' pictures.**
  Bluesky's embed markup replaces pictures, videos and link cards with "[image or embed]".
  Its public API (`public.api.bsky.app`, `app.bsky.feed.getPosts`, no key needed) returns them, so a background runner like enrichment could fetch each embedded post once, through `internal/fetch`, and the card could show its picture.
  Deferred from #699.
- [ ] **Excerpts of articles that open with an embedded post.**
  The excerpt is plain text cut at ingest, so an article that opens with an X post shows the post's text and its "— Name (@handle) date" byline in its row (noticed in #698).
- [ ] **Saved's search as you type.**
  Discover's and My feeds' boxes update as the reader types; Saved's still searches only on Enter (the magnifier or a phone keyboard's Search key), so it's the one box that behaves differently, and its clear button reloads `/saved` when the page shows a query's results (#764).
  Live search's pattern would fit: fetch `/saved?q=…` once typing pauses and swap in the article list, as infinite scroll swaps in the next page, with the URL following the query.
  It searches article text, so each pause costs the watchlist's "Saved search scans with `ILIKE`" query; plan it with that entry's fix, and add a watchlist entry for reads per pause, as Discover's has.
- [ ] **Clip from a phone's share sheet.**
  Clippings (#907) has only the bookmarklet (#911) for adding from outside the app; a share target in the manifest (from #394) pointing at `/clip` would add Android's share sheet, but iOS web apps can't be share targets.
  An iOS app's share extension would need an authenticated way to add a link (a per-reader token, or the app's own session), planned with the app; Feedbin's needed its native app too.
- [ ] **Clip by email.**
  Sending a link to the reader's newsletter address could clip it, the one iOS route that works today; the owner chose the bookmarklet alone for now (#911).
  Needs telling a link sent to clip from a newsletter in `internal/newsletter`'s judgment.
- [ ] **A browser extension for Clippings.**
  It could send the page the reader is looking at, so pages behind a login or a paywall clip in full, which a server fetch can't (Feedbin's 2025 extension does this), and offer Follow on sites with feeds from any page.
  A new codebase to build, review and publish in three stores.
- [ ] **A clipping's byline, date and images.**
  #909 stores only a clipping's text; readability also finds its byline and date, which could fill `authors` and show in the dateline (its position stays the time clipped), and Feedbin keeps copies of a clipping's images so it survives the site changing them.
- [ ] **Show a clipping's extraction in debug mode.**
  The article page inspector shows what enrichment would store from a page's tags, but not what `enrich.Extract` would make of a clipping's page (found or not, and its text's length), and the article panel says a clipping's excerpt comes from its feed's summary or content, where it came from the page.
- [ ] **Clip from a feed's copy.**
  When a clipped link is a copy of a feed's article the reader doesn't follow, its feed content could stand in for extraction, which helps where the page is paywalled; #907 adds the copy and #909 extracts as for any clipping.
- [ ] **Public owned feeds.**
  A feed someone keeps by hand that others can follow, such as an author's feed of everything they've written across publications, or a reader's public picks.
  Owned feeds have a kind since #906, but "owned" still means private everywhere; this would need a separate visibility rule, a public page and Atom output like shared timelines', and a decision on who may claim a site's identity.
- [ ] **Image proxy (needs planning).**
  Serve article and card images from our domain so publishers and trackers don't see readers' IPs, browsers and read times.
  Newsletters' images (#831) would go through it too, so senders couldn't tell when a reader opened an email.
  Its own project because the proxy fetches stranger-chosen URLs (through `internal/fetch`), must only fetch URLs we signed (HMAC) so it isn't an open proxy, must never serve SVG or HTML from our origin, would decode untrusted images if it resized them (decompression bombs), and costs bandwidth, caching and possibly copyright questions.
  Site icons (#304, #305) are already served from our domain: they're small, one per site, and checked once a month.
  It would also know when a publisher's image fails, so it could fall back or drop it on the server, without the broken-image box readers without JavaScript still see; `image-fallback.ts` and `data-fallback-src` (#525) could then go.
  It would also cut the timeline's heaviest bytes: publishers' card images are usually full-size (1200×630 or larger), and could be resized and re-encoded (WebP or AVIF) for the card's width (noted while planning #540–#547).
- [ ] **Keyboard shortcuts.**
  E.g. `j`/`k` to move between rows, `o` or Enter to open, `v` to open the original, a key each for Star and Save, and `?` to list them; never while typing in a field or with a modifier held, and `j` on the last row loads the next page.
  Single-key shortcuts must be possible to turn off (WCAG 2.1.4: they collide with screen readers and speech input), so plan an off switch in Settings, a typed column on `users`.
  Deferred while planning #396 and #397; open questions are the letters for Star and Save (`s` meant star in older readers, but could read as Save).
- [ ] **Site names from `og:site_name`.**
  For articles on another site than their feed's, enrichment could store the page's `og:site_name` ("The New York Times") so "Read on" shows it instead of the domain (#341).
  Enrichment doesn't run for every article, so the domain stays the fallback.
  Deferred from #344.
- [ ] **"Discussion on Hacker News".**
  For aggregator items, a second link on the article page to the item's own page (the feed's `comments` link), next to "Read on {domain}".
  Deferred from #344.

## Filtering and timelines

Deferred while planning filters (#365).
The decisions are under "Filtering and timelines" in decisions.md.

- [ ] **Related articles (needs planning).**
  "More like this" on the article page, and smarter topic matching than keyword filters (#360).
  Two approaches to compare:
  - *Content similarity:* article embeddings, in Postgres with `pgvector` or in a separate vector store, which means a model call per article and its cost; or Postgres full-text search (`tsvector` similarity) as a cheap baseline first.
  - *Signals across users:* articles starred together ("people who starred this also starred…", within a similar category), and a feed's category from the tags readers give it.

  The second needs real usage first, and the conditions under "Cross-user use" in decisions.md: anonymous totals above a minimum count, and a privacy policy update.
- [ ] **Sharing (needs planning).**
  Four ways for readers to share what they read, beside today's shared timelines (#381): plan them together, so they make one sharing system, not several.
  Each also needs its cost to Home pages on the watchlist, and the privacy policy's wording.
  - **Shared timelines in Search.**
    An opt-in "List in search" per shared timeline (#381), and a Timelines section in search results.
    Plan moderation first: names and descriptions are the first user-written text strangers would see (spam, impersonation, reporting), and whether to show an owner name or profile.
  - **Your friends' picks.**
    Share the articles you star with people you choose, and follow friends' picks inside Paper Round, labelled with their name in your timeline.
    It's the in-reader stream of friends' shared items that people still miss from Google Reader, and a way for the app to spread: every shared link shows someone who isn't a user what Paper Round is.
    The pieces exist (stars, starred-only timelines, sharing as an Atom feed, #381), but sharing your picks takes six steps through the timeline form, and following them only works in another reader.
    Needs #471 first: a shared link looked up or imported in Paper Round becomes a feed every account can find.
    Thoughts so far, all to test in planning, none decided:
    - *Sharing:* a "Your picks" page with one Share action (a name, an optional description, the link through the share sheet, and the email confirmation inline), perhaps as a second tab on Saved rather than a new nav item.
      Any timeline stays shareable as now; picks is the obvious way in, not a second system.
    - *The landing page* lists the newest picks, with "Follow in Paper Round" first and the feed link for other readers second.
      It needs the session to know who's looking (the shared routes are outside the session group today), and it reverses #381's page without articles, whose reason (the feed is the better copy) doesn't hold for people without a feed reader.
    - *Following natively, not as a feed:* a follows table, read as one more source in `ListTimeline`'s merge and positioned by `starred_at`, so a pick appears when it's picked.
      It uses the real article rows, so read state, Save, Star and the article page just work, and an article already in one of your feeds gains "Picked by {name}" instead of a second row.
      Following the Atom feed as an ordinary feed looks wrong: the app fetches itself over the internet, articles are duplicated with excerpts only, and rows can't say who picked them.
    - *Reading:* a round avatar for people (sites stay squares, see "Design" in decisions.md), a People group in My feeds, and a "Picks from people I follow" condition on the timeline form.
    - *No counts either way:* the sharer never sees who follows.
      New link and Stop sharing delete the follows, so they still cut people off, and the follower is told the sharer stopped sharing rather than the row just disappearing.
    - *Later:* a one-line note on a pick ("why I liked this"), which is what made Google Reader's sharing personal.
    Open questions for planning: whether a shared link lets someone sign up while signup needs an invite (the growth case depends on it); where picks live (Saved or the nav); whether the sharer ever sees who follows; the privacy policy's new wording; and the cost each followed timeline adds to every Home page (a watchlist entry).
    Its counterpart is "Shared timelines in Search": this keeps links unlisted.
  - **Group timeline.**
    A shared timeline several people post to, for friends, a team or a family: each member adds articles and sees what the others add.
    It's different from "Your friends' picks": that is one person's stream that others follow, one-way and built from stars.
    This one belongs to the group, so anyone in it can contribute, and it could also be offered as an Atom feed like other shared timelines (#381).
    Nothing here is decided.
    Questions for planning: how people join (invite link, email, or an owner adding them); roles (owner and members, who can remove an item or a member); how an item is added (a "Share to…" action on an article, pasting a URL, or both), and whether it can carry a note; whether members see who added what; whether it's visible to people outside the group; and the privacy policy's wording.
    Add its cost to Home pages and any moderation needs to the Performance watchlist when it's planned.
  - **Lists readers make and share, to bring people in.**
    From #450: starter packs, reimagined as a reader's list of sites ("What I read on design") with a public page and "Follow all on Paper Round", which carries the list through the waitlist or signup so the newcomer's Home starts with it.
    For the traction stage, not first run: unlisted links first, since discoverable lists bring the spam and impersonation that keep shared timelines out of Search.
- [ ] **More posting-frequency conditions.**
  Beyond "at most N posts a week" (#359): posts a day, "posted in the last N days", "hasn't posted for N months".
  When someone asks.
- [ ] **Word filters from a full-text index.**
  Word filters (#360) check the text of every article in the reader's feeds: ~0.9 s at #388's scale, and a shared word timeline pays it on every poll of its feed.
  Store each article's words as a `tsvector` (`simple` dictionary, so no stemming: "run" doesn't match "running") with a GIN index, find candidates with it, and keep today's exact match (`wordsPattern`) as the final check, so results don't change.
  Measured on #388's seed: rare words ~0.9 s → ~50 ms; very common words (in a quarter of articles) only ~1.0 → 0.4 s, since every match still gets sorted; a 26 MB index (about 3% on top of `articles`, growing with it) that every new article updates.
  Today's text expression (`concat_ws`) can't be indexed because Postgres doesn't count it as immutable, so build the text with `||` (same result: the columns are never NULL).
  Words with punctuation (`c++`, `node.js`) are split differently by the index, so they skip it and use the exact match alone.
  If common words matter in practice, look at recent weeks first and widen only when a page isn't full.
  The same index could serve searching your articles (#647 plans it).
  Plan after #404, so it's measured against the new timeline query.
- [ ] **A timeline condition by kind** (from #862).
  "Only newsletters" or "only videos" as a timeline condition, using My feeds' kinds (#862), as Reeder's Video and Audio timelines do; the audio/video condition (#359) counts articles' enclosures, not the kind of feed.
  When someone asks.
- [ ] **Embedded videos for the audio/video condition.** #359 only counts enclosures.
  A flag set at ingest for YouTube or Vimeo iframes would add blog posts with videos; decide with "Measure embeds and media".

## Design

- [ ] **Decide whether both article layouts stay.**
  Headlines and Cards are both supported (#680), so every change to article rows is designed twice.
  Once testers have used both, look at how many chose Cards and whether it earns that cost; "Article rows have two layouts" in [decisions.md](decisions.md) has why both exist.
- [ ] **A dateline where the day changes in a timeline.**
  Mocked during #680 and liked, not built: a labelled rule ("Today · Monday 16 November") between days, so each row shows only its time.
  It marks time, not unread articles, so it fits "Reading"; it needs the reader's time zone, which only the browser knows, so it would be an enhancement like the local times.
  Rendering it on the server instead ("Today" and "Yesterday" without JavaScript) would need a time zone setting; only if the enhancement isn't enough.
- [ ] **Whether the admin takes the reader's shape.**
  #680 made the reader's corners nearly square and left the admin's as they were (it overrides the radius tokens); decide if the two should match.
- [ ] **Generated avatars for sites without a usable icon.**
  Sites whose only icon is a small favicon keep their letter (#304).
  Explore generating something better, possibly with AI: the site's colors on the tile, an upscaled or redrawn logo.
  Ideas only so far.
- [ ] **Icons a feed declares.**
  RSS `<image>`, Atom `<icon>` / `<logo>` and JSON Feed `icon` as extra candidates for #304, if many sites end up without an icon.
- [ ] **Design review leftovers.**
  Found in the design review that filed #419–#424 (#425), and not filed yet; each needs a design checkpoint ("Design" in decisions.md) unless it's copy only.
  - Two checkbox-list patterns: inline on Edit subscription, full-width rows on the timeline form and tag pages.
  - Sub-nav pages: Tags and a tag aren't in the nav (they're reached from a pill on My feeds), so their heads carry hand-made links up ("My feeds", "All tags"). Rethink how they're reached rather than add back links (see "No back links in page heads" in decisions.md). Timelines are reached from the tab row's Edit (#479), and Edit timeline's "All timelines" goes (#483).
    The owner finds the Tags pill and its page wrong too (while revising newsletters' places, #862): a tag could become a choice on My feeds, as kinds are (#862), with creating, renaming and deleting tags moved elsewhere.
  - Ways up by hand: Discover's sections, Blocked senders and a held email write their head's kicker link themselves; `/clip` uses the `way-up` partial (#908), and the others, with Edit subscription and a tag, could move onto it, once the owner approves it on `/clip`.
  - Feed URLs in small monospace on feed pages and Edit subscription, the only monospace outside debug panels.
  - Phones: the top bar's border and the tab head's divider stack into two hairlines, and the account avatar looks oversized next to the name.
- [ ] **My feeds' sort at its search's end on wide screens** (from #862's checkpoint).
  The sort has its own row under the search; where both fit (the column leaves the search 18rem), it could sit at the search's end, as GitLab's lists put it, and wrap under it on phones, saving about 50 px on desktop. #862 built and compared it; the owner kept the sort under the search for now.
- [ ] **A Discover section's tabs share the timeline tabs' motion** (#634; My feeds' kinds too, #862).
  They reuse `.tab-indicator`, so going from a section page (or My feeds with its kinds' tabs) to Home or a timeline slides the underline from the section's tab to the timeline's, across unrelated rows, instead of fading with the page; and `timeline-tabs.ts` hands the section row's scroll (0) to the next page, so a timeline's row restores to its start before it scrolls its current tab into view.
  Fix: give the section row its own view-transition name and saved-scroll key, or save and restore only between rows of the same kind.
- [ ] **Flash messages push the page down (needs planning).**
  A flash is in the column above the page's content, so a page that gains one after a redirect lays its content out about 40 px lower than the page before it; the page crossfade (#513) blends the two, so everything below shows twice, offset, for its 150 ms (unsubscribing on a feed page shows it best).
  An entrance animation (#516; its PR, #551, was closed) made it worse: the content landed before the flash appeared in its empty space, so the page seemed pushed down by nothing.
  Options: a flash that takes no space in the column (laid over the top of the content, but never dismissing itself, "Motion and feedback" in decisions.md), or naming the content for the view transition so it slides rather than doubles; each needs a design checkpoint.
- [ ] **Reading preferences (needs planning).**
  Text size, serif or sans (Newsreader is the default, #414), and line width on the article page (deferred from #295), as fieldsets in Settings → Reading's form (#446), next to the theme (#413).
  Stored as typed columns on `users`, not a key-value table ("Accounts" in decisions.md).
  obsidian-clipper's reader (#718) offers text size (9–24 px, plus `0.25vw` so it grows with the window), line height (1.1–2), line width (30–60em) and font, and sets them as custom properties from its script; here they'd be a few fixed steps rendered as `data-*` attributes on `<html>`, like `data-theme`, since pages work without JavaScript and the CSP blocks `style` attributes.
- [ ] **Instant navigation (needs planning).**
  Make moving between pages feel instant, beyond the view transitions in #513; deferred from #507, since each option needs server work ("Motion and feedback" in decisions.md).
  The back-forward cache in Chrome is #773 (Roadmap 2's wave 18, with #771 measuring why a page isn't restored); our own navigation, htmx and Turbo were rejected in its planning ("Overall" in decisions.md).
  What's left, after #773 ships:
  - The back-forward cache in Safari and Firefox, which don't restore `no-store` pages, or not dependably: drop `no-store` on logged-in navigations for `private, no-cache`, with `Clear-Site-Data: "cache"` on logout, and a check on `pageshow` (with `persisted`) that reloads a page restored after logging out, by a mark the logged-out pages leave in `localStorage` as they clear recent searches.
    Decide from the real-user metrics once #773 has shipped: how often Back is a `restore` in Chrome, against how often it's a `back_forward` in Safari, which most phones use.
  - Speculation rules: a `Speculation-Rules` header naming a static rules file (the CSP blocks inline rules), prefetching article and feed pages on hover or press.
    A prefetch (`Sec-Purpose: prefetch`) must skip a GET's upkeep: `articleHandler` records an opened article and `feedHandler` queues a refresh.
    Prefetch rather than prerender, which runs the app's script in a hidden page.
    Chromium only (Safari 26.2 has it behind a setting); check whether Chrome uses a prefetched `no-store` response, and add each prefetched page's queries to the watchlist.
    Prefetching on intent (hover, press or keyboard focus) is the rules' `eagerness`; the next page's assets need no prefetch of their own, since the article page shares the reading pages' bundle ("Frontend assets" in decisions.md).
  - A faster server, from what "Load and performance testing" finds.
- [ ] **Forms that update in place.**
  A shared helper, `form[data-swap]`, that posts a form with `fetch`, follows its redirect and swaps in the page's `<main>` (or a named part), keeping the scroll and focus, with the flash announced.
  It would suit a tag's checklist (saving a long list lands at the top of the page again), sharing and unsharing a timeline, renaming a tag, and Settings → Reading, where the theme and layout could also show as soon as they're picked.
  The same fetch, parse and swap is already in `infinite-scroll.ts`, `live-search.ts` and `poll-self.ts`, which could move onto the helper with it.
  Deferred in Roadmap 2's wave 18 planning until a second form needs it, since these pages are visited rarely; each form that adopts it needs a design checkpoint.

## Mobile

The plan, and why, is under "Mobile" in decisions.md; installing the web app is #394.

- [ ] **Phone review pass (due now: #394 shipped on October 29).**
  Every page on a phone, in the browser and installed (#394): tap targets, the bottom tab bar over long pages and forms, the keyboard covering inputs, wide tables and code, and anything under the status bar or the home indicator.
  By hand, like the first error-state pass (#392), in both themes and both article layouts, listing fixes as issues.
  Known already, to decide in the pass, since each changes every page:
  - `.btn-sm` (Edit, Follow, Refresh) is 35 px tall on touch screens too, under the 44 px usually recommended; nothing in the stylesheets enlarges it for `(pointer: coarse)` (found in #431).
  - Plain buttons (Save, Log out, the Settings rows' "Log them out" and "Turn on") are 41 px, a little under too (#446).
  - The article actions' icon buttons (Star, Share, Save) are 30 px with a 4 px gap, enough for WCAG 2.5.8 but close for a thumb; a wider gap under `(pointer: coarse)` would keep the tight group on desktop (found in #511).
- [ ] **Install hint.**
  If testers don't find the browser's install, a short "Add Paper Round to your home screen" note in Settings with the steps for iOS and Android.
  Never a banner or a prompt on the timeline (see "Mobile" in decisions.md).
- [ ] **Offline reading.**
  A service worker that keeps the recent timeline pages and the articles opened from them, so the installed app opens without a connection.
  Needs a cache budget, what to show offline for everything else, and care that a logged-out or other user's page is never served from the cache (logged-in pages are `no-store` today).
  When testers ask for it, or with the native shell.
- [ ] **Native app shell (needs planning, shortly after launch).**
  An iOS and Android app (Hotwire Native or Capacitor) around the server-rendered pages, with native navigation and share sheet, and native screens only where they pay off (the article reader first).
  Plan with it: App Store review (guideline 4.2 rejects apps that are just a website, so it needs real native parts), in-app payments (under "Plans and billing"), Sign in with Apple (Apple requires it when other social logins are offered; see "Sign in with Google or Apple" under Accounts), and whether there are any push notifications at all: never "N new articles", which is the inbox the timeline isn't.
- [ ] **Third-party client API.**
  Not at launch (see "Mobile" in decisions.md); only on the signals there, starting with the Fever API.

## Error-state walkthrough (needs planning)

A way to see every error state an end user can hit and judge the experience (wording, what the user can do next, tone, layout) without having to provoke each one by hand.
The first pass, by hand, was #392: it catalogued about 135 states in 15 areas (the catalog, `docs/error-states.md`, is in git history; it was deleted because it restated the code's messages and every PR had to update it).
The states it and later passes left open, each with how to reproduce it:

- [ ] **F13 Login: rate limited per IP** (to reproduce: 21 login posts from one IP in 10 minutes): the alert's "Reset it" link repeats the form's "Forgot password?" link just below.
- [ ] **F14 Login: rate limited per email** (to reproduce: 11 wrong passwords for one email in 15 minutes): as F13.
- [ ] **F16 Malformed form body** (to reproduce: `curl` a post with body `name=%zz` (with an `Origin` matching the app)): HTTP jargon as the heading (see H1).
- [ ] **F17 Form body over 64 KiB** (to reproduce: `curl` a post with a 70,000-character field): HTTP jargon as the heading (see H1).
- [ ] **S1 Login-only page while logged out** (to reproduce: Open `/feeds` in a private window): nothing says the page needs logging in.
- [ ] **S2 Session ended mid-action** (to reproduce: Open Settings → Account → Name, then `DELETE FROM user_sessions WHERE user_id = '{A}'` (or "Log them out" under Other devices elsewhere), then save): say they were logged out; return to the page the form was on.
- [ ] **S3 Session idle for 90 days** (to reproduce: `UPDATE user_sessions SET last_seen_at = now() - interval '91 days' WHERE user_id = '{A}'`, open `/`): as S2.
- [ ] **S4 Save or Star after the session ended (JavaScript)** (to reproduce: Open Home, run S2's `DELETE`, click Save on a row): changed in #775 (was "ok (saying they were logged out is S2's)"), not reviewed.
- [ ] **S5 Older articles after the session ended (JavaScript)** (to reproduce: Log out in another tab, then scroll down a timeline: infinite scroll gets a redirect): changed in #514 (was a silent stop), not reviewed.
- [ ] **E13 An email over the outbox's hourly cap** (to reproduce: `INSERT INTO emails (to_address, subject, text_body, html_body) SELECT '{email}', 'x', 'x', 'x' FROM generate_series(1, 20)`, then ask for a reset): pages say an email was sent when the cap dropped it; same for Resend (E6) and the email change (E17).
- [ ] **E15 Change password: same as current, or empty** (to reproduce: New password = current; or submit empty): two styles of "required" message on one form (see N2).
- [ ] **E19 Change-email link, address taken since** (to reproduce: Request a change, then give another account that address (`UPDATE users SET email = '{new}' WHERE id = '{B}'`), then confirm): add a way on (Settings).
- [ ] **E23 Account deleted** (to reproduce: Delete with the right password): says "rss", not "Paper Round" (#419).
- [ ] **H1 Error page in general** (to reproduce: any error page): tab title doesn't say what failed, headings are HTTP terms ("Bad request", "Method not allowed", "Request too large"), and the 500 doesn't say whether to retry.
- [ ] **H5 405** (to reproduce: `curl localhost:8080/logout`): see H1.
- [ ] **H8 500 from a handler** (to reproduce: Code read: any store error): see H1.
- [ ] **H9 Database down, with a session cookie** (to reproduce: Stop Postgres, reload a logged-in page): scs's default error handler answers before ours; set `sessionManager.ErrorFunc`.
- [ ] **L4 Lookup fails** (to reproduce: Look up `nonexistent.invalid` (also: a timeout, too many redirects, a blocked or huge or non-HTML response, or a page that answers with an error status, unless it's on a platform whose own feed for the site answers: a Medium author's page that refuses the server succeeds from `/feed/@name`, #849)): one message for every cause, and "later" means an hour.
- [ ] **O6 Rate limited** (to reproduce: A 6th import in an hour): say how long, like the other limits.
- [ ] **O10 Malformed upload** (to reproduce: `curl` a post that isn't multipart): see H1.
- [ ] **P3 Invalid `before` cursor** (to reproduce: `/?before=garbage`, `/feeds/{feed}?before=garbage`, `/saved?before=garbage`): see H1.
- [ ] **P9 Save or Star fails** (to reproduce: A post for `/articles/{uuid}/save`; with JavaScript, a click on a row whose article was deleted (anything but a 204 puts the button back and submits the form normally)): changed in #775 (was "ok"), not reviewed.
- [ ] **N1 Flash messages** (to reproduce: Any flash above (S6, E6, D5, U1, …)): `.flash` has no `role="status"`, so screen readers don't announce it, including failures (D6).
- [ ] **N2 Required-field messages** (to reproduce: F12, E15, E22, T1, G1): two styles, with and without a final period.
- [ ] **A1 Overview: an empty database** (to reproduce: Open `/` on a database with no accounts, feeds or queued work): changed in #575 and #610 (was #562's "Nothing here yet."), not reviewed.
- [ ] **A15 Destructive action with an old code** (to reproduce: Open a reader's Delete account page, or submit it, over 10 minutes after the last code): changed in #590 (was code read only), not reviewed.
- [ ] **A67 A user's page: a failed email** (to reproduce: An email to the reader (their address, or the new one of a change of address) that the outbox gave up on): changed in #590, not reviewed.


- [ ] **Walkthrough tool.**
  Something that renders every state in one place so they can be clicked through in a browser, preferably a dev-only route group (e.g. `/dev/states`, mounted only with a flag, never in production) that lists each state and renders it with fake data.
  A test table (`name`, `setup`, `request`, `want status`) can drive the same list, so the catalog can't drift: a test fails if a state is in the code but not the catalog.
  Prefer this over screenshots, which go stale.
  What #392 suggests: fake data would show the copy and layout of most states (form errors, empty states, error pages), but the two broken behaviours it found only show against a real app: Save and Star with an expired session need JavaScript and a session (S4), and the plain-text 500 needs the database down (H9).
  The pass was driven by a throwaway browser script against the running app, which reached every state but the code-read ones; the slow parts were setup (feed rows by SQL, email links, rate-limit windows that lock a flow for up to an hour), not the clicking.
  So an end-to-end script that makes its own rows may be worth more than a fake-data route; plan it with the fixes in hand.
- [ ] **Cadence.**
  Repeat after any change to a template, middleware or error path, and at least before each release.
  Note the date of the last pass at the top of the catalog.
  What #392 suggests: a PR already updates the rows it touches, so a full pass is for before inviting testers and before each release; by hand it takes a few hours, mostly setup.

## Load and performance testing (needs planning)

Background refresh (#128) has never run against more than a few feeds.
Rough capacity: feeds per hour ≈ workers × 3600 s ÷ average fetch duration (2 workers at 1 s per fetch ≈ 7,200 feeds/hour).
The poll interval only matters when nothing is due, so it doesn't limit throughput.
Measure before relying on these numbers.
Worth doing before production, or once there are a few thousand feeds.
`make db/loadseed` (#388) measures the reading queries at realistic scale; its numbers are in the Performance watchlist entries below.

- [ ] **Load-test harness.**
  A program that seeds N fake feeds pointing at a local fake feed server and runs the refresh workers against them.
  The fake server takes configurable latency, error rate, hang rate and body size.
  The `www` binary can't fetch local addresses (`fetch.Options.AllowPrivate` is tests-only), so the harness should wire `internal/refresh` itself rather than add a `www` flag that turns off the address check.
  Rows are uniquely named and deleted afterwards, as in the DB tests.
- [ ] **What to measure.**
  - Due backlog: `count(*)` and `max(now() - next_fetch_at)` of overdue feeds.
    Should stay near 0 and under a minute.
  - Fetch duration p50/p95 (from the `feed refreshed` log's `duration`).
  - Worker utilization: fetches per hour × average duration ÷ (workers × 3600).
    Keep it under ~50–70% to leave headroom for spikes.
  - Web request latency p95 while the workers are busy.
  - Database connections in use (`pg_stat_activity`).
  - Memory and CPU of the `www` process.
- [ ] **Scenarios.**
  - Steady state: find the most feeds each worker count (2, 8, 16) keeps up with, using a realistic latency mix.
  - Slow and dead feeds: a share of feeds hang until the 10 s fetch timeout or fail outright.
    How much capacity they cost, and whether backoff wins it back over time.
  - Everything due at once: a fresh database, a restart after downtime, or a large import (`next_fetch_at` defaults to `now()`).
    How long the backlog takes to drain, and whether jitter spreads the next round.
  - Outage recovery: a host serving many feeds goes down and comes back.
    Do retries cluster?
    Does jitter spread them?
  - Many feeds on one host: requests per second hitting a single host (input for per-host politeness).
  - Large feeds: bodies near the fetch size cap and `ingest.MaxArticles` items, so the per-article upserts in `saveArticles` show their cost.
  - Web traffic during refresh load: page latency and DB connection contention.
    Workers and handlers share one pool (`-db-max-open-conns`, default 25).
  - Lookups and refresh together: both runners claiming and writing at the same time.
  - Several instances: `SKIP LOCKED` claims never fetch a feed twice, and throughput scales with instances.
  - Data growth: `EXPLAIN ANALYZE` for `ClaimDue`, `ListByFeed`, search (`ILIKE`) and site pages at ~100k feeds and millions of articles.
- [ ] **Act on the results.**
  Possible outcomes: a different default `-refresh-workers`, a DB connection cap, per-host politeness, a separate worker process, or fetching quiet feeds less often (all listed under Feed ingestion).
  Record the numbers that led to each decision.

## Performance watchlist

Things that are fine at today's scale but could become performance problems as feeds, articles, users or instances grow: what each is, the issue that introduced it, the signal that it has become a problem, and the planned fix.
Don't fix these early: watch the signal, and use the load tests above to measure (see "Writing issues" in [conventions.md](conventions.md)).
Add a new entry next to related ones, not at the end, so parallel PRs don't conflict.

Admin and observability:

- [ ] **`request_metrics` grows with routes × statuses × instances × minutes** (#563).
  Each instance writes a row per route, method and status class it served each minute, kept 7 days before hourly rollups.
  *Signal:* the table passes a few million rows, or the hourly rollup takes over a second.
  *Fix:* write every 5 minutes, or keep minute rows for a day.
- [ ] **A database write on every 500** (#564).
  A route that fails on every request (a template bug on Home) inserts a `server_errors` row per request, and the table holds an hour's worth until the housekeeper trims it to 1,000.
  *Signal:* `server_errors` passes 100,000 rows between trims, or its insert shows up in `pg_stat_statements` by total time.
  *Fix:* record at most one error per route per second in `ErrorLog.Record`, counting the rest.
- [ ] **A database write on every page view** (#565).
  Each page view sends one beacon, so `POST /rum` doubles page requests and inserts a `rum_views` row for each, kept 30 days.
  *Signal:* the insert shows up near the top of `pg_stat_statements` by total time, `/rum` nears `rumTotalLimiter`'s 600 a minute on an instance (in the request metrics), or `rum_views` holds its cap of 500,000 rows with real traffic, so raw views go before 30 days.
  *Fix:* count beacons in memory per instance and write per minute, as request metrics do, keeping raw rows only for a sample.
- [ ] **Real-user rollups multiply by route, device, browser and metric** (#565).
  Each day adds a `rum_daily` row for every combination seen (at most the app's 46 GET routes × 3 devices × 6 browsers × 6 metrics), kept 13 months, and the nightly rollup reads the day's `rum_views` rows once per metric.
  *Signal:* `rum_daily` passes a million rows, or the rollup takes over a second.
  *Fix:* past 30 days, keep rows by route and device only, or read the day's views once for every metric.
- [ ] **The web performance page sorts every raw view per metric and group** (#578).
  Up to 30 days, the page reads `rum_views` with `percentile_cont`, which sorts each group's values: the totals, the breakdowns by device, browser, installed and route (LCP, INP and CLS only), and each step's points.
  With 300,000 views (`rum_views` caps at 500,000), on a 4-core laptop: 24h about 80 ms, 7d about 0.5 s, 30d about 2 s (1.1 s on one device); from `rum_daily`, 13m about 0.7 s with 180,000 daily rows.
  The Back and Forward section (#771) adds two scans of the window's `restore` and `back_forward` views, a count and an `unnest` of their reasons, with no sorts per metric: about 5 ms at 24h, 25 ms at 7d and 50 ms at 30d with 300,000 views, a fifth of them Back or Forward.
  *Signal:* 7d, the default, takes over a second, or 30d over 5 s.
  *Fix:* finer buckets per hour (an `rum_hourly` rollup) for the breakdowns, keeping exact percentiles for the totals only.
- [ ] **A route's web performance page scans the window's views for one route** (#589).
  `rum_views` has no index on `route`, so each of the route page's queries reads every view in the window through `rum_views_received_at_idx` and keeps the route's, then sorts them per metric for `percentile_cont`, as the page does; a route's endpoints page adds an `EXISTS` for GET routes that scans the window when the route has no views (`/healthcheck`, files).
  With 300,000 views and the busiest route at 120,000 of them, on a 4-core container: 24h about 60 ms, 7d about 0.4 s, 30d about 1.8 s, 13m from `rum_daily` about 150 ms; the `EXISTS` about 20 ms at 30 days.
  *Signal:* a route's page at 7d takes over a second, or `/endpoints/route` over half a second.
  *Fix:* an index on `rum_views (route, received_at)` (one more index on the beacon's insert), or the per-hour rollup above.
- [ ] **The service page counts 90 days of checks on every view** (#616).
  `AvailabilityRepository.Uptime` counts the four windows in one pass over up to 90 days of `availability_checks` (about 130,000 rows, one a minute), and 90d's `Incidents` runs two window functions over the same rows, whatever is on screen.
  *Signal:* the service page takes over half a second, or `availability_checks` holds more than one check a minute (several pingers).
  *Fix:* an hourly rollup of checks and ok checks for the uptime windows; incidents stay on the raw rows, which only failed runs need.
- [ ] **The service page steps runtime samples in Go** (#616).
  Its runtime charts read every `runtime_metrics` row in the period, one per instance per minute, and step them in Go: at 30 days about 43,000 rows per instance, more while instances overlap during deploys.
  *Signal:* the service page at 30 days takes over a second, or `www` runs several instances for good.
  *Fix:* step in SQL (`date_bin` with `max` per step) and read only the points.
- [ ] **The endpoints pages read every request metrics row in the period and sum it in Go** (#577).
  `AdminEndpointsRepository.Endpoints` reads each row of the period (minute rows up to 24 hours, hourly rows and the last hours' minute rows beyond) with its latency buckets, and sums them by step, route and instance in Go, which on local data was 2 to 3 times faster than summing the buckets in SQL.
  With about 48,000 rows (3 days of minute rows and 27 of hourly ones for 20 routes), on a 4-core laptop: 24h about 36 ms (11,000 rows), 7d about 22 ms, 30d about 54 ms (16,000 rows); a route's page under 5 ms.
  *Signal:* `/endpoints` at 24h or 30d takes over half a second (the admin's own request logs say), or `request_metrics` passes a million rows.
  *Fix:* step in SQL with the buckets summed there too (`unnest ... WITH ORDINALITY`), so fewer rows leave the database; or roll up 10-minute rows.
- [ ] **The admin's overview counts big tables** (#575, #610).
  `count(*)` on `articles` and `reads` reads the whole table, so the overview uses `pg_class.reltuples` estimates for them from the start and exact counts only for small tables.
  Its queues are counted exactly, with their claim queries' conditions: refresh's and enrichment's run an `EXISTS` per due row, and enrichment's joins `articles`, so a large backlog is the slow part.
  *Signal:* the overview takes over a second (on `make db/loadseed`'s 750,000 articles, the People and Content query took about 1 ms warm, and the queues about 2 ms with empty queues and 130 ms with 200,000 enrichment jobs due).
  *Fix:* an hourly counts table; for the queues, count at most 10,000 due jobs each and show "10,000+".
- [ ] **A second service on the database's connections** (#573).
  `www` opens up to 10 connections; the admin adds its own pool on the same small Postgres plan.
  *Signal:* connection errors, or the waits in #563's runtime metrics rising.
  *Fix:* cap the admin at 3 connections (from the start), or a bigger database plan.
- [ ] **Unconfirmed waitlist entries are never deleted** (#566).
  An entry nobody confirms (a typo, or a bot past the honeypot and the per-IP limit) stays in `waitlist` for good, and each join queues an email.
  *Signal:* unconfirmed rows outnumber confirmed ones several times over, or waitlist emails show up in the outbox's per-day counts against the email limit.
  *Fix:* delete entries left unconfirmed for 30 days in the housekeeper, and add the bot challenge under "Security".
- [ ] **The admin's waitlist page counts every entry and pages by offset** (#574).
  `WaitlistRepository.Counts` scans the whole table with a subquery on `invites` per row, and `List` skips pages with `OFFSET`, on every view of `/waitlist`.
  *Signal:* the waitlist passes about 50,000 entries, or `/waitlist` takes over 200ms.
  *Fix:* page by the last row's `(created_at, id)`, like the audit log, and count the tabs from a partial index on confirmed entries.
- [ ] **The admin's feed list reads every feed and counts its subscribers** (#581).
  `AdminFeedRepository.ListFeeds` filters and sorts with no index (only Gone could use one): every view reads every feed, and the default order, by subscribers, counts each feed's subscriptions before taking the first 100; a page after the first does the same again from the cursor.
  The filters' counts (`CountFeeds`) read every feed once more per view, with an `EXISTS` on `subscriptions` for Stale and No subscribers.
  On `make db/loadseed`'s 1,000 feeds, a page took about 3 ms by posts, failures or last success and 20 ms by subscribers (35 ms past the first page); a feed's page about 11 ms, counting a busy feed's 36,000 articles.
  *Signal:* feeds pass about 50,000, or `/feeds` takes over 200ms.
  *Fix:* a `subscribers` count column on `feeds`, kept by subscribing and unsubscribing, with indexes on the orders the page uses.
- [ ] **The admin's site list reads every site and counts its feeds and subscribers** (#706).
  `AdminFeedRepository.ListSites` filters and sorts with no index (only Host and Found could use one), counting each site's feeds and distinct subscribers before taking the first 100, and joining `site_icons` and `lookups` by host; `CountSites` reads every site once more per view.
  *Signal:* sites pass about 50,000, or `/sites` takes over 200ms.
  *Fix:* the `subscribers` count the feed list's entry plans, summed per site, with indexes on the orders the page uses.
- [ ] **The admin's users list reads every user** (#579).
  `AdminUserRepository.ListUsers` sorts every user by `created_at`, which has no index, and its search (`ILIKE` on the start of the email or name) can't use one, before taking the first 50, and it reads each listed user's newest session; a user's page (`User`) reads every invite to find theirs, as `invites.user_id` has no index.
  *Signal:* users pass about 50,000, invites about 50,000, or `/users` or a user's page takes over 200ms.
  *Fix:* an index on `users (created_at DESC, id DESC)`, `text_pattern_ops` indexes on `lower(email)` and `lower(name)` with the search written to use them, and an index on `invites (user_id)`.
- [ ] **The admin's seed list page counts every entry and the found sites' feeds on each view** (#648, #710).
  `/seed` is paged since #710, but `CountSeed` joins every `seed_sites` row to `lookups` for the filters' counts, and both it and `SeedList` count the feeds and catalog feeds of every listed site in one grouped pass (the Found but not in Discover filter needs them), so each view grows with the list and its sites' feeds; the list is meant to grow to thousands of sites.
  Measured in #710 on 5,000 entries with no feeds: a page and the counts took under 5 ms each.
  *Signal:* the list passes about 20,000 entries, or `/seed` takes over 200ms.
  *Fix:* keep each found site's feed and catalog counts on `sites` (or in a table the catalog's edits update), and count the filters from those.
- [ ] **The admin's queues page reads every failed job** (#582).
  Each view of `/queues` reads every failed lookup, import feed and enrichment job (`AdminQueuesRepository.Failures`) to group them in Go by their normalized error, and counts each queue's jobs by state over the whole of `lookups` and `import_feeds` (`Counts`), which keep finished rows: lookups are also the sites' cache, and import feeds their imports' results.
  *Signal:* failed lookups or import feeds pass about 10,000, or `/queues` takes over 200ms.
  *Fix:* store the normalized error in a column when a job fails, with a partial index on failed rows, and group and count in SQL.
- [ ] **A seed upload's audit entry lists every site key it added** (#711).
  One `seed.add` holds up to 10,000 site keys, which the audit log shows in full: measured on a 10,000-line add, the entry took 45 KB stored and about 260 KB of page text, and the add itself 260 ms (the preview's check of the list, 10 ms).
  *Signal:* the audit log's pages get slow to load or scroll, or `admin_audit` grows by megabytes a week from uploads.
  *Fix:* show an upload's count with a link to its keys on their own page, or keep the keys in a table of uploads and only the upload's ID in the entry.
- [ ] **The picking page looks for candidate feeds across all feeds** (#712).
  Each view of `/discover/pick` finds sites with a feed that isn't gone, in the catalog or skipped (anti-joins on `discover_feeds` and `discover_skips`), counts the sites per filter (as `/discover` does too, for its Pick feeds link), and probes `articles_feed_sort_idx` for each listed feed's newest titles (up to 25 sites × 20 feeds).
  Measured in #712 on 9,000 feeds and 3,000 sites: a page took 40–55 ms, the counts 8.5 ms.
  *Signal:* feeds pass about 50,000, or `/discover/pick` takes over 200ms.
  *Fix:* a partial index on candidate feeds, or a `pick_state` kept on `feeds` by the catalog and skip writes.
- [ ] **The invites page sums every wave on each view** (#607).
  `InviteRepository.Waves` groups every invite with a wave and checks each signed-up one's sessions, on every view of `/invites`.
  *Signal:* invites pass about 50,000, or `/invites` takes over 200ms.
  *Fix:* keep each wave's counts in a table, updated when an invite is sent or redeemed, or cache the summary for a few minutes.

Background refresh:

- [ ] **`ClaimDue` walks past feeds nobody wants refreshed** (#137).
  The `EXISTS` subscription check and `refresh_requested_at` can't be in the partial `feeds_next_fetch_at_idx`.
  Unsubscribed feeds keep an old `next_fetch_at`, so they pile up at the front of the order and every claim skips them.
  Ordering requested feeds first (`refresh_requested_at IS NULL, next_fetch_at`) also stops the index from serving the sort.
  The seed list (#447) adds every seeded site's feeds as unsubscribed feeds from the start.
  *Signal:* `EXPLAIN ANALYZE` of `ClaimDue` reads far more rows than it returns, or idle claims get slow, once most feeds are unsubscribed.
  *Fix:* keep a `subscriber_count` on `feeds` (updated by `Subscribe`/`Unsubscribe` in the same transaction) and index `next_fetch_at WHERE gone_at IS NULL AND (subscriber_count > 0 OR refresh_requested_at IS NOT NULL)`.
- [ ] **Busy feeds fetched up to four times an hour** (#456).
  Fetches grow with how many busy feeds readers follow, not just how many feeds: one posting 24 a day or more is fetched every 15 minutes, and one that outruns its file is fetched again in half the time.
  In #438's simulation, 22% more fetches for a mix of ~120 feeds, all on the busiest tenth.
  *Signal:* due feeds piling up (`count(*)` and `max(now() - next_fetch_at)` of overdue feeds), refresh workers busy over ~70% of the time, or 429s from busy hosts.
  *Fix:* more `-refresh-workers`, per-host politeness (under Feed ingestion), or WebSub for the hubs busy feeds advertise.
- [ ] **Polling latency and idle queries.**
  Each idle refresh, lookup and mail worker queries every poll interval (15 s for refresh, 10 s for mail (#260)), on every instance.
  A requested refresh can wait a full interval before a worker sees it; the mail worker is woken by its own instance when an email is queued, so only emails queued by another instance wait.
  *Signal:* users wait noticeably for "Checking for new articles…" or for emails, or idle claim queries show up in `pg_stat_statements`.
  *Fix:* Postgres `LISTEN`/`NOTIFY` from `RequestRefresh`, `Subscribe`, lookup requests and email `Enqueue` to wake a worker, keeping the poll as a fallback.
- [ ] **Stale lookup resets scan `lookups`** (#195).
  Every instance's lookup runner resets stale jobs every minute, and no index covers `ResetStale`'s `status = 'running'` filter, so each reset scans the table, which keeps a row per site key ever looked up.
  *Signal:* `ResetStale` in `pg_stat_statements` totals, or a large `lookups` table.
  *Fix:* a partial index on `started_at WHERE status = 'running'`.
- [ ] **The site-key re-key reads every feed on a bare host's site** (#727).
  When `SiteKeyRulesVersion` changes, `www migrate` computes the key of every feed whose site's key has no path (most feeds) in Go, in one transaction during the pre-deploy, which holds the deploy and its locks.
  *Signal:* the pre-deploy's re-key log line, or the deploy, takes over a few seconds.
  *Fix:* read only feeds whose site is a bare host the rules can split (a host with a rule, or a `site_url` with `/@`), in batches with a transaction each.
  #850, #851 and #856 each bump the version, so each of their deploys runs it, and #851 also reads the feeds of alias hosts' sites.
- [ ] **A request to YouTube inside `POST /lookups`** (#852).
  Looking up a video's address asks YouTube's oEmbed endpoint for its channel before the lookup is keyed, inside the request, for up to 2 seconds.
  *Signal:* `POST /lookups` latency rising in the request metrics, or oEmbed failures (429s) in the logs as lookups of videos grow.
  *Fix:* key such lookups by the video's address and resolve the channel in the lookup worker, or cache video → channel answers.
- [ ] **One statement per article in `saveArticles`.**
  Each fetched item is a separate upsert inside the `SaveFetch` transaction, and inside `DiscoveryRepository.Save` for lookups and imports.
  #448 measured about 1 ms per article locally: about 190 ms of a 200-item feed's first save, most of an imported feed's own time.
  *Signal:* `SaveFetch` time dominates the `feed refreshed` log's `duration` for large feeds (see the "Large feeds" scenario above).
  *Fix:* a single multi-row upsert (`unnest` of arrays) per fetch.
- [ ] **Posting rate recomputed on every save** (#350).
  `saveArticles` and `RecordNotModified` count each feed's articles of the last 30 days and look up its oldest article on every fetch, 304s included, both served by `articles_feed_sort_idx`.
  Busy feeds fetched every 15 minutes (#456) recompute it four times as often.
  *Signal:* the count shows up in `pg_stat_statements`, or `SaveFetch` time grows for busy feeds.
  *Fix:* recompute only when articles were inserted, plus at most once a day.
- [ ] **Rows written for every active follower** (#493, planned in #491).
  `saveArticles` writes a `timeline_entries` row for each new news article and each follower who looked in the last 6 hours, in one statement but inside the fetch's transaction, which holds the feed's row lock.
  *Measured 2026-11-02* on a prototype (`make db/loadseed`'s seed plus 1,000 readers with 500 rows each; Postgres 16 on a dev container): 1.2 ms a save with 1 follower; 2.4 ms for one article and 21 ms for 20 with 50 followers; 20 ms for one article and 430 ms for 20 with 1,000 followers, about 20 µs a row (the article's own upsert is about 1 ms).
  Following a feed also writes the reader's rows for its posts from the last 6 hours, a few per feed, in the subscription's transaction, so an OPML import writes a few hundred.
  It also checks each of the feed's articles flagged `has_copies` for a copy in the reader's other feeds (`keepCopiesInPlace`, #506), an index lookup each: *measured 2026-11-03* (`make db/loadseed`, Postgres 16 on a dev container), 20–27 ms to follow the unfollowed feed with the most flagged articles (948 of its 36,500), for the 300-feed reader.
  *Signal:* `SaveFetch` time, or the `feed refreshed` log's `duration`, climbing with a feed's follower count.
  *Fix:* write the rows from a job queued in the transaction and run outside the feed's lock, or insert followers on the shared positions with one `INSERT … SELECT` over `subscriptions` and only raised ones from arrays.
- [ ] **Writes from feed page views** (#137).
  Viewing a stale feed runs an `UPDATE` (`RequestRefresh`).
  The `refresh_requested_at IS NULL` guard limits it to once per stale period per feed, so this is unlikely to matter.
  *Signal:* `RequestRefresh` shows up in `pg_stat_statements` or in row-lock waits on `feeds`.
  *Fix:* skip the call unless the feed has been stale for a while, or move requests to their own table.
- Also listed under Feed ingestion: fetching quiet feeds less often, per-host politeness, separate worker process, giving up on long-dead feeds.

Other background work (#302, #304, #306):

- [ ] **Enrichment request volume** (#306).
  Every new article missing an image, title or excerpt costs one page fetch, and a feed's first save queues up to 20.
  One worker fetches one page at a time (about one a second), so a large OPML import (#302) of feeds without images queues thousands of jobs that take hours to drain, and many of them hit the same few hosts back to back.
  *Signal:* `SELECT priority, count(*), min(next_attempt_at) FROM enrich_jobs GROUP BY 1` growing or the oldest due job getting older; 429s from one host in the `article enriched` logs.
  *Fix:* per-host pacing (skip jobs whose host was fetched in the last few seconds), more `-enrich-workers`, or a lower first-save count.
- [ ] **Icon claims skip unsubscribed sites** (#304).
  Like `ClaimDue`, `ClaimIconCheck` filters on an `EXISTS` subscription check the index can't serve, so sites nobody follows whose icon was checked once stay due and every claim walks past them; the seed list (#447, #711) adds thousands of such sites.
  Enrichment's claim had the same problem until #708, which keeps jobs only for feeds that are followed or in Discover's catalog, so `ClaimNext` has none to skip.
  *Signal:* `EXPLAIN ANALYZE` of `ClaimIconCheck` reading far more rows than it returns.
  *Fix:* the `subscriber_count` column planned for `ClaimDue`, or moving an unfollowed site's next check far ahead once it's checked.
- [ ] **One import at a time** (#302).
  The import queue takes the oldest import's feeds first, so a 1,000-feed import delays a small one started after it, up to 20 minutes with six workers (#448).
  *Signal:* imports reported slow, or pending `import_feeds` rows waiting long behind another user's import.
  *Fix:* round-robin between imports (claim the lowest position across imports, oldest import first), or a per-import worker cap.
  #448 left it for when production shows overlapping imports.
- [ ] **Platform imports send hundreds of fetches to one host** (#858).
  A YouTube subscriptions file can list hundreds of channels, and the six import workers fetch their feeds from youtube.com back to back, from one server address; YouTube answered a server's watch-page request with a captcha while planning.
  *Signal:* an import's failures on youtube.com (429s, or redirects to `google.com/sorry`) in its results or the import logs.
  *Fix:* per-host politeness (the backlog's "Per-host politeness"), or spreading one import's same-host feeds over time.
- [ ] **Six import workers** (#448).
  A large import of unknown feeds runs six fetches, parses and saves at once, alongside page requests, on a Starter instance (512 MB, a fraction of a CPU) and production's 10 database connections; each worker can hold a body of up to 5 MiB and its parsed items.
  Locally, a 100-feed import with six workers and 10 connections never waited for a connection, and used about 12 MB more heap than with two.
  *Signal:* pages slow or connections waiting in `sql.DBStats` while an import runs, memory near the instance's limit, or `import feed finished` durations growing with the worker count instead of the fetch.
  *Fix:* fewer workers (`RSS_IMPORT_WORKERS`), a cap on concurrent saves, or the separate worker process under Feed ingestion.
- [ ] **Seeding thousands of sites fills the database with work nobody asked for** (#447, #711).
  Each site the seed list (1,000 and up) finds saves its feeds' current articles and gets an icon check, though most of those sites will never be followed; after a production reset, the lookup workers spend an hour or more on the seed.
  Readers' lookups go first, so they don't wait, but the articles and the icon claims that walk past them (the entry above) grow with the list; #711's bulk upload is what makes it grow by the thousand.
  Since #708 a seeded feed queues no enrichment jobs until someone follows it or it's put in Discover's catalog.
  *Signal:* the database's size or the `articles` row count dominated by feeds without subscribers, or the icon claim slowing.
  *Fix:* save no articles for a seeded lookup's feeds until someone subscribes, opens one or puts it in the catalog (a feed page view already requests a refresh), or delete unfollowed, uncatalogued seeded feeds' articles after a while.
- [ ] **Daily refreshes of Discover's feeds** (#632).
  Every feed in Discover's catalog is fetched about once a day even with no followers, so N catalog feeds cost N fetches and their article saves a day, growing with the catalog rather than with readers.
  `ClaimDue` checks the catalog with a hashed subplan over all of `discover_feeds`, still on `feeds_next_fetch_at_idx`: on `make db/loadseed`'s data plus 5,000 unfollowed feeds, 3,000 of them in the catalog spread over the day (160 due), a claim took 1.3–1.9 ms against 0.6 ms without the catalog check; with 1,500 catalog feeds overdue at once (a backlog after downtime), 3.2 ms against 1.4 ms.
  *Signal:* refresh workers busy with unfollowed feeds in the admin's job metrics, or `ClaimDue`'s claim latency rising.
  *Fix:* a longer interval, or refreshing only the sites Discover and Picks showed recently.
- [ ] **Enrichment of Discover's catalog** (#708).
  Catalog feeds are enriched as followed ones are, so their page fetches grow with the catalog's posting rate, not with readers: at 3,000 catalog feeds posting about 5 times a week, about 2,000 new articles a day, roughly half of which need a fetch, against one worker's 86,000 a day; plus, as each feed is picked, up to 20 backlog fetches behind new arrivals (60,000 for 3,000 picks, about 17 hours).
  `ClaimNext` checks the catalog with an `EXISTS` on `discover_feeds` beside its subscription check, as `ClaimDue` does (not measured on its own).
  *Signal:* the Overview's enrichment queue staying behind, or `SELECT priority, count(*), min(next_attempt_at) FROM enrich_jobs GROUP BY 1` growing after a large pick.
  *Fix:* a smaller backlog for catalog picks, more `-enrich-workers`, or enriching only the catalog feeds Discover and Picks showed recently.
- [ ] **A section's page lists every catalog feed in the section, and its Recent posts merge every feed's newest articles** (#634).
  The Feeds tab is unpaginated, with an index probe and three latest titles per feed; each Recent posts page reads up to 31 articles from `articles_feed_sort_idx` per catalog feed in the section, then keeps 31, so a page costs about feeds × 31 index rows; both grow with how many feeds an admin puts in one section, not with readers.
  *Signal:* a section past about 200 feeds, or `/discover/sections/{slug}` or its `/posts` p95 over 200 ms on the admin's endpoints page.
  *Fix:* page the Feeds tab, and bound Recent posts' per-feed scan below by the previous page's last post (as `timelineStmt` does with `above`), or keep a section's recent posts in a table refreshed by ingest.
- [ ] **Discover reads every section on each visit** (#633, #643).
  The no-query page reads each section's first catalog feeds that the reader doesn't follow, their latest titles and the reader's followed count per section, in one or two statements per load, computed for each reader rather than stored.
  #633's `DiscoverRepository.Sections` is one statement that probes `articles_feed_sort_idx` once per catalog feed (since #634, followed ones too, for "All N") to order each section by its newest post: on `make db/loadseed`'s data (750,000 articles) with 4,000 catalog feeds (1,000 with articles) and a reader following 300 feeds, it took 20 ms warm (planning 1.5–2 ms) and 950 ms with a cold cache right after a restart; the probes grow with the catalog, not with readers.
  #643 added the reader's followed count per section and their waitlist sections to the same statement's order, at no measurable cost: on the same data with 4,000 catalog feeds, a median of 15.5–16.7 ms over three runs of 50 against 14.9–16.4 ms before, and 6.4–6.7 ms against 6.2–7.1 ms with only the 1,000 feeds with articles in the catalog.
  A stored latest-article time on `feeds`, kept by `saveArticles`, would drop the probes.
  *Signal:* `/discover` p95 over 200 ms on the admin's endpoints page, or the query in `pg_stat_statements`.
  *Fix:* cache each reader's sections for a few minutes, or precompute the per-section lists when the seed or refreshes change them.
- [ ] **Discover counts the reader's latest import's feeds on each visit** (#636).
  To decide between the import card, its progress and the end line, the no-query page reads the newest import with its feeds counted by status (`ImportRepository.ListByUser` with a limit of 1, up to 1,000 `import_feeds` rows, long after it has finished) and, for readers who have never imported, counts all their subscriptions.
  *Signal:* `/discover` p95 over 200 ms on the admin's endpoints page with these queries in `pg_stat_statements`.
  *Fix:* check only whether the latest import has a pending feed (`EXISTS`), counting its feeds only then, and cap the subscription count at 10.

Newsletters (planned in #839):

- [ ] **Raw emails stored in Postgres** (#828).
  Each received email is an `inbound_emails` row with the raw message (up to 5 MiB) until the runner processes it, and a failed one stays 7 days; newsletters with inline images are often several hundred KB.
  *Signal:* the table passes 1 GB, or the nightly backup grows noticeably from it, or its writes show up in `pg_stat_statements`.
  *Fix:* the Worker writes raw messages to R2 and the row keeps only the key.
- [ ] **Every reader's copy of a newsletter is its own article** (#829).
  A newsletter sent to a thousand readers is a thousand `articles` rows with its full HTML, since each copy carries the reader's own links; email HTML is several times a feed article's.
  *Signal:* newsletter feeds' articles become a large share of the `articles` table's size, or the database's disk.
  *Fix:* keep newsletter articles for less time than others (with "how long to keep articles" under "Feed ingestion"), or store the body once per content hash with the personal links kept apart.
- [ ] **Clippings store a page's full text per reader** (#909).
  Each clipping is its own `articles` row with its extracted HTML, a copy per reader who clips the same page, kept until they remove it.
  *Signal:* clippings' articles become a large share of the `articles` table's size, or a reader's clippings run into the thousands.
  *Fix:* a cap on clippings per reader, or storing one extraction per canonical URL that readers' clippings share.
- [ ] **Clippings jump the enrichment queue** (#907, #909).
  A clipping's page fetch has the first priority, and its extraction parses the whole page in memory, so a burst of clips (30 per 10 minutes per reader, `clipLimiter`) delays feeds' enrichment and adds parsing to the runner's memory.
  *Signal:* `SELECT priority, count(*), min(next_attempt_at) FROM enrich_jobs GROUP BY 1` showing feeds' jobs waiting while clippings' run, or the instance's memory rising with enrichment.
  *Fix:* a separate worker for clippings, or a lower per-reader limit.
- [ ] **Queries that list feeds across readers leave newsletter feeds out** (#846).
  Search, sign-up matching, site pages, enrichment, shared timelines and the admin's lists gain `owner_id IS NULL`; while newsletter feeds are few it costs nothing.
  A shared timeline leaves out newsletter subscriptions before each feed's walk of `articles_feed_timeline_idx` (`sharedSubscriptions`), since a condition on the articles inside the walk made it read every article of every feed (about 36 ms against 2 ms with 20 feeds of 2,000 articles, measured in #846).
  *Signal:* those queries' plans filter out many owned rows, or newsletter feeds outnumber web feeds.
  Most leave out the internal `newsletters` site by host, which costs nothing; the feed-level conditions are the ones to watch.
  *Fix:* partial indexes `WHERE owner_id IS NULL` on the indexes those queries use.
- [ ] **One runner processes all received mail** (#829).
  One worker by default parses each email and saves it in a transaction; a burst (a big newsletter going to many readers at once) queues behind it.
  *Signal:* the oldest unprocessed `inbound_emails` row is more than 5 minutes old, or the runner's job metrics show a growing backlog.
  *Fix:* more workers (`-newsletter-workers`), which `SKIP LOCKED` already allows.
- [ ] **Sorting an email reads the reader's held mail and newsletter feeds** (#833).
  Each email deletes the reader's done and expired `held_emails` rows (no sweeper), and a confirmation, or an article from a sender, reads the reader's newsletter feeds' sender addresses or waiting confirmations to compare their `rss.ConfirmKey` in Go, as Postgres has no public suffix list.
  Settings › Newsletters lists at most 200 held emails, which the 30-day keeping time and the per-reader inbound cap keep short.
  *Signal:* the newsletter runner's job durations grow with readers' numbers of newsletter feeds, or `deleteExpiredHeld` shows up in `pg_stat_statements`.
  *Fix:* store each feed's and held email's confirm key in a column, indexed, and sweep expired held mail in the background.
- [ ] **Waiting confirmations add a query to Home, My feeds and Settings** (#847).
  For readers with newsletters, each Home view they load (not its polls or infinite scroll) and My feeds' All and Newsletters views read their waiting confirmations (`WaitingConfirmations`), and Settings their held mail, from `held_emails` (indexed by reader, received first), without the emails' bodies.
  *Signal:* the query shows up in `pg_stat_statements` by total time, or Home's p95 rises after #833.
  *Fix:* keep a "confirmation waiting" flag on the reader's address row, set and cleared by the runner and the page's actions.
- [ ] **Expected confirmations and a site's newsletter row add queries** (#902).
  When a confirmation waits, Home's view and My feeds' All and Newsletters views also read the reader's recent presses of Sign up (`RecentSignups`, by primary key), and a site page with a newsletter reads them, the reader's waiting confirmations and, after a press, their newsletter feeds made since and their held confirmations (`SignupFeed`), matched in Go as `rss.ConfirmKey` is.
  *Signal:* `RecentSignups` or `SignupFeed`'s queries show up in `pg_stat_statements` by total time, or the site page's p95 rises after #902.
  *Fix:* skip the reads for a reader with no `newsletter_signups` row (a flag on the session's features), and store each held confirmation's matching site when it's held.
- [ ] **Held mail is kept per reader for 30 days** (#833).
  Other mail and confirmations sit in `held_emails` with their HTML; a leaked address can collect a lot of spam before the reader blocks it.
  *Signal:* `held_emails` passes a million rows, or one reader holds thousands.
  *Fix:* cap held mail per reader (keep the newest 200), and refuse an address's mail while its held mail is over the cap.
- [ ] **Matching newsletter articles to feeds' articles** (#837).
  After each newsletter article is saved, the runner looks up web feeds' articles with the same `canonical_url` (through `articles_canonical_url_idx`, as copies are found) and counts the latest three's matches.
  *Signal:* the lookup shows up in `pg_stat_statements` by total time, or saving a newsletter takes over 100 ms.
  *Fix:* stop checking a newsletter once it has matched or its first ten articles didn't.

Pages and queries:

- [ ] **My feeds is unpaginated** (#136).
  It loads every subscription with a `LATERAL` lookup of each feed's newest article.
  *Signal:* users with hundreds of subscriptions, or `/feeds` p95 latency rising.
  *Fix:* store `latest_article_at` on `feeds` (set in `SaveFetch`) instead of the `LATERAL` subquery; add filtering or pagination.
- [ ] **Site pages and search results load all of a site's feeds.**
  `ListBySite` and the second search query have no limit.
  Platform hosts and category-heavy sites can have hundreds of feeds.
  Since #635 a site page also probes `articles_feed_sort_idx` once per feed for its newest article (`SiteFeedFacts`), and, when none of its feeds is in Discover, reads 20 index rows per live feed for Recent posts (`ListByFeeds`); it shows 4 feeds and hides the rest, so the cost isn't visible on the page.
  *Signal:* a site page or search response with hundreds of feeds, or slow ones in the logs.
  *Fix:* limit feeds per site in search (with a "more" link to the site page); on the site page, store `latest_article_at` on `feeds` (as for My feeds) and load the hidden feeds' rows on demand.
- [ ] **Debug panels count a feed's articles on every view** (#327).
  `FeedDebug` runs `count(*)` and `max()` over a feed's articles, for every feed on a site page, while debug mode is on.
  Only allowed accounts pay for it.
  *Signal:* site or feed pages are noticeably slower with debug mode on, for feeds with many thousands of articles.
  *Fix:* drop the counts from the site page's per-feed lines, or use the `articles_feed_timeline_idx` for the newest time and stop counting.
- [ ] **`SubscribedFeedIDs` on every page** (#135, #138).
  One extra indexed query per site, feed and search page.
  Unlikely to matter.
  *Signal:* it shows up in `pg_stat_statements` totals.
  *Fix:* fold it into the page's main query.
- [ ] **Search scans with `ILIKE`.**
  Sites and feeds are matched with `%q%`, which can't use a b-tree index, and the seed list (#447) can add thousands of sites to scan.
  Search as you type (#449) runs it once per pause in typing, not once per search, and also matches site and feed descriptions, which are longer to scan than titles.
  *Measured 2026-11-01* (#449, on a dev container with about 1,300 sites and feeds): 5–11 ms per search request while typing, 3–8 ms of it the query.
  Since #739, the same statement groups the sites on shared hosts: it adds a `regexp_replace` of each matching path-scoped site's title and a count over the matches, but no query, and the limit no longer bounds how many matches are read before it applies (it never did for the scan).
  *Signal:* search latency growing with the number of sites and feeds, or `/discover?q=` requests while typing taking over 100 ms.
  *Fix:* `pg_trgm` or full-text search, with an index, planned in #451.
- [ ] **Signup matches the waitlist's site names by scanning every site's title** (#640).
  `SiteRepository.MatchForSignup` compares `lower(btrim(title))` with up to 10 names, which no index has, so each signup with a waitlist answer reads every site once (addresses use `sites_host_key`).
  *Measured 2026-11-25* (#640, 100,000 sites on a dev container): about 55 ms per signup.
  *Signal:* sites pass about 500,000, or signups take over half a second.
  *Fix:* an index on `lower(btrim(title))`.
- [ ] **Infinite scroll keeps every page in the DOM** (#155, #159).
  A long read appends a page of rows at a time and never removes any, so style, layout and memory grow with every page, and phones feel it first; the motion batch (#507) adds animations to those pages.
  *Signal:* scrolling, pressing or opening an article gets janky after many pages on a mid-range phone (long style and layout tasks in DevTools' Performance panel), or testers report it.
  *Fix:* `content-visibility: auto` with `contain-intrinsic-size` on rows, checked against Back's anchored position; or drop rows far above once the URL has moved past them.
- [ ] **Timeline cost per followed feed** (#404).
  `ListTimeline` reads each subscription's newest page of entries from `articles_feed_timeline_idx` and merges them, so a page costs about one index scan per followed feed (about 0.2 ms each), however deep the page or long the history.
  *Signal:* `/` p95 rising with subscription count, or Home page 1 over 100 ms for heavy readers.
  *Measured 2026-10-27* (#404, #388's seed, on a dev container): Home page 1 for 300 subscriptions 54–76 ms (19,590 buffers, 13,618 rows read), page 20 the same; for 30 subscriptions 6–9 ms.
  Before, they took 1,187 ms and 243 ms.
  #455 grouped what arrived since the reader's last look ahead of the rest, one statement per group; #494 replaced that with the reader's own rows, read first, and when they fill the page each feed's scan is bounded below the last of them, so a reader's first pages read only each feed's recent entries.
  *Measured 2026-10-31* on a prototype (#438, same seed, Postgres 16, warm cache), Home page 1 for 300 subscriptions: 34–41 ms today; grouped, 3.0 ms back after a night, 5.3 ms after 4 days, 4.7 ms on a reload, but 27 ms back after 35 minutes, when the page also needs older articles, and 39 ms for pages below the line (36 ms today).
  *Measured 2026-10-31* with #455 (`make db/loadseed`, now with `created_at` up to an hour after `timeline_at`; Postgres 16 on a dev container, warm cache), Home page 1 for 300 subscriptions: 43–46 ms ungrouped; grouped, 5.1 ms back after a night (1,584 buffers), 7.4 ms after 4 days, 6.7 ms on a reload, but 37 ms back after 35 minutes (group 0's scan reads 304k rows to skip what arrived) and 49 ms just below the line; for 30 subscriptions 3–10 ms in every case.
  *Measured 2026-11-02* on a prototype of #491's per-reader rows (same seed, plus each user's 500 newest rows of the last 7 days; Postgres 16 on a dev container, warm cache), Home page 1 for 300 subscriptions: 79 ms with today's query ungrouped, 5.2 ms grouped back after a night and 52 ms back after 35 minutes; with the rows, 4.6 ms whenever the reader has a page of rows (1.2 ms for the rows, 3.4 ms for the articles without a row above the last of them), and 7–17 ms back after 1 to 8 days, when the rows stop 6 hours after the last look; for 30 subscriptions 1.7 ms.
  *Measured 2026-11-03* with #494 (`make db/loadseed`, now with each seeded user's mark and their newest 500 rows of the last 7 days; Postgres 16 on a dev container, warm cache, two runs), Home for 300 subscriptions: page 1 5.9–6.6 ms (1,584 buffers; `main` before #494: 47–48 ms, 19,500 buffers), page 5 6.0 ms, page 20 66–70 ms (`main`: 48–52 ms); for 30 subscriptions page 1 5.7–8.5 ms and page 20 10–14 ms (`main`: 6.5–12 ms and 6.4–10.5 ms).
  *Fix:* #494's per-reader rows fixed the first pages; pages past the rows keep this cost (the next entry).
- [ ] **First page past a reader's rows** (#494, planned in #491).
  Past a reader's newest 500 or so rows, a page is #404's per-feed query again, and each feed's scan also skips the articles that have a row, which can't be an index range: since #502, by checking each against the reader's article IDs, hashed once per query, rather than with a lookup each.
  *Measured 2026-11-02* on the prototype above: 75 ms for 300 subscriptions (today's page 20: 76 ms) and 10.7 ms for 30 (8.8 ms).
  *Measured 2026-11-03* with #494 (same seed and container as the entry above): 65–67 ms for 300 subscriptions, against 48–52 ms for `main`'s page 20 before #494, so slower than planned: 44,000 buffers to `main`'s 19,500, of which the lookup per scanned article (9,300 of them) reads 18,700; 9–14 ms for 30 subscriptions (`main`'s page 20: 6.4–10.5 ms).
  *Measured 2026-11-03* with #502 (`make db/loadseed`, Postgres 16 on a dev container, warm cache): 33–36 ms and 20,450 buffers for 300 subscriptions, against 39–43 ms and 43,900 before it and #404's page 20 on the same container (before #494) at 29–30 ms and 19,650; with 500,000 rows of 1,000 other readers in `timeline_entries`, 33–35 ms and 20,900 buffers (54,600 before); with the reader at 1,500 rows, 33–36 ms and 20,600 buffers (44,100 before); 5–6 ms for 30 subscriptions; page 1 unchanged at 4–5 ms.
  What's left over #404's cost is the copy check's lookup of each earlier copy's row (about 500 lookups, 1,500 buffers).
  *Signal:* the first page past the rows slower than #404's page 2, or readers paging that deep often (`/` requests with a `before` older than a day).
  *Fix:* keep more rows (a higher `rss.MaxEntries`), then rows for every article, the full per-reader table #491 decided against (a backfill on every subscribe and import).
- [ ] **Trimming at every visit start** (#495, planned in #491).
  `MarkSeen` deletes a reader's rows past what's kept at the start of each visit: a few hundred rows a visit for a heavy reader, so `timeline_entries` churns and needs vacuuming.
  *Measured 2026-11-02* on the prototype above: 4–8 ms to trim a reader's 800 rows to 500.
  *Measured 2026-11-03* with #495 (`make db/loadseed` plus 1,000 readers of 500 rows each, 501,000 rows taking 115 MB; Postgres 16 on a dev container, warm cache, the prepared statement's generic plan): 0.8–1.1 ms to trim the 300-subscription reader's 800 rows to 500, and about 1.0 ms to 200.
  *Signal:* dead tuples or bloat on `timeline_entries` (`pg_stat_user_tables.n_dead_tup`, its size well over 224 B a row), or autovacuum falling behind on it.
  *Fix:* trim only once a reader is well past `rss.MaxEntries`, or in batches.
- [ ] **Filtered timelines read past many articles** (#356, #359, #360).
  Keyword matches (`~*` over title, page title and excerpt) can't use an index, and Postgres can't estimate how many articles they match, so a page that matches few articles reads many to fill 30 rows.
  *Signal:* `/timelines/{id}` p95 above `/`'s, or `EXPLAIN ANALYZE` reading far more rows than the page returns.
  *Measured 2026-10-26* (#388, same seed): page 1 of every filtered timeline read all 748k articles to return 31: Tag only 258 ms, Quiet posters 267 ms, Media 160 ms, Words (3 words in 1% of titles) 898 ms.
  *Measured 2026-10-27* (#404's per-feed query, same seed): Tag only 8–14 ms, Quiet posters 39–52 ms, Media 31–66 ms (the planner hash-joins `feeds` inside each subscription's loop), Words 1,286–1,527 ms (it reads all 324k subscribed articles, now with the earlier-copy check on flagged ones).
  Only words are left.
  #482 gives every new account a Quiet posters timeline, so the rate filter's query runs for everyone who opens that tab, not only those who made one.
  *Fix:* "Word filters from a full-text index" under Filtering and timelines.
- [ ] **A write on every timeline view** (#397, #493, #498, planned in #491).
  Each timeline page reads the user's `timeline_marks` row (a primary-key lookup), and the "seen" beacon (`seen-beacon.ts`) reports when a timeline page is shown as well as when it's hidden (#493), and every 10 minutes while it's being used (#506); each report upserts the user's `timeline_marks` row and the timeline's `timeline_lines` row (#498), so every timeline view writes at least twice, plus six times an hour of reading.
  *Signal:* `MarkSeen` in `pg_stat_statements` totals, `timeline_marks` updates showing up in row-lock waits or WAL volume, or bloat on `timeline_marks` from frequent updates of the same rows.
  *Fix:* skip a report that changes nothing (the same position, `seen_at` under a minute old), report at most once a minute per page, or batch them in the browser.
- [ ] **Deleting a timeline scans `timeline_lines`** (#498).
  `timeline_lines.timeline_id` has no index of its own (its unique index leads with `user_id`), so the `ON DELETE CASCADE` from `timelines` reads the whole table, up to 21 rows per user.
  *Signal:* timeline deletes slow in the request logs, or that cascade's scan in `pg_stat_statements` totals.
  *Fix:* a composite foreign key on `(timeline_id, user_id)`, like `timeline_tags`, whose cascade the unique index serves, or an index on `timeline_id`.
- [ ] **Timeline tabs on every Home view** (#356).
  The tab row adds one small indexed query (`TimelineRepository.List`) to `/` and each timeline page.
  *Signal:* it shows up in `pg_stat_statements` totals.
  *Fix:* keep the tab list in the session until a timeline changes.
- [ ] **Home's last page reads the reader's subscriptions** (#639).
  For the end line, the last page of Home (every first page of an account with fewer than 30 articles) runs `SubscriptionRepository.Following`, one aggregate over the reader's subscriptions joined to their feeds and sites, as does an empty Home on each check while it's getting the latest (every 3 s for a minute).
  *Signal:* `Following` in `pg_stat_statements` totals, or Home's p95 rising for readers with hundreds of feeds.
  *Fix:* count sites only for the end line (`count(DISTINCT f.site_id)`, no names), or keep the count in the session until a subscription changes.
- [ ] **Tag page checklist is unpaginated** (#351, #356).
  A tag's page, and also the timeline form, list all of a user's subscriptions as checkboxes, like My feeds.
  Saving a tag posts every ticked feed's ID (43 bytes each), so past about 1,500 ticked feeds the form outgrows `decodePostForm`'s 64 KiB and gets a 413.
  *Signal:* users with hundreds of subscriptions, or those pages' p95 rising.
  *Fix:* with My feeds' fix, plus a filter box over the list.
- [ ] **Starred timelines read all of a user's stars** (#358).
  With Show limited to tags, `ListStarred` walks the user's stars by `starred_at` and drops those outside the filter, like the Saved search.
  Fine for hundreds of stars.
  *Signal:* starred-only timelines slow for users with thousands of stars.
  *Measured 2026-10-26* (#388, 2,000 stars): showing all feeds, page 1 reads 31 stars (1.8 ms, 286 buffers); limited to a tag of 5 feeds, it walks all 2,000 stars to return 3 (11.6 ms, 14,030 buffers).
  Not a risk at this scale: the cost grows linearly with the user's stars, so it nears 100 ms around 17,000 stars.
  *Fix:* join from the filter's feeds instead, or index stars by feed.
- [ ] **Shared feeds polled by other readers** (#381).
  Every request for a shared timeline's Atom feed runs its owner's timeline query, anonymously, and feed readers poll every 15–60 minutes; a link that spreads multiplies that.
  (The landing page only reads the timeline row.)
  `ETag`, 304s and `Cache-Control: public` cut the bytes, not the query.
  *Signal:* `/shared/` requests in the logs, their latency, or `ListShared` in `pg_stat_statements`.
  *Measured 2026-10-26* (#388): `ListShared` for a shared Words timeline takes 852 ms and reads 72,095 buffers (all 748k articles) on every request, since it's the owner's timeline query, so each poll costs nearly a second of database time.
  *Measured 2026-10-27* (#404): still 1,256–1,433 ms (39,017 buffers, 324k rows read), since #404 doesn't speed up word filters; a shared timeline without words costs what its owner's timeline does (tens of milliseconds).
  A cache still bounds what polls cost.
  *Fix:* an in-memory cache per token (keyed by the timeline's `updated_at` and newest article), a CDN in front of `/shared/`, or a per-IP limit.
- [ ] **Sanitizing article HTML on every view** (#151).
  `sanitize.HTML` parses and renders the article with `x/net/html`, then bluemonday parses it again, on each article page view; cost grows with the size of the HTML, which feeds don't bound.
  #719, #721 and #723 add passes over the parsed tree (ids and links, lazy images, headings), each linear in its size.
  #723's `outline` is two of them: one collecting the ids, one over the headings.
  *Signal:* article page p95 latency or CPU rising, especially for long articles.
  *Fix:* cache the sanitized HTML per article (keyed by a policy version, so a policy change still applies everywhere), or cap the HTML size we render.
- [ ] **The contents list reads every heading's position while scrolling** (#723).
  On wide screens `contents.ts` reads the top of each heading in the list once a frame during a scroll; an article's headings aren't bounded, so a very long one could make scrolling janky.
  *Signal:* INP or long-animation-frame reports on article pages, or a slow scroll by hand on an article with hundreds of headings.
  *Fix:* an `IntersectionObserver` on the headings instead, or a cap on the headings listed.
- [ ] **Read writes on article views** (#156, #158).
  Opening an article page, and each click through to the original, runs an `INSERT … ON CONFLICT DO NOTHING` on `reads`.
  *Signal:* `MarkRead` in `pg_stat_statements` totals, or lock waits on `reads`.
  *Fix:* skip the insert when the page already knows the article is read, or batch writes.
- [ ] **Copy flag on every save** (#404).
  `saveArticles` runs one more statement per save: an indexed `UPDATE` that flags the saved articles' copies by `canonical_url`.
  *Signal:* `saveArticles` slower in the refresh logs, or that `UPDATE` in `pg_stat_statements` totals, especially for feeds that resend many edited items.
  *Fix:* only check the URLs of inserted rows and of updates that changed `canonical_url`.
- [ ] **`ReadArticleIDs` on every list page** (#156, #161).
  One query per timeline or feed page, matching reads across copies by `canonical_url` (#161).
  Saves add `SavedArticleIDs` (#299), stars add `StarredArticleIDs` (#349) and icons add `IconHashes` (#305), each one more query per page with the same shape.
  #789 shares the first three's code (`markedArticleIDs` in `internal/psql/marks.go`) but keeps their three queries.
  *Signal:* they show up in `pg_stat_statements`, or slow for users with many reads or saves.
  *Fix:* fold them into the page's main query, or store the canonical URL on `reads` and `saves`.
- [ ] **Saved search scans with `ILIKE`** (#301).
  Search within Saved matches `%q%` against each of the user's saved articles.
  Fine for hundreds of saves.
  *Signal:* `/saved?q=` latency rising for users with thousands of saves.
  *Fix:* `pg_trgm` or full-text search, chosen with the site search's (#451).
- [ ] **Discover's search reads per pause in typing** (#645, #666).
  Each pause reads the reader's subscriptions (an `ILIKE` scan of them, up to 6) and the sites (the "Search scans with `ILIKE`" entry, up to 12), ordered by match quality: the suggestions.
  Enter runs the full search: those two with up to 51 rows each, their saves (the scan above, 51), and whether they've saved anything (an index probe).
  *Signal:* `/discover?q=` p95 rising on the admin's endpoints page, or any of its queries in `pg_stat_statements`.
  *Fix:* indexes chosen by #451 and #647.
- [ ] **Site icons served from Postgres** (#305).
  Each icon request that misses the browser's cache reads its `bytea` row.
  URLs carry the icon's hash and are cached for a year, so repeat views cost nothing, but every new visitor's first timeline asks for up to 30 icons.
  *Signal:* `GetIcon` in `pg_stat_statements` totals, or icon requests in the logs dominating traffic.
  *Fix:* an in-memory cache keyed by hash, or a CDN in front of `/sites/*/icon`.

Data growth:

- [ ] **Articles grow without bound.**
  Raw `summary` and `content` HTML is stored for every article forever.
  *Signal:* `articles` table and index size, slower `ListByFeed` and timeline queries, backup size.
  *Fix:* see "Article retention" under Feed ingestion.
- [ ] **`timeline_entries` grows with readers** (#493, planned in #491).
  Each reader who has ever looked keeps up to about 500 rows, plus what arrives during a visit and the 6 hours after it, at about 224 B a row (the row and its three indexes): about 110 KB a reader, 210 KB for a heavy one, and 110 MB for 1,000 readers.
  Rows of readers who never come back stay until their account or the articles are deleted.
  *Signal:* `timeline_entries` size against the number of readers seen in the last month.
  *Fix:* delete the rows of readers not seen for a month (their articles go back to their shared positions), or article retention.
- [ ] **`reads` grows with every article read** (#156).
  One row per user per article opened, kept until the article is deleted.
  *Signal:* `reads` table and index size.
  *Fix:* article retention (deleting articles cascades to `reads`).
- [ ] **Imports are kept forever** (#302).
  Every upload keeps its `imports` row and a row per feed in the file, only shown on the results page and the last five in Settings.
  *Signal:* `import_feeds` table size.
  *Fix:* delete imports older than 90 days (the results page then says the import is no longer available).
- [ ] **Sessions in Postgres.** scs reads the `sessions` row on every request in the session group and writes it whenever the session changes (flash messages, login).
  `authenticate` then reads the `user_sessions` row joined to `users` (#258, in place of the old `Exists` query) and updates its `last_seen_at` at most once a day.
  Expired scs rows are swept periodically, but they live up to a year (#258), and visitors who aren't logged in get one too as soon as something is stored for them: a flash message after logging out, or the page to return to after login (#262), which crawlers following links to login-only pages would trigger.
  *Signal:* session queries in `pg_stat_statements`, or a `sessions` table much larger than the number of logged-in devices.
  *Fix:* keep the return-to page in a short-lived cookie of its own instead of the session, or a faster store (e.g. Redis) or signed cookie sessions.
- [ ] **In-memory rate limiters.**
  Their maps grow with distinct keys between sweeps and aren't shared between instances.
  The login and signup limits (#182, #183) add maps keyed by client IP and by any submitted email, so a stream of made-up emails or rotating addresses grows them within a window: the sweep only drops expired entries.
  *Signal:* process memory climbing during login floods.
  *Fix:* cap each map and refuse new keys past it, or move the limits to the proxy or edge.
  Revisiting the limiter in general is the "Rate limiter approach" item under Security.
- [ ] **Queued password hashing** (#184).
  Argon2 runs in at most `GOMAXPROCS` slots, and requests beyond that wait in line instead of failing: logins and signups, and from
  #263–#268 password changes, resets, email changes and account deletions, which also
  hash or verify a password.
  *Signal:* slow logins under load, or login requests running past `WriteTimeout`.
  *Fix:* bound the queue and return 503 with `Retry-After` when it's full.

Hosting (once deployed; see Deployment in decisions.md):

- [ ] **Small instance and database.**
  The web service is a Render Starter instance (512 MB, a fraction of a CPU), and Postgres is the smallest paid plan with little storage.
  Argon2 hashing runs at most `GOMAXPROCS` at once (1 here, since Go sizes it to the container's CPU limit).
  The common-password list (#256) adds about 1 MB (the 450 KB file and its 700 KB index).
  *Signal:* Render's memory and CPU graphs near their limits, restarts for running out of memory, slow logins, or database storage above 80%.
  *Fix:* the next instance or database size, or the separate worker process under Feed ingestion.
- [ ] **Email sending limits** (#259, #260).
  Resend's free tier allows 100 emails a day and 3,000 a month, and one mail worker sends one email at a time.
  *Signal:* sends failing with quota or rate-limit errors in the logs, or emails waiting in the outbox for minutes.
  *Fix:* a paid plan, the move to SES (see Accounts), or more mail workers (`-mail-workers`).
- [ ] **Database connections.**
  Each instance opens up to `-db-max-open-conns` connections (default 25), and small Postgres plans allow few.
  Production sets `RSS_DB_MAX_OPEN_CONNS=10`.
  *Signal:* "too many connections" errors, or connections waiting in `sql.DBStats`.
  *Fix:* lower it per instance, or a bigger plan.
