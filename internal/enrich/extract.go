package enrich

import (
	"bytes"
	"net/url"
	"strings"
	"unicode/utf8"

	readability "codeberg.org/readeck/go-readability/v2"
	"golang.org/x/net/html"
)

// minArticleText is the fewest characters of text, spaces collapsed, an
// extracted article has; less is a page with no article (a paywall's
// teaser, a login form, a page built by scripts), not a short one.
const minArticleText = 200

// Extract finds the article in a web page, readability-style, and returns
// its HTML, its relative links and images resolved against page (the
// page's final address): raw, to be sanitized when it's rendered, like any
// article's content. body is UTF-8 (discovery.DecodePage), so it's parsed
// as it is, not decoded again by the library's guess at its encoding.
// ok is false when the page has no article: readability finds none, what
// it finds has under minArticleText characters of text, or the library
// panics, which leaves the page's metadata to be saved without it.
func Extract(page *url.URL, body []byte) (content string, ok bool) {
	defer func() {
		if recover() != nil {
			content, ok = "", false
		}
	}()

	doc, err := html.Parse(bytes.NewReader(body))
	if err != nil {
		return "", false
	}
	parser := readability.NewParser()
	article, err := parser.ParseAndMutate(doc, page)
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
	var out strings.Builder
	if err := article.RenderHTML(&out); err != nil {
		return "", false
	}
	return out.String(), true
}
