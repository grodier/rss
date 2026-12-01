# Design review brief: how a waiting newsletter confirmation reaches the reader

## The product

Paper Round is a server-rendered RSS reader (Go, HTML templates, progressive-enhancement TypeScript; every page works without JavaScript).
The code is at `/home/user/rss`. Its rules are in `CLAUDE.md`, and the reasons behind them are in `docs/decisions.md`.

Points from those files that bear on this review:

- **Reading is a timeline, not an inbox.** There are no unread counts, badges, "N new" indicators or "mark all read" (`docs/decisions.md`, "Reading").
- **It looks like a paper, not a social app.** It has headline-led rows, barely rounded corners, and the logo's ink, sky and sunrise. Sunrise is the orange used for the current place: the rail's edge and the tab underline.
- **Every page must look right in each theme (Light, Dark) and each article layout (Headlines, Cards)**, at desktop and phone widths.
- **Home has timeline tabs** (here: "All feeds", "Quiet posters", "Starred"). A reader can make more.
- **My feeds has kind tabs** (All, Websites, Newsletters). Newsletters are a kind of feed.
- **Notices.** There is one notice spot above the first article on Home. At most one message shows there, in this order: a flash (the result of the last action), then the confirm-your-email notice (`internal/ui/templates/partials/confirm_notice.html`).
- **Rules the owner approved at a recent checkpoint for a related row** (#836, a site's newsletter on its site page; see "A site's newsletter is a row under its header" in `docs/decisions.md`):
  - actions on a line of their own at every width, so a button never sits beside text that wraps;
  - the same parts in the same places in every state;
  - tight spacing within a group and clear space between groups;
  - only sizes and controls the app already uses.
- **Design changes.** A new visual device needs a reason to differ from existing patterns, or it becomes a pattern other places should adopt.

Read "Newsletters" in `docs/features.md` and `docs/decisions.md` for how newsletters work, and issue #847 (`gh api repos/grodier/rss/issues/847 --jq .body`).
Decisions in those files may be revisited if the review finds a better experience; say so where you think one should be.

## The problem

A reader signs up to a newsletter on the publisher's site using their Paper Round address.
Many newsletters then send a confirmation email ("double opt-in"). Until the reader opens its link, no issues arrive.
Paper Round never opens that link for them, because anyone who knew the address could otherwise sign them up to anything.
Today the confirmation waits in Settings › Newsletters, under "Waiting for you". Each held email is a row that opens the email's own page, which has Confirm (a link to the publisher's page in a new tab, using `ping` to mark it done; Firefox sends no ping), Dismiss and Block.
Readers don't look in Settings, so confirmations go unanswered.
Issue #847 asks for a way to lead the reader to it. The owner's note in the issue: the planning prototype's notice took four lines on a phone, and its Open and ✕ crowded the text.

The ways a reader signs up, and where they probably are when the confirmation lands (usually within a minute):

1. From a site's page in Paper Round (its newsletter row has Copy your address and Sign up, which opens the publisher's page in a new tab). They return to the site page they left.
2. After copying the address from My feeds › Newsletters. They return to My feeds.
3. Somewhere else entirely (on a phone, from a link, another day). They next open Paper Round on Home.
4. Gmail forwarding setup: Gmail sends a confirmation to the address. This is part of setting up the address, not a newsletter.

Questions raised during the owner's review, which the review should weigh. These are open, not settled:

- **Home tabs.** Home has several timeline tabs. Should anything about a confirmation appear on Home? If so, on which tab, given that it's unrelated to the timeline's content and that showing it on only some tabs may hide it?
- **Persistence.** If an indicator marks where something waits, should it stay while the reader is looking at that place, until they act?
- **Two patterns.** The confirm-your-email notice and this feature might use different patterns. Is that justified or confusing?
- **Indicators.** Is an indicator in the navigation acceptable for something that needs the reader's action, given the "no badges" rule for reading? Which color, given that sunrise already marks the current place?
- **One tap.** Should Confirm be one tap from wherever the confirmation appears, rather than only from the email's own page? What does that cost in trust (the host the link opens) and safety?

## The options

All options are built as a working prototype in the real app (branch `claude/vibrant-clarke-ml67v3`, files `internal/server/proto.go`, `internal/ui/templates/partials/proto_waiting.html` and `web/app/styles/partials/waiting.css`, plus small edits to `timeline.html`, `feeds.html`, `nav.html`, `settings.html` and `site.html`). The code uses letters for the options: option 1 = `a1`, 2 = `a2`, 3 = `a3`, 4 = `b`, 5 = `c`, 6 = `d`, 7 = `e`.
In the prototype, ✕ and Not now do nothing, and states like "after Confirm" are simulated.
Where an option shows Confirm outside the email's page, it's a form that posts to `/settings/newsletters/held/{id}/confirm` in a new tab. That marks the confirmation done, then redirects to the publisher's link, in every browser.

