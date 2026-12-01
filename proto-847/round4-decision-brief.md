# Decision brief: how a waiting newsletter confirmation reaches the reader

You're deciding which design Paper Round should build for issue #847, and settling the open questions below. Make the decisions and give the reasons for each.

## The product and its rules

Paper Round is a server-rendered RSS reader. The code is at `/home/user/rss`, with its rules in `CLAUDE.md` and the reasons behind them in `docs/decisions.md`. Every page works without JavaScript.

What matters here:

- **Reading is a timeline, not an inbox:** no unread counts, badges, "N new" indicators or "mark all read" ("Reading" in `docs/decisions.md`).
- **It reads like a paper.** Sunrise (orange) marks the current place; the accent (blue) marks links.
- **Every page must work** in Light and Dark, Headlines and Cards, at desktop and phone widths.
- **Home has timeline tabs; My feeds has kind tabs** (All, Websites, Newsletters).
- **Home has one notice spot above the first article.** A flash (the result of the last action) wins it today, then the confirm-your-email notice.
- **Rules approved for a related row** (#836): actions on their own line at every width; the same parts in the same places in every state; only controls the app already uses. New visual devices need a reason.
- Read "Newsletters" in `docs/features.md` and `docs/decisions.md`, and issue #847 (`gh api repos/grodier/rss/issues/847 --jq .body`). Decisions there can be changed if the result is better; say which ones your choices change.

## The problem

A reader signs up to a newsletter on a publisher's site with their Paper Round address. Many newsletters send a confirmation email, and no issue arrives until its link is opened.
Paper Round never opens it for them, since anyone who knows the address could otherwise sign them up to anything.
Today the confirmation waits in Settings › Newsletters, where readers don't look.

Where readers are when it lands (usually within a minute):

1. Signed up from a site's page in Paper Round: back on that page.
2. Copied the address from My feeds › Newsletters: back on My feeds.
3. Signed up somewhere else entirely: next time they open Paper Round, on Home.
4. Gmail forwarding setup: Gmail's own confirmation, part of setting up the address in Settings.

## The owner's notes and questions

Earlier rounds:

- A notice must not take four lines on a phone or crowd its text with buttons.
- A Home notice raises the question of which timeline tab it belongs under.
- An indicator for something that needs action should stand out, and should not disappear before the reader acts.
- One-tap Confirm is valued, and so is the site page showing the confirmation where the reader signed up.
- Two patterns (this and the confirm-your-email notice) need a reason.

This round:

- What happens when a reader starts out and signs up to several newsletters at once? A long list feels like a mistake.
- Can they be dismissed, and what happens if they are?
- Would ✕ rather than a Hide button shorten the button row?
- Is a slider of notifications better, or is this more reason not to put them on Home?
- If they're notifications, should they stand out more on the timeline? Without more style, does the notice need a divider so it doesn't look like part of the top post, or is a border enough?
- How long should the site page's state after Confirm last? Always seeing it would be odd.
- What's the difference between Open again and See the email, and why open again once confirmed?
- What does Not mine actually do?

## Two independent reviews

They're in `../review/FEEDBACK.md` and `../review4/FEEDBACK.md`. Each reviewed an earlier set of options and gave feedback without recommending. The changes below respond to both.
A third option from earlier rounds, a dot on My feeds in the navigation and on the Newsletters tab, was criticised in both reviews: it reads as an unread badge, says nothing on its own, is tiny on desktop and needs a query on every page. It's not rebuilt here, but you may bring it back if you judge it better.

## What both options share (rebuilt this round)

- **My feeds** (All and Newsletters tabs): a "Waiting for you" group above the search box. Its head says once: "Confirm each on its publisher's page, and its issues arrive as a feed."
- **Each row** has:
  - the newsletter's name, which opens our copy of the email, where Dismiss and Block are;
  - one sentence for its state;
  - its actions on their own line: Confirm ↗ and Dismiss.
- **The state sentences,** the same wherever the confirmation appears:
  - **Signed up somewhere else:** "Arrived today. If you signed up, confirm on <host>."
  - **Pressed Sign up in Paper Round:** "You opened its sign-up page today. Confirm on <host>.", with Confirm as the primary button. Recording that press means making Sign up a small POST that redirects; the prototype simulates it.
  - **After Confirm:** "Finish confirming on <host>, and its issues arrive in Home. Didn't finish? Open it again." The last part is a link, not a button. The row keeps Dismiss, and stays under the same head, mixed with waiting rows.
- **What the actions do:**
  - **Confirm ↗** posts to our route in a new tab, which records that it was opened and redirects to the publisher's link.
  - **Dismiss** is one name for one action, as on the email page. It removes the confirmation from every list. Ignoring a double opt-in link is refusing it, so nothing else needs to happen.
  - **"Open it again"** is only for a reader who didn't finish (a closed tab, a CAPTCHA).
  - There's no separate "See the email" button; the name is the link.
- **The site page's newsletter row** keeps one sentence (in the row's hint style) and an action line in every state:
  - **after Sign up:** the sentence adds "Waiting for its email: Confirm shows up here when it arrives." Copy your address and Sign up stay;
  - **arrived:** Confirm ↗ and Dismiss;
  - **after Confirm:** "Finish confirming…", with Copy and Sign up back;
  - **after the first issue arrives:** "You get it by email. Its issues arrive in Home." with Go to its feed.
