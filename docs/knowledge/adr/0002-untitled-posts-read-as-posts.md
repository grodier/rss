# 2. A post with no title reads as a post, not as a headline

Status: accepted (#859, the owner's pick of three options)

## Context

Mastodon and Bluesky feeds give items no title.
Rows showed the post's opening twice: cut short as a bold headline, then again as the excerpt.

## Decision

"No title" means the feed gave none (`Article.Untitled`), whatever enrichment found: a social post's page title is its author and text, not a title.
Such a row's main content is the post's text, at reading size and as the link, under a visually hidden "Post by {feed}" heading so heading navigation still reaches every row.
Lists of links name it by the start of its text (`ListTitle`); Share keeps the page title, which names the author for whoever receives it.
A post with no text falls back to `DisplayTitle`.

## Alternatives rejected

- The first sentence as the headline and the rest as the excerpt: keeps every row headline-led, but first sentences are often fragments or run on, and it makes up a title the author never wrote.
- The headline without the repeated excerpt: the smallest change, but a bold cut-off sentence still reads as a broken headline, and drops the rest of the post.

## Consequences

Rows, the article page and every list of links branch on `Untitled`; enrichment never gives such an item a headline.
