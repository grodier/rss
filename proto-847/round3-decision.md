# Decision: how a waiting newsletter confirmation reaches the reader (#847)

## 1. The decision

**Build Option A: one outlined notice on Home, on every tab, and no dots anywhere.**

- **No dot**, in any color, on the nav, the Newsletters tab or the Settings avatar. The dot's color question goes away with the dot.
- **The shared component** (name linking to the email's page, one sentence with Confirm's host, actions on their own line) is used as built: the rows under "Waiting for you" on My feeds' All and Newsletters tabs, the site page's newsletter row, and the compact form in Home's notice.
- **Provenance-aware Confirm** as built: primary Confirm beside See the email when the reader pressed Sign up in Paper Round; otherwise "If you signed up…" with Confirm and Not mine at equal weight.
- **After Confirm**, "Opened <host>" with Open again and See the email, until the first issue arrives or 14 days pass, as built.
- **The confirm-email notice's layout:** the same as the newsletter request's, and in the same frame.
  - Sentence first ("Confirm your email address: we sent a link to **alex@example.com**."), then Resend and Change address on their own line, as in `option-a/email-unconfirmed/home-all-feeds_390_light.png`.
  - Both requests share one outlined frame (`--border`, `--radius`, no fill), separated by a rule; neither hides the other.
  - A flash still takes the whole spot for one page load.
- **Hide** hides the newsletter request from Home only (`notice_dismissed_at`). The confirmation still waits in My feeds and Settings › Newsletters. The confirm-email request has no Hide, as today.
- **Gmail's forwarding confirmation stays in Settings only.** The reader who meets it is already in Settings › Newsletters, following the forwarding guide (path 4).

## 2. The reasons

### Against the four paths

| Path | Where the reader is | What A gives them |
| --- | --- | --- |
| 1. Signed up from a site's page | Back on that page | The site page's row turns from "Waiting for its email…" into Confirm (primary) and See the email (`site-page/arrived/site-page_390_light.png`). Same in all three options. |
| 2. Copied the address from My feeds | Back on My feeds | The row at the top of All and Newsletters, under "Waiting for you" (`option-a/my-feeds-newsletters-tab_390_light.png`). B and C add a dot on the tab the reader is already looking at, which says nothing the row doesn't. |
| 3. Signed up elsewhere | Opening Paper Round, on Home | A sentence with what, where and two answers, on whatever tab they land on (`option-a/home-all-feeds_390_light.png`). B gives this reader only a 7 px dot with no words, which is the original problem ("it waits where readers don't look") in a smaller size. C gives the words once, then falls back to B. |
| 4. Gmail forwarding | Settings › Newsletters | The Settings row's extra line (`option-a/gmail-forwarding-also-waiting/settings_390_light.png`). B adds a dot on the avatar, for a reader who is already on the page. |

Path 3 is the only path where the three options really differ, and it's the path that most needs help: paths 1, 2 and 4 already show the request in place in every option.
A is the only option that answers path 3 with words on every visit until the reader acts.

### Against the owner's notes

