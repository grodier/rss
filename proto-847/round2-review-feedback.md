# Design and UX review: how a waiting newsletter confirmation reaches the reader (#847)

Independent review of the seven prototyped options.
It gives feedback, not a recommendation: no option is picked, ranked or scored.
Screenshots are named by their path under `review/`.
Code references are to the prototype branch (`proto_waiting.html`, `waiting.css`, and the edits to `timeline.html`, `feeds.html`, `nav.html`, `settings.html`, `site.html`).

Sources read: `CLAUDE.md`, `docs/decisions.md` ("Reading", "Design", "Newsletters", "First run and discovery"), issue #847, the prototype templates and CSS, and every screenshot folder.

---

## 0. What the whole set gets right, and the yardstick used

Before the options, the bar each one is measured against, taken from the brief and the decisions:

1. **It must reach the reader where they are** after each of the four sign-up paths (site page, My feeds, Home, Gmail forwarding).
2. **It must not read as an inbox**: no counts, no "N new", nothing that implies the reader is behind.
3. **#836's approved rules**: actions on their own line at every width, the same parts in the same places in every state, tight within a group, clear between groups, only existing sizes and controls.
4. **The confirmation's safety model**: Paper Round never clicks for the reader, because an address can be signed up by anyone; Confirm must make the destination host visible, and a reader who didn't sign up must have an obvious way out.
5. **Every theme, both layouts, phone and desktop.**

Shared strengths across most options: the newsletter's own name leads every message; the host Confirm opens is shown in options 4–7, which is the single most important trust signal; and options 4, 6 and 7 extend the existing "Waiting for you" vocabulary from Settings › Newsletters rather than inventing a new one.

---

## 1. Option by option

### Option 1: "Confirm your subscription to <name>." with the name as the link, and ✕

**What works**

- It is the closest to what #847 already decided (one line, the existing notice spot, ✕ hides the notice only), so it costs the least design debt and reuses `.notice` exactly.
- The sentence is verb-first and plain; a reader knows what is being asked without opening anything (`option-1/home-all-feeds_390_light.png`).
- On desktop it really is one line (`option-1/home-all-feeds_1280_dark.png`), which answers the owner's "four lines on a phone" note better than the planning prototype did. On a phone it is two lines, not four (`option-1/home-all-feeds_390_light.png`).
- Leading to the email's page keeps every decision after seeing the email, as #833's approved held-mail design intended.

**What doesn't**

- **Light theme: the notice almost disappears.** `--info-bg` in Paper is a warm grey a shade off the column (`option-1/home-all-feeds_390_light.png`, `option-1/my-feeds-newsletters-tab_390_light.png`). The very problem is that readers don't notice the confirmation; a notice this quiet in the default theme reproduces it. Dark is the opposite: a saturated navy bar that is the loudest thing on the page (`option-1/home-all-feeds_1280_dark.png`). The two themes don't carry the same weight.
- **The link is styled as bold text.** The prototype sets `.notice a:not(.btn) { color: var(--text); font-weight: 600 }`, so the only affordance is the underline. It reads as emphasis more than as "press here", and the sentence gives no hint that the name leads to Confirm. A reader who wants to confirm has to guess that the name is the way.
- **Confirming takes three steps from Home** (name → email page → Confirm on host ↗). That is the status quo's two taps plus finding it; the notice fixes discovery, not effort.
- **Two waiting: the second is invisible** (`option-1/two-waiting/home-all-feeds_390_light.png` is pixel-identical to the single case). Nothing says there is more, and dismissing the first doesn't say the second will appear.
- **Confirm-email notice wins the spot** (`option-1/email-unconfirmed/home-all-feeds_390_light.png`), so a brand-new reader, the one most likely to be signing up to newsletters in their first week, never sees the newsletter notice on Home until they confirm their own address.
- **My feeds placement:** the notice shows on the Websites tab too, where newsletters aren't (`option-1/my-feeds-websites-tab_390_light.png`), and on the Newsletters tab it sits above "Your address" with no divider, crowding the head (`option-1/my-feeds-newsletters-tab_390_light.png`).
- **Unexpected confirmation:** nothing in the notice says "didn't sign up?"; the reader's only exits are the link (which treats it as theirs) or ✕ (which hides it but leaves it waiting for 14 days).

**Accessibility**

