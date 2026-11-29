package newsletter

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/grodier/rss/internal/ingest"
	"github.com/grodier/rss/internal/rss"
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

// maxPixel is the largest an image can be, in either dimension, and still be
// a tracking pixel or a spacer rather than a picture.
const maxPixel = 3

// FirstImage returns the email's first real image: the first <img> with an
// absolute http(s) src that isn't a tracking pixel or spacer (3 px or less
// wide or tall, by its attributes or inline style), "" when there's none. It
// becomes the article's image, so Cards show newsletters with pictures;
// enrichment never fetches a newsletter's links. #831's
// sanitize.IsTrackingPixel replaces the size check once it merges.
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
		var src, width, height, style string
		for _, a := range tok.Attr {
			switch a.Key {
			case "src":
				src = strings.TrimSpace(a.Val)
			case "width":
				width = a.Val
			case "height":
				height = a.Val
			case "style":
				style = a.Val
			}
		}
		if !strings.HasPrefix(src, "https://") && !strings.HasPrefix(src, "http://") {
			continue
		}
		if tiny(width) || tiny(height) || tiny(styleValue(style, "width")) || tiny(styleValue(style, "height")) {
			continue
		}
		return src
	}
}

// tiny reports whether a size, "1", "1px" or " 0 ", is maxPixel or less. An
// empty or unreadable size isn't tiny.
func tiny(size string) bool {
	size = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(size)), "px")
	n, err := strconv.ParseFloat(strings.TrimSpace(size), 64)
	return err == nil && n <= maxPixel
}

// styleValue returns a property's value in an inline style, "" when it's
// not there.
func styleValue(style, property string) string {
	for _, decl := range strings.Split(style, ";") {
		k, v, ok := strings.Cut(decl, ":")
		if ok && strings.EqualFold(strings.TrimSpace(k), property) {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

// Excerpt returns the article's excerpt: the text of the email's first
// paragraph with any, else its first line of text, cut as feeds' excerpts
// are (rss.Shorten to ingest.ExcerptLen). #831's sanitize.Preheader comes
// first once it merges.
func Excerpt(e rss.Email) string {
	text := firstParagraph(e.HTML)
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

// Article returns the article an email becomes, received at receivedAt:
// titled with its Subject, its HTML as content, its view-online link as its
// URL (canonicalized, so a feed's copy of the same post is recognized), its
// first real image and an excerpt, published and placed at the time
// received. Its external ID is the Message-ID, else a hash of what the email
// says, so a replay adds nothing.
func Article(e rss.Email, receivedAt time.Time) rss.Article {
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

// FeedTitle returns the title of a feed first made by e, of kind k (from
// Classify): From's display name, else List-Id's description, else From's
// domain. For a manual forward, whose From is the reader and whose
// forwarded block gives only an address, it's the forwarded sender's
// domain. Readers can rename it.
func FeedTitle(e rss.Email, k Kind) string {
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

// UnsubscribeURL returns e's https List-Unsubscribe link, the first of its
// <…> entries that is one, "" when there's none (a mailto: one is never
// used: we never send mail on the reader's behalf).
func UnsubscribeURL(e rss.Email) string {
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

// OneClickUnsubscribe reports whether e allows RFC 8058 one-click
// unsubscribe: an https List-Unsubscribe and List-Unsubscribe-Post:
// List-Unsubscribe=One-Click.
func OneClickUnsubscribe(e rss.Email) bool {
	return UnsubscribeURL(e) != "" && strings.EqualFold(strings.ReplaceAll(e.ListUnsubscribePost, " ", ""), "List-Unsubscribe=One-Click")
}

// Note returns what a newsletter feed's debug note records about e: its
// List-Id, the verdict, its kind, whether it was sent to the reader's
// address, and how it was sorted. Never its subject or body.
func Note(e rss.Email, v Verdict, k Kind, toReader bool, sorted string) string {
	return fmt.Sprintf("list-id=%q verdict=%s kind=%s to-reader=%t sorted=%s", e.ListID, v, k, toReader, sorted)
}
