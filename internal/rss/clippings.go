package rss

import (
	"strings"

	"github.com/grodier/rss/internal/textcut"
)

// ClippingsSiteHost is the host of the one internal site every Clippings
// feed belongs to, made by a migration (see IsInternalSite).
const ClippingsSiteHost = "clippings"

// ClipMaxURLBytes is the longest address a reader can clip.
const ClipMaxURLBytes = 2048

// ClipMaxTitleBytes is the longest stand-in title a clipping keeps from
// what it was clipped with, until enrichment finds its page's.
const ClipMaxTitleBytes = 500

// ClipMatch is what a reader already has of a link they're clipping.
type ClipMatch struct {
	ArticleID   string // "" when they have nothing
	InClippings bool   // it's in their Clippings; else, when ArticleID is set, in a feed they follow
	FeedTitle   string // that feed's name for them (their name for it, else its title)
}

// Found reports whether the reader already has the link.
func (m ClipMatch) Found() bool { return m.ArticleID != "" }

// ClipTitle is the title a clipping of address gets until enrichment finds
// its page's: title, cut to ClipMaxTitleBytes, else the address without its
// scheme, so it never reads as untitled (Article.Untitled).
func ClipTitle(title, address string) string {
	if t := textcut.Bytes(strings.TrimSpace(title), ClipMaxTitleBytes); t != "" {
		return t
	}
	return textcut.Bytes(strings.TrimPrefix(strings.TrimPrefix(address, "https://"), "http://"), ClipMaxTitleBytes)
}
