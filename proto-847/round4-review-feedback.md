# Design review: how a waiting newsletter confirmation reaches the reader (#847, round 3)

Independent review of options A, B (accent and sunrise dot) and C, from the screenshots in this folder, the prototype's templates (`proto_r3.html`, `proto.go`, `waiting.css`) and the docs (`CLAUDE.md`; `docs/decisions.md` "Reading", "Design", "Newsletters"; `docs/features.md` "Newsletters"; issue #847).
This is feedback, not a recommendation: nothing here ranks the options.
Screenshot paths are relative to this folder.

---

## 0. Framing worth keeping in view

All three options share the same rows in My feeds and on the site page, so for the reader's scenarios 1 and 2 (back on the site page, back on My feeds) they behave **identically**.
The options differ only in scenario 3 (signed up elsewhere, comes back to Home later) and, for B, scenario 4 (Gmail forwarding).
Most of the real work, and most of the problems this review finds, are in the **shared** component, not in the A/B/C choice.
It's worth settling the shared states before picking how Home announces them.

Two recorded decisions are revisited by these options, and the owner should know which:

- #847 (in `decisions.md`, "A waiting confirmation gets one line…"): **"no number, no badge and nothing in the nav"**. A's notice says "5 more are waiting in My feeds" (a number); B and C put a dot in the nav (a badge in all but name).
- #640 "At most one notice above the first article": A shows two requests in one frame (email confirm + newsletter).
- #833 "Confirming takes a second tap, once per newsletter … every decision is made after seeing the email": all three options put one-tap Confirm in lists and on Home.

None of these is wrong to revisit, but the implementation PR has to edit those entries and say so.

Also a mechanics point that affects every option: **Confirm, Sign up and Open again open a new tab, and without JavaScript the page left behind doesn't change.**
The "Waiting for its email…", "Opened…" and "On its way" states only appear after a reload.
In the real flow the reader comes back to a tab that still offers Confirm on the same item (see §3 and §4 for fixes).

---

## 1. Each option

### Option A: a notice on Home, no dots

**What works**

- It meets scenario 3 head-on: the reader opening Home sees the thing, in words, with the action, without learning what a dot means (`option-a/home-all-feeds_390_light.png`).
- It reuses the notice spot that already exists for the confirm-your-email notice, so it's a known place, not a new device.
- The outlined, unfilled frame reads the same in Paper and Graphite (`option-a/home-all-feeds_390_dark.png`), and it's the same treatment Discover's import card already uses, so it's not a new pattern.
- Showing it on every Home tab, including an empty one (`option-a/home-starred-tab_390_light.png`), answers "which tab?" cleanly: the notice is about the reader, not about a timeline.
- Leaving it off Home once Confirm is pressed (`option-a/after-confirm/home-all-feeds_390_light.png`) keeps Home a timeline; the follow-up lives in My feeds.
- Three buttons fit on one line at 390 px, which is the best case for an actions line.

**What doesn't**

