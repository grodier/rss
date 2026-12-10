# 1. Article rows have two layouts: Headlines by default, Cards as a setting

Status: accepted (#680, the owner's pick of three options after three rounds)

## Context

Rows were social-timeline cards: the feed's avatar in its own column and a framed preview under its name.
Beside Bluesky the app looked like it, on phones above all, where every app has the same bars and the row is what's left.

## Decision

Headlines is the default: the feed as a kicker, a large headline across the row, then the excerpt beside the picture, with no frame.
It also shows about twice the articles per desktop screen.
Cards stays as a choice in Settings › Reading, and is not a compatibility path.
Every change to article rows is designed, built and screenshotted in both (conventions.md).

## Alternatives rejected

- Headlines only: a framed card reads as one thing to press without hovering, and gives pictures more room; some readers will want that.
- A thumbnail beside the headline on phones too: denser, but cramped.
- A frame around each Headlines row: clearest to press, but on a phone it was the card again.
- Serif headlines, and a masthead in place of the rail: further from the app's voice; the masthead shows nothing on phones and two sticky bars cost height.

## Consequences

Every row change costs two designs and two sets of screenshots.
Dropping Cards later takes a setting away from the readers who chose it, so it waits for usage data (backlog, "Decide whether both article layouts stay").
