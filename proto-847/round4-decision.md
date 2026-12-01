# Decision: how a waiting newsletter confirmation reaches the reader (#847)

## 1. The decision

**Build Option P (a notice on Home that stays until the reader acts or closes it), with the shared rows, site-page states and Settings line, and the changes in section 5.**
Option F is not built, and the nav dot doesn't come back.

In one paragraph: the confirmation is shown where the reader is.
On a site page it's in that site's newsletter row; on My feeds it's a row under "Waiting for you"; anywhere else, Home carries one framed notice above the first article, on every tab, until the reader confirms, dismisses, or closes it with ✕.
Home never lists confirmations: one names it and offers Confirm ↗; several name two "and others" and send the reader to My feeds.
Pressing Confirm takes the notice off Home; the follow-up ("Finish confirming…") lives in My feeds and on the site page only.

Why not F, in short: the owner's own rule is that an indicator for something that needs action "should not disappear before the reader acts", and F is defined by disappearing after one page load, whatever that page is and whether or not it was read.
Why not the dot: both reviews' objections stand (it reads as unread, says nothing, is tiny on desktop, costs a query on every page), and P answers path 3 in words without it.

## 2. The owner's questions, decided

**A reader starting out signs up to several newsletters at once: a long list feels like a mistake.**
Home never shows a list: with two or more waiting, the notice names the two newest and "others", with one button, Confirm in My feeds (`option-p/five-waiting-first-start/home-all-feeds_390_light.png`; no count, as #847 decided).
My feeds is where the list belongs, since each row is a task that becomes a feed, but it shows the three newest rows and puts the rest in a `<details>` disclosure, "More waiting for you" (the control the site page and Discover already use, works without JavaScript), so five confirmations don't push the reader's feeds two screens down (`option-p/five-waiting-first-start/my-feeds-newsletters-tab_390_light.png`).
Settings' row keeps one accent line: the newest "and others" (`option-p/five-waiting-first-start/settings_390_light.png`, already right).

**Can they be dismissed, and what happens if they are?**
Yes, two different ways, with two different controls in two different places:
- **Dismiss** (a row's button on My feeds and the site page, and on the email's page) removes that confirmation from every list, Settings included. Nothing is sent to the publisher and nobody is blocked: an unopened double opt-in link is a refusal. It answers with a flash, "Dismissed <name>. Sign up again if you change your mind." No undo: signing up again sends a fresh confirmation, so a mistaken Dismiss costs one step, not the newsletter.
- **✕** (the Home notice only) hides the notice from Home for every confirmation waiting now; a confirmation that arrives later shows it again. The confirmations still wait in My feeds and Settings until confirmed, dismissed or 14 days old. It answers with a flash, "Hidden from Home. It still waits in My feeds." (plain text, like every flash).

**Would ✕ rather than a Hide button shorten the button row?**
Yes: ✕, as built. It frees the action line for the one real action, and it can't be mistaken for Dismiss because Dismiss isn't in the notice (the name opens the email, where Dismiss and Block are).
It sits in the frame's top corner, on the label's line, never beside the sentence or Confirm; its accessible name and tooltip say "Hide from Home", and its hit area is at least 44 px on phones.

**Is a slider of notifications better, or is this more reason not to put them on Home?**
No slider. It hides items 2…n behind a gesture, needs JavaScript, has known focus and announcement problems, and is a new device nothing else uses.
It's a reason not to put *a list* on Home, not a reason to keep Home empty: Home carries one summary, and the list is in My feeds.

**If they're notifications, should they stand out more? Does the notice need a divider, or is a border enough?**
No more style: no fill, no sunrise (it means "where you are"), no accent frame. The stronger border and the small "Waiting for you" label are enough, and both themes carry them (`option-p/home-all-feeds_390_light.png`, `option-p/home-all-feeds_1280_dark.png`).
No divider: a rule under a frame is a double line. What it needs is space: the gap below the frame must be at least the gap between two rows, in both layouts, so it can't read as part of the top post (today it's tighter on desktop: `option-p/home-all-feeds_1280_light_cards.png`, `option-p/home-all-feeds_1280_dark.png`).
In Cards the frame spans the avatar column, which no card does, and carries a label no card has; with the extra space that is enough to tell it apart (`option-p/home-all-feeds_390_light_cards.png`).