- **Lifetimes, not yet built:**
  - "after Sign up" lasts a day;
  - "after Confirm" lasts until the first email from it arrives (many platforms send a welcome email within a minute) or 14 days pass;
  - "after the first issue" lasts a day, then the plain row comes back.
  - Refreshing the row when its tab regains focus (`visibilitychange`, one request) would update the tab the reader returns to. That's a progressive enhancement, not built.
- **Settings' Newsletters row** shows the address, plus one accent line naming the first waiting confirmation "and others".

## The options

- **Option P: a notice on Home** that stays until the reader acts or closes it.
  - It sits in the notice spot on every Home tab: a frame with a stronger border, a small "Waiting for you" label, and more space below it before the first article.
  - **One confirmation:** its sentence and Confirm ↗.
  - **Several:** two names and "and others are waiting for you to confirm", with Confirm in My feeds. No count, no list on Home.
  - **✕** hides it from Home until another confirmation arrives; it still waits in My feeds. Dismiss isn't in the notice, so ✕ can't be mistaken for it.
  - **The confirm-your-email request** shares the frame, under its own sentence with Resend and Change address.
- **Option F: a one-time flash on the next page the reader loads** after a confirmation arrives, whatever page that is: "<name> (and others) sent a confirmation to your address. Confirm in My feeds".
  - It uses the existing flash.
  - Home is otherwise untouched, and nothing stays.
  - Recording that the flash was shown is a write on a GET, which the code rules allow only as documented upkeep.

## Screenshots

They're in this directory, taken from the running app. Read them with your image tool.
Names are `<page>_<width>_<theme>[_cards].png` (1280 is desktop, 390 is a phone at 2×).

- **Per option** (`option-p`, `option-f-first-page-after-arrival`):
  - Home, the Starred tab, My feeds, Settings and Saved;
  - Cards;
  - `two-waiting/`, `five-waiting-first-start/`, `email-unconfirmed/` and `signed-up-in-paper-round/`.
- `option-p/after-close-on-home/`.
- `option-f-later-pages/`.
- `shared/`: after-confirm, and after-confirm-with-another-waiting.
- `site-page/`: before-sign-up, after-sign-up, arrived, after-confirm, after-first-issue.
- `nothing-waiting/` and `held-email-page/`.

The app runs at http://localhost:8080. Log in as `alex@example.com` with password `paperround-dev-1`. Set cookies: `proto` = `pa` (P) or `pf` (F), optionally `proto_prov=signed-up`, and `proto_state` = `opened`, `flash`, `hidden`, `waiting` or `subscribed`.
Judge from the screenshots, code and docs. Don't read the git log, commit messages, or anything under `/home/user/rss/proto-847/`.

## What to produce

Write `DECISION.md` in this directory:

1. **The decision:** P, F, or a specific combination you can justify (bringing back the dot only with reasons that answer both reviews).
2. **An answer to each of the owner's questions** from this round, as decisions.
3. **The reasons,** weighed against the four paths, the owner's notes, the app's rules and both reviews.
4. **What the decision costs:** the decisions in `docs/decisions.md` it changes, risks, and what to watch in testing.
5. **Remaining changes before it ships,** with the screenshot each is visible in.
6. **A suggested split into issues or PRs.**

Be decisive. End your final message with the decision, the answers to the owner's questions in one line each, and the three strongest reasons, in under 350 words.
