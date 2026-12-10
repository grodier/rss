# Conventions

The rules for changing Paper Round that no check enforces, for people and coding agents.
Rules a check can enforce are checks instead (`.golangci.yml`, `staticcheck.conf`, the oxlint and Stylelint configs in `web/`, and `internal/lint`'s tests), each failure saying what to do; this file has only judgment calls and process.
Reasons are in [decisions.md](decisions.md), mechanisms in [architecture.md](architecture.md) and [features.md](features.md); each package's doc comment says what it's for.

## Product

- Reading is a timeline, not an inbox: read state is recorded but shown only as a quiet marker on read articles; no unread counts, badges, "N new" indicators or "mark all read" ("Reading" in decisions.md).
- It looks like a paper, not a social app: headline-led article rows, barely rounded corners, the logo's ink, sky and sunrise.
  Every page must look right in each theme (System, Light, Dark) and each article layout (Headlines, Cards; [ADR 1](knowledge/adr/0001-two-article-row-layouts.md)), and no page scrolls sideways at 320 px or wider.

## Prototype stage

- Pre-alpha, but production data is kept ("Pre-alpha testing" in decisions.md).
- When new work replaces behavior, change or remove the old code: no compatibility shims, fallbacks or special cases for rows or flows the old code produced; question issues and plans that ask for legacy support.
- Once past alpha, every compatibility path needs a plan for when and how it goes.

### Schema changes

- Every change is a **new** goose migration (`make db/migrations/new name=<name>`) that also migrates the existing rows it affects; CI refuses edits to migrations on `main` and duplicate versions.
- A migration works with the version still running during a deploy: add a column or table before code uses it, drop it only after code stops.
- If two branches add the same version, the one merging second renumbers; merge the latest `main` just before merging a branch that adds a migration.

## Code conventions

- Routes live in `internal/server/router.go`; logged-in routes go in the `requireAuthentication` group (a new public route goes on `TestRoutesRequireAuthentication`'s list).
- A record's UUID in the URL is read with `s.uuidParam`; a feed or article named in the URL is loaded with `s.visibleFeed`/`s.visibleArticle`, never by ID alone, so another reader's owned feed is a 404 ("Owned feeds are private" in architecture.md).
- GET handlers don't write, except idempotent upkeep documented at the call site.
- Forms: a struct with `form` tags embedding `validator.Validator`, decoded with `s.decodePostForm`, re-rendered with **422** when invalid; fields follow `login.html`'s markup (error after the input, `aria-invalid`, `aria-describedby`, `autofocus` on the first error, `role="alert"` for non-field errors).
- Outbound HTTP to user-influenced URLs goes through `internal/fetch` (`s.services.Fetcher` in handlers).
- Repositories map driver errors to the sentinels in `internal/rss/errors.go`, checked with `errors.Is`; a statement that must change one row runs with `execOne`.
- Templates are standalone pages; shared fragments are `{{define}}` blocks in `templates/partials/`; a page whose main content is empty is the `empty-state` partial, an empty secondary list a quiet `<p class="empty">`.
- Lists are sections separated by dividers; cards are only for previews of something elsewhere.
- Article rows have one markup (`partials/article_row.html`) and two layouts in `rows.css`; a change to them is made and checked in both, on every kind of page that lists articles, at desktop and phone widths.
  Only a row's `.article-card` opens the article and it holds no other link or button.
- Stylesheet partials have one order, listed in `web/app/styles/base.css`, with `press.css` last.
- Motion only adds to a change that has already happened: state, text, `hidden` and focus change at once, and what motion shows is also in the markup or a live region; flourishes are kept for rare moments (starring, the sunrise), busy indicators wait for `--delay-busy`, and no message dismisses itself (a time limit on reading fails WCAG 2.2.1).
- JavaScript is progressive enhancement: every page works without it; one module per enhancement, exporting a setup function the page groups' entries call; nothing runs on import; modules hook onto server-rendered `data-*` attributes.
- Debug panels are read-only and render untrusted text only as escaped text.
- The admin follows these conventions with its own files; code both sites share goes in a package both use, styles in `web/shared`.
- Article HTML is only rendered through `sanitize.HTML`.
- Only the commands handle OS signals; long-running components take a `context.Context` and stop when it's canceled.

## Testing conventions

- Handler tests: `newTestServer(t)` or `newTestServerWith(t, Services{...})` with the fakes in `internal/server/fakes_test.go`; repository tests use a real database (`psqltest.NewDB(t)`, skipped without `RSS_TEST_DB_DSN`).
- DB tests create uniquely named rows (`psqltest.Unique()`), delete them in `t.Cleanup` and never truncate; a test that touches only its own rows calls `t.Parallel()`, one that reads whole tables doesn't, nor do the others in its file.
- A bug fix comes with a test that fails before it.
- Test behavior the app has: when code is removed, delete its tests; no tests that a removed route or function is gone.
- Frontend tests (Vitest, happy-dom) sit next to their module and go through the server-rendered markup hooks; where a module mirrors Go, a Go test writes the fixture both check.

## Before pushing

Merge the latest `main` in first, so the checks see what CI will merge: a new migration number, the bundle budget, new `internal/lint` checks.
`make check` must pass; once warm it takes seconds, because Go's test cache reruns only what changed. Set `RSS_TEST_DB_DSN` so the database tests run too.
CI runs everything (`-race`, a clean database, the builds) and is the real gate: a PR is done only when CI is green.

## Docs

Docs hold only what code can't: reasons (ADRs in `docs/knowledge/adr/`, and decisions.md until #941 empties it), flows that cross packages and invariants that aren't obvious (architecture.md, features.md), and these rules.
Never restate code in them: no user-facing strings, CSS classes, helper or test names, column lists, routes or package lists; the code, its doc comments and the schema's comments are the reference.
So most PRs change no docs; update one only when what it says stops being true:

| File | Update it when |
| --- | --- |
| `README.md` | A prerequisite, setup step or make target changes |
| `docs/architecture.md` | How the process, its workers, an invariant across tables or a security measure changes |
| `docs/features.md` | A flow across packages changes, or a feature's entry points move |
| `docs/knowledge/` | A term's meaning changes (`GLOSSARY.md`), or a choice is hard to reverse, surprising without context, and beat a real alternative (a new ADR, per the plan skill's KNOWLEDGE.md) |
| `docs/decisions.md` | Planning settles a question, a PR makes a choice later work must respect, or a PR deliberately changes a decision (say so in the PR) |
| `docs/backlog.md` | Work is identified but not filed, an item gets an issue (delete it), or a performance risk is found or fixed |
| `docs/conventions.md` | A rule changes; if a check can enforce it, write the check instead |

A look-and-feel choice is recorded in the PR that makes it, once the owner has approved the result, and in an ADR only when it clears the bar above.
One sentence per line; link between docs rather than copying.
Code comments say why, not what or when: no issue numbers (git blame has the history) and no pointers to doc sections (`internal/lint` checks both).

## Git and PR workflow

- Never push to `main`; one issue, one branch (`fix/`, `feat/`, `docs/`, `test/`, `ci/<slug>`, or the branch a session assigns), one PR; branch from the latest `main` and merge it in before opening the PR.
- Keep a PR to its issue and small enough to review in one sitting; if it won't be, stop and propose a split at its seams (a refactor first, a self-contained helper, a second flow, an optional extra), each part merging on its own.
  Note unrelated problems in the PR or the backlog; don't fix them there.
- A PR that changes how the app looks starts as a draft with several options that differ in approach, each justified, one recommended, with screenshots at desktop and phone widths (both layouts for article rows, Light and Dark for colors, short recordings with and without reduced motion for motion), and waits for the owner, unless its issue says no checkpoint is needed.
- PR description: what changed and why, how it was verified (and what couldn't be run), `Closes #N`; a new dependency's one-line justification.
- No Claude session links or `Claude-Session:` trailers anywhere (a public repository; CI checks); `Co-Authored-By:` is fine.
- Not done until CI is green.

## Finding work

Issues are the source of truth.
[Roadmap 2 (#770)](https://github.com/grodier/rss/issues/770) orders the planned work in waves (it continues the full [Roadmap, #385](https://github.com/grodier/rss/issues/385)); the [Admin Roadmap (#560)](https://github.com/grodier/rss/issues/560) does the same for the admin and observability.
Unfiled work and the Performance watchlist are in [backlog.md](backlog.md).

## Writing issues

Start from `.github/ISSUE_TEMPLATE/planned-work.md`, also through the API; it holds the layout.
Size each issue for one reviewable PR with one purpose; state settled decisions as decisions with a one-line reason; give new signatures, SQL and user-facing strings verbatim; name each test and its failure cases.
File it as a sub-issue of Roadmap 2 (or the Admin Roadmap) and update its waves; never add to the full Roadmap (#385).
A planning PR records its decisions in decisions.md, deferred work in backlog.md, and each performance risk (queries without an index, unpaginated lists, writes on page views, polling, per-row loops, unbounded tables) in the watchlist with its signal and planned fix, and doesn't describe unbuilt code in architecture.md or features.md.