**How long should the site page's state after Confirm last?**
Until the first email from that newsletter arrives, or **one day**, whichever is first; then the row shows the next state ("You get it by email…", for a day) or, if nothing came, the plain row with Copy your address and Sign up, which is what a reader who didn't finish needs anyway.
This shortens the brief's 14 days for the site page only. On My feeds, an opened confirmation keeps its "Finish confirming…" row until its first email, Dismiss, or the held email's 14-day expiry, since My feeds is the list of what's unfinished; it never returns to Home.

**What's the difference between Open again and See the email, and why open again once confirmed?**
There's no See the email any more: the newsletter's name is the link to our copy of the email, wherever the name appears.
"Didn't finish? Open it again" reopens the publisher's confirmation link. It's there because Paper Round never knows a confirmation succeeded, only that Confirm was pressed; the only proof is the first email. A reader who closed the tab, hit a CAPTCHA or got lost in an upsell needs a way back. Once the first email arrives, the state ends and the link goes with it.

**What does Not mine actually do?**
Nothing different from Dismiss, which is why it's gone: one action, one name, Dismiss, everywhere. It marks the confirmation done, so it leaves every list. It doesn't block (Block is on the email's page, for a sender who keeps writing) and sends nothing anywhere.

## 3. The reasons

**Against the four paths.**
1. *Site page:* the row changes state in place: after Sign up, arrived (Confirm ↗ and Dismiss), after Confirm, after the first issue (`site-page/*`). Same in P and F.
2. *My feeds:* the "Waiting for you" rows (`option-p/my-feeds-all-tab_1280_light.png`, `option-p/my-feeds-newsletters-tab_390_light.png`). Same in P and F.
3. *Signed up elsewhere, opens Home later:* this is the only path the options differ on, and the one that needs Home. P meets the reader on Home in words, with the action, on whatever tab they land, and stays until they decide. F reaches them only if the flash lands on a page they read: a reload, an article opened in a hurry, another device, or Saved (`option-f-first-page-after-arrival/saved_390_light.png`) uses it up, and after that nothing outside My feeds and Settings says anything (`option-f-later-pages/home-all-feeds_390_light.png`), which is today's problem again.
4. *Gmail forwarding:* stays in Settings › Newsletters, where the reader is setting it up; Settings' row line names it. Neither option puts it on Home, rightly.

P also escalates naturally: a reader who confirmed on the site page or My feeds never sees the Home notice, because Confirm takes it off Home. Home only speaks to the reader who hasn't acted anywhere else.

**Against the owner's notes.**
- *Not four lines, no buttons crowding text:* the sentence is two lines on a phone, the action has its own line, ✕ sits on the label's line (`option-p/home-all-feeds_390_light.png`).
- *Which tab:* every tab, including an empty one (`option-p/home-starred-tab_390_light.png`): it's about the reader, not a timeline, and the frame plus label make it read as page-level.
- *Stands out and doesn't disappear before the reader acts:* P does both; F fails the second by design.
- *One-tap Confirm and the site page showing it where they signed up:* both kept.
- *Two patterns need a reason:* P makes them one: the confirm-your-email request shares the frame, under its own sentence with Resend and Change address (`option-p/email-unconfirmed/home-all-feeds_390_light.png`). That also ends the problem both reviews found, that the email notice won the spot and hid the newsletter from exactly the new readers who sign up to the most newsletters. F keeps two patterns (a flash and the email notice), and its flash beats the email notice whenever it shows (`option-f-first-page-after-arrival/email-unconfirmed/home-all-feeds_390_light.png`).

**Against the app's rules.**
- *Not an inbox:* P has no count, no badge, nothing in the nav, and no list on Home; it goes when the reader acts or closes it. The dot would break all of that.
- *GET handlers don't write:* P writes only on POSTs (Confirm, Dismiss, ✕). F needs "the flash was shown" written on whatever GET renders it, on every page, a new exception to a rule that today names three.
- *Flashes are plain text and report the last action* (decisions.md, #640): F's flash is a link and reports nothing the reader did; it would take the flash slot from the real result of their last action, or wait behind it. P uses the flash only for its own actions' results.
- *#836's row rules:* sentence, then actions on their own line, the same parts in the same places, only existing controls (outlined button, primary button, ✕ `row-icon-btn`, `<details>`). The frame's border is the only device Home gains, and it's Discover's import card's (an outlined call to action), not a new one.

**Against the reviews.**
Review 1 asked for: words not a dot, the second confirmation visible, the email notice not hiding it, a "didn't sign up?" path, an honest after-Confirm state, accent not sunrise, the Settings address kept. P plus the shared rows answer each (the "If you signed up" sentence in section 5 closes the last gap on Home).
Review 4 asked for: no number (gone: "and others"), more space below the frame and a label (label done, space in section 5), "your address" not ambiguous beside the email request (section 5 drops the phrase), Hide defined (✕ = every waiting confirmation, until a new one), return to the current tab after actions (section 5), an opened state separate from done (built), mixed states under one head (`shared/after-confirm-with-another-waiting/my-feeds-newsletters-tab_390_light.png`), the site page keeping its actions after Sign up (`site-page/after-sign-up/site-page_390_light.png`), and the after-first-issue state (`site-page/after-first-issue/site-page_1280_light.png`).

## 4. What it costs

### Decisions in `docs/decisions.md` it changes (edit each in the implementation PRs and say so)

- **Newsletters, "A waiting confirmation gets one line in the notice spot…, on Home and My feeds" (#847):** becomes a framed notice on Home only (stronger border, "Waiting for you" label, sentence, action line, ✕), and rows under "Waiting for you" on My feeds' All and Newsletters tabs (not Websites). The exception to "no indicators" stays, worded the same: no number, no badge, nothing in the nav.
- **#847's issue decision "✕ hides the notice only… sets `notice_dismissed_at`" per confirmation:** ✕ hides every confirmation waiting now; a later arrival shows the notice again.
- **Newsletters, "Confirming takes a second tap, once per newsletter" and "every decision is made after seeing the email" (#833):** Confirm ↗ is one tap on Home, My feeds and the site page. Safety moves into the sentence ("If you signed up, confirm on <host>") and the button's weight (primary only when the reader pressed Sign up in Paper Round). The email stays one tap away through the name.
- **Newsletters, Confirm's `ping` marks the email done (#833):** Confirm posts to our route, which records that it was opened (not done) and redirects; done stays "a matching newsletter arrives, or it's dismissed, or it expires". The ping goes.
- **Design / First run, "At most one notice above the first article" (#640):** still one notice spot and one frame, but the frame can hold two requests, the email confirmation first.
- **Newsletters, the site's newsletter row (#836):** Sign up becomes a small POST that records the press and redirects; the row's sentence gains states. Its parts and their places don't change.
- **Settings › Newsletters' row:** keeps the address and adds one accent line.

### Risks

- **One-tap Confirm on unexpected mail.** Someone else can sign the address up, and the reader may press Confirm without reading. Mitigations: "If you signed up" in every unexpected sentence, Confirm outlined (not primary) there, the host shown in bold, and the harm is small (one unwanted newsletter, which unfollowing unsubscribes). A lookalike host remains the residual risk; the classifier only holds authenticated mail.
- **Provenance matching misses.** Matching a confirmation to a Sign up press (and to a site's newsletter) on shared sending domains goes through `rss.ConfirmKey`'s address rule; a miss shows the unexpected sentence for an expected sign-up (safe, just less helpful), and the site page stays on "Waiting for its email" for its one day.
- **The tab left behind is stale without JavaScript.** Confirm, Sign up and Open again open a new tab; the page left behind changes only on reload. Acceptable for v1; the `visibilitychange` refresh is the follow-up.
- **A notice ignored for 14 days.** A reader who neither acts nor closes it sees it on every Home view until the held email expires. ✕ is one tap and says where it went; watch whether testers press it.
- **Queries.** One indexed query per Home view (already on the watchlist), plus My feeds and the Settings row; none per page elsewhere. Update the watchlist entry ("The confirmation notice adds a query to Home and My feeds") to name Settings too.

### What to watch in testing

- With a real Substack, beehiiv and Mailchimp sign-up: does the welcome email end "Finish confirming" within a minute, and does provenance match?
- Whether testers read "If you signed up" before pressing Confirm on an unexpected one (send one from a second account).
- Whether ✕ gets pressed, and whether anyone then can't find the confirmation (the flash should prevent it).
- The combined frame for a brand-new reader: do they do both requests, or only the top one?
- Every state in Light and Dark, Headlines and Cards, at 390 and 1280.

## 5. Remaining changes before it ships

1. **The Home notice uses the shared state sentences**, not its own. Today it says "The Overlap is waiting for you to confirm on theoverlap.substack.com." with no "if you signed up" (`option-p/home-all-feeds_390_light.png`), while My feeds says "Arrived today. If you signed up, confirm on …" (`option-p/my-feeds-newsletters-tab_390_light.png`). Use "**<Name>** sent a confirmation today. If you signed up, confirm on **<host>**." and, after Sign up in Paper Round, "You opened **<Name>**'s sign-up page today. Confirm on **<host>**." with Confirm primary (`option-p/signed-up-in-paper-round/home-all-feeds_390_light.png`). This also removes "your address" beside the email request.
2. **Space below the notice at least the gap between rows**, both layouts, both widths (`option-p/home-all-feeds_1280_light_cards.png`, `option-p/home-all-feeds_1280_dark.png`, `option-p/home-all-feeds_390_light_cards.png`).
3. **In the combined frame, ✕ belongs to the newsletter part**, at the top of its section under the rule, named "Hide newsletter confirmations from Home"; the email request can't be hidden, as today (`option-p/email-unconfirmed/home-all-feeds_390_light.png`, where ✕ sits by the frame's label and would seem to close both).
4. **The flashes after ✕ and Dismiss** ("Hidden from Home. It still waits in My feeds.", "Dismissed <name>. Sign up again if you change your mind."), and every action returns to the page and tab it came from (`option-p/after-close-on-home/home-all-feeds_390_light.png` shows none).
5. **My feeds caps the group at three rows**, the rest in a `<details>` "More waiting for you" (`option-p/five-waiting-first-start/my-feeds-newsletters-tab_390_light.png`, `…_1280_light.png`).
6. **The site page's arrived sentence is the shared one**: "Its confirmation arrived today. Confirm on …, and it arrives as a feed." (`site-page/arrived/site-page_390_light.png`) becomes the after-Sign-up sentence of item 1, minus the name the row already has ("You opened its sign-up page today. Confirm on <host>."), and "it arrives" (which can read as the confirmation) goes.
7. **Confirm's accessible name** says what and where: "Confirm <name> on <host> (opens in a new tab)", on every Confirm and Open it again, so a list of several is distinguishable (all row and notice screenshots).
8. **The frame's border holds in Graphite**: check `--border-strong` against the column at 3:1 (`option-p/home-all-feeds_1280_dark.png`, `option-p/home-all-feeds_390_dark.png`).
9. **Lifetimes** as decided in section 2: after Sign up one day; after Confirm until the first email or one day on the site page, until the first email or expiry on My feeds; after the first issue one day.

Not in scope, noted for the backlog: the held email page stacks Confirm and Dismiss on two lines on a phone because the host makes Confirm wide (`held-email-page/held-email-page_390_light.png`); the Starred tab fades under Edit on phones (every Home phone shot).

## 6. Suggested split

Each merges on its own, with its tests and docs, and leaves `main` working.

1. **Confirm records "opened", not done** (refactor the work needs first): a migration adding `held_emails.confirm_opened_at`, `POST /settings/newsletters/held/{id}/confirm` (records, then redirects to the link), the email page's Confirm using it in place of the `ping`, and the "Finish confirming…" sentence on Settings › Newsletters. No design checkpoint (copy only).
2. **My feeds' "Waiting for you"**: the rows on All and Newsletters, their states (waiting, opened), Dismiss with its flash, the three-row cap with `<details>`, and Settings' row line. Design checkpoint already shown here; record the approved look.
3. **The Home notice** (closes #847): the frame on every tab, one or several, ✕ with its flash (a migration adding the hide marker, before the code uses it), and the confirm-your-email request moved into the frame. Its tests include the combined frame and "a flash wins the spot".
4. **Sign up through Paper Round**: the Sign up POST recording the press, provenance on confirmations (the expected sentence and primary Confirm everywhere), and the site page's states with their lifetimes. Depends on 1 and 2.
5. **Later, progressive enhancement:** refresh the site page's row and My feeds' group on `visibilitychange` (one request when the tab regains focus). Goes in `docs/backlog.md` until filed.
