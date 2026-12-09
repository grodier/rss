package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/net/html"

	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/sanitize"
)

const testArticleID = "22222222-2222-4222-8222-222222222222"

func serveArticle(t *testing.T, s *Server, id string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/articles/x", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(http.HandlerFunc(s.articleHandler)).ServeHTTP(rr, req)
	return rr
}

// articleServer returns a server whose article store returns article (or
// articleErr), and whose feed and site stores return feedErr and siteErr when
// set.
func articleServer(t *testing.T, article rss.Article, articleErr, feedErr, siteErr error) *Server {
	t.Helper()
	article.ID = testArticleID
	article.FeedID = testFeedID
	return newTestServerWith(t, Services{
		ReadService:         &fakeReadStore{},
		SaveService:         &fakeSaveStore{},
		SubscriptionService: &fakeSubscriptionStore{},
		ArticleService: &fakeArticleStore{getVisibleFn: func(ctx context.Context, _, id string) (rss.Article, error) {
			if articleErr != nil {
				return rss.Article{}, articleErr
			}
			return article, nil
		}},
		FeedService: &fakeFeedStore{getVisibleFn: func(ctx context.Context, _, id string) (rss.Feed, error) {
			if feedErr != nil {
				return rss.Feed{}, feedErr
			}
			return rss.Feed{ID: id, Title: "Example Feed Title", Url: "https://example.com/feed.xml", SiteID: testSiteID}, nil
		}},
		SiteService: &fakeSiteStore{getByIDFn: func(ctx context.Context, id string) (rss.Site, error) {
			if siteErr != nil {
				return rss.Site{}, siteErr
			}
			return rss.Site{ID: id, Host: "example.com", Title: "Example Site"}, nil
		}},
	})
}

func assertBodyContains(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("body does not contain %q: %s", want, body)
		}
	}
}

func TestArticleHandler(t *testing.T) {
	var gotID string
	article := rss.Article{
		Title:       "A <b>title</b>",
		URL:         "https://example.com/posts/a",
		Content:     `<p>Hello <strong>world</strong></p><script>CONTENT-MARKER</script><img src="/pic.png">`,
		Summary:     "SUMMARY-MARKER",
		Authors:     []string{"Ada", "<b>Grace</b>"},
		PublishedAt: time.Date(2024, time.March, 2, 10, 5, 0, 0, time.UTC),
	}
	s := articleServer(t, article, nil, nil, nil)
	s.services.ArticleService.(*fakeArticleStore).getVisibleFn = func(ctx context.Context, _, id string) (rss.Article, error) {
		gotID = id
		article.ID, article.FeedID = testArticleID, testFeedID
		return article, nil
	}

	rr := serveArticle(t, s, testArticleID)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	if gotID != testArticleID {
		t.Errorf("GetVisible(%q), want %q", gotID, testArticleID)
	}
	body := rr.Body.String()
	assertBodyContains(t, body,
		"<title>Paper Round - A &lt;b&gt;title&lt;/b&gt;</title>",
		"<h1>A &lt;b&gt;title&lt;/b&gt;</h1>",
		`<a href="/feeds/`+testFeedID+`">Example Feed Title</a>`,
		`<p class="reader-dateline"><span class="reader-byline">By Ada and &lt;b&gt;Grace&lt;/b&gt;</span> <span aria-hidden="true">·</span> <time data-local datetime="2024-03-02T10:05:00Z">2 Mar 2024 10:05 UTC</time></p>`,
		`<script type="module" src="`+entryJS("reading")+`"></script>`,
		`<div class="article-body">`,
		// code-copy.ts clones it into each code block.
		`<template data-code-copy><button class="code-copy" type="button" aria-label="Copy code"><svg class="icon icon-copy"`,
		"<strong>world</strong>",
		`src="https://example.com/pic.png"`,
		`<a class="read-on" href="https://example.com/posts/a" target="_blank" rel="noopener noreferrer" aria-label="Read on Example Site (opens in new tab)" title="Read on Example Site"><span class="read-on-verb">Read on</span><span class="read-on-site">Example Site</span>`,
	)
	for _, bad := range []string{"<script>", "CONTENT-MARKER", "SUMMARY-MARKER", "<b>title</b>", "<b>Grace</b>"} {
		if strings.Contains(body, bad) {
			t.Errorf("body contains %q: %s", bad, body)
		}
	}
}

// TestArticleHandlerUntitledPost checks a post (no title in its feed, even
// with a page title from enrichment) is named for its feed, in a hidden
// heading and the page's title, without repeating its text.
func TestArticleHandlerUntitledPost(t *testing.T) {
	article := rss.Article{PageTitle: "Ada (@ada): Okay so", Excerpt: "Okay so the thing is", Content: "<p>Okay so the thing is</p>"}
	rr := serveArticle(t, articleServer(t, article, nil, nil, nil), testArticleID)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	body := rr.Body.String()
	assertBodyContains(t, body,
		"<title>Paper Round - Post by Example Feed Title</title>",
		`<h1 class="visually-hidden">Post by Example Feed Title</h1>`,
		"<p>Okay so the thing is</p>",
	)
	if n := strings.Count(body, "Okay so"); n != 1 {
		t.Errorf("the post's text appears %d times, want once: %s", n, body)
	}

	t.Run("nothing", func(t *testing.T) {
		rr := serveArticle(t, articleServer(t, rss.Article{}, nil, nil, nil), testArticleID)
		assertBodyContains(t, rr.Body.String(), `<h1 class="visually-hidden">Post by Example Feed Title</h1>`)
	})
}

func TestArticleHandlerDateOnly(t *testing.T) {
	day := time.Date(2026, time.October, 9, 0, 0, 0, 0, time.UTC).In(time.FixedZone("EDT", -4*60*60))
	rr := serveArticle(t, articleServer(t, rss.Article{Title: "T", PublishedAt: day, PublishedDateOnly: true}, nil, nil, nil), testArticleID)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	body := rr.Body.String()
	assertBodyContains(t, body, `<p class="reader-dateline"><time data-local="day" datetime="2026-10-09">9 Oct 2026</time></p>`)
	// A calendar day: never an instant the script would move to the reader's zone.
	if strings.Contains(body, "<time data-local datetime=") || strings.Contains(body, "00:00 UTC") {
		t.Errorf("date-only date is shown as an instant or with a time: %s", body)
	}
	if strings.Contains(body, "reader-byline") {
		t.Errorf("shows a byline for an article without authors: %s", body)
	}
}

func TestArticleHandlerSummaryWhenNoContent(t *testing.T) {
	rr := serveArticle(t, articleServer(t, rss.Article{Title: "T", Summary: "<p>Just a summary</p>"}, nil, nil, nil), testArticleID)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	assertBodyContains(t, rr.Body.String(), "<p>Just a summary</p>")
	// Neither authors nor a date: no dateline.
	if body := rr.Body.String(); strings.Contains(body, "reader-dateline") {
		t.Errorf("shows an empty dateline: %s", body)
	}
}

func TestArticleHandlerNoText(t *testing.T) {
	rr := serveArticle(t, articleServer(t, rss.Article{Title: "T"}, nil, nil, nil), testArticleID)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	body := rr.Body.String()
	assertBodyContains(t, body, "This article has no text in its feed.")
	if strings.Contains(body, "article-body") {
		t.Errorf("empty article rendered a body: %s", body)
	}
}