- **In Cards it reads as an article card.** Same 1 px border, same radius, same width-ish block, sitting where the first card would (`option-a/home-all-feeds_390_light_cards.png`). In Headlines the frame is the only framed thing and stands apart; in Cards it's one more frame, without an avatar. This is the strongest argument for a divider or a different treatment (see Q "Standing out").
- **Tight to the first article.** The gap below the frame (about 12–16 px CSS) is smaller than the gap between rows, so the notice visually belongs to the top post, especially on desktop (`option-a/home-all-feeds_1280_light.png`). The brief's own rule ("clear space between groups") isn't met here.
- **It's a lot of chrome for Home.** On a phone the notice takes about 160 CSS px, a third of the first screen, and with the email notice above it about 240 px (`option-a/email-unconfirmed/home-all-feeds_390_light.png`); the top article's picture is pushed below the fold. Every Home view for up to 14 days unless hidden.
- **The two-requests frame mixes two different "addresses."** "Confirm your email address: we sent a link to alex@example.com" sits directly above "The Overlap sent a confirmation to **your address**" (`option-a/email-unconfirmed/home-all-feeds_390_light.png`). "Your address" here means the newsletter address, not the email the line above is about. A reader can easily think the two are the same task.
- **The count.** "5 more are waiting in My feeds." is a number on Home, which #847 ruled out. It's also **off by one**: `r3-newsletter-notice` prints `len $cs` for 3+ items ("{{$n}} more are"), so five waiting reads "5 more" when four more wait (`option-a/five-waiting-first-start/home-all-feeds_390_light.png`; the 2-case "1 more is" is correct).
- **Five link-or-button targets in one notice** in the many case: the name, "N more…", Confirm, Not mine, Hide. The underlined "5 more are waiting in My feeds." wraps across two lines in heavy underline on a phone and outweighs the newsletter's name.
- **Hide is undefined for many.** It hides "the newsest one"? Then the next one appears on the next view, and Hide becomes a five-step chore. Or all of them? The label and the brief don't say.
- **Not mine's `return_to` is `/`**, so pressing it on the Starred tab or a custom timeline lands the reader on All feeds. It should come back to the tab they were on.
- **Merging the email notice changes it for every unconfirmed reader**, including those who will never have newsletters. Its "Wrong address?" link becomes a "Change address" button: fine, but that's a change to a shipped pattern outside this issue's purpose.
- Desktop: the sentence stops well short of the frame's right edge and wraps with "on" orphaned onto the host's line (`option-a/home-all-feeds_1280_light.png`); the paragraph has a narrower max width than its box.

**Concrete changes**

- Give the notice clear space below (at least the row gap) and a quiet label that says whose voice it is (e.g. a kicker "Newsletters" in the list-head style), so it can't read as an article in either layout.
- Drop the number: "Others are waiting in My feeds." or "See all waiting in My feeds" (and fix the off-by-one if a number survives).
- Say "your newsletter address", or name it, whenever the email-confirm notice can sit beside it; or keep the two notices separate (the email one wins, as today) so they never meet.
- Define Hide as "hide every waiting confirmation from Home until a new one arrives," and label it so ("Hide from Home").
- Return to the current tab after Not mine and Hide.

### Option B: dots, nothing on Home

**What works**

- Home stays exactly a timeline (`option-b-accent-dot/home-all-feeds_390_light.png`): nothing pushes the first article down, in either layout (`…_390_light_cards.png`), on any tab.
- The dot is a trail rather than a message: rail/tab bar → My feeds → Newsletters tab → the row. Each step points to the next. For Gmail forwarding the avatar → Settings › Newsletters row (accent text) chain is coherent (`option-b-sunrise-dot/gmail-forwarding-also-waiting/settings_390_light.png`).
- The accent dot reuses a meaning the app already has: accent = "what a held email needs" on Settings › Newsletters.
- It scales: five waiting is the same dot as one.
- It doesn't interact with the email-confirm notice at all; today's notice stays as it is (`option-b-accent-dot/email-unconfirmed/home-all-feeds_390_light.png`).

**What doesn't**

