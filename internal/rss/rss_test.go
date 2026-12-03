package rss

import (
	"strings"
	"testing"
	"time"
)

func TestArticleDisplayTitle(t *testing.T) {
	long := strings.Repeat("word ", 30)
	tests := []struct {
		name string
		a    Article
		want string
	}{
		{"title wins", Article{Title: "T", PageTitle: "P", Excerpt: "e"}, "T"},
		{"page title when untitled", Article{PageTitle: "P", Excerpt: "e"}, "P"},
		{"short excerpt", Article{Excerpt: "short text", PageDescription: "d"}, "short text"},
		{"long excerpt cut at word", Article{Excerpt: long}, strings.TrimSpace(strings.Repeat("word ", 16)) + "…"},
		{"page description when no excerpt", Article{PageDescription: long}, strings.TrimSpace(strings.Repeat("word ", 16)) + "…"},
		{"neither", Article{}, "(untitled)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.a.DisplayTitle(); got != tt.want {
				t.Errorf("DisplayTitle = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestArticleUntitled(t *testing.T) {
	tests := []struct {
		name string
		a    Article
		want bool
	}{
		{"title", Article{Title: "T", Excerpt: "e"}, false},
		{"no title", Article{}, true},
		{"page title only", Article{PageTitle: "P"}, true},
		{"excerpt only", Article{Excerpt: "e", PageDescription: "d"}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.a.Untitled(); got != tt.want {
				t.Errorf("Untitled = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestArticleListTitle(t *testing.T) {
	long := strings.Repeat("word ", 30)
	tests := []struct {
		name string
		a    Article
		want string
	}{
		{"title wins", Article{Title: "T", PageTitle: "P", Excerpt: "e"}, "T"},
		{"post: its text, not its page title", Article{PageTitle: "Ada (@ada): Okay", Excerpt: "Okay so"}, "Okay so"},
		{"post: long text cut at word", Article{Excerpt: long}, strings.TrimSpace(strings.Repeat("word ", 16)) + "…"},
		{"post: page description", Article{PageTitle: "P", PageDescription: "d"}, "d"},
		{"no text: page title", Article{PageTitle: "P"}, "P"},
		{"nothing", Article{}, "(untitled)"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.a.ListTitle(); got != tt.want {
				t.Errorf("ListTitle = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestArticleDisplayExcerpt(t *testing.T) {
	tests := []struct {
		name string
		a    Article
		want string
	}{
		{"excerpt wins", Article{Excerpt: "e", PageDescription: "d"}, "e"},
		{"page description", Article{PageDescription: "d"}, "d"},
		{"neither", Article{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.a.DisplayExcerpt(); got != tt.want {
				t.Errorf("DisplayExcerpt = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestArticleByline(t *testing.T) {
	tests := []struct {
		authors []string
		want    string
	}{
		{nil, ""},
		{[]string{"A"}, "A"},
		{[]string{"A", "B"}, "A and B"},
		{[]string{"A", "B", "C"}, "A, B and C"},
	}
	for _, tt := range tests {
		if got := (Article{Authors: tt.authors}).Byline(); got != tt.want {
			t.Errorf("Byline of %q = %q, want %q", tt.authors, got, tt.want)
		}
	}
}

func TestArticleShortByline(t *testing.T) {
	tests := []struct {
		authors []string
		want    string
	}{
		{nil, ""},
		{[]string{"A"}, "A"},
		{[]string{"A", "B"}, "A and B"},
		{[]string{"A", "B", "C"}, "A and 2 others"},
		{[]string{"A", "B", "C", "D", "E"}, "A and 4 others"},
	}
	for _, tt := range tests {
		if got := (Article{Authors: tt.authors}).ShortByline(); got != tt.want {
			t.Errorf("ShortByline of %q = %q, want %q", tt.authors, got, tt.want)
		}
	}
}

func TestArticleCardImageURL(t *testing.T) {
	tests := []struct {
		name string
		a    Article
		want string
	}{
		{"feed image wins", Article{ImageURL: "https://a/feed.jpg", PageImageURL: "https://a/page.jpg"}, "https://a/feed.jpg"},
		{"page image", Article{PageImageURL: "https://a/page.jpg"}, "https://a/page.jpg"},
		{"http feed image over https", Article{ImageURL: "http://a/feed.jpg?w=1", PageImageURL: "https://a/page.jpg"}, "https://a/feed.jpg?w=1"},
		{"http page image over https", Article{PageImageURL: "http://a/page.jpg"}, "https://a/page.jpg"},
		{"neither", Article{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.a.CardImageURL(); got != tt.want {
				t.Errorf("CardImageURL = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestArticleCardImageFallbackURL(t *testing.T) {
	tests := []struct {
		name string
		a    Article
		want string
	}{
		{"page image behind the feed's", Article{ImageURL: "https://a/feed.jpg", PageImageURL: "https://a/page.jpg"}, "https://a/page.jpg"},
		{"http page image over https", Article{ImageURL: "https://a/feed.jpg", PageImageURL: "http://a/page.jpg"}, "https://a/page.jpg"},
		{"same image", Article{ImageURL: "https://a/x.jpg", PageImageURL: "https://a/x.jpg"}, ""},
		{"same image once over https", Article{ImageURL: "http://a/x.jpg", PageImageURL: "https://a/x.jpg"}, ""},
		{"only the page image, already shown", Article{PageImageURL: "https://a/page.jpg"}, ""},
		{"only the feed image", Article{ImageURL: "https://a/feed.jpg"}, ""},
		{"neither", Article{}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.a.CardImageFallbackURL(); got != tt.want {
				t.Errorf("CardImageFallbackURL = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestArticleFeedSortAt(t *testing.T) {
	published := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	created := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	tests := []struct {
		name string
		a    Article
		want time.Time
	}{
		{"published", Article{PublishedAt: published, CreatedAt: created}, published},
		{"undated uses created", Article{CreatedAt: created}, created},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.a.FeedSortAt(); !got.Equal(tt.want) {
				t.Errorf("FeedSortAt = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestArticleURLHost(t *testing.T) {
	tests := []struct {
		url  string
		want string
	}{
		{"https://www.example.com/a", "example.com"},
		{"http://blog.example.com", "blog.example.com"},
		{"https://example.com:8443/a", "example.com"},
		{"", ""},
		{"mailto:someone@example.com", ""},
		{"/relative/path", ""},
		{"https://exa mple.com/", ""},
	}
	for _, tt := range tests {
		if got := (Article{URL: tt.url}).URLHost(); got != tt.want {
			t.Errorf("URLHost(%q) = %q, want %q", tt.url, got, tt.want)
		}
	}
}

func TestFeedKinds(t *testing.T) {
	tests := []struct {
		name              string
		feed              Feed
		owned, newsletter bool
		clippings         bool
	}{
		{"web feed", Feed{Kind: FeedKindWeb}, false, false, false},
		{"newsletter feed", Feed{Kind: FeedKindNewsletter, OwnerID: "u1"}, true, true, false},
		{"clippings feed", Feed{Kind: FeedKindClippings, OwnerID: "u1"}, true, false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.feed.IsOwned(); got != tt.owned {
				t.Errorf("IsOwned() = %v, want %v", got, tt.owned)
			}
			if got := tt.feed.IsNewsletter(); got != tt.newsletter {
				t.Errorf("IsNewsletter() = %v, want %v", got, tt.newsletter)
			}
			if got := tt.feed.IsClippings(); got != tt.clippings {
				t.Errorf("IsClippings() = %v, want %v", got, tt.clippings)
			}
		})
	}
}