func TestArticleHandlerPageDescriptionWhenNoText(t *testing.T) {
	rr := serveArticle(t, articleServer(t, rss.Article{Title: "T", PageDescription: "From the <page> & more"}, nil, nil, nil), testArticleID)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	body := rr.Body.String()
	assertBodyContains(t, body, `<div class="article-body"><p>From the &lt;page&gt; &amp; more</p></div>`)
	if strings.Contains(body, "This article has no text in its feed.") {
		t.Errorf("body shows the no-text message: %s", body)
	}
}

func TestArticleHandlerNoURL(t *testing.T) {
	rr := serveArticle(t, articleServer(t, rss.Article{Title: "T", Content: "<p>x</p>"}, nil, nil, nil), testArticleID)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	if body := rr.Body.String(); strings.Contains(body, "Read on") {
		t.Errorf("article without a URL has a Read on link: %s", body)
	}
}

func TestArticleHandlerRelativeURLsUseFeedURLWithoutArticleURL(t *testing.T) {
	rr := serveArticle(t, articleServer(t, rss.Article{Content: `<img src="/pic.png">`}, nil, nil, nil), testArticleID)

	assertBodyContains(t, rr.Body.String(), `src="https://example.com/pic.png"`)
}

// A newsletter's article gets the email pass: its hidden preview text goes,
// and a relative link isn't resolved into a link inside the app.
func TestArticleHandlerNewsletter(t *testing.T) {
	content := `<div style="display:none">Preview text</div><p>Body <a href="/settings/delete">text</a>.</p>`
	newsletter := articleServer(t, rss.Article{Title: "Issue 1", Content: content}, nil, nil, nil)
	newsletter.services.FeedService = &fakeFeedStore{getVisibleFn: func(ctx context.Context, _, id string) (rss.Feed, error) {
		return rss.Feed{ID: id, Title: "Letters", Kind: rss.FeedKindNewsletter, OwnerID: "u1", SiteID: testSiteID}, nil
	}}
	body := serveArticle(t, newsletter, testArticleID).Body.String()
	if strings.Contains(body, "Preview text") || strings.Contains(body, "/settings/delete") {
		t.Errorf("a newsletter shows its hidden text or a relative link: %s", body)
	}
	assertBodyContains(t, body, "Body text.")

	// A feed's article doesn't: its relative link resolves.
	body = serveArticle(t, articleServer(t, rss.Article{Title: "Issue 1", Content: content}, nil, nil, nil), testArticleID).Body.String()
	assertBodyContains(t, body, `href="https://example.com/settings/delete"`)
}

func TestArticleHandlerLeadImage(t *testing.T) {
	const image = "https://example.com/lead.jpg"
	tests := []struct {
		name    string
		article rss.Article
		want    bool
	}{
		{name: "image only in metadata", article: rss.Article{Title: "T", ImageURL: image, Content: "<p>Text</p>"}, want: true},
		{name: "content starts with the image", article: rss.Article{Title: "T", ImageURL: image, Content: `<img src="/lead.jpg"><p>Text</p>`}, want: false},
		{name: "image after loose opening text", article: rss.Article{Title: "T", ImageURL: image, Content: `Text <p><img src="https://example.com/other.jpg"></p>`}, want: false},
		{name: "page image when the feed has none", article: rss.Article{Title: "T", PageImageURL: image, Content: "<p>Text</p>"}, want: true},
		{name: "no image", article: rss.Article{Title: "T", Content: "<p>Text</p>"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := serveArticle(t, articleServer(t, tt.article, nil, nil, nil), testArticleID)

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
			}
			img := leadImage(t, rr.Body.String())
			switch {
			case tt.want && img == nil:
				t.Errorf("no lead image: %s", rr.Body.String())
			case tt.want:
				if got := attr(img, "src"); got != image {
					t.Errorf("lead image src = %q, want %q", got, image)
				}
			case img != nil:
				t.Errorf("body has a lead image: %s", rr.Body.String())
			}
		})
	}
}