- **Option 1.** A notice in the existing notice spot on Home (every tab) and above My feeds' search box: "Confirm your subscription to <name>.", with the name linking to the email's page, and a ✕ that hides the notice only.
- **Option 2.** The same spots: an envelope icon, the name as a link to the email's page, and ✕.
- **Option 3.** The planning prototype's notice: "Confirm your subscription to <name>.", an Open button to the email's page, and ✕.
- **Option 4.** A framed strip above the first article on Home (every tab), with a sunrise top rule and a small-caps "Finish subscribing" kicker. It has a row per confirmation: avatar, name, the host Confirm opens, a Confirm ↗ button and ✕. My feeds lists the confirmation as a row at the top of the All and Newsletters tabs ("Waiting for you to confirm", dashed avatar, Confirm ↗). The Newsletters tab gets a dot only when another kind's tab is open.
- **Option 5.** The confirmation as an entry at the top of the Home timeline, at the time it arrived: a kicker, a heading "Confirm your subscription to <name>", a sentence, then Confirm on <host> ↗ and See the email. My feeds lists it as in option 4.
- **Option 6.** Nothing on Home. A dot on My feeds in the navigation (the rail on desktop, the tab bar on phones) and on the Newsletters tab, both shown until the confirmation is confirmed or dismissed. My feeds lists the confirmation under "Waiting for you" on the All and Newsletters tabs, as a My feeds row: avatar, name, one sentence with the host, then Confirm ↗ and Dismiss on their own line. Gmail's forwarding confirmation puts the dot on the Settings avatar instead, and the Settings Newsletters row says what's waiting. Shown with the dot in the accent (blue) and in sunrise (orange).
- **Option 7.** Option 6's My feeds rows and tab dot, with no navigation dot. Home gets a notice in the notice spot (every tab), laid out as the sentence, then Confirm ↗ and Not now on their own line. The confirm-your-email notice is shown in the same layout (sentence, then Resend and Change address) for comparison with its current layout.

Shared by options 4, 6 and 7:

- **The site page's newsletter row changes with each state:**
  - before sign-up: today's row;
  - right after Sign up: the sentence says it's waiting, and the buttons stay;
  - when the confirmation has arrived: Confirm ↗ and See the email;
  - after Confirm: a sentence saying the first issue will arrive.

  A script would re-check the page for a few minutes after Sign up.
- **Settings' Newsletters row** shows "<name> is waiting for you to confirm" in the accent color instead of the address.

## The screenshots

They're in this directory (`review/`), taken from the running app with seeded data. Read them with your image-reading tool.
File names are `<page>_<width>_<theme>[_cards].png`: width 1280 is desktop and 390 is a phone (taken at 2× scale); the theme is light or dark; `_cards` is the Cards layout (others are Headlines).

- **`option-N/`:**
  - Home ("home-all-feeds", "home-starred-tab");
  - My feeds' tabs;
  - Settings;
  - `two-waiting/`: two confirmations waiting;
  - `email-unconfirmed/`: Home for a reader who hasn't confirmed their account's email address, so the confirm-email notice competes for the spot.

  `option-4/after-confirm/` and `option-6-sunrise-dot/after-confirm/` show the state just after Confirm, and `option-6-sunrise-dot/gmail-forwarding/` shows forwarding.
- **`site-page/`:** the site page's states: before-sign-up, after-sign-up, arrived, after-confirm.
- **`nothing-waiting/`:** the pages with no confirmation waiting, for reference.
- **`current-app/`:** today's Settings › Newsletters and the held email's page, where Confirm is now.

You can also run the app yourself if you need to. It's at http://localhost:8080. Log in as `alex@example.com` with password `paperround-dev-1`, and set a `proto` cookie to the option's letter (`proto_dot=sunrise` for the sunrise dot).
To keep the review independent, judge from the screenshots, the code and the docs. Don't read the git log or commit messages.

## What to produce

A thorough design and UX review. **Give feedback, not a recommendation: don't pick or rank options.**

Write it to `review/FEEDBACK.md`:

1. **For each option:**
   - what works;
   - what doesn't, with the screenshot it's visible in;
   - concrete changes that would make that option better.

   Cover:
   - visual design and consistency with the rest of the app;
   - phone and desktop;
   - both themes and both layouts;
   - copy;
   - accessibility (screen readers, focus, touch targets, color contrast and color-only meaning);
   - edge cases (several confirmations, the confirm-email notice, nothing waiting, after Confirm, a confirmation the reader didn't expect).
2. **Cross-cutting issues** that apply to several options, including the open questions above.
3. **Ideas the options don't cover yet,** if any: new options or combinations, and changes to the shared pieces (the site page, Settings, one-tap Confirm).
4. **Anything in the screenshots that looks broken or unpolished,** with the file name.

Be specific and direct, and severe where it's warranted. End your final message with a short summary of the most important findings.
