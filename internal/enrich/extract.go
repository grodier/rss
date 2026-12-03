package enrich

import (
	"bytes"
	"net/url"
	"strings"
	"unicode/utf8"

	readability "codeberg.org/readeck/go-readability/v2"
)

// minArticleText is the fewest characters of text, spaces collapsed, an
// extracted article has; less is a page with no article (a paywall's
// teaser, a login form, a page built by scripts), not a short one.
const minArticleText = 200

// Extract finds the article in a web page, readability-style, and returns
// its HTML, its relative links and images resolved against page (the
// page's final address): raw, to be sanitized when it's rendered, like any
// article's content. ok is false when the page has no article: readability
// finds none, or what it finds has under minArticleText characters of
// text.
func Extract(page *url.URL, body []byte) (content string, ok bool) {
	article, err := readability.FromReader(bytes.NewReader(body), page)
	if err != nil || article.Node == nil {
		return "", false
	}
	var text strings.Builder
	if err := article.RenderText(&text); err != nil {
		return "", false
	}
	if utf8.RuneCountInString(strings.Join(strings.Fields(text.String()), " ")) < minArticleText {
		return "", false
	}
	var html strings.Builder
	if err := article.RenderHTML(&html); err != nil {
		return "", false
	}
	return html.String(), true
}