- **It's a badge.** A dot on a nav item is the universal "new stuff here" marker. On "My feeds", next to a timeline app, readers will read it as "new articles in my feeds" — exactly the unread indicator "Reading" rejects. The distinction "it's a call to action, not a count" holds for the app's authors, not for a reader glancing at the tab bar.
- **It's tiny on desktop.** About 6–8 px at the icon's corner in the rail (`option-b-accent-dot/home-all-feeds_1280_light.png`); easy to miss entirely, which undercuts scenario 3, the only scenario B is responsible for.
- **It says nothing.** The reader has to know a dot means "a newsletter confirmation" and go looking; the `title` tooltip ("Something is waiting for you") never shows on touch. A reader who signed up a week ago on their phone has no reason to connect a dot with that.
- **Sunrise variant breaks a color meaning.** Sunrise marks the current place (rail edge, tab underline) and, in its deep shade, Star and "You were here". On My feeds the sunrise dot sits next to the sunrise rail edge and the sunrise underline (`option-b-sunrise-dot/my-feeds-newsletters-tab_390_light.png`): three oranges meaning two things. In Graphite it's indistinguishable from the rail edge's orange (`option-b-sunrise-dot/home-all-feeds_1280_dark.png`).
- **Accent variant** is clearer in meaning but sits next to orange on the current item; in Graphite it's a light sky dot that reads fine (`option-b-accent-dot/my-feeds-newsletters-tab_1280_dark.png`).
- **The tab dot looks like a superscript** or a stray mark after "Newsletters" (`option-b-accent-dot/my-feeds-newsletters-tab_390_light.png`), and its extra padding changes the tab's spacing only while it shows.
- **Redundant on the page itself.** On My feeds › Newsletters the reader sees the dot in the tab bar, the dot on the tab and the row itself, all at once.
- **The dot stays for 14 days** for a confirmation the reader decided to ignore, unless they press Not mine. Ignoring is a legitimate answer to an unexpected confirmation, and B turns it into a permanent nag on the main nav.
- **Two destinations for one thing.** The avatar dot appears only for Gmail forwarding, but the Settings row it leads to also lists The Overlap (`option-b-sunrise-dot/gmail-forwarding-also-waiting/settings_390_light.png`), whose dot is on My feeds. Which surface owns a newsletter confirmation is ambiguous.
- **Cost.** The nav renders on every logged-in page, so the dot is a query on every page view, not "one per Home and My feeds view" as #847's watchlist entry says. It would need loading with the session (like features) or a cached flag, and a watchlist update.

**Concrete changes**

