# #847 design checkpoint: progress (prototype branch, not for merging)

Published page: https://claude.ai/artifact/3jRqCi2Kf9ib7XDCYu9Jwa (private; update it by publishing the same page).

## Process the owner asked for (each round)
1. Send the current options to an independent reviewer agent: neutral brief, no recommendation of ours, feedback only.
2. Refine the options from the feedback.
3. Send the refined options to a second independent agent to decide.
4. Update the page and report.

## Done
- Round 1–2: options a1–a3, b, bdot, c, d, e (cookie `proto`).
- Round 2 review: round2-review-feedback.md.
- Round 3: options na (A, notice), nb (B, dots), nc (C, dots + first-visit notice); decision: A (round3-decision.md).

## Round 4 (in progress)
Owner feedback to add to the review:
- Many newsletters at first start: a long list on Home feels wrong? Can they be dismissed, and what happens then? ✕ instead of Hide to shorten the button row? A slider of notifications? Or is this a reason not to use Home?
- If they're notifications, should they stand out more on the timeline? Without extra style, a divider so it doesn't look like part of the top post, or is the border enough?
- Site page after confirmation: how long does that state last (always seeing it would be odd)? Open again vs See the email: what's the difference, and why open again once confirmed?
- What does Not mine actually do?

Steps: [x] review brief v4 + captures (scratchpad review4/, script capture3.sh) [x] review agent (round4-review-feedback.md) [x] refine: options P (pa, persistent Home notice) and F (pf, one-time flash), shared rows/site/settings in proto_r4.html; pack in scratchpad decide4/ via capture4.sh [x] decision: P (round4-decision.md) [x] page updated [ ] refine [ ] decision agent [ ] page + report.

## Running locally (after a container restart)
service postgresql start; .env has RSS_DB_DSN, RSS_NEWSLETTER_DOMAIN=in.localhost, RSS_INBOUND_SECRET; user alex@example.com / paperround-dev-1 (seed.sql); restart.sh rebuilds assets and runs the app with workers off; shot.js takes screenshots (PROTO, STATE, DOT, PROV, THEME, W, LAYOUT env).
