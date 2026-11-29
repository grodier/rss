package newsletter

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/grodier/rss/internal/ingest"
	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/sanitize"
	"golang.org/x/net/html"
)

// viewOnlineWords match a view-online link's whole text: "View online",
// "Read online", "View this email in your browser", "View in browser",
// "View this post on the web", "Web version". The whole text, so a sentence
// that happens to mention a browser ("Open the app in your browser to
// unsubscribe") isn't one: the link becomes the article's canonical URL, and
// a link repeated on every issue would collapse them as copies.
var viewOnlineWords = regexp.MustCompile(`(?i)^\s*(?:(?:view|read)(?:\s+(?:it|this|the))?(?:\s+(?:email|e-mail|post|issue|newsletter|message|edition|version))?\s+(?:online|in\s+(?:(?:your|a|the)\s+)?(?:web\s+)?browser|on\s+the\s+web)|(?:web|browser|online)\s+version)\s*[.!»›→]?\s*$`)

// ViewOnlineURL returns the email's view-online link: its first https link
// whose whole text reads like "view online" or "view in your browser", ""
// when there's none. It becomes the article's link.
func ViewOnlineURL(e rss.Email) string {
	for _, l := range links(e.HTML) {
		if l.text != "" && viewOnlineWords.MatchString(l.text) {
			return l.url.String()
		}
	}
	return ""
}

// FirstImage returns the email's first real image: the first <img> with an
// absolute http(s) src that isn't a tracking pixel or spacer (see
// sanitize.IsTrackingPixel), "" when there's none. It becomes the article's
// image, so Cards show newsletters with pictures; enrichment never fetches a
// newsletter's links.
func FirstImage(e rss.Email) string {
	z := html.NewTokenizer(strings.NewReader(e.HTML))
	for {
		tt := z.Next()
		if tt == html.ErrorToken {
			return ""
		}
		if tt != html.StartTagToken && tt != html.SelfClosingTagToken {
			continue
		}
		tok := z.Token()
		if tok.Data != "img" {
			continue
		}
		var src string
		for _, a := range tok.Attr {
			if a.Key == "src" {
				src = strings.TrimSpace(a.Val)
			}
		}
		if !strings.HasPrefix(src, "https://") && !strings.HasPrefix(src, "http://") {
			continue
		}
		if sanitize.IsTrackingPixel(tok.Attr) {
			continue
		}
		return src
	}
}

// Excerpt returns the article's excerpt: the email's preheader (see
// sanitize.Preheader), the preview text its sender wrote for it, else the
// text of its first paragraph with any, else its first line of text, cut as
// feeds' excerpts are (rss.Shorten to ingest.ExcerptLen).
func Excerpt(e rss.Email) string {
	text := sanitize.Preheader(e.HTML)
	if text == "" {
		text = firstParagraph(e.HTML)
	}
	if text == "" {
		for _, line := range strings.Split(htmlText(e.HTML), "\n") {
			if text = strings.Join(strings.Fields(line), " "); text != "" {
				break
			}
		}
	}
	return rss.Shorten(text, ingest.ExcerptLen)
}

// firstParagraph returns the whitespace-collapsed text of the first <p> with
// any text, "" when there's none. Inline tags join their text as written
// ("<b>S</b>ubstack" is "Substack"); a <br> or block tag inside is a space.
func firstParagraph(body string) string {
	z := html.NewTokenizer(strings.NewReader(body))
	depth := 0 // inside a <p>
	var b strings.Builder
	for {
		tt := z.Next()
		switch tt {
		case html.ErrorToken:
			return ""
		case html.TextToken:
			if depth > 0 {
				b.Write(z.Text())
			}
			continue
		}
		name, _ := z.TagName()
		tag := string(name)
		switch {
		case tag == "p" && tt == html.StartTagToken:
			depth++
		case tag == "p" && tt == html.EndTagToken && depth > 0:
			depth--
			if depth > 0 {
				continue
			}
			if text := strings.Join(strings.Fields(b.String()), " "); text != "" {
				return text
			}
			b.Reset()
		case depth > 0 && blockTags[tag]:
			b.WriteByte(' ')
		}
	}
}

// article returns the article an email becomes, received at receivedAt:
// titled with its Subject, its HTML as content, its view-online link as its
// URL (canonicalized, so a feed's copy of the same post is recognized), its
// first real image and an excerpt, published and placed at the time
// received. Its external ID is the Message-ID, else a hash of what the email
// says, so a replay adds nothing.
func article(e rss.Email, receivedAt time.Time) rss.Article {
	view := ViewOnlineURL(e)
	return rss.Article{
		ExternalID:   externalID(e),
		URL:          view,
		CanonicalURL: ingest.CanonicalURL(view),
		ImageURL:     FirstImage(e),
		Title:        e.Subject,
		Content:      e.HTML,
		Excerpt:      Excerpt(e),
		PublishedAt:  receivedAt.UTC(),
	}
}

// externalID returns the email's Message-ID, else a hash of its From, Date,
// Subject and body.
func externalID(e rss.Email) string {
	if e.MessageID != "" {
		return e.MessageID
	}
	sum := sha256.Sum256([]byte(e.From + "\n" + e.Date.UTC().Format(time.RFC3339Nano) + "\n" + e.Subject + "\n" + e.HTML))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// feedTitle returns the title of a feed first made by e, of kind k (from
// Classify): From's display name, else List-Id's description, else From's
// domain. For a manual forward, whose From is the reader and whose
// forwarded block gives only an address, it's the forwarded sender's
// domain. Readers can rename it.
func feedTitle(e rss.Email, k Kind) string {
	if k == ManualForward {
		return domain(e.ForwardedFrom)
	}
	if e.FromName != "" {
		return e.FromName
	}
	if e.ListName != "" {
		return e.ListName
	}
	return domain(e.From)
}

// unsubscribeURL returns e's https List-Unsubscribe link, the first of its
// <…> entries that is one, "" when there's none (a mailto: one is never
// used: we never send mail on the reader's behalf).
func unsubscribeURL(e rss.Email) string {
	for _, part := range strings.Split(e.ListUnsubscribe, ",") {
		part = strings.TrimSpace(part)
		if !strings.HasPrefix(part, "<") || !strings.HasSuffix(part, ">") {
			continue
		}
		if u := strings.TrimSpace(part[1 : len(part)-1]); strings.HasPrefix(strings.ToLower(u), "https://") {
			return u
		}
	}
	return ""
}

// oneClickUnsubscribe reports whether e allows RFC 8058 one-click
// unsubscribe: an https List-Unsubscribe and List-Unsubscribe-Post:
// List-Unsubscribe=One-Click.
func oneClickUnsubscribe(e rss.Email) bool {
	return unsubscribeURL(e) != "" && strings.EqualFold(strings.ReplaceAll(e.ListUnsubscribePost, " ", ""), "List-Unsubscribe=One-Click")
}

// note returns what a newsletter feed's debug note records about e: its
// List-Id, the verdict, its kind, and whether it was sent to the reader's
// address (the store adds how it was sorted). Never its subject or body.
func note(e rss.Email, v Verdict, k Kind, toReader bool) string {
	return fmt.Sprintf("list-id=%q verdict=%s kind=%s to-reader=%t", e.ListID, v, k, toReader)
}
