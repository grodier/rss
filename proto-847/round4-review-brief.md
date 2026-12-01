# Design review brief: how a waiting newsletter confirmation reaches the reader

## The product

Paper Round is a server-rendered RSS reader (Go, HTML templates, progressive-enhancement TypeScript; every page works without JavaScript).
The code is at `/home/user/rss`. Its rules are in `CLAUDE.md`, and the reasons behind them are in `docs/decisions.md`.

What bears on this review:

- **Reading is a timeline, not an inbox.** There are no unread counts, badges, "N new" indicators or "mark all read" (`docs/decisions.md`, "Reading").
- **It looks like a paper, not a social app.** It has headline-led rows, barely rounded corners, and the logo's ink, sky and sunrise. Sunrise (orange) marks the current place: the rail's edge and the tab underline. The accent (blue) marks links and what a held email needs on Settings › Newsletters.
- **Every page must look right in each theme (Light, Dark) and each article layout (Headlines, Cards)**, at desktop and phone widths.
- **Home has timeline tabs** ("All feeds", "Quiet posters", "Starred", and any the reader makes). **My feeds has kind tabs** (All, Websites, Newsletters). Newsletters are a kind of feed.
- **Notices.** Home has one notice spot above the first article. Today a flash (the result of the last action) wins it, then the confirm-your-email notice (`internal/ui/templates/partials/confirm_notice.html`).
- **Rules the owner approved for a related row** (#836, a site's newsletter on its page; see "A site's newsletter is a row under its header" in `docs/decisions.md`):
  - actions on a line of their own at every width;
  - the same parts in the same places in every state;
  - tight spacing within a group and clear space between groups;
  - only sizes and controls the app already uses.
- **A new visual device needs a reason** to differ from existing patterns, or it becomes a pattern other places should adopt.

Read "Newsletters" in `docs/features.md` and `docs/decisions.md`, and issue #847 (`gh api repos/grodier/rss/issues/847 --jq .body`).
Decisions there may be revisited if the review finds a better experience; say so where you think one should be.

## The problem

A reader signs up to a newsletter on the publisher's site with their Paper Round address. Many newsletters then send a confirmation email, and no issues arrive until its link is opened.
Paper Round never opens that link for the reader, since anyone who knew the address could otherwise sign them up to anything.
Today the confirmation waits in Settings › Newsletters, under "Waiting for you". Readers don't look there, so confirmations go unanswered.

Where readers probably are when it lands (usually within a minute):

1. Signed up from a site's page in Paper Round (its newsletter row has Copy your address and Sign up, which opens the publisher's page in a new tab): back on the site page.
2. Copied the address from My feeds › Newsletters: back on My feeds.
3. Signed up somewhere else entirely (on a phone, from a link, another day): next time they open Paper Round, on Home.
4. Gmail forwarding setup: Gmail's own confirmation, part of setting up the address in Settings.

## The options

Three options are built as a working prototype in the real app (branch `claude/vibrant-clarke-ml67v3`, mostly `internal/ui/templates/partials/proto_r3.html`, `internal/server/proto.go` and `web/app/styles/partials/waiting.css`; the code calls them `na`, `nb`, `nc`).
The prototype simulates some states with cookies, and the forms behind Hide and the dots do nothing.

### What all three share

- **One component for a waiting confirmation**, used in My feeds (on the All and Newsletters tabs, under a "Waiting for you" list head), on the site page, and in compact form in Home's notice (options A and C). It has:
  - the newsletter's name, which links to the email's own page (where Dismiss and Block are);
  - one sentence with the host Confirm opens;
  - two actions on a line of their own.
- **Two cases, depending on whether the reader pressed Sign up in Paper Round** (meant to be recorded by making Sign up a small POST that redirects; simulated in the prototype):
  - **Pressed Sign up in Paper Round:** "You signed up on its page today…", with Confirm ↗ as the primary button, beside See the email.
  - **Otherwise:** "A confirmation arrived today. If you signed up, confirm on <host> and it arrives as a feed.", with Confirm ↗ and Not mine at equal weight. Not mine posts to the same route as the email page's Dismiss: it marks the confirmation done, which removes it from every list.
- **Confirm ↗** posts to `/settings/newsletters/held/{id}/confirm` in a new tab, which redirects to the publisher's link.
- **After Confirm:**
  - the row reads "Opened <host>. Its first issue shows up here once you've confirmed there.", with Open again ↗ (the same link again) and See the email;
  - the list head becomes "On its way";
  - it's meant to last until the first issue arrives (which clears it) or 14 days pass.
- **The site page's newsletter row** keeps its sentence about the newsletter and adds a line per state, each meant to last as long as the state does:
  - after Sign up: "Waiting for its email…";
  - when the confirmation arrives: Confirm ↗ and See the email;
  - after Confirm: "Opened…", with Open again ↗ and See the email.