- If a dot ships, use the accent, never sunrise, and make it larger on the rail (or move it after the label as a small text-colored marker rather than over the icon's corner).
- Clear the dot when the reader has seen the row (a visit to the tab), not only when they act, or after a day; keep the row itself until it's done.
- Drop the tab dot when the reader is on that tab.
- Give the dot's accessible name the actual reason ("My feeds: a newsletter is waiting for you to confirm"), not "Waiting for you".

### Option C: dots, plus the notice on the first Home visit

**What works**

- It tries to get A's explicitness once and B's calm afterwards: one clear message, then a trail (`option-c-first-home-visit/home-all-feeds_390_light.png`, `option-c-later-home-visits/home-all-feeds_390_light.png`).
- After one view Home is back to being a timeline, so the nag problem of A is gone.

**What doesn't**

- **"First view" is fragile.** A reload, a second tab, a quick glance on the phone before tapping an article, or opening Home on another device all consume it. The reader's one explicit chance can disappear before they read it, leaving only the dot they don't understand.
- **It writes on GET.** Recording "the notice was shown" makes the Home handler write on a page view, which CLAUDE.md allows only for listed, documented upkeep. It's another per-view write to put on the watchlist.
- **It inherits both sets of problems**: A's Cards confusion, frame-on-first-article spacing, combined email-notice and count (`option-c-first-home-visit/five-waiting-first-start/home-all-feeds_390_light.png`, same off-by-one), plus B's badge semantics, sunrise/accent question and every-page cost.
- **Two devices for one message** is more to learn: the reader sees a framed notice once, then a dot; nothing tells them the dot is the same thing.
- On first view the dot and the notice show together (`option-c-first-home-visit/home-all-feeds_390_light.png`): double signaling exactly when the reader can already see the request.
- Graphite desktop: the notice's 1 px `--border` frame almost disappears (`option-c-first-home-visit/home-all-feeds_1280_dark.png`); the same is true of A.

**Concrete changes**

- Make "first view" "until the reader acts, hides it, or a day passes," and decide whether it's per device (no write) or per reader (a write, documented).
- Hide the dot while the notice is on screen.
- Use `--border-strong` for the frame, or a fill, so it holds up in Graphite.

---

## 2. The owner's questions

### First start: several newsletters at once

What the screenshots show: My feeds' "Waiting for you" grows one tall row per item (about 150 CSS px each on a phone); with five, the reader's actual feeds start below the first two screens (`option-a/five-waiting-first-start/my-feeds-newsletters-tab_390_light.png`, `…_1280_light.png`, where all of the first desktop screen is waiting rows). On Home, A and C show one at a time plus a link.

- **Long list in My feeds**: it's the right place for all of them, since that's where they'll become feeds, but each row repeats the same sentence five times. Trade-off: full rows are explicit and self-contained; a compact form (name, host, actions; the sentence once in the list head) is a third the height but needs a sentence somewhere. A middle way: the full sentence on the first row only, compact rows after.
- **Long list on Home**: a mistake. Home is a timeline; one item plus "others in My feeds" is the most it should carry.
- **Dismissing**: today the only per-item dismissal is Not mine, which deletes. There's no "not now" for "I'll do it later," so a reader who signed up for five and wants to confirm two tonight must look at all five on every visit (A) or live with the dot (B, C). If they press Not mine on one they wanted, it's gone from every list with no undo. Options: a flash with Undo after Not mine; a "Hide from Home" that covers all of them; leaving Not mine'd items in Settings › Newsletters' history for a while.

### Controls: ✕ instead of Hide

At 390 px the three-button line already fits (`option-a/home-all-feeds_390_light.png`), so ✕ doesn't solve a wrapping problem today; it would if a long label or a third action is added.

- For ✕: it's universally read as "close this notice", it frees the action line for the two real choices, and the app already has a close icon (`icon-close`, `row-icon-btn`).
- Against ✕: in a notice that also has Not mine, many readers read ✕ as "dismiss this confirmation," i.e. Not mine; the distinction between hiding the notice and removing the confirmation is the whole point of having both. A ✕ in the corner also needs space beside the text, which is exactly the crowding the owner disliked in #847's first prototype. An icon-only button needs an accessible name and a tooltip that touch devices don't show.
- If ✕ is used, its accessible name should be "Hide from Home" and Not mine should be renamed something that clearly removes (see "Not mine" below), so the two can't be confused.

### Several at once: a slider?

A carousel would hide items 2…n behind a gesture, needs JavaScript (the app works without it), has well-known accessibility problems (focus order, announcement, swipe vs scroll on phones), and is a new device with no other use in the app. It's also a more insistent, app-like pattern than a paper's.
The many case is better read as an argument that Home should carry at most a summary and the list belongs in My feeds. That supports A's "newest + link" form, or B's no-Home stance, not a slider.

### Standing out, and a divider

- In **Headlines**, the outlined frame is distinct enough from the frameless rows; the problem is spacing, not contrast: the frame sits closer to the first row than rows sit to each other. More space below it, or the timeline's own divider under it, fixes "belongs to the top post."
- In **Cards**, the frame is the problem: it reads as a card (`option-a/home-all-feeds_390_light_cards.png`). A divider alone doesn't fix that; a different surface does. Choices: today's tinted notice fill (it already exists, `option-b-accent-dot/email-unconfirmed/home-all-feeds_390_light.png`, and doesn't look like a card in either layout; it needs its dark token checked), or a kicker label ("Newsletters", "From Paper Round") above the text, or both.
- Standing out *more* (color, icon, accent border) would push Home toward an inbox and compete with the sunrise tab underline. The current weight is about right if it's clearly separated and clearly not an article.

### The site page after Confirm: how long?

The row reads "Opened… Its first issue arrives in Home once you've confirmed there." with Open again and See the email (`site-page/after-confirm/site-page_390_light.png`).

- It's useful for minutes, not days: the reader confirming in the other tab and coming back. Many newsletters send a welcome email within a minute of confirmation, which would end the state quickly; weekly ones with no welcome would hold it for days.
- Options: until the first email arrives (accurate, can last a week); until the reader leaves the site page (session-scoped, no storage, but gone on reload); a short fixed time (a day) then back to a neutral state.
- **The missing state is what comes after.** Once the first issue arrives, the row must not revert to "Copy your address / Sign up," which would invite signing up again. It should say they get it by email, with a link to its feed. That state is more important than how long "Opened" lasts, and none of the screenshots shows it.

### Open again vs See the email

- **Open again** reopens the publisher's confirm link. It's for a reader who closed the tab before finishing, hit a CAPTCHA, or got lost in the publisher's upsell pages. Once they've actually confirmed, it does nothing useful, and some platforms' links are single-use, so it may show "link expired."
- **See the email** opens our copy of the email. It's for checking what it was, or for a confirmation whose link we picked wrong.
- **The newsletter's name already links to the email** in every row (`proto_r3.html`, `r3-rows`), so See the email duplicates the name on My feeds; on the site page there's no name link to the email, so there it's the only way.
- Choices: keep both (explicit, but two equal buttons for two edge cases); make Open again a quiet "Didn't finish? Open it again" text link and drop See the email where the name links to it; or drop Open again and let the email page carry the link.

### Not mine: what does it do?

It posts to the same route as Dismiss: marks the confirmation done, which removes it from every list (`proto_r3.html`, `r3-actions`). It doesn't block the sender, doesn't tell the publisher, and doesn't unsubscribe anything — and it doesn't need to: an unconfirmed double opt-in never starts sending, so ignoring the link *is* refusing.
So functionally it's "Remove", and its real value is psychological and practical: it clears the list and (in B/C) the dot.

- The label is clear for the unexpected case, but wrong for "I did sign up but changed my mind," which will be common at first start.
- The email page calls the same action **Dismiss** (`held-email-page/held-email-page_390_light.png`); two names for one action.
- It has no undo.
- Choices: "Dismiss" everywhere (consistent, neutral); "Not mine" in lists and Dismiss on the page (explains itself where it matters, inconsistent); "Remove" (plain). After it, a flash with Undo, and for repeat offenders a "Block <sender>" link in that flash.

### Which Home tab?

A and C show it on every tab (`option-a/home-starred-tab_390_light.png`). Trade-offs: every tab means it's never hidden by where the reader happens to land, but it also appears above a custom timeline's empty state or a narrow "Starred" view where it's unrelated; All feeds only would hide it from readers who start elsewhere. Since it's about the reader, not a timeline, every tab is the consistent answer; just make sure shared (public) timeline pages never render it.

### Should an indicator stay while the reader is looking at its place?

B shows both dots on the open Newsletters tab (`option-b-accent-dot/my-feeds-newsletters-tab_390_light.png`). Keeping it: consistent ("the dot means something waits, period"), and it clears only when acted on. Clearing on view: calmer and matches how readers expect dots to behave, but then the dot means "unseen", which is closer to the unread semantics "Reading" rejects. On the page itself the row is the indicator; a dot on the active tab adds nothing.

### One pattern or two for the email-confirm notice?

- One pattern (A): consistent layout (sentence, then actions), one spot. But it changes a shipped notice for every unconfirmed reader, merges two requests that use the word "address" differently, and breaks #640's "one notice".
- Two patterns, one spot (today's precedence: flash > email > newsletter): simpler, never shows both, and the email request (which gates password reset) never competes with a newsletter. Cost: a reader with an unconfirmed email never sees the newsletter notice on Home until they confirm.
- One layout, two separate notices shown one at a time, is a third way: same look, no merging.

### Is a nav indicator acceptable under "no badges"?

The rule was written about reading (unread counts, "N new"). A dot that means "you have to do something" is a different thing in intent, but not in appearance: readers can't see intent. If one ships, it needs (a) a color that already means "needs you" (the accent, not sunrise), (b) words at its destination immediately, and (c) to go away on its own after a while. It also sets a precedent: the next feature that "needs the reader" will want the same dot. #847 recorded "nothing in the nav" for that reason.

### Is one-tap Confirm safe?

What changed from #833: the reader no longer sees the email before Confirming. What still protects them: the host is shown in bold; Confirm posts to our route, which redirects (the reader sees where they land); in the unexpected case Confirm and Not mine have equal weight and the copy says "If you signed up".

- Risk if a stranger signed them up: confirming subscribes them to a newsletter they didn't want (low harm, they can unfollow, and unfollowing unsubscribes) and confirms the address is live to whoever did it (more spam).
- Risk of a malicious "confirmation": only authenticated mail classified as a confirmation is held, and the link opens in a new tab on a named host; a lookalike host is the remaining risk, and bold host text doesn't help a reader who doesn't read hosts.
- Choices: one tap only in the expected case (the reader pressed Sign up in Paper Round), and the name/See the email as the path in the unexpected case; or one tap everywhere with the host; or keep #833's second tap. The brief's split already leans toward the first.

---

## 3. The shared component and its states

### The row (My feeds, both tabs)

- Works: name, sentence, actions on their own line; same parts in the same places across the waiting, expected and opened states (`option-a/my-feeds-newsletters-tab_390_light.png`, `…/signed-up-in-paper-round/…`, `…/after-confirm/…`). It sits between the address and the search box, which is where a reader who just copied the address looks.
- It looks like a followed newsletter: same avatar, same name with the envelope, same row height. Only the list head says otherwise, and on the All tab it's the first thing under the tabs. A muted avatar or a different leading mark (an envelope icon instead of the letter tile) would say "not a feed yet."
- The avatar is top-aligned while the feeds below are vertically centered (`option-a/my-feeds-all-tab_390_light.png`); deliberate for tall rows, but it shows as a misalignment between two adjacent lists.
- **Mixed states aren't designed.** The list head switches between "Waiting for you" and "On its way" for the whole list (`proto_r3.html` keys it on a global `.Opened`). With one opened and two waiting, which head? Either two groups (each with its head) or a per-row state label under one neutral head ("Newsletters to finish").
- Not mine's `return_to` is hard-coded to `/feeds?kind=newsletters`, so on the All tab (and on the site page) it drops the reader somewhere else.

### The two cases (expected / unexpected)

- The split is a good idea: it puts the safety copy only where it's needed.
- "You signed up on its page today" overclaims: we know they *pressed Sign up* (opened the publisher's page), not that they completed the form. "You opened its sign-up page today" is accurate.
- "its page" is ambiguous (Paper Round's site page or the publisher's?).
- "…confirm on <host> and **it** arrives as a feed": "it" can read as the confirmation. "…and its issues arrive here as a feed."
- Scenario 2 (copied the address from My feeds) is also expected but gets the doubting copy. Recording Copy needs JavaScript; acceptable to leave, but worth knowing that most readers coming from My feeds will see "If you signed up."
- The site page's "arrived" sentence ("Its confirmation arrived. Confirm on …", `site-page/arrived/site-page_390_light.png`) differs from My feeds' expected sentence for the same state. One sentence per state, everywhere, would be easier to learn.

### After Confirm

- **The prototype's Confirm route marks the confirmation done** (`proto.go`, `heldConfirmHandler` calls `HeldDone`), but the design wants it to keep showing as "On its way" for up to 14 days. These conflict: the implementation needs an "opened" state separate from "done", or the row disappears the moment it's pressed.
- "Opened <host>" is honest but reads like a log line. "You opened <host>." or "Finish confirming on <host>." says what's still needed.
- "shows up **here**" on My feeds vs "arrives in Home" on the site page (`site-page/after-confirm/…`). The issue arrives in Home; the feed appears in My feeds. Pick one.
- The tab the reader returns to still shows Confirm until reloaded (no JavaScript). Pressing it again is harmless (the same link), but it makes the "Opened" state invisible at the moment it's meant for. A small progressive enhancement (swap the row's state when the Confirm form is submitted) would fix this without polling.
- 14 days is the held email's own expiry; nothing tells the reader if they never finished. The opened row could quietly revert to "Waiting" wording after a day without an issue.

### The site page's states

- Before sign-up (`site-page/before-sign-up/…`) is the approved #836 row.
- **After Sign up, Copy your address and Sign up disappear** (`site-page/after-sign-up/site-page_390_light.png`). That breaks #836's approved rule ("every case has the same parts in the same places") and strands a reader whose sign-up failed (CAPTCHA, typo, closed tab): there's no way to sign up again from here, for as long as the state lasts. Keep the actions; add the state line above them.
- **The state line is set in a different size and color from the sentence above it, with no space between them** (all four `site-page/*` screenshots; on desktop 15 px dark under 13 px muted). It reads as a second paragraph pasted in. Same size and color as the sentence (or as a second sentence in the same paragraph), and the group spacing the #836 rule asks for.
- "Waiting for its email. If it asks you to confirm, Confirm shows up here." promises something that only happens on reload. The reader is sitting on this page in scenario 1. Either say "Reload this page when it arrives" (honest, clumsy), or refresh the row when the tab regains focus (`visibilitychange`), which is exactly when the reader returns from the publisher's tab and costs one request, not polling.
- "Waiting for its email" has no end. Single opt-in newsletters may send nothing until the next issue; a failed sign-up sends nothing ever. It needs a lifetime (a day?) after which the row is back to the plain row.
- Matching a confirmation to *this site's* newsletter is not trivial (Substack confirmations come from a shared domain; `rss.ConfirmKey` matches by address there). If matching misses, the reader sees "Waiting for its email" forever while the confirmation sits in My feeds. The waiting line could add "or see My feeds" as a fallback.
- The state after the first issue arrives isn't designed (see Q "site page after Confirm").

### The Settings row

- One accent line per waiting item works for one or two (`option-a/gmail-forwarding-also-waiting/settings_390_light.png`). With five it becomes five blue lines in a Settings row, the tallest row on the page. Cap it: the first item, then "and others", without a number if #847's rule stands.
- "Gmail is waiting for you to allow forwarding" and "The Overlap is waiting for you to confirm" are good, plain copy.

### Meaning and lifetime of each action

| Action | What it does | Lifetime of its result | Issue |
| --- | --- | --- | --- |
| Confirm ↗ | Posts, redirects to the publisher's link in a new tab | Row becomes "Opened" until first issue or 14 days | Prototype marks it done instead; the tab left behind doesn't update |
| Open again ↗ | Same link again | Same as above | Useful only if confirming didn't finish; may hit an expired link |
| See the email | Opens our copy of the email (Dismiss, Block there) | — | Duplicates the name link in list rows |
| Not mine | Marks done (= Dismiss) | Gone from every list, no undo | Two names for one action; mislabels "changed my mind" |
| Hide (A, C) | Hides from Home only | Undefined: per item? until when? | Must say what it covers (all waiting? the newest?) and when it returns (a new arrival?) |

---

## 4. Ideas the options don't cover

- **Close the loop where the reader already is.** In scenario 1 the reader returns to the site page tab; in scenario 2 to My feeds. Refresh the row on `visibilitychange` (one request when the tab regains focus) so "Confirm" appears without a reload. That makes Home's role (scenario 3) smaller, whichever option is picked.
- **Say it when it lands, by flash.** For a reader who's in Paper Round when the confirmation arrives, the next page they load could carry a one-time flash ("The Overlap sent a confirmation. Confirm it in My feeds."), using the existing flash slot rather than a new device. A flash is already the app's way to report something that just happened.
- **A newsletter-to-be as a row in the newsletter list**, in its alphabetical place, with its state where "Latest post" goes ("Waiting for you to confirm on <host>"), instead of a separate block at the top. It scales to five without dominating the page and makes the "it becomes a feed" promise visible. (Round 1 tried a separate block; this is the in-list version.)
- **Gmail forwarding where the reader is doing it.** Show Gmail's confirmation inside the forwarding guide's step on Settings › Newsletters, since that's where scenario 4's reader is standing; the avatar dot then isn't needed.
- **"Not now" distinct from "Not mine"**: hide from Home and clear the dot, keep in My feeds. That's what Hide is in A, but it's absent from the rows, where B and C need it most.
- **Undo after Not mine** via the flash, and a Block link in it.
- **Welcome emails as the end of "On its way."** Many platforms send one immediately on confirming; if that email starts the feed (or marks the confirmation done), the "Opened" state usually lasts minutes, which answers the lifetime question for most readers.

---

## 5. Broken or unpolished

- **Off-by-one count**: "5 more are waiting in My feeds." with five waiting (should be four). `option-a/five-waiting-first-start/home-all-feeds_390_light.png`, `…_1280_light.png`, `option-c-first-home-visit/five-waiting-first-start/home-all-feeds_390_light.png`. Cause: `{{$n}} more are` in `r3-newsletter-notice` uses `len`, not `len - 1`.
- **Mismatched button heights and text size in My feeds rows**: the `<a class="btn btn-sm">` "See the email" is taller and its text slightly larger than the `<button>` beside it (Confirm / Open again). `option-a/after-confirm/my-feeds-newsletters-tab_390_light.png`, `option-a/signed-up-in-paper-round/my-feeds-newsletters-tab_390_light.png`, same in B. The same pair matches in the Home notice and on the site page, so it's a `.feed-row a` style leaking into the button.
- **Site page state line typography**: larger, darker text than the sentence above it, with no gap. `site-page/after-sign-up/site-page_390_light.png`, `site-page/arrived/…`, `site-page/after-confirm/…` (both widths).
- **Site page after Sign up loses its actions** (Copy your address, Sign up). `site-page/after-sign-up/site-page_390_light.png`, `…_1280_light.png`.
- **Notice paragraph narrower than its frame on desktop**, wrapping early with "on" orphaned: `option-a/home-all-feeds_1280_light.png`, `option-c-first-home-visit/home-all-feeds_1280_dark.png`.
- **Notice frame nearly invisible in Graphite** (1 px `--border`): `option-c-first-home-visit/home-all-feeds_1280_dark.png`, `option-a/home-all-feeds_390_dark.png`.
- **Notice too close to the first article** (smaller gap than between rows): `option-a/home-all-feeds_1280_light.png`, `option-a/home-all-feeds_390_light.png`.
- **Notice reads as an article card in Cards**: `option-a/home-all-feeds_390_light_cards.png`, `option-c-first-home-visit/home-all-feeds_390_light_cards.png`.
- **Tab dot floats like a superscript** and widens the tab: `option-b-accent-dot/my-feeds-newsletters-tab_390_light.png`, `option-b-sunrise-dot/my-feeds-newsletters-tab_390_light.png`.
- **Sunrise dot indistinguishable from the rail's current-place edge** in Graphite: `option-b-sunrise-dot/home-all-feeds_1280_dark.png`.
- **Wide gap between "Confirm" and ↗** compared with "Sign up ↗" on the site page: `option-a/home-all-feeds_390_light.png` vs `site-page/before-sign-up/site-page_390_light.png`.
- **List head can't express mixed states** ("Waiting for you" vs "On its way" switch globally): visible by comparing `option-a/my-feeds-newsletters-tab_390_light.png` and `option-a/after-confirm/my-feeds-newsletters-tab_390_light.png`; a mix isn't shown.
- **Held email page stacks Confirm and Dismiss on two lines** on a phone because the host makes Confirm wide (`held-email-page/held-email-page_390_light.png`); not new in this prototype, but it's the page every row's name now links to.
- Pre-existing, not from this prototype, but visible in every Home phone shot: the Starred tab is faded under Edit (`option-a/home-all-feeds_390_light.png`), and Settings has an empty band between the account row and Reading (`option-a/settings_390_light.png`).

---

## Summary of the most important findings

1. The options differ only for scenario 3 (and B for Gmail); the shared rows carry scenarios 1 and 2, and that's where most problems are.
2. The site page after Sign up drops Copy and Sign up, breaking #836's approved rule and stranding failed sign-ups; its state line uses a different size and color with no spacing.
3. New-tab actions leave the original tab unchanged without JavaScript, so "Waiting…", "Opened…" and "On its way" only appear on reload; refreshing on `visibilitychange` would fix the scenario the site page exists for.
4. The prototype's Confirm marks the confirmation done, which contradicts the "On its way" state; an "opened" state is needed, and mixed states (one opened, two waiting) aren't designed.
5. A: the notice reads as an article card in Cards, sits too close to the first article, uses a number #847 ruled out (and it's off by one), and "your address" is ambiguous beside the email-confirm notice.
6. B: a dot on "My feeds" reads as unread/new-articles, is tiny on desktop and says nothing; the sunrise variant collides with the current-place color; it costs a query on every page.
7. C: "first Home view" is easily consumed by a reload or another device and needs a write on GET; it inherits both A's and B's issues.
8. Not mine = Dismiss under two names, with no undo; See the email duplicates the name link; Open again only helps when confirming didn't finish.
9. A, B and C each revisit recorded decisions (#847's no number / nothing in the nav, #640's one notice, #833's second tap before Confirm); the implementation PR must edit those entries.