- The link's accessible name is just "The Overlap". In a screen reader's links list it's indistinguishable from the feed of the same name; WCAG 2.4.4 passes only via the sentence context.
- ✕ is `2rem` (32 px): above WCAG 2.5.8's 24 px minimum, below the 44 px most platforms recommend, and on a phone it sits at the far right edge where thumbs are least precise.
- `aria-label="Hide this notice"` is good; it should say what it hides ("Hide the reminder for The Overlap").

**Changes that would make it better**

- Give the notice a weight that survives Paper: a hairline `--border` frame or a 3 px start rule in the accent, rather than relying on `--info-bg` alone, and check its contrast against the column in both themes side by side.
- Style the name as a real link (accent color, as Settings › Newsletters already uses for "Confirm your subscription"), or link the verb: "**Confirm your subscription** to The Overlap."
- Say when there are more: "Confirm your subscription to The Overlap and one other." (a sentence, not a badge; "one other" stays within "no counts" better than "2").
- Show it on My feeds' All and Newsletters tabs only, not Websites.

### Option 2: envelope icon, the name as a link, and ✕

**What works**

- It's the shortest: one line at every width (`option-2/home-all-feeds_390_light.png`), so it fully answers the owner's height complaint.

**What doesn't**

- **It doesn't say anything.** An envelope and a newsletter's name, with no verb, reads as "you have mail from The Overlap", i.e. an inbox notification, which is precisely the inbox feel "Reading" rejects. A reader cannot tell whether it's a new issue, a problem, or a request.
- **The envelope is already the newsletter mark** (the `newsletter-mark` beside every newsletter's name in My feeds). Reusing it here as a standalone notice icon gives it a second meaning ("new mail").
- **Screen readers get even less**: the icon is `aria-hidden`, so the notice is a single link named "The Overlap" with no purpose at all. That fails WCAG 2.4.4 (link purpose in context) since there is no context.
- Unexpected confirmation: a bare name invites a tap out of curiosity, which is acceptable only because it leads to the email page, not to the publisher.
- Same theme imbalance, invisible second confirmation and confirm-email collision as option 1 (`option-2/my-feeds-newsletters-tab_1280_dark.png`, `option-2/two-waiting/home-all-feeds_390_light.png`, `option-2/email-unconfirmed/home-all-feeds_390_light.png`).

**Changes that would make it better**

- At minimum a verb: "Confirm The Overlap" with the name linked. Once a verb is there, it is option 1 with an icon; the icon earns its place only if it isn't the newsletter mark (or if the notice is explicitly "newsletter business", which the mark already says next to the name).
- Give the link a visually hidden purpose ("Confirm your subscription to The Overlap").

### Option 3: the planning prototype, "Confirm your subscription to <name>." with Open and ✕

**What works**

- Open is a clear, pressable target, which the owner's #742 finding (text links read as less pressable on touch) supports.
- Desktop is tidy on one line (`option-3/home-all-feeds_1280_light.png`).

**What doesn't**

- **Phone layout is broken.** The ✕ wraps onto a third line on its own at the bottom left, under the sentence, far from Open (`option-3/home-all-feeds_390_light.png`, `option-3/my-feeds-websites-tab_390_light.png`, `option-3/my-feeds-newsletters-tab_390_dark.png`). That is exactly the crowding the owner flagged, now with an orphaned control; it's the tallest of the notice options on a phone.
- It violates #836's rule twice: the button sits beside a sentence that wraps, and the parts are in different places at different widths.
- "Open" is vague: open what? Out of context (screen reader links/buttons list) it's meaningless.
- The name is `<strong>`, not a link, so there are two different "things to press" conventions across options 1–3 for the same message.
- Same invisible-second, confirm-email and Websites-tab issues as options 1 and 2.

**Changes that would make it better**

- Adopt #836's layout: sentence, then Open and Hide on their own line (this is what option 7 does for its own actions).
- Rename Open to what it opens: "See the email" (the wording option 5 and the site page already use).
- Add a visually hidden name to the button ("See The Overlap's confirmation email").

### Option 4: "Finish subscribing" strip on Home, rows at the top of My feeds

**What works**

- **One-tap Confirm with the host shown** is the clearest path to done. On desktop the row reads well: name, "Confirm your subscription on theoverlap.substack.com", Confirm ↗, ✕ (`option-4/home-all-feeds_1280_dark.png`).
- It handles several confirmations: a row each (`option-4/two-waiting/home-all-feeds_390_light.png`).
- The Confirm button has a visually hidden name ("Confirm The Overlap on theoverlap.substack.com"), the best accessible naming in the set.
- It has an after-Confirm state on Home (`option-4/after-confirm/home-all-feeds_390_light.png`), which no notice option has.

**What doesn't**

- **Sunrise is spent twice in the same place.** The 3 px sunrise top rule sits directly under the sunrise tab underline (`option-4/home-all-feeds_390_light.png`, `option-4/home-starred-tab_390_light.png`). Sunrise means "where you are"; here it means "attention". It also turns the kicker and My feeds' list head sunrise-orange ("WAITING FOR YOU TO CONFIRM", `option-4/my-feeds-newsletters-tab_390_light.png`), a colored list head nothing else in the app uses.
- **A framed box above the timeline** is a new device. "Design" allows boxes only for previews or, as with Discover's import card, a call to action for switchers. If this is approved, it becomes the pattern for every future call to action, and the confirm-email notice would look out of family beside it.
- **Phone breaks #836's rule.** The Confirm button sits beside the name, and a long name wraps beside it ("Weekend / Longreads", `option-4/two-waiting/home-all-feeds_390_light.png`). The ✕ is 0.75 rem from an external-link button: a mis-tap either dismisses or opens a third-party site.
- **On a phone the verb is gone.** The CSS hides "Confirm your subscription on" below 43 rem, leaving a bare host under the name (`option-4/home-all-feeds_390_light.png`). The host reads like the site's address, not like the destination of Confirm.
- **Cards layout:** the framed strip sits above framed cards and reads as one more card, but full-bleed while the cards are inset under their avatar column (`option-4/home-all-feeds_390_light_cards.png`). Its frame competes with the cards' frames.
- **After Confirm is self-contradictory**: a green check, under a "FINISH SUBSCRIBING" kicker, beside "Confirm in the tab that opened" (`option-4/after-confirm/home-all-feeds_390_light.png`). Is it done or not? Meanwhile My feeds says "✓ Confirmed · its first issue is on its way" (`option-4/after-confirm/my-feeds-newsletters-tab_390_light.png`), which overclaims: Paper Round only knows the button was pressed, not that the publisher's page accepted it.
- **My feeds rows have no way out.** Only Confirm ↗; no Dismiss, no See the email except via the name. A reader who didn't sign up has nothing to press except the button that confirms.
- **Dashed avatar** is another new device; in Dark the tile loses its color and reads as an empty placeholder (`option-4/my-feeds-newsletters-tab_1280_dark.png`).
- **Newsletters tab dot only when another tab is open** means on the All tab the dot is absent too (the condition excludes `$.Kind == ""`), so the dot appears only on Websites; inconsistent and easy to miss.
- My feeds' Confirm buttons lack the visually hidden name the Home strip has: two waiting gives two identical "Confirm ↗" buttons to a screen reader.
- Settings › Newsletters' row replaces the address with "The Overlap is waiting for you to confirm" in accent (`option-4/settings_390_light.png`): see "Settings row" in section 2.

**Changes that would make it better**

- Drop the sunrise rule and kicker color; use the accent (which Settings › Newsletters already uses for "Confirm your subscription") or plain ink with a heavier border.
- On phones, put Confirm and ✕ on their own line under the name and host (#836), and keep a short verb before the host ("Confirms on theoverlap.substack.com").
- Make ✕ a labeled "Hide" text button on the action line, away from Confirm.
- Add See the email / Dismiss to the My feeds rows.
- Rewrite after-Confirm as an honest pending state (see "After Confirm" in section 2).
- Use the regular avatar, not a dashed one; let "Waiting" in the row's text carry the state.

### Option 5: the confirmation as an entry at the top of the Home timeline

**What works**

- **The clearest explanation of any option**: a headline, then "It sent a confirmation to your address. Its issues can't arrive until you confirm.", then Confirm on <host> ↗ and See the email (`option-5/home-all-feeds_390_light.png`). The host is in the button itself, so the reader can't press Confirm without reading where it goes.
- It puts the action exactly where the reader's attention is.
- It mirrors the held email's own page (kicker, headline, sentence, actions), so the two read as one family.

**What doesn't**

- **It is what the owner treated as a bug.** "A confirmation never starts a feed" was written after the owner found a confirmation in their timeline (#833's follow-up). This option deliberately puts one back, styled like an article. Whatever the intent, it reopens that decision; if it's pursued, `decisions.md` needs to say why this is different.
- **It breaks "a timeline, not an inbox".** An actionable item pinned at the top of the reading list is the inbox's core move. It's also not "at the time it arrived": `timeline.html` renders it before all rows whenever the page isn't paginated (`{{if not .Before}}`), so it stays at the top as newer articles arrive.
- **It is huge on a phone.** One confirmation is about 40% of the first screen (`option-5/home-all-feeds_390_light.png`); two fill the whole screen before the first article (`option-5/two-waiting/home-all-feeds_390_light.png`).
- **It has no dismiss on Home.** A reader who didn't sign up, or who will do it later, has to look at it on every visit until they go to the email page.
- **It ignores the Cards layout**: in Cards it stays a full-bleed Headlines-style block with a tinted fill above framed cards (`option-5/home-all-feeds_390_light_cards.png`). It's in neither layout's grammar.
- **It shows only on tabs that have rows**: the Starred tab, empty, shows nothing (`option-5/home-starred-tab_390_light.png`), and a custom tab that filters out newsletters may or may not show it, depending on whether "timeline" means the tab or Home.
- Its time is "today" while every article row shows an absolute date ("Dec 1, 2026, 1:26 AM"): two time grammars on one list.
- **Inside `.article-list`** it's an `<article>`: screen readers' article navigation, the "You were here" divider and `data-seen-up-to` logic, and keyboard shortcuts that step through articles will all count it. That is a behavioral risk beyond looks.
- `Confirm on theoverlap.substack.com ↗` is a long primary button; a long host (Mailchimp's list hosts) will wrap the button or overflow at 390 px.

**Changes that would make it better**

- If the "entry" idea is kept, move it out of `.article-list` and give it ✕/Hide, so it's a pinned notice that borrows the entry's copy, rather than a fake article.
- Use its explanatory sentence in whichever option is chosen: it's the best copy in the set.
- Cap the host in the button with the existing `.btn-truncate` and put the full host in the sentence.

### Option 6: nothing on Home; a dot on My feeds in the nav and on the Newsletters tab; rows under "Waiting for you"

**What works**

- **Home stays a timeline**: the cleanest reading of "Reading" (`option-6-accent-dot/home-all-feeds_390_light.png`).
- **The My feeds row is the best-built component in the set**: avatar, name with the newsletter mark, one sentence with the host in bold, then Confirm ↗ and Dismiss on their own line (`option-6-sunrise-dot/my-feeds-newsletters-tab_390_light.png`, `option-6-accent-dot/my-feeds-newsletters-tab_1280_dark.png`). It follows #836's rules exactly, uses only existing controls, and has a grey list head like the rest of the app.
- It scales: two waiting is two identical rows (`option-6-accent-dot/two-waiting/my-feeds-newsletters-tab_390_light.png`).
- It has no collision with the confirm-email notice: Home's spot is untouched, so a new reader sees both (`option-6-sunrise-dot/email-unconfirmed/home-all-feeds_390_light.png`).
- Gmail forwarding is routed to Settings, where the forwarding setup lives (`option-6-sunrise-dot/gmail-forwarding/settings_390_light.png`).
- The accent dot ties to the accent text Settings › Newsletters already uses for "what it needs".

**What doesn't**

- **A dot is a badge.** It is the single most recognizable "unread" device in software. "No badges" is a rule about reading, and this is about an action, but readers can't see the distinction: they'll read a dot on My feeds as "something new in your feeds". It also reverses #847's "nothing in the nav" decision, which should be said explicitly.
- **It's easy to miss**, which is the original problem. At 7 px on the desktop rail it's barely visible beside a 20 px icon (`option-6-sunrise-dot/home-all-feeds_1280_light.png`, `option-6-accent-dot/home-all-feeds_1280_dark.png`). On a phone's tab bar it's more visible but says nothing about what or why.
- **Path 3 (signed up elsewhere, opens Home) gets only the dot.** A reader who doesn't go to My feeds never learns there's a confirmation; nothing on the page explains the dot.
- **Sunrise dot**: on the current section (My feeds open) the rail has a sunrise edge, the tab a sunrise underline, and now a sunrise dot on both: three sunrise marks meaning two things (`option-6-sunrise-dot/my-feeds-newsletters-tab_390_light.png`). `--brand` (not `--brand-strong`) on Paper is likely under the 3:1 non-text contrast WCAG 1.4.11 needs for a meaningful graphic; measure it.
- **The dot extends the tab underline.** The dot is inside the tab's link, so the sunrise underline stretches under it (`option-6-sunrise-dot/my-feeds-newsletters-tab_390_light.png`, `option-6-accent-dot/my-feeds-newsletters-tab_390_dark.png`).
- **Color-only meaning**: nothing visible says what the dot means. The `aria-label` helps screen readers; sighted readers get a colored circle.
- **The dot outlives Confirm** in the screenshots: `option-6-sunrise-dot/after-confirm/my-feeds-newsletters-tab_390_light.png` shows "On its way / Confirmed" with the dot still on the tab and the nav; so does `site-page/after-confirm/site-page_390_light.png`. If that's the simulation, fine, but it must clear on Confirm.
- **Dismiss is ambiguous and unguarded.** It posts to `/done`: it drops the confirmation everywhere, including Settings. Next to Confirm, with equal weight, with no undo and no flash shown, one mis-tap loses a sign-up. And "Dismiss" doesn't say whether it means "not mine" or "later".
- **Avatar floats mid-row.** In a tall row with an action line, the avatar is vertically centered, far below the name it belongs to (`option-6-sunrise-dot/my-feeds-newsletters-tab_390_light.png`). The CSS sets `.waiting-row-d { align-items: start }`, so this looks like a rule that didn't take effect.
- **Gmail forwarding state is muddled**: `option-6-sunrise-dot/gmail-forwarding/settings_390_light.png` shows a dot on the Settings avatar and a dot on My feeds, while the Settings row mentions only Gmail. If a newsletter confirmation is also waiting, the Settings row hides it.
- "Asked today" is terse and passive (who asked?).

**Changes that would make it better**

- Pair the dot with words somewhere the reader already looks; for example a quiet line in the existing notice spot once, the first time Home is opened after the confirmation arrives (see section 3, "Escalation").
- If a dot stays, use the accent, `--brand-strong` never `--brand`, position it outside the tab's underline, and don't show it on the tab that's already open.
- Rename Dismiss to "Not mine" or "Remove", with a flash and an undo, or keep "Dismiss" but move it after See the email so Confirm's neighbor is harmless.
- Top-align the avatar with the name.
- "Sent today" or "Arrived today" instead of "Asked today".

### Option 7: option 6's My feeds rows and tab dot, plus a notice on Home with Confirm ↗ and Not now on their own line

**What works**

- **It's the most consistent with #836**: sentence, then actions on their own line, on Home as on My feeds and on the site page (`option-7/home-all-feeds_390_light.png`, `option-7/my-feeds-all-tab_390_light.png`).
- **It unifies notices.** The confirm-email notice in the same layout (`option-7/email-unconfirmed/home-all-feeds_390_light.png`) is visibly better than today's, which puts Resend beside wrapping text and a stray "Wrong address?" on its own line (`option-1/email-unconfirmed/home-all-feeds_390_light.png`). That's an improvement to an existing page, not only to this feature.
- One-tap Confirm with the host in the sentence.
- No nav dot, so "nothing in the nav" survives.
- Desktop dark is balanced (`option-7/home-all-feeds_1280_dark.png`).

**What doesn't**

- **No way to see the email from Home.** Only Confirm and Not now; the name isn't a link (`option-7/home-all-feeds_390_light.png`). A reader who doesn't recognize the newsletter has to confirm blind or leave.
- **"Not now" promises a return** that the design doesn't define. If it's #847's ✕ (sets `notice_dismissed_at`, gone for good), "Not now" is the wrong word. If it comes back, say when.
- **Two waiting: the second is invisible** (`option-7/two-waiting/home-all-feeds_390_light.png`).
- **It's three lines plus a button row on a phone**, about the height the owner objected to, though better organized (`option-7/home-all-feeds_390_light.png`).
- **The confirm-email notice still wins the spot**, so a new reader sees only one (`option-7/email-unconfirmed/home-all-feeds_390_light.png`).
- "The Overlap is waiting for you to confirm your subscription on theoverlap.substack.com." is long; the subject is the newsletter but the action is the reader's.
- Confirm ↗ in the notice has no visually hidden name; the My feeds row's does.
- The Newsletters tab dot uses sunrise here (`option-7/my-feeds-all-tab_390_light.png`); same issues as option 6.

**Changes that would make it better**

- Make the name a link to the email ("**The Overlap** wants you to confirm…") or add See the email as a third, quiet action.
- Rename "Not now" to "Hide", or make it truly temporary ("Remind me tomorrow") and say so.
- Shorten: "Confirm your subscription to **The Overlap** on theoverlap.substack.com." (the verb first, as option 1).
- Add "and one other" when more are waiting.
- Decide the priority with the confirm-email notice (section 2).

---

## 2. Cross-cutting issues

### Home and its tabs

- The notice spot sits under the timeline tabs, so it looks scoped to the tab you're on. On "Starred" or "Quiet posters", a newsletter confirmation is unrelated to the content, yet hiding it on some tabs makes it vanish depending on where the reader last stood.
- If anything is on Home, it should be on every tab, as #847 decided; that's the only rule a reader can predict. The awkwardness is placement, not presence: consider whether the spot belongs above the tabs (page-level) rather than below them (tab-level). That's a change to the existing spot, so it would apply to the confirm-email notice too.
- Option 5 is the exception that proves it: as a timeline entry it can't be on every tab coherently (it disappears from the empty Starred tab).

### Persistence

- A to-do should stay visible until it's done or the reader says "not mine", and the reader's "later" should be respected. That's three states: waiting, hidden from Home (still in My feeds and Settings), and resolved (confirmed or removed).
- While the reader is looking at the list itself (My feeds › Newsletters), an extra marker on the open tab is redundant; the rows are the marker. Nav dots on the current section are similar.
- No option shows a reader-facing "hidden" state: after ✕ or Not now, where does it go, and how does the reader find it? A one-line flash ("Hidden from Home. It still waits in My feeds.") would answer it.

### Two patterns

- Today the confirm-email notice and this feature are both "something outside Paper Round needs you". Two different layouts for the same kind of request is confusing; option 7 shows one layout can serve both, and that the existing confirm-email notice benefits.
- Their **priority** is the real issue. Today the confirm-email notice always wins. A new reader is both unconfirmed and actively signing up to newsletters, so for them every newsletter notice is suppressed on Home. Options: let a confirmation that arrived in the last day win (it's time-sensitive and the reader is mid-task); or let the spot hold both, one under the other, divided by a rule; or show the newsletter notice on My feeds only until the email is confirmed (that's what options 1–3 already do).

### Indicators and color

- A dot in the nav is a badge in every reader's vocabulary, whatever it means here. If one is used, say so in "Reading" as a second exception, with the limit (never a number, only for things the reader must act on, cleared by acting).
- Sunrise is the "you are here" color; using it for "needs you" muddles both (options 4, 6-sunrise, 7). The accent is already this feature's "needs you" color on Settings › Newsletters ("Confirm your subscription" in accent), so the accent is the consistent choice if color is used at all.
- `--brand` is lighter than `--brand-strong`; the latter exists because the former didn't pass AA. Any sunrise mark that carries meaning should use `--brand-strong`.

### One-tap Confirm: trust and safety

- **It inverts the safety argument when the reader didn't sign up.** The whole reason for "never click for the reader" is that someone else can sign the address up. A large primary Confirm on Home makes confirming the easiest action for exactly that unwanted mail. The email page solves this by showing the email and "Didn't sign up? Dismiss it, or block the sender" (`current-app/held-email-page_390_light.png`); none of the Home placements carry that sentence.
- **Showing the host is necessary but not sufficient.** It's the right signal for a reader who expected the confirmation; it's meaningless to one who didn't. Options 4–7 show the host; options 1–3 don't need to (they lead to the email page).
- **The POST marks it done before the reader finishes.** One-tap posts, marks the confirmation done, then redirects. If the publisher's page fails, the reader closes the tab, or the link has expired, the confirmation has already left Home, My feeds and Settings. That's a quiet loss with no way back. The `ping` on the email page has the same flaw; one-tap spreads it to every placement.
- Consider making one-tap conditional on provenance: if the reader pressed Sign up on that site's page (or copied their address from My feeds) recently, one tap is safe and expected; otherwise the row leads to the email page. That also makes the site page's "Waiting for its email" state real, which today needs the server to know the reader pressed Sign up, an external link it doesn't track.

### After Confirm

- Every after-Confirm state says "Confirmed" (`option-4/after-confirm/my-feeds-newsletters-tab_390_light.png`, `option-6-sunrise-dot/after-confirm/my-feeds-newsletters-tab_390_light.png`, `site-page/after-confirm/site-page_390_light.png`). Paper Round doesn't know that; it knows the link was opened.
- An honest state: "Opened theoverlap.substack.com. Its first issue will show up here once the publisher confirms. Didn't work? Open it again." Keep it until the first issue arrives (which already marks it done) or 14 days pass.

### Settings row

- Options 4–7 replace the address in the Settings › Newsletters row with "<name> is waiting for you to confirm" (`option-4/settings_390_light.png`, `option-6-sunrise-dot/gmail-forwarding/settings_390_light.png`). The address is the row's job; a reader going to Settings to copy it now sees a status line instead. Show the status as an extra line under the address.
- With both a forwarding and a newsletter confirmation waiting, the row names only Gmail; a row can't say two things, which is another argument for a second line ("Gmail and The Overlap are waiting for you").

### Copy

- Verbs: the set uses Confirm, Open, See the email, Dismiss, Not now, Hide, ✕, for overlapping meanings. Settle on three: Confirm (opens the publisher), See the email (opens our page) and one for "not mine / remove" distinct from one for "hide here".
- "Subscription" is fine, but the app's own word is "arrives as a feed"; option 6's "and it arrives as a feed" ties the action to what the reader gets, which is the best motivator.
- "↗" is read as "north east arrow" by screen readers. Every external Confirm needs "(opens <host> in a new tab)" in its accessible name; only option 4's Home strip and option 6's rows have any hidden name, and neither says "new tab".

### Accessibility, across options

- ✕ at 32 px next to an external-link button (option 4) risks mis-taps; text buttons on an action line avoid it.
- Notices have no live region; that's right for something present at page load, and should stay so (don't announce on every page).
- A visually hidden name on every Confirm and every See the email, so lists of several are distinguishable.

### Several confirmations

- Only options 4, 5 and the My feeds rows show more than one. Every notice option (1, 2, 3, 7) silently shows only the newest. At minimum say "and one other" / "and 2 others" in the sentence, linking to My feeds.

---

## 3. Ideas the options don't cover yet

- **Escalation instead of a fixed placement.** Lead in context first (the site page's arrived state and the My feeds rows), and only if the confirmation is still waiting the next time the reader opens Home, show one notice there. That covers path 3 without a nav dot and keeps Home quiet for paths 1 and 2, where the reader already saw it in place.
- **Provenance-aware Confirm** (see section 2): one tap when the reader started the sign-up from Paper Round in the last hour or day; See the email otherwise. The site page's "waiting" state needs Sign up to go through Paper Round (a small POST that records the intent and redirects), which also provides that provenance.
- **A pending state that holds the reader's hand.** After Confirm, keep the row as "Opened, waiting for its first issue" with "Open again", until an issue arrives. Readers whose publisher page failed have a way back.
- **Notice that holds both requests.** If the confirm-email notice and a newsletter confirmation are both waiting, one notice frame with two sentences and their action lines, separated by a rule, instead of a priority rule that hides one.
- **Option 6's row as the shared component.** It's the strongest piece in the set; it could be the shape used on My feeds, the site page (already nearly identical) and, in a compact form, the Home notice, so the three places look like one thing.
- **Site page**: the after-confirm state drops all actions, so the row changes shape (`site-page/after-confirm/site-page_390_light.png`), against #836's "same parts in the same places". Keep the action line with See the email (or "Open again") so the row's shape holds. The after-sign-up state ("If it asks you to confirm, Confirm shows up here") is good copy, but loses the sentence about what the newsletter sends; keep both.
- **Expiry visibility**: confirmations are held 14 days, and publishers' links often expire sooner. "Arrived 3 days ago" in place of "Asked today" helps the reader judge whether the link still works.

---

## 4. Broken or unpolished in the screenshots

- `option-3/home-all-feeds_390_light.png`, `option-3/my-feeds-websites-tab_390_light.png`, `option-3/my-feeds-newsletters-tab_390_dark.png`: the ✕ wraps onto its own line at the bottom left of the notice.
- `option-1/two-waiting/home-all-feeds_390_light.png`, `option-2/two-waiting/...`, `option-3/two-waiting/...`, `option-7/two-waiting/home-all-feeds_390_light.png`: identical to one waiting; the second confirmation has no trace.
- `option-4/two-waiting/home-all-feeds_390_light.png`: "Weekend Longreads" wraps beside the Confirm button; the host line falls under it with uneven spacing.
- `option-4/home-all-feeds_390_light.png`: on phones the host stands alone with no verb.
- `option-4/after-confirm/home-all-feeds_390_light.png`: green check under "FINISH SUBSCRIBING" with "Confirm in the tab that opened": done and not done at once.
- `option-4/home-all-feeds_390_light.png`, `option-4/home-starred-tab_390_light.png`: sunrise top rule directly under the sunrise tab underline.
- `option-4/my-feeds-newsletters-tab_1280_dark.png`: dashed avatar loses its tile color in Dark.
- `option-5/home-all-feeds_390_light_cards.png`: the entry ignores the Cards layout.
- `option-5/home-all-feeds_1280_dark.png`: "today" beside absolute dates on every other row.
- `option-6-sunrise-dot/my-feeds-newsletters-tab_390_light.png`, `option-6-accent-dot/my-feeds-newsletters-tab_390_dark.png`, `option-6-accent-dot/my-feeds-newsletters-tab_1280_dark.png`: the tab underline extends under the dot.
- `option-6-sunrise-dot/my-feeds-newsletters-tab_390_light.png`, `option-6-accent-dot/two-waiting/my-feeds-newsletters-tab_390_light.png`: avatars centered in tall rows, detached from their names (the CSS's `align-items: start` isn't taking effect).
- `option-6-sunrise-dot/after-confirm/my-feeds-newsletters-tab_390_light.png`, `site-page/after-confirm/site-page_390_light.png`: dots still shown after "Confirmed".
- `option-6-sunrise-dot/gmail-forwarding/settings_390_light.png` and `_1280_light.png`: dots on both Settings and My feeds while the Settings row names only Gmail.
- `option-1/home-all-feeds_390_light.png` vs `option-1/home-all-feeds_1280_dark.png` (and the same pair for options 2, 3 and 7): the notice is nearly invisible in Light and the loudest element in Dark.
- `option-1/email-unconfirmed/home-all-feeds_390_light.png` (and options 2–5): the prototype's `.notice a:not(.btn)` rule also restyles the existing confirm-email notice's "Wrong address?" link as bold ink; scope it to the new notice.
- `site-page/after-confirm/site-page_390_light.png`: the newsletter row loses its action line, changing shape between states.
- `option-1/settings_390_light.png` vs `option-4/settings_390_light.png`: the Settings row trades the address for a status line.

---

## Summary of the most important findings

1. **One-tap Confirm undercuts the safety model for unexpected confirmations** and marks the confirmation done before the reader finishes; it needs a "didn't sign up?" path everywhere it appears, an honest pending state after Confirm, and ideally provenance (one tap only when the sign-up started in Paper Round).
2. **Every notice option (1, 2, 3, 7) hides the second confirmation, and loses the spot to the confirm-email notice**, so new readers, the most likely to sign up, see nothing on Home.
3. **The existing notice is nearly invisible in Light and loud in Dark**; any notice option inherits that imbalance.
4. **Sunrise is overloaded** in options 4, 6-sunrise and 7; the accent is already this feature's "needs you" color.
5. **Option 5 puts back what the owner treated as a bug** (a confirmation in the timeline) and sits inside `.article-list` as an `<article>`.
6. **Option 6's row is the best-built component** and could be shared by My feeds, the site page and a Home notice; its Dismiss needs a clearer name and an undo, and its avatar alignment is off.
7. **A nav dot is a badge to readers** and reverses #847's "nothing in the nav"; if kept, record it as an exception in "Reading", and fix the dot under the tab underline and the dot that outlives Confirm.
8. **Phone layouts in options 3 and 4 break #836's rule** (orphaned ✕; button beside wrapping text).