- **Settings' Newsletters row** shows the address and one line per waiting item.

### Option A: a notice on Home, no dots

- A notice in the notice spot on every Home tab, outlined with no fill. It holds the confirm-your-email request and the newsletter request in one frame, split by a rule.
- The newsletter part shows the newest confirmation and a link saying how many more wait in My feeds. Its actions are Confirm ↗ and Not mine (or See the email), plus Hide, which is meant to hide it from Home only; it still waits in My feeds.
- The confirm-your-email notice moves to the same layout: its sentence, then Resend and Change address.

### Option B: dots, nothing on Home

- A dot on My feeds in the navigation (the rail on desktop, the tab bar on phones), and on the Newsletters tab outside its underline.
- Both dots show while a confirmation waits and hasn't been opened, including on the open tab.
- Gmail's forwarding confirmation puts the dot on the Settings avatar instead.
- Shown in the accent (blue) and in a darker sunrise.

### Option C: dots, plus the notice on the first Home visit

- Option B's dots.
- Option A's notice, but only on the first Home view after a confirmation arrives. Later Home views show only the dots.

## Questions the owner raised, to weigh

These are open, not settled:

- **First start.** What happens when a reader starts out and signs up to several newsletters at once? Is a long list a mistake, on Home or in My feeds? Can these be dismissed, and what happens if they are?
- **Controls.** Would a ✕ button rather than Hide shorten the button row?
- **Several at once.** Is a slider (carousel) of notifications a better approach? Or is this more reason not to put them on Home?
- **Standing out.** If they're notifications, should they stand out more on the timeline, or is the current treatment best? Without additional style, should there be a divider so the notice doesn't look like it belongs to the top post, or is the border enough?
- **The site page after Confirm.** How long should that state last? Always seeing it would be odd.
- **Open again.** What's the difference between Open again and See the email, and why would anyone press Open again once they've confirmed?
- **Not mine.** What does it actually do? Anything?

Earlier rounds also raised these:

- Which Home tab should a confirmation appear under, given it's unrelated to any timeline's content and that showing it on only some tabs hides it?
- Should an indicator stay while the reader is looking at its place, until they act?
- Should the confirm-your-email notice and this use one pattern or two?
- Is an indicator in the navigation acceptable for something that needs the reader's action, given the "no badges" rule for reading?
- Is one-tap Confirm safe, given anyone can sign up an address?

## The screenshots

They're in this directory, taken from the running app with seeded data. Read them with your image tool.
Names are `<page>_<width>_<theme>[_cards].png`: 1280 is desktop and 390 is a phone (taken at 2×); `_cards` is the Cards layout (others are Headlines).

Per option folder (`option-a`, `option-b-accent-dot`, `option-b-sunrise-dot`, `option-c-first-home-visit`):
- Home ("home-all-feeds", "home-starred-tab");
- My feeds' tabs;
- Settings;
- `two-waiting/`;
- `five-waiting-first-start/`;
- `email-unconfirmed/`: the reader's own email isn't confirmed;
- `after-confirm/`;
- `signed-up-in-paper-round/`;
- `gmail-forwarding-also-waiting/` (options A and B).

Elsewhere:
- `option-c-later-home-visits/`;
- `site-page/`: before-sign-up, after-sign-up, arrived, after-confirm;
- `nothing-waiting/`;
- `held-email-page/`: today's held email page.

The app is at http://localhost:8080 if you need it. Log in as `alex@example.com` with password `paperround-dev-1`. Set cookies: `proto` = `na`, `nb` or `nc`, optionally `proto_dot=sunrise`, `proto_prov=signed-up`, and `proto_state=opened` or `first-visit`.
To keep the review independent, judge from the screenshots, the code and the docs. Don't read the git log, commit messages, or anything under `proto-847/` in the repository.

## What to produce

A thorough design and UX review. **Give feedback, not a recommendation: don't pick or rank options.**

Write it to `FEEDBACK.md` in this directory:

1. **For each option:**
   - what works;
   - what doesn't, with the screenshot it's visible in;
   - concrete changes that would make it better.

   Cover:
   - visual design and consistency with the rest of the app;
   - phone and desktop;
   - both themes and both layouts;
   - copy;
   - accessibility;
   - edge cases: several or many confirmations, the confirm-email notice, after Confirm, a confirmation the reader didn't expect, dismissing.
2. **The owner's questions above, answered one by one** with what the screenshots and the design show, and with the trade-offs of each possible answer. Don't pick an option.
3. **The shared component and states:** the row, its two cases, after Confirm, the site page's states, the Settings row, and the meaning and lifetime of each action (Confirm, Open again, See the email, Not mine, Hide).
4. **Ideas the options don't cover yet,** if any.
5. **Anything in the screenshots that looks broken or unpolished,** with the file name.

Be specific and direct, and severe where it's warranted. End your final message with a short summary of the most important findings.