// TestArticleHandlerLeadImageFallback checks the lead image carries the page
// image as its fallback, unless the content already shows that one.
func TestArticleHandlerLeadImageFallback(t *testing.T) {
	const feedImage, pageImage = "https://example.com/feed.jpg", "https://example.com/page.jpg"
	tests := []struct {
		name    string
		article rss.Article
		want    string // the lead image's data-fallback-src, or "" for none
	}{
		{name: "page image", article: rss.Article{Title: "T", ImageURL: feedImage, PageImageURL: pageImage, Content: "<p>Text</p>"}, want: pageImage},
		{name: "content shows the page image", article: rss.Article{Title: "T", ImageURL: feedImage, PageImageURL: pageImage, Content: `<p>Text</p><p>More</p><img src="/page.jpg">`}, want: ""},
		{name: "no page image", article: rss.Article{Title: "T", ImageURL: feedImage, Content: "<p>Text</p>"}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := serveArticle(t, articleServer(t, tt.article, nil, nil, nil), testArticleID)
			img := leadImage(t, rr.Body.String())
			if img == nil {
				t.Fatalf("no lead image: %s", rr.Body.String())
			}
			if got := attr(img, "src"); got != feedImage {
				t.Errorf("lead image src = %q, want %q", got, feedImage)
			}
			if got := attr(img, "data-fallback-src"); got != tt.want {
				t.Errorf("data-fallback-src = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestArticleHandlerLeadImageReportsFailure checks the lead image carries
// image-fallback.ts's data-image-failed only when it's the feed's image and
// no failure of it has been reported.
func TestArticleHandlerLeadImageReportsFailure(t *testing.T) {
	const image = "https://example.com/lead.jpg"
	tests := []struct {
		name    string
		article rss.Article
		want    string // data-image-failed, or "" for none
	}{
		{name: "feed image", article: rss.Article{Title: "T", ImageURL: image, Content: "<p>Text</p>"}, want: "/articles/" + testArticleID + "/image-failed"},
		{name: "feed image reported", article: rss.Article{Title: "T", ImageURL: image, ImageFailedAt: time.Now(), Content: "<p>Text</p>"}, want: ""},
		{name: "page image", article: rss.Article{Title: "T", PageImageURL: image, Content: "<p>Text</p>"}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := serveArticle(t, articleServer(t, tt.article, nil, nil, nil), testArticleID)
			img := leadImage(t, rr.Body.String())
			if img == nil {
				t.Fatalf("no lead image: %s", rr.Body.String())
			}
			if got := attr(img, "data-image-failed"); got != tt.want {
				t.Errorf("data-image-failed = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestArticleRowReportsImageFailure checks a row's card image carries
// image-fallback.ts's data-image-failed only when it's the feed's image and
// no failure of it has been reported.
func TestArticleRowReportsImageFailure(t *testing.T) {
	s := newTestServer(t)
	ts, ok := s.templates["timeline.html"]
	if !ok {
		t.Fatal("no timeline.html template")
	}
	const image = "https://example.com/card.jpg"
	tests := []struct {
		name    string
		article rss.Article
		want    string // data-image-failed, or "" for none
	}{
		{name: "feed image", article: rss.Article{ID: "a1", ImageURL: image}, want: "/articles/a1/image-failed"},
		{name: "feed image with a fallback", article: rss.Article{ID: "a1", ImageURL: image, PageImageURL: "https://example.com/page.jpg"}, want: "/articles/a1/image-failed"},
		{name: "feed image reported", article: rss.Article{ID: "a1", ImageURL: image, ImageFailedAt: time.Now()}, want: ""},
		{name: "page image", article: rss.Article{ID: "a1", PageImageURL: image}, want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			if err := ts.ExecuteTemplate(&b, "article-row", articleRow{Article: tt.article}); err != nil {
				t.Fatal(err)
			}
			doc, err := html.Parse(strings.NewReader(b.String()))
			if err != nil {
				t.Fatal(err)
			}
			imgs := findAll(doc, func(n *html.Node) bool { return n.Data == "img" && hasClass(n, "article-image") })
			if len(imgs) != 1 {
				t.Fatalf("card images = %d, want 1: %s", len(imgs), b.String())
			}
			if got := attr(imgs[0], "data-image-failed"); got != tt.want {
				t.Errorf("data-image-failed = %q, want %q", got, tt.want)
			}
		})
	}
}

// leadImage returns the article page's lead image in body, or nil if it has
// none.
func leadImage(t *testing.T, body string) *html.Node {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	imgs := findAll(doc, func(n *html.Node) bool { return n.Data == "img" && hasClass(n, "reader-image") })
	if len(imgs) > 1 {
		t.Fatalf("lead images = %d, want at most 1", len(imgs))
	}
	if len(imgs) == 0 {
		return nil
	}
	return imgs[0]
}

// TestArticleLeadImageHighPriority checks the lead image, the article page's
// largest, is fetched ahead of other images: fetchpriority="high", not lazy.
func TestArticleLeadImageHighPriority(t *testing.T) {
	rr := serveArticle(t, articleServer(t, rss.Article{Title: "T", ImageURL: "https://example.com/lead.jpg", Content: "<p>Text</p>"}, nil, nil, nil), testArticleID)
	doc, err := html.Parse(strings.NewReader(rr.Body.String()))
	if err != nil {
		t.Fatal(err)
	}
	imgs := findAll(doc, func(n *html.Node) bool { return n.Data == "img" && hasClass(n, "reader-image") })
	if len(imgs) != 1 {
		t.Fatalf("lead images = %d, want 1", len(imgs))
	}
	if got := attr(imgs[0], "fetchpriority"); got != "high" {
		t.Errorf("fetchpriority = %q, want high", got)
	}
	if got := attr(imgs[0], "loading"); got != "" {
		t.Errorf("loading = %q, want none", got)
	}
}

func TestArticleHandlerRepeatedTitle(t *testing.T) {
	article := rss.Article{
		Title:   "The Big Story",
		Content: `<h1>The Big Story</h1><p>Text</p><h1>A section</h1>`,
	}
	rr := serveArticle(t, articleServer(t, article, nil, nil, nil), testArticleID)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	body := rr.Body.String()
	assertBodyContains(t, body, "<h1>The Big Story</h1>", `<h2 id="body-a-section">A section</h2>`)
	if n := strings.Count(body, "The Big Story"); n != 2 {
		// The <title> and the page's <h1>.
		t.Errorf("title shown %d times, want 2 (<title> and <h1>): %s", n, body)
	}
	if n := strings.Count(body, "<h1"); n != 1 {
		t.Errorf("page has %d <h1>s, want 1: %s", n, body)
	}
}

// TestArticleHandlerUntitledKeepsHeading checks a post's body keeps a first
// heading that matches its page title: the page shows no title, so dropping
// the heading would lose it.
func TestArticleHandlerUntitledKeepsHeading(t *testing.T) {
	article := rss.Article{PageTitle: "Notes on bookbinding", Content: `<h2>Notes on bookbinding</h2><p>Text</p>`}
	rr := serveArticle(t, articleServer(t, article, nil, nil, nil), testArticleID)

	assertBodyContains(t, rr.Body.String(), `<h2 id="body-notes-on-bookbinding">Notes on bookbinding</h2>`)
}

func TestArticleHandlerMalformedID(t *testing.T) {
	s := newTestServer(t)
	for _, id := range []string{"abc", " "} {
		t.Run(id, func(t *testing.T) { assertNotFoundHTML(t, serveArticle(t, s, id)) })
	}
}

func TestArticleHandlerErrors(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name                         string
		articleErr, feedErr, siteErr error
		want                         int
	}{
		{"no record", rss.ErrNoRecord, nil, nil, http.StatusNotFound},
		{"article error", boom, nil, nil, http.StatusInternalServerError},
		{"feed error", nil, boom, nil, http.StatusInternalServerError},
		{"site error", nil, nil, boom, http.StatusInternalServerError},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rr := serveArticle(t, articleServer(t, rss.Article{}, tt.articleErr, tt.feedErr, tt.siteErr), testArticleID)
			if rr.Code != tt.want {
				t.Errorf("status = %d, want %d", rr.Code, tt.want)
			}
			if tt.want == http.StatusNotFound {
				assertNotFoundHTML(t, rr)
			}
		})
	}
}

func TestArticleHandlerMarksRead(t *testing.T) {
	var gotUser, gotArticle string
	calls := 0
	s := articleServer(t, rss.Article{Title: "T"}, nil, nil, nil)
	s.services.ReadService = &fakeReadStore{markReadFn: func(ctx context.Context, userID, articleID string) error {
		calls++
		gotUser, gotArticle = userID, articleID
		return nil
	}}

	rr := serveArticleAs(t, s, "user-1", testArticleID)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	if calls != 1 || gotUser != "user-1" || gotArticle != testArticleID {
		t.Errorf("MarkRead called %d times with (%q, %q), want once with (user-1, %q)", calls, gotUser, gotArticle, testArticleID)
	}
}

func TestArticleHandlerMarkReadErrorStillRenders(t *testing.T) {
	s := articleServer(t, rss.Article{Title: "Still here"}, nil, nil, nil)
	s.services.ReadService = &fakeReadStore{markReadFn: func(context.Context, string, string) error {
		return errors.New("db down")
	}}

	rr := serveArticleAs(t, s, "user-1", testArticleID)

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	assertBodyContains(t, rr.Body.String(), "<h1>Still here</h1>")
}

func TestArticleHandlerDoesNotMarkMissingArticles(t *testing.T) {
	tests := []struct {
		name string
		id   string
		err  error
	}{
		{"malformed ID", "abc", nil},
		{"unknown ID", testArticleID, rss.ErrNoRecord},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := articleServer(t, rss.Article{}, tt.err, nil, nil)
			s.services.ReadService = &fakeReadStore{markReadFn: func(context.Context, string, string) error {
				t.Error("MarkRead was called")
				return nil
			}}

			assertNotFoundHTML(t, serveArticleAs(t, s, "user-1", tt.id))
		})
	}
}

// serveArticleAs is serveArticle for a logged-in user.
func serveArticleAs(t *testing.T, s *Server, userID, id string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/articles/x", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	ctx = context.WithValue(ctx, authenticatedUserIDContextKey, userID)
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(http.HandlerFunc(s.articleHandler)).ServeHTTP(rr, req.WithContext(ctx))
	return rr
}

// readStoreReporting returns a read store reporting readIDs as read, recording
// the user and IDs it was asked about.
func readStoreReporting(gotUser *string, gotIDs *[]string, readIDs ...string) *fakeReadStore {
	return &fakeReadStore{readArticleIDsFn: func(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error) {
		*gotUser, *gotIDs = userID, articleIDs
		read := map[string]bool{}
		for _, id := range readIDs {
			read[id] = true
		}
		return read, nil
	}}
}

// assertReadMarkers checks that the row for readID is marked read and the row
// for unreadID isn't.
func assertReadMarkers(t *testing.T, body, readID, unreadID string) {
	t.Helper()
	row := func(id string) string {
		start := strings.Index(body, `id="article-`+id+`"`)
		if start < 0 {
			t.Fatalf("no row for %s: %s", id, body)
		}
		start = strings.LastIndex(body[:start], "<article")
		end := strings.Index(body[start:], "</article>")
		return body[start : start+end]
	}
	read, unread := row(readID), row(unreadID)
	if !strings.Contains(read, `class="article-row read"`) || !strings.Contains(read, `<span class="visually-hidden"> (read)</span>`) {
		t.Errorf("read row isn't marked read: %s", read)
	}
	if strings.Contains(unread, " read\"") || strings.Contains(unread, "(read)") {
		t.Errorf("unread row is marked read: %s", unread)
	}
}

// TestArticleRowReadMarkup pins a row's title, read and unread, to the markup
// read-pings.ts (initReadMarks) gives a row when the reader opens its article:
// the hidden " (read)" right after the title's link. Change both together.
func TestArticleRowReadMarkup(t *testing.T) {
	s := newTestServer(t)
	ts, ok := s.templates["timeline.html"]
	if !ok {
		t.Fatal("no timeline.html template")
	}
	tests := []struct {
		name string
		read bool
		want string
	}{
		{"unread", false, `<h3 class="article-title"><a href="/articles/a1">Title</a></h3>`},
		{"read", true, `<h3 class="article-title"><a href="/articles/a1">Title</a><span class="visually-hidden"> (read)</span></h3>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			row := articleRow{Article: rss.Article{ID: "a1", Title: "Title"}, Read: tt.read}
			if err := ts.ExecuteTemplate(&b, "article-row", row); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(b.String(), tt.want) {
				t.Errorf("title isn't %s:\n%s", tt.want, b.String())
			}
		})
	}
}

// TestArticleRowUntitledPost checks a post's row (no title in its feed)
// shows its text once, as the link that opens it, under a hidden heading
// naming its feed; read, it carries the hidden " (read)" read-pings.ts
// (initReadMarks) adds too.
func TestArticleRowUntitledPost(t *testing.T) {
	s := newTestServer(t)
	ts := s.templates["timeline.html"]
	const text = "Okay so the thing is that this post goes on"
	tests := []struct {
		name string
		row  articleRow
		want []string
	}{
		{"unread", articleRow{Article: rss.Article{ID: "p1", PageTitle: "Ada: Okay so", Excerpt: text}, Feed: rss.Feed{ID: "f1", Title: "Ada"}}, []string{
			`<h3 class="visually-hidden">Post by Ada</h3>`,
			`<p class="article-post"><a href="/articles/p1">` + text + `</a></p>`,
		}},
		{"read", articleRow{Article: rss.Article{ID: "p1", Excerpt: text}, Feed: rss.Feed{ID: "f1", Title: "Ada"}, Read: true}, []string{
			`<p class="article-post"><a href="/articles/p1">` + text + `</a><span class="visually-hidden"> (read)</span></p>`,
		}},
		{"on its feed's page", articleRow{Article: rss.Article{ID: "p1", Excerpt: text}}, []string{
			`<h3 class="visually-hidden">Post</h3>`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			if err := ts.ExecuteTemplate(&b, "article-row", tt.row); err != nil {
				t.Fatal(err)
			}
			got := b.String()
			for _, want := range tt.want {
				if !strings.Contains(got, want) {
					t.Errorf("row doesn't contain %s:\n%s", want, got)
				}
			}
			if n := strings.Count(got, "Okay so"); n != 1 {
				t.Errorf("the post's text appears %d times, want once:\n%s", n, got)
			}
			for _, bad := range []string{"article-title", "article-excerpt"} {
				if strings.Contains(got, bad) {
					t.Errorf("post row has %s:\n%s", bad, got)
				}
			}
		})
	}

	t.Run("no text", func(t *testing.T) {
		// Nothing to show as a post: the row keeps its headline.
		var b strings.Builder
		row := articleRow{Article: rss.Article{ID: "p1", PageTitle: "Page title"}}
		if err := ts.ExecuteTemplate(&b, "article-row", row); err != nil {
			t.Fatal(err)
		}
		if want := `<h3 class="article-title"><a href="/articles/p1">Page title</a></h3>`; !strings.Contains(b.String(), want) {
			t.Errorf("row doesn't contain %s:\n%s", want, b.String())
		}
	})

	t.Run("titled", func(t *testing.T) {
		var b strings.Builder
		row := articleRow{Article: rss.Article{ID: "a1", Title: "Title", Excerpt: text}}
		if err := ts.ExecuteTemplate(&b, "article-row", row); err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{`<h3 class="article-title"><a href="/articles/a1">Title</a></h3>`, `<p class="article-excerpt">` + text + `</p>`} {
			if !strings.Contains(b.String(), want) {
				t.Errorf("row doesn't contain %s:\n%s", want, b.String())
			}
		}
	})
}

func postArticleRead(t *testing.T, s *Server, userID, id string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/articles/x/read", strings.NewReader("PING"))
	req.Header.Set("Content-Type", "text/ping")
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	ctx = context.WithValue(ctx, authenticatedUserIDContextKey, userID)
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(http.HandlerFunc(s.articleReadHandler)).ServeHTTP(rr, req.WithContext(ctx))
	return rr
}

func TestArticleReadHandler(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		var gotUser, gotArticle string
		calls := 0
		s := newTestServerWith(t, Services{ReadService: &fakeReadStore{markReadFn: func(ctx context.Context, userID, articleID string) error {
			calls++
			gotUser, gotArticle = userID, articleID
			return nil
		}}})

		rr := postArticleRead(t, s, "user-1", testArticleID)

		if rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusNoContent)
		}
		if rr.Body.Len() != 0 {
			t.Errorf("body = %q, want empty", rr.Body.String())
		}
		if calls != 1 || gotUser != "user-1" || gotArticle != testArticleID {
			t.Errorf("MarkRead called %d times with (%q, %q), want once with (user-1, %q)", calls, gotUser, gotArticle, testArticleID)
		}
	})

	t.Run("malformed id", func(t *testing.T) {
		s := newTestServer(t) // nil stores: any store call would panic
		assertNotFoundHTML(t, postArticleRead(t, s, "user-1", "abc"))
	})

	t.Run("unknown article", func(t *testing.T) {
		s := newTestServerWith(t, Services{ReadService: &fakeReadStore{markReadFn: func(context.Context, string, string) error {
			return rss.ErrNoRecord
		}}})
		assertNotFoundHTML(t, postArticleRead(t, s, "user-1", testArticleID))
	})

	t.Run("store error", func(t *testing.T) {
		s := newTestServerWith(t, Services{ReadService: &fakeReadStore{markReadFn: func(context.Context, string, string) error {
			return errors.New("db down")
		}}})
		rr := postArticleRead(t, s, "user-1", testArticleID)
		if rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
		}
	})

	t.Run("cross-origin", func(t *testing.T) {
		s := newTestServer(t)
		req := httptest.NewRequest(http.MethodPost, "/articles/"+testArticleID+"/read", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rr := httptest.NewRecorder()

		s.router().ServeHTTP(rr, req)

		if rr.Code != http.StatusForbidden {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusForbidden)
		}
	})
}

// assertSaveButtons checks that body has a Save form for savedID showing it
// saved and one for unsavedID showing it not saved, both returning to
// returnTo.
func assertSaveButtons(t *testing.T, body, returnTo, savedID, unsavedID string) {
	t.Helper()
	forms := saveForms(t, body)
	want := map[string]toggleFormMarkup{
		savedID:   {Action: "/articles/" + savedID + "/unsave", Pressed: "true", ReturnTo: returnTo},
		unsavedID: {Action: "/articles/" + unsavedID + "/save", Pressed: "false", ReturnTo: returnTo},
	}
	for id, w := range want {
		if got, ok := forms[id]; !ok {
			t.Errorf("no Save form for %s: %s", id, body)
		} else if got != w {
			t.Errorf("Save form for %s = %+v, want %+v", id, got, w)
		}
	}
}

// assertStarButtons checks that body has a Star form for starredID showing
// it starred and one for unstarredID showing it not starred, both returning
// to returnTo.
func assertStarButtons(t *testing.T, body, returnTo, starredID, unstarredID string) {
	t.Helper()
	forms := starForms(t, body)
	want := map[string]toggleFormMarkup{
		starredID:   {Action: "/articles/" + starredID + "/unstar", Pressed: "true", ReturnTo: returnTo},
		unstarredID: {Action: "/articles/" + unstarredID + "/star", Pressed: "false", ReturnTo: returnTo},
	}
	for id, w := range want {
		if got, ok := forms[id]; !ok {
			t.Errorf("no Star form for %s: %s", id, body)
		} else if got != w {
			t.Errorf("Star form for %s = %+v, want %+v", id, got, w)
		}
	}
}

// starStoreReporting returns a StarStore whose StarredArticleIDs records its
// arguments and reports starredIDs as starred.
func starStoreReporting(gotUser *string, gotIDs *[]string, starredIDs ...string) *fakeStarStore {
	return &fakeStarStore{starredArticleIDsFn: func(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error) {
		*gotUser, *gotIDs = userID, articleIDs
		starred := map[string]bool{}
		for _, id := range starredIDs {
			starred[id] = true
		}
		return starred, nil
	}}
}

// saveStoreReporting returns a SaveStore whose SavedArticleIDs records its
// arguments and reports savedIDs as saved.
func saveStoreReporting(gotUser *string, gotIDs *[]string, savedIDs ...string) *fakeSaveStore {
	return &fakeSaveStore{savedArticleIDsFn: func(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error) {
		*gotUser, *gotIDs = userID, articleIDs
		saved := map[string]bool{}
		for _, id := range savedIDs {
			saved[id] = true
		}
		return saved, nil
	}}
}

func TestArticleHandlerSaved(t *testing.T) {
	for _, saved := range []bool{true, false} {
		t.Run(fmt.Sprintf("saved=%v", saved), func(t *testing.T) {
			s := articleServer(t, rss.Article{Title: "T"}, nil, nil, nil)
			var gotUser string
			var gotIDs []string
			var ids []string
			if saved {
				ids = []string{testArticleID}
			}
			s.services.SaveService = saveStoreReporting(&gotUser, &gotIDs, ids...)

			rr := serveArticle(t, s, testArticleID)

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
			}
			if !slices.Equal(gotIDs, []string{testArticleID}) {
				t.Errorf("SavedArticleIDs(%q, %v), want [%s]", gotUser, gotIDs, testArticleID)
			}
			want := toggleFormMarkup{Action: "/articles/" + testArticleID + "/save", Pressed: "false", ReturnTo: "/articles/x"}
			if saved {
				want.Action, want.Pressed = "/articles/"+testArticleID+"/unsave", "true"
			}
			forms := saveForms(t, rr.Body.String())
			if got := forms[testArticleID]; len(forms) != 1 || got != want {
				t.Errorf("Save forms = %+v, want only %+v", forms, want)
			}
		})
	}

	t.Run("SavedArticleIDs error is 500", func(t *testing.T) {
		s := articleServer(t, rss.Article{Title: "T"}, nil, nil, nil)
		s.services.SaveService = &fakeSaveStore{savedArticleIDsFn: func(context.Context, string, []string) (map[string]bool, error) {
			return nil, errors.New("db down")
		}}

		if rr := serveArticle(t, s, testArticleID); rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
		}
	})
}

func TestArticleHandlerStarred(t *testing.T) {
	for _, starred := range []bool{true, false} {
		t.Run(fmt.Sprintf("starred=%v", starred), func(t *testing.T) {
			s := articleServer(t, rss.Article{Title: "T"}, nil, nil, nil)
			var gotUser string
			var gotIDs []string
			var ids []string
			if starred {
				ids = []string{testArticleID}
			}
			s.services.StarService = starStoreReporting(&gotUser, &gotIDs, ids...)

			rr := serveArticle(t, s, testArticleID)

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
			}
			if !slices.Equal(gotIDs, []string{testArticleID}) {
				t.Errorf("StarredArticleIDs(%q, %v), want [%s]", gotUser, gotIDs, testArticleID)
			}
			want := toggleFormMarkup{Action: "/articles/" + testArticleID + "/star", Pressed: "false", ReturnTo: "/articles/x"}
			if starred {
				want.Action, want.Pressed = "/articles/"+testArticleID+"/unstar", "true"
			}
			forms := starForms(t, rr.Body.String())
			if got := forms[testArticleID]; len(forms) != 1 || got != want {
				t.Errorf("Star forms = %+v, want only %+v", forms, want)
			}
			// The Star button is icon-only, so its aria-label names it.
			assertBodyContains(t, rr.Body.String(), `aria-label="Star"`)
		})
	}

	t.Run("StarredArticleIDs error is 500", func(t *testing.T) {
		s := articleServer(t, rss.Article{Title: "T"}, nil, nil, nil)
		s.services.StarService = &fakeStarStore{starredArticleIDsFn: func(context.Context, string, []string) (map[string]bool, error) {
			return nil, errors.New("db down")
		}}

		if rr := serveArticle(t, s, testArticleID); rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
		}
	})
}

// actionSurfaces render an article's actions on Home's timeline (a row) and
// on the article page, returning the page's body.
var actionSurfaces = []struct {
	name   string
	render func(*testing.T, rss.Article) string
}{
	{"row", func(t *testing.T, a rss.Article) string {
		t.Helper()
		a.ID = testArticleID
		s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, ArticleService: &fakeArticleStore{
			listTimelineFn: func(context.Context, string, rss.TimelineFilter, rss.ArticleCursor, int) ([]rss.ArticleWithFeed, error) {
				return []rss.ArticleWithFeed{{Article: a, Feed: rss.Feed{ID: "feed-1", Title: "Feed One"}}}, nil
			},
		}})
		return getHome(t, s, "/", true).Body.String()
	}},
	{"article page", func(t *testing.T, a rss.Article) string {
		t.Helper()
		return serveArticle(t, articleServer(t, a, nil, nil, nil), testArticleID).Body.String()
	}},
}

// TestArticleActionNames checks that Star, Share and Save, on a row and on
// the article page, are icon-only buttons with no visible text, each named
// by its aria-label and with the same word as its title (its tooltip).
func TestArticleActionNames(t *testing.T) {
	for _, surface := range actionSurfaces {
		t.Run(surface.name, func(t *testing.T) {
			body := surface.render(t, rss.Article{Title: "A post", CanonicalURL: "https://example.com/post"})
			doc, err := html.Parse(strings.NewReader(body))
			if err != nil {
				t.Fatal(err)
			}
			for class, name := range map[string]string{"star-button": "Star", "share-button": "Share", "save-button": "Save"} {
				buttons := findAll(doc, func(n *html.Node) bool { return n.Data == "button" && hasClass(n, class) })
				if len(buttons) != 1 {
					t.Errorf("found %d button.%s, want 1", len(buttons), class)
					continue
				}
				b := buttons[0]
				if got := attr(b, "aria-label"); got != name {
					t.Errorf("%s aria-label = %q, want %q", class, got, name)
				}
				if got := attr(b, "title"); got != name {
					t.Errorf("%s title = %q, want %q", class, got, name)
				}
				if got := strings.TrimSpace(textContent(b)); got != "" {
					t.Errorf("%s text = %q, want none", class, got)
				}
			}
		})
	}
}

// TestShareButton checks the Share button on a row and on the article page:
// for an article with a canonical URL, a hidden icon-only button carrying the
// URL and the title, between the Star and Save forms; for one without, no
// button and Star and Save unchanged.
func TestShareButton(t *testing.T) {
	for _, surface := range actionSurfaces {
		t.Run(surface.name, func(t *testing.T) {
			for _, tt := range []struct {
				name      string
				article   rss.Article
				wantTitle string // "" for no Share button
				rawTitle  string // how data-share-title is written in the HTML, if set
			}{
				{"canonical URL", rss.Article{Title: "A post", CanonicalURL: "https://example.com/post"}, "A post", ""},
				{"no canonical URL", rss.Article{Title: "A post", URL: "not a url"}, "", ""},
				{"title escaped", rss.Article{Title: `"Quotes" & <tags>`, CanonicalURL: "https://example.com/post"}, `"Quotes" & <tags>`, `data-share-title="&#34;Quotes&#34; &amp; &lt;tags&gt;"`},
			} {
				t.Run(tt.name, func(t *testing.T) {
					body := surface.render(t, tt.article)
					if tt.rawTitle != "" {
						assertBodyContains(t, body, tt.rawTitle)
					}
					doc, err := html.Parse(strings.NewReader(body))
					if err != nil {
						t.Fatal(err)
					}
					bars := findAll(doc, func(n *html.Node) bool { return n.Data == "div" && hasClass(n, "article-actions") })
					if len(bars) != 1 {
						t.Fatalf("found %d .article-actions, want 1", len(bars))
					}
					var got []string
					var share *html.Node
					for c := bars[0].FirstChild; c != nil; c = c.NextSibling {
						// The article page's Read on follows the actions
						// (TestArticleHandler).
						if c.Type == html.ElementNode && !hasClass(c, "read-on") {
							got = append(got, c.Data+"."+attr(c, "class"))
							if hasClass(c, "share-button") {
								share = c
							}
						}
					}
					want := []string{"form.star-form", "form.save-form"}
					if tt.wantTitle != "" {
						want = []string{"form.star-form", "button.share-button", "form.save-form"}
					}
					if !slices.Equal(got, want) {
						t.Fatalf("actions = %v, want %v", got, want)
					}
					if share == nil {
						return
					}
					for key, want := range map[string]string{
						"type":             "button",
						"aria-label":       "Share",
						"data-share-url":   "https://example.com/post",
						"data-share-title": tt.wantTitle,
					} {
						if got := attr(share, key); got != want {
							t.Errorf("Share button %s = %q, want %q", key, got, want)
						}
					}
					if !hasAttr(share, "hidden") {
						t.Error("Share button isn't hidden")
					}
					// share.ts relies on it: showCopied fills it.
					labels := findAll(share, func(n *html.Node) bool { return n.Data == "span" && hasClass(n, "copied-label") })
					if len(labels) != 1 || attr(labels[0], "aria-hidden") != "true" {
						t.Error(`Share button has no span.copied-label[aria-hidden="true"]`)
					}
				})
			}
		})
	}
}

func postSave(t *testing.T, s *Server, handler http.HandlerFunc, userID, id, returnTo string) *httptest.ResponseRecorder {
	t.Helper()
	return postSaveMode(t, s, handler, userID, id, returnTo, "")
}

// postSaveMode is postSave with the Sec-Fetch-Mode header set to mode, as a
// browser sets it for fetch ("cors", "same-origin") or a form submission
// ("navigate"); an empty mode sends no header.
func postSaveMode(t *testing.T, s *Server, handler http.HandlerFunc, userID, id, returnTo, mode string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"return_to": {returnTo}}
	req := httptest.NewRequest(http.MethodPost, "/articles/x/save", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if mode != "" {
		req.Header.Set("Sec-Fetch-Mode", mode)
	}
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	ctx = context.WithValue(ctx, authenticatedUserIDContextKey, userID)
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(handler).ServeHTTP(rr, req.WithContext(ctx))
	return rr
}

func TestArticleSaveHandler(t *testing.T) {
	testToggleAction(t, "save", func(s *Server) http.HandlerFunc { return s.articleSaveHandler },
		func(fn func(ctx context.Context, userID, articleID string) error) Services {
			return Services{SaveService: &fakeSaveStore{saveFn: fn}}
		})
}

func TestArticleUnsaveHandler(t *testing.T) {
	testToggleAction(t, "unsave", func(s *Server) http.HandlerFunc { return s.articleUnsaveHandler },
		func(fn func(ctx context.Context, userID, articleID string) error) Services {
			return Services{SaveService: &fakeSaveStore{unsaveFn: fn}}
		})
}

func TestArticleStarHandler(t *testing.T) {
	testToggleAction(t, "star", func(s *Server) http.HandlerFunc { return s.articleStarHandler },
		func(fn func(ctx context.Context, userID, articleID string) error) Services {
			return Services{StarService: &fakeStarStore{starFn: fn}}
		})
}

func TestArticleUnstarHandler(t *testing.T) {
	testToggleAction(t, "unstar", func(s *Server) http.HandlerFunc { return s.articleUnstarHandler },
		func(fn func(ctx context.Context, userID, articleID string) error) Services {
			return Services{StarService: &fakeStarStore{unstarFn: fn}}
		})
}

// testToggleAction tests the save, unsave, star or unstar handler (path is
// "save", "unsave", "star" or "unstar"); services returns the services with
// fn as the store method the handler should call.
func testToggleAction(t *testing.T, path string, handler func(*Server) http.HandlerFunc, services func(fn func(ctx context.Context, userID, articleID string) error) Services) {
	t.Helper()
	newServer := func(fn func(ctx context.Context, userID, articleID string) error) *Server {
		return newTestServerWith(t, services(fn))
	}

	t.Run("redirects to return_to at the row", func(t *testing.T) {
		var gotUser, gotArticle string
		calls := 0
		s := newServer(func(ctx context.Context, userID, articleID string) error {
			calls++
			gotUser, gotArticle = userID, articleID
			return nil
		})

		rr := postSave(t, s, handler(s), "user-1", testArticleID, "/feeds/"+testFeedID+"?before=abc")

		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusSeeOther)
		}
		if want := "/feeds/" + testFeedID + "?before=abc#article-" + testArticleID; rr.Header().Get("Location") != want {
			t.Errorf("Location = %q, want %q", rr.Header().Get("Location"), want)
		}
		if calls != 1 || gotUser != "user-1" || gotArticle != testArticleID {
			t.Errorf("store called %d times with (%q, %q), want once with (user-1, %q)", calls, gotUser, gotArticle, testArticleID)
		}
		// Saving and starring are quiet: a flash would have written the
		// session cookie.
		if c := rr.Header().Get("Set-Cookie"); c != "" {
			t.Errorf("Set-Cookie = %q, want none (no flash)", c)
		}
	})

	for name, mode := range map[string]string{"204 for a script": "cors", "204 for a same-origin script": "same-origin"} {
		t.Run(name, func(t *testing.T) {
			var gotUser, gotArticle string
			calls := 0
			s := newServer(func(ctx context.Context, userID, articleID string) error {
				calls++
				gotUser, gotArticle = userID, articleID
				return nil
			})

			rr := postSaveMode(t, s, handler(s), "user-1", testArticleID, "/", mode)

			if rr.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusNoContent)
			}
			if loc := rr.Header().Get("Location"); loc != "" {
				t.Errorf("Location = %q, want none", loc)
			}
			if c := rr.Header().Get("Set-Cookie"); c != "" {
				t.Errorf("Set-Cookie = %q, want none", c)
			}
			if calls != 1 || gotUser != "user-1" || gotArticle != testArticleID {
				t.Errorf("store called %d times with (%q, %q), want once with (user-1, %q)", calls, gotUser, gotArticle, testArticleID)
			}
		})
	}

	t.Run("303 for a form submission", func(t *testing.T) {
		s := newServer(nil)
		rr := postSaveMode(t, s, handler(s), "user-1", testArticleID, "/feeds/"+testFeedID+"?before=abc", "navigate")
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusSeeOther)
		}
		if want := "/feeds/" + testFeedID + "?before=abc#article-" + testArticleID; rr.Header().Get("Location") != want {
			t.Errorf("Location = %q, want %q", rr.Header().Get("Location"), want)
		}
	})

	t.Run("script, unknown article", func(t *testing.T) {
		s := newServer(func(context.Context, string, string) error { return rss.ErrNoRecord })
		assertNotFoundHTML(t, postSaveMode(t, s, handler(s), "user-1", testArticleID, "/", "cors"))
	})

	t.Run("script, store error", func(t *testing.T) {
		s := newServer(func(context.Context, string, string) error { return errors.New("db down") })
		if rr := postSaveMode(t, s, handler(s), "user-1", testArticleID, "/", "cors"); rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
		}
	})

	for _, returnTo := range []string{"https://evil.example/", "//evil.example/", ""} {
		t.Run("off-site return_to "+returnTo, func(t *testing.T) {
			s := newServer(nil)
			rr := postSave(t, s, handler(s), "user-1", testArticleID, returnTo)
			if loc := rr.Header().Get("Location"); rr.Code != http.StatusSeeOther || loc != "/#article-"+testArticleID {
				t.Errorf("status %d, Location = %q, want 303 to /#article-%s", rr.Code, loc, testArticleID)
			}
		})
	}

	t.Run("a fragment in return_to is replaced", func(t *testing.T) {
		s := newServer(nil)
		rr := postSave(t, s, handler(s), "user-1", testArticleID, "/#article-other")
		if loc := rr.Header().Get("Location"); loc != "/#article-"+testArticleID {
			t.Errorf("Location = %q, want /#article-%s", loc, testArticleID)
		}
	})

	t.Run("malformed id", func(t *testing.T) {
		s := newServer(func(context.Context, string, string) error {
			t.Error("store called for a malformed id")
			return nil
		})
		assertNotFoundHTML(t, postSave(t, s, handler(s), "user-1", "abc", "/"))
	})

	t.Run("unknown article", func(t *testing.T) {
		s := newServer(func(context.Context, string, string) error { return rss.ErrNoRecord })
		assertNotFoundHTML(t, postSave(t, s, handler(s), "user-1", testArticleID, "/"))
	})

	t.Run("store error", func(t *testing.T) {
		s := newServer(func(context.Context, string, string) error { return errors.New("db down") })
		if rr := postSave(t, s, handler(s), "user-1", testArticleID, "/"); rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
		}
	})
}

func TestArticleHandlerSiteIcon(t *testing.T) {
	s := articleServer(t, rss.Article{Title: "Hello"}, nil, nil, nil)
	testSiteIcons(t, s, testSiteID, "E", func(t *testing.T) string {
		rr := serveArticle(t, s, testArticleID)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d", rr.Code)
		}
		return rr.Body.String()
	})
}

func TestReadOnLabel(t *testing.T) {
	example := rss.Site{Host: "example.com", Title: "Example Site"}
	tests := []struct {
		name     string
		url      string
		site     rss.Site
		feedName string
		want     string
	}{
		{"same host", "https://example.com/a", example, "", "Example Site"},
		{"name on the same site", "https://example.com/a", example, "My Name", "My Name"},
		{"name with no article URL", "", example, "My Name", "My Name"},
		{"name with an article on another site", "https://www.nytimes.com/a", example, "My Name", "nytimes.com"},
		{"www", "https://www.example.com/a", example, "", "Example Site"},
		{"article on a subdomain", "https://blog.example.com/a", example, "", "Example Site"},
		{"site on a subdomain", "https://ycombinator.com/a", rss.Site{Host: "news.ycombinator.com", Title: "Hacker News"}, "", "Hacker News"},
		{"another site", "https://www.nytimes.com/2026/a.html", example, "", "nytimes.com"},
		{"suffix that isn't a subdomain", "https://notexample.com/a", example, "", "notexample.com"},
		{"uppercase host", "https://EXAMPLE.com/a", example, "", "Example Site"},
		{"no title", "https://example.com/a", rss.Site{Host: "example.com"}, "", "example.com"},
		{"not http", "mailto:x@example.org", example, "", "Example Site"},
		{"site on a shared host names its platform", "https://medium.com/@alice/a-post", rss.Site{Host: "medium.com/@alice", Title: "Alice"}, "Alice's posts", "Medium"},
		{"site on a shared host, no title", "https://medium.com/@alice/a-post", rss.Site{Host: "medium.com/@alice"}, "", "Medium"},
		{"site on an @name host names the host", "https://mastodon.social/@bob/1", rss.Site{Host: "mastodon.social/@bob", Title: "Bob"}, "", "mastodon.social"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := readOnLabel(rss.Article{URL: tt.url}, tt.site, tt.feedName); got != tt.want {
				t.Errorf("readOnLabel(%q, %q) = %q, want %q", tt.url, tt.feedName, got, tt.want)
			}
		})
	}
}

func TestArticleHandlerReadOnOtherSite(t *testing.T) {
	s := articleServer(t, rss.Article{Title: "A", URL: "https://www.nytimes.com/a"}, nil, nil, nil)
	s.services.SiteService.(*fakeSiteStore).getByIDFn = func(ctx context.Context, id string) (rss.Site, error) {
		return rss.Site{ID: id, Host: "news.ycombinator.com", Title: "Hacker News"}, nil
	}

	rr := serveArticle(t, s, testArticleID)

	assertBodyContains(t, rr.Body.String(), `<span class="read-on-site">nytimes.com</span>`)
}

func TestArticleHandlerSubscriptionName(t *testing.T) {
	article := rss.Article{Title: "A", URL: "https://example.com/a"}

	t.Run("renamed", func(t *testing.T) {
		s := articleServer(t, article, nil, nil, nil)
		var gotUser, gotFeed string
		s.services.SubscriptionService = &fakeSubscriptionStore{getFn: func(ctx context.Context, userID, feedID string) (rss.Subscription, error) {
			gotUser, gotFeed = userID, feedID
			return rss.Subscription{Title: "Pro Football Talk"}, nil
		}}

		rr := serveArticleAs(t, s, "user-1", testArticleID)

		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
		}
		if gotUser != "user-1" || gotFeed != testFeedID {
			t.Errorf("Get(%q, %q), want (user-1, %s)", gotUser, gotFeed, testFeedID)
		}
		body := rr.Body.String()
		assertBodyContains(t, body,
			`<a href="/feeds/`+testFeedID+`">Pro Football Talk</a>`,
			`title="Read on Pro Football Talk"><span class="read-on-verb">Read on</span><span class="read-on-site">Pro Football Talk</span>`,
		)
		if strings.Contains(body, "Example Feed Title") {
			t.Errorf("body contains the feed's own title: %s", body)
		}
	})

	t.Run("subscribed without a name", func(t *testing.T) {
		s := articleServer(t, article, nil, nil, nil)
		s.services.SubscriptionService = &fakeSubscriptionStore{getFn: func(context.Context, string, string) (rss.Subscription, error) {
			return rss.Subscription{}, nil
		}}

		body := serveArticle(t, s, testArticleID).Body.String()

		assertBodyContains(t, body,
			`<a href="/feeds/`+testFeedID+`">Example Feed Title</a>`,
			`<span class="read-on-site">Example Site</span>`,
		)
	})

	t.Run("not subscribed", func(t *testing.T) {
		s := articleServer(t, article, nil, nil, nil)

		rr := serveArticle(t, s, testArticleID)

		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
		}
		assertBodyContains(t, rr.Body.String(),
			`<a href="/feeds/`+testFeedID+`">Example Feed Title</a>`,
			`<span class="read-on-site">Example Site</span>`,
		)
	})

	t.Run("store error", func(t *testing.T) {
		s := articleServer(t, article, nil, nil, nil)
		s.services.SubscriptionService = &fakeSubscriptionStore{getFn: func(context.Context, string, string) (rss.Subscription, error) {
			return rss.Subscription{}, errors.New("db down")
		}}

		rr := serveArticle(t, s, testArticleID)

		if rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
		}
	})
}

func TestArticlePageOutline(t *testing.T) {
	t.Run("three headings", func(t *testing.T) {
		article := rss.Article{
			Title:   "A long read",
			Content: `<h2>One</h2><p>a</p><h3>Two</h3><p>b</p><h2>Three</h2><p>c</p>`,
		}
		rr := serveArticle(t, articleServer(t, article, nil, nil, nil), testArticleID)
		doc, err := html.Parse(rr.Body)
		if err != nil {
			t.Fatal(err)
		}

		navs := findAll(doc, func(n *html.Node) bool { return n.Data == "nav" && hasClass(n, "reader-contents") })
		if len(navs) != 1 {
			t.Fatalf("found %d nav.reader-contents, want 1", len(navs))
		}
		if got := attr(navs[0], "aria-label"); got != "Contents" {
			t.Errorf("nav aria-label = %q, want %q", got, "Contents")
		}

		ids := map[string]bool{}
		for _, n := range findAll(doc, func(n *html.Node) bool { return attr(n, "id") != "" }) {
			ids[attr(n, "id")] = true
		}
		type link struct {
			href, text string
			nested     bool
		}
		var got []link
		for _, a := range findAll(navs[0], func(n *html.Node) bool { return n.Data == "a" }) {
			href := attr(a, "href")
			if !strings.HasPrefix(href, "#body-") || !ids[strings.TrimPrefix(href, "#")] {
				t.Errorf("link %q doesn't point at an id in the page", href)
			}
			// A nested link's <li> is in an <ol> in an <li>.
			nested := a.Parent.Parent.Parent != nil && a.Parent.Parent.Parent.Data == "li"
			got = append(got, link{href, textContent(a), nested})
		}
		want := []link{
			{"#body-one", "One", false},
			{"#body-two", "Two", true},
			{"#body-three", "Three", false},
		}
		if !slices.Equal(got, want) {
			t.Errorf("links = %+v, want %+v", got, want)
		}
	})

	t.Run("two headings", func(t *testing.T) {
		article := rss.Article{
			Title:   "A short read",
			Content: `<h2>One</h2><p>a</p><h3>Two</h3><p>b</p>`,
		}
		rr := serveArticle(t, articleServer(t, article, nil, nil, nil), testArticleID)
		if body := rr.Body.String(); strings.Contains(body, "reader-contents") {
			t.Errorf("page has a contents list for 2 headings: %s", body)
		}
	})
}

func TestContents(t *testing.T) {
	h := func(id string, level int) sanitize.Heading {
		return sanitize.Heading{ID: id, Text: id, Level: level}
	}
	tests := []struct {
		name     string
		headings []sanitize.Heading
		want     []outlineItem
	}{
		{
			name:     "fewer than outlineMin",
			headings: []sanitize.Heading{h("a", 2), h("b", 2)},
		},
		{
			name:     "h3s nest under the h2 before them",
			headings: []sanitize.Heading{h("a", 2), h("b", 3), h("c", 3), h("d", 2)},
			want: []outlineItem{
				{Heading: h("a", 2), Children: []sanitize.Heading{h("b", 3), h("c", 3)}},
				{Heading: h("d", 2)},
			},
		},
		{
			name:     "h3s before any h2 are top level",
			headings: []sanitize.Heading{h("a", 3), h("b", 3), h("c", 2), h("d", 3)},
			want: []outlineItem{
				{Heading: h("a", 3)},
				{Heading: h("b", 3)},
				{Heading: h("c", 2), Children: []sanitize.Heading{h("d", 3)}},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := contents(tt.headings)
			if !slices.EqualFunc(got, tt.want, func(a, b outlineItem) bool {
				return a.Heading == b.Heading && slices.Equal(a.Children, b.Children)
			}) {
				t.Errorf("contents() = %+v, want %+v", got, tt.want)
			}
		})
	}
}

func postArticleImageFailed(t *testing.T, s *Server, id string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/articles/x/image-failed", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	ctx = context.WithValue(ctx, authenticatedUserIDContextKey, "user-1")
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(http.HandlerFunc(s.articleImageFailedHandler)).ServeHTTP(rr, req.WithContext(ctx))
	return rr
}

func TestArticleImageFailedHandler(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		var got []string
		s := newTestServerWith(t, Services{ArticleService: &fakeArticleStore{reportImageFn: func(ctx context.Context, id string) error {
			got = append(got, id)
			return nil
		}}})

		rr := postArticleImageFailed(t, s, testArticleID)

		if rr.Code != http.StatusNoContent {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusNoContent)
		}
		if rr.Body.Len() != 0 {
			t.Errorf("body = %q, want empty", rr.Body.String())
		}
		if len(got) != 1 || got[0] != testArticleID {
			t.Errorf("ReportImageFailed calls = %q, want [%s]", got, testArticleID)
		}
	})

	t.Run("malformed id", func(t *testing.T) {
		s := newTestServer(t) // nil stores: any store call would panic
		assertNotFoundHTML(t, postArticleImageFailed(t, s, "abc"))
	})

	t.Run("unknown article", func(t *testing.T) {
		s := newTestServerWith(t, Services{ArticleService: &fakeArticleStore{reportImageFn: func(context.Context, string) error {
			return rss.ErrNoRecord
		}}})
		assertNotFoundHTML(t, postArticleImageFailed(t, s, testArticleID))
	})

	t.Run("store error", func(t *testing.T) {
		s := newTestServerWith(t, Services{ArticleService: &fakeArticleStore{reportImageFn: func(context.Context, string) error {
			return errors.New("db down")
		}}})
		rr := postArticleImageFailed(t, s, testArticleID)
		if rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
		}
	})

	t.Run("cross-origin", func(t *testing.T) {
		s := newTestServer(t)
		req := httptest.NewRequest(http.MethodPost, "/articles/"+testArticleID+"/image-failed", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rr := httptest.NewRecorder()

		s.router().ServeHTTP(rr, req)

		if rr.Code != http.StatusForbidden {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusForbidden)
		}
	})
}