- **"An indicator for something that needs the reader's action should stand out."** The notice stands out more than either dot. It sits above the first article, in the column the reader is reading, and says what it is. A sunrise dot is more noticeable than a blue one, but it's still a dot at the edge of the nav, and it explains nothing.
- **"A dot should not disappear before the reader acts."** A's notice doesn't either: it stays on every Home view until the reader confirms, says Not mine, or hides it. C's notice breaks this very rule: it shows once and then disappears before the reader acts, leaving only the dot.
- **"Confirming in one tap is valued."** A has one-tap Confirm on Home, My feeds and the site page. B has it only after the reader finds My feeds.
- **"The site page that shows the confirmation where the reader signed up is valued."** Kept unchanged in all three; A doesn't trade it away.
- **"Two different patterns need a reason, or one should become the other."** A makes them one: both requests use the same sentence-then-actions layout in one frame (`option-a/email-unconfirmed/home-all-feeds_390_light.png`). B and C keep the confirm-email notice on Home while putting the newsletter request in a dot, which is exactly two patterns for one kind of request.
- **"Which timeline tab does it belong under?"** None: the timeline tabs are Home's heading (`timeline.html` says they "stand in for the page's heading"), so what's under them belongs to Home, and the notice is the same on every tab (`option-a/home-starred-tab_390_light.png`). The confirm-email notice has worked that way since #640. Moving the spot above the tabs would put it above the page's heading and the sticky head on desktop, so I don't recommend it.
- **"The planning prototype's notice took four lines on a phone, and its buttons crowded the text."** The buttons now have their own line (#836's rule), so nothing crowds. The sentence is still three lines on a phone; section 4 shortens it to two.
- **"Open on whether Home should show anything."** Home should, because path 3 has nowhere else to be reached without a badge.

### Against the app's rules

- **"A timeline, not an inbox: no badges."** A dot on a nav item is the universal "something new" badge. Readers won't see a difference between "needs you" and "unread". A keeps "Reading" intact apart from the exception #847 already recorded: a call to action in words, with no number and nothing in the nav.
- **Sunrise marks the current place.** The sunrise dot puts a third sunrise mark beside the rail's edge and the tab's underline, meaning something else (`option-b-sunrise-dot/my-feeds-newsletters-tab_390_light.png`). The accent dot avoids that but is the one the owner found weaker. A needs neither color: the notice is ink on an outlined frame, with the name as an underlined link, like the rest of the app's text.
- **Themes.** The outlined, unfilled frame reads with the same weight in Paper and Graphite (`option-a/home-all-feeds_390_light.png` and `option-a/home-all-feeds_1280_dark.png`). That fixes the review's finding that the old filled `.notice` disappeared in Light and was the loudest thing in Dark.
- **#836's rules.** Actions are on their own line at every width, and the parts stay in place across states. On Home, the after-Confirm state removes the notice (`option-a/after-confirm/home-all-feeds_390_light.png`), and the "Opened" state lives in My feeds and on the site page, where the reader can act on it.
- **No new visual devices.** A uses the outlined frame Discover's import card already uses for a call to action, and existing small buttons. B and C add a dot, which the app has nowhere else.

### Against the review's findings

- **Finding 1 (one-tap Confirm and safety):** answered by the shared design. Confirm is primary only with provenance, "If you signed up" and Not mine otherwise, the host is in the sentence, and the after-Confirm state says "Opened", not "Confirmed".
- **Finding 2 (the second confirmation is hidden, and the confirm-email notice takes the spot):** A is the only option that fixes both on Home. It says more are waiting, and it holds both requests (`option-a/two-waiting/…`, `option-a/email-unconfirmed/…`).
- **Finding 3 (notice imbalance between themes):** fixed by the outlined frame.
- **Finding 4 (sunrise is overloaded):** avoided by having no dot.
- **Finding 7 (a nav dot is a badge, and reverses "nothing in the nav"):** avoided.

### Why not B or C

- **B** reaches path 3 only by a badge with no words, reverses two recorded decisions ("no badges" and "nothing in the nav"), and leaves the two-patterns question open.
- **C** has the costs of both and adds its own.
  - It needs the dot, the notice, and a stored "first Home view seen" state per confirmation.
  - Its notice vanishes before the reader acts, which is the behavior the owner objected to.
  - A reader who opens Home on a phone while doing something else loses the only sentence that explained the dot.

## 3. What the decision costs

### Decisions in `docs/decisions.md` it changes

- **"A waiting confirmation gets one line in the notice spot above the first article, on Home and My feeds (#847)"** (Newsletters).
  - It becomes a request in Home's notice, with a sentence and an action line, not one line.
  - My feeds gets rows under "Waiting for you" on All and Newsletters (not Websites), not a notice.
  - ✕ becomes a labeled Hide.
  - The "Reading" exception it records stays and is reworded: words, no number, no badge, nothing in the nav. That last part is kept, not reversed.
- **"At most one notice above the first article" (#640, First run and discovery):** the spot can now hold the confirm-email request and the newsletter request together in one frame. A flash still takes the spot alone.
- **"Held mail is rows that open the email, whose page holds the actions" (#833):**
  - "Confirming takes a second tap" and "every decision is made after seeing the email" are relaxed for confirmations: Confirm is one tap from Home, My feeds and the site page.
  - The safety that rule bought is kept by the host in the sentence, "If you signed up", Not mine, and primary weight only with provenance.
  - Settings › Newsletters' list itself is unchanged.
- **"Confirmations are never clicked for the reader" (#833):** stays. Its mechanism changes:
  - Confirm is a POST that records "opened" and redirects to the link in a new tab, replacing `ping`.
  - Opening no longer marks the confirmation done. It shows "Opened <host>" until the first issue arrives or 14 days pass.
  - The "Firefox sends no ping" workaround goes away.
- **"Newsletters are a kind of feed; the mailbox is a setting":** "whose row in Settings shows the address" stays. The row adds one line per waiting item under the address.
- **"A site's newsletter is a row under its header… Copy your address and Sign up" (#836):**
  - Sign up becomes a small POST that records the sign-up and redirects.
  - The row gains its waiting, arrived and opened states with the same parts in the same places.
- **Accounts, "a quiet notice asks you to confirm":** its layout becomes sentence, then Resend and Change address on their own line, in the shared frame.

### Risks

- **Home gets taller while a request waits.** On a phone the notice is about 260 px (≈ 30% of the first screen at 390 px) before the first article, more with two requests (`option-a/email-unconfirmed/home-all-feeds_390_light.png`, ≈ 480 px). That's acceptable because it goes when the reader acts or hides it, but it's the main cost of A. Section 4's shorter copy reduces it.
- **Not mine is a one-tap destructive POST** to `/done` with no undo, beside Confirm and Hide. A mis-tap loses a sign-up the reader wanted. Mitigation in section 4.
- **The Confirm POST redirecting to a third-party host.**
  - It must redirect only to the held email's stored `ConfirmLink`, never to a URL from the form.
  - `www`'s CSP has no `form-action` today. Adding `form-action 'self'` later would make Chrome block the redirect: note it at the CSP's call site.
- **Provenance is a guess.**
  - The "signed up in Paper Round" record should expire (a day is enough), and match by the site's sign-up host or the confirmation's organizational domain.
  - A wrong match makes Confirm primary for mail the reader didn't expect, and the host in the sentence is the backstop.
- **Hide has no visible "where did it go".** A reader who hid it and forgot has only My feeds and Settings.
- **Query cost:** one indexed query per Home view (already on the Performance watchlist as "The confirmation notice adds a query to Home and My feeds"). The provenance lookup adds a second, small one to the site page. Add it to the watchlist if it isn't covered.

### What to watch in testing

- Every Home tab (All feeds, Quiet posters, Starred, a reader's own, an empty tab) shows the notice in the same place.
- Headlines and Cards, Light and Dark, 390 and 1280. In Cards the full-width outlined frame sits above inset framed cards: check that it doesn't read as one more card (`option-c-first-home-visit/nc-first-visit__390_light_cards.png` shows the same notice).
- A flash, then the next load, with both requests waiting: the flash alone, then both requests.
- One, two and three waiting. Confirm, then the first issue arriving, which clears "Opened". Hide, then a second confirmation arriving: does the new one show? It should, since Hide is per confirmation.
- Provenance on and off, and expired.
- Screen reader names: Confirm says the host and "opens in a new tab"; Hide and Not mine say which newsletter; the ↗ is hidden.
- With JavaScript off: every action is a plain form or link.
- Firefox: Confirm records "opened" now that `ping` isn't relied on.

## 4. Remaining changes before it ships

1. **"1 more is waiting in My feeds" is a count.** "Reading" rejects numbers, and it makes the phone notice four lines (`option-a/two-waiting/home-all-feeds_390_light.png`). Use words, with the link to My feeds: "Another is waiting in My feeds." / "Others are waiting in My feeds."
2. **Shorten the Home sentence so a phone shows two lines, not three** (`option-a/home-all-feeds_390_light.png`). The desktop also leaves "on" alone at the start of a line (`option-a/home-all-feeds_1280_dark.png`).
   - Without provenance: "**The Overlap** sent a confirmation. If you signed up, confirm on **theoverlap.substack.com**."
   - With provenance: "**The Overlap** is waiting for you to confirm on **theoverlap.substack.com**." (already two lines, `option-a/signed-up-in-paper-round/home-all-feeds_390_light.png`).
   - Keep "to your address" and "and it arrives as a feed" for the longer My feeds rows.
3. **Not mine needs a way back.** After it, show a flash "Removed The Overlap's confirmation. If it was yours, sign it up again." (plain text, as flashes are). Give the button the hidden name ": remove The Overlap's confirmation" it already has on My feeds. No screenshot shows the after state yet; add `option-a/after-not-mine/…`.
4. **Hide needs a flash and a name.** "Hidden from Home. It still waits in My feeds." Accessible name "Hide The Overlap's confirmation from Home". No screenshot shows it yet; add `option-a/after-hide/…`.
5. **The site page's after-sign-up state drops the action line**, so the row changes shape, against #836 and against this brief's own "its shape doesn't change between states" (`site-page/after-sign-up/site-page_390_light.png` vs `site-page/before-sign-up/site-page_390_light.png`). Keep Copy your address and Sign up ↗ on the action line, under "Waiting for its email. If it asks you to confirm, Confirm shows up here." The reader may need both again if they mistyped.
6. **The site page's state sentence is set larger and in ink, under the row's muted sentence**, so the row has two text styles stacked (`site-page/arrived/site-page_390_light.png`, `site-page/after-sign-up/…`, `site-page/after-confirm/…`). Set both in the row's sentence style, with only the host bold.
7. **"Opened" copy differs between places.** My feeds says "Its first issue shows up here once you've confirmed there", but issues show up in Home, not My feeds (`option-b-sunrise-dot/after-confirm/my-feeds-newsletters-tab_390_light.png`). The site page says "arrives in Home" (`site-page/after-confirm/site-page_390_light.png`). Use the site page's wording in both.
8. **My feeds' list head switches from "Waiting for you" to "On its way" after Confirm** (`option-b-sunrise-dot/after-confirm/my-feeds-newsletters-tab_390_light.png`). With one waiting and one opened that would be two heads for two rows. Keep one head, "Waiting for you", and let each row's sentence carry its state.
9. **Remove the dots and the prototype switches.**
   - Remove the `proto*` cookies, `proto_r3.html` and the option B/C/E branches in `timeline.html` (lines 34–46 hold four notice variants).
   - Remove the dot CSS and the avatar dot (`option-b-sunrise-dot/gmail-forwarding-also-waiting/settings_390_light.png`).
   - Build provenance and "opened" as real state, not cookies.
10. **Check the outlined notice in Cards** at 1280 and 390, Light and Dark, and add the missing `option-a/home-all-feeds_1280_light_cards.png` and dark Cards screenshots to the checkpoint.

## 5. Suggested split

Each part merges on its own, with its tests and docs, and leaves `main` working.

1. **The notice frame and the confirm-email notice's layout** (refactor, no new data).
   - The outlined, unfilled frame for the notice spot; the confirm-email notice as sentence plus action line.
   - The spot becomes able to hold more than one request (still only one today).
   - Updates #640's decision and the Accounts entry. Design checkpoint: Light/Dark, Headlines/Cards, 390/1280.
2. **The waiting-confirmation component on My feeds, with Confirm as a recording POST** (depends on #833).
   - Migration: `held_emails.opened_at`, plus `notice_dismissed_at` for 4, added now or there.
   - `POST /settings/newsletters/held/{id}/confirm`, which records the opening and redirects to the stored link (replacing `ping`).
   - The "Opened" state until the first issue or 14 days. Not mine with its flash.
   - The rows on My feeds' All and Newsletters tabs, and Settings' row lines.
   - Updates the #833 decisions on `ping` and the second tap.
3. **Sign-up provenance and the site page's states** (depends on 2).
   - Sign up as a POST that records the sign-up (a small table or column, expiring after a day) and redirects.
   - The site page's waiting, arrived and opened states with a fixed shape.
   - Primary Confirm when provenance matches, in the component everywhere.
   - Updates #836's decision; adds the provenance lookup to the watchlist if needed.
4. **The newsletter request on Home** (depends on 1 and 2; the #847 issue itself).
   - The newest confirmation not hidden, "Another/Others are waiting in My feeds", and Hide (`notice_dismissed_at`) with its flash, on every tab.
   - Held in the same frame as the confirm-email request.
   - Rewrites #847's decision, and records the approved look.

Parts 1 and 2 can be built in parallel. 3 and 4 can be built in parallel once 2 has merged (4 also needs 1).
If part 2 grows past one sitting, split the Settings row lines into their own PR.

---

**Decision: Option A** (a notice on Home on every tab, no dots), with the confirm-email notice in the same sentence-then-actions layout, sharing one outlined frame.

1. **It's the only option that reaches path 3 with words, and keeps them until the reader acts.** B gives that reader a wordless dot. C gives words once, then takes them away before the reader has acted, which is the behavior the owner objected to.
2. **It turns two patterns into one.** The confirm-email request and the newsletter request share a layout and a frame, and neither hides the other. B and C keep a notice for one request and a dot for the other.
3. **It keeps "a timeline, not an inbox" and the color system intact.** It adds no badge to the nav and doesn't reverse "nothing in the nav". It doesn't spend sunrise on a meaning other than "where you are". Its outlined frame reads the same in Paper and Graphite.
