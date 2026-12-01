# Decision brief: how a waiting newsletter confirmation reaches the reader

You're deciding which design Paper Round should build for issue #847. Make the decision and give the reasons for it.

## The product and its rules

Paper Round is a server-rendered RSS reader. The code is at `/home/user/rss`, with its rules in `CLAUDE.md` and the reasons behind them in `docs/decisions.md`.

What matters here:

- **Reading is a timeline, not an inbox.** There are no unread counts, badges, "N new" indicators or "mark all read" ("Reading" in `docs/decisions.md`).
- **The look.** It reads like a paper: the logo's ink, sky and sunrise. Sunrise (orange) marks the current place: the rail's edge and the tab underline. The accent (blue) marks links, and it's the color Settings › Newsletters already uses for what a held email needs.
- **Themes, layouts, widths.** Every page must work in Light and Dark, Headlines and Cards, and at desktop and phone widths.
- **Tabs.** Home has timeline tabs ("All feeds", "Quiet posters", "Starred", and the reader's own). My feeds has kind tabs (All, Websites, Newsletters).
- **The notice spot.** Home has one spot above the first article. A flash wins it, then the confirm-your-email notice.
- **Rules approved for a related row** (#836: actions on their own line at every width; the same parts in the same places in every state; only controls the app already uses), and new visual devices need a reason.
- Read "Newsletters" in `docs/features.md` and `docs/decisions.md`, and issue #847 (`gh api repos/grodier/rss/issues/847 --jq .body`). Decisions there can be changed if the result is better; say which ones your choice changes.

## The problem

A reader signs up to a newsletter on a publisher's site with their Paper Round address. Many newsletters send a confirmation email, and no issue arrives until its link is opened.
Paper Round never opens it for them, since anyone who knows the address could otherwise sign them up to anything.
Today the confirmation waits in Settings › Newsletters, where readers don't look.

Where readers are when it lands (usually within a minute):

1. Signed up from a site's page in Paper Round: back on that page.
2. Copied the address from My feeds › Newsletters: back on My feeds.
3. Signed up somewhere else entirely: next time they open Paper Round, on Home.
4. Gmail forwarding setup: Gmail's own confirmation, which belongs to setting up the address in Settings.

The owner's notes from reviewing earlier rounds:

- The planning prototype's notice took four lines on a phone, and its buttons crowded the text.
- A notice on Home raises the question of which timeline tab it belongs under, since it's unrelated to any of them and hiding it on some tabs makes it hard to find.
- An indicator for something that needs the reader's action should stand out. The owner found the sunrise dot more noticeable than the blue one.
- A dot should not disappear before the reader acts.
- Confirming in one tap is valued.
- The site page that shows the confirmation where the reader signed up is valued.
- Two different patterns (this and the confirm-your-email notice) need a reason, or one should become the other.
- The owner is open on whether Home should show anything.

An independent design review of the earlier, wider set of options is in `../review/FEEDBACK.md` (its option numbers refer to that earlier set, in `../review/`). The changes below respond to it.

## What all three remaining options share

All three were built after the review, in the real app:

- **One component for a waiting confirmation**, used in My feeds (All and Newsletters tabs, under "Waiting for you"), on the site page, and in compact form in Home's notice:
  - the newsletter's name, which opens the email's own page (where Dismiss and Block are);
  - one sentence with the host Confirm opens;
  - two actions on their own line.
- **Confirm depends on where the sign-up started.**
  - The reader pressed Sign up in Paper Round, recorded by making Sign up a small POST that redirects (simulated in the prototype by a cookie; not built): Confirm is the primary button, beside See the email.
  - Otherwise: the sentence says "If you signed up…", and Confirm and Not mine have equal weight. So confirming isn't the easiest path for a sign-up someone else made.
  - Confirm opens the publisher's page in a new tab through a POST that records it. It works in every browser, unlike `ping`.
- **After Confirm, the row says "Opened <host>"**, with Open again and See the email. It doesn't claim "Confirmed", since the app only knows the link was opened. It stays until the first issue arrives (which already clears it) or 14 days pass.
- **The site page's newsletter row:**
  - keeps its sentence about the newsletter in every state;
  - adds "Waiting for its email…" after Sign up;
  - shows Confirm and See the email when the email arrives;
  - shows "Opened…" with Open again after Confirm.

  Its shape doesn't change between states.
- **Settings' Newsletters row** keeps the address and adds one line per waiting item.
- **Accessibility.** Confirm's accessible name says the host and that it opens a new tab. The ↗ is hidden from screen readers.

## The options

- **Option A: a notice on Home, no dots.**
  - The notice is in the notice spot on every Home tab, outlined with no fill so it reads the same in Light and Dark.
  - It holds both requests when both apply: the confirm-your-email request and the newsletter one, separated by a rule. Neither hides the other.
  - The newsletter part shows the newest confirmation, says how many more wait in My feeds, and offers Confirm and Not mine (or See the email), plus Hide. Hide hides it from Home only; it still waits in My feeds.
  - The confirm-your-email notice moves to the same layout: sentence, then Resend and Change address.
- **Option B: dots, nothing on Home.**
  - A dot on My feeds in the navigation (the rail on desktop, the tab bar on phones) and on the Newsletters tab, while a confirmation waits and hasn't been opened.
  - Gmail's forwarding confirmation puts the dot on the Settings avatar instead.
  - The dot sits outside the tab's underline and stays on the open tab until the reader acts.
  - Shown in the accent (blue) and in a darker sunrise (`--brand-strong`, chosen for contrast).
- **Option C: dots, plus a notice on the first Home visit.**
  - Option B's dots.
  - Option A's notice, but only on the first Home view after a confirmation arrives. Later Home views show only the dots.

## Screenshots

They're in this directory, taken from the running app. Read them with your image tool.
Names are `<page>_<width>_<theme>[_cards].png` (1280 is desktop, 390 is a phone at 2×).

Per option folder:
- Home ("home-all-feeds", "home-starred-tab");
- My feeds' tabs;
- Settings;
- `two-waiting/`;
- `email-unconfirmed/`: the reader's own email isn't confirmed;
- `after-confirm/`;
- `signed-up-in-paper-round/`: Confirm as the primary button;
- `gmail-forwarding-also-waiting/` (options A and B).

Elsewhere:
- `option-c-later-home-visits/`;
- `site-page/`, with before-sign-up, after-sign-up, arrived and after-confirm;
- `nothing-waiting/`;
- `held-email-page/`.

The app is running at http://localhost:8080 if you want it. Log in as `alex@example.com` with password `paperround-dev-1`. Set cookies: `proto` = `na` / `nb` / `nc`, optionally `proto_dot=sunrise`, `proto_prov=signed-up`, and `proto_state=opened` or `first-visit`.
Judge from the screenshots, code and docs; don't read the git log or commit messages.

## What to produce

Write `DECISION.md` in this directory:

1. **The decision:**
   - one of A, B or C (or a specific combination, if you can justify it);
   - the dot's color, if your choice has a dot;
   - the confirm-your-email notice's layout.
2. **The reasons,** weighed against the problem's four paths, the owner's notes, the app's rules and the review's findings.
3. **What the decision costs:**
   - the decisions in `docs/decisions.md` it changes;
   - risks;
   - what to watch in testing.
4. **Remaining changes the chosen design still needs before it ships,** with the screenshot each is visible in.
5. **A suggested split into issues or PRs.**

Be decisive. End your final message with the decision and the three strongest reasons, in under 250 words.
