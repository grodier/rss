# 3. Fonts and site icons are copies served from our own origin

Status: accepted (fonts with the redesign; site icons planned in #309)

## Context

Pages need web fonts and each site's icon.
Loading either from its source tells that host who is reading, and needs the CSP opened beyond `default-src 'self'`.

## Decision

The fonts (Bricolage Grotesque, Newsreader) are self-hosted from `web/shared/fonts`, subset to Latin.
Site icons are downloaded, checked and served from `/sites/{id}/icon?v={hash}` with a sandboxing CSP and `nosniff`: PNG, JPEG, GIF or ICO only, never SVG, which could run script from our origin.
An icon under 32 px or far from square keeps the letter avatar: a stretched favicon looks worse than the letter.
X's and Bluesky's logos are files the stylesheet uses as masks, since the CSP blocks inline SVG and `data:` URLs.

## Alternatives rejected

- Google Fonts and hotlinked icons: no storage or refresh job, but a third-party request on every page, publishers' hotlink blocking breaks icons, and an icon's real size is only known after downloading it anyway.
- SVG icons: crisp at any size, but script from our origin.

## Consequences

The app stores icons and runs a runner to recheck them (about every 30 days, with conditional requests).
Fonts are part of the bundle and its budget; adding a weight or script costs bytes on every first visit.
