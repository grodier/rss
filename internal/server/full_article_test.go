package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/grodier/rss/internal/ratelimit"
	"github.com/grodier/rss/internal/rss"
)

func TestSummaryOnly(t *testing.T) {
	titled := rss.Article{Title: "T"}
	short := "<p>A short summary of the article, as many feeds send. <a href=\"/a\">Continue reading</a></p>"
	for _, tt := range []struct {
		name    string
		article rss.Article
		raw     string
		want    bool
	}{
		{"nothing", titled, "", true},
		{"a summary", titled, short, true},
		{"tags don't count", titled, "<p>" + strings.Repeat("<b></b>", 200) + "Short.</p>", true},
		{"just under", titled, strings.Repeat("é", summaryLen-1), true},
		{"the whole article", titled, "<p>" + strings.Repeat("word ", summaryLen/5+1) + "</p>", false},
		{"a post", rss.Article{}, short, false},
		{"an episode", rss.Article{Title: "T", MediaType: "audio/mpeg"}, short, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := summaryOnly(tt.article, tt.raw); got != tt.want {
				t.Errorf("summaryOnly(%+v, %q) = %v, want %v", tt.article, tt.raw, got, tt.want)
			}
		})
	}
}

// fullArticleServer is articleServer for article, whose FullArticle is
// full.
func fullArticleServer(t *testing.T, article rss.Article, full rss.FullArticle) *Server {
	t.Helper()
	s := articleServer(t, article, nil, nil, nil)
	s.services.ArticleService.(*fakeArticleStore).fullArticleFn = func(ctx context.Context, id string) (rss.FullArticle, error) {
		if id != testArticleID {
			t.Errorf("FullArticle(%q), want %q", id, testArticleID)
		}
		return full, nil
	}
	return s
}

// TestArticleHandlerFullArticle checks the end of the article page's text
// offers Load full article for a feed's article that looks like a summary,
// without saying it is one; says it's getting it while it's fetched, with
// Read on and Check again for page-fetching.ts to show if it gives up; says
// its page couldn't be loaded when it failed, with Read on as the primary
// button; and shows it in place of the feed's text once it's here, saying
// it came from the page, unless the page had little more than the feed,
// when it keeps the feed's text and says the page was checked. Any end
// that's known has the end mark.
func TestArticleHandlerFullArticle(t *testing.T) {
	const (
		offer     = `<form class="reader-end" method="post" action="/articles/` + testArticleID + `/full" data-busy>`
		offerText = `aria-describedby="reader-offer-about"><span data-busy-text>Load full article</span></button>`
		about     = `<p class="visually-hidden" id="reader-offer-about">Gets the article from its page on Example Site</p>`
		fetching  = `<p class="end-line" role="status" data-page-fetching-line>Getting it from Example Site…</p>`
		standIn   = `<span class="reader-offer reader-offer-busy" aria-hidden="true">`
		gaveUp    = `data-gave-up="This is taking a while. Example Site hasn't sent its page yet."`
		again     = `<div class="end-acts" data-page-fetching-gave-up hidden>`
		checkLink = `<a class="end-link end-again" href="/articles/` + testArticleID + `">Check again</a>`
		refresh   = `<noscript><meta http-equiv="refresh" content="3" /></noscript>`
		failed    = "<strong>We couldn't load its page.</strong> It may need a login, or Example Site didn't answer."
		noText    = "This article has no text in its feed."
		primary   = `class="btn btn-primary btn-truncate"`
		endMark   = `<span class="end-mark" aria-hidden="true"></span>`
		endLink   = `<a class="end-link" href="https://example.com/a" target="_blank" rel="noopener noreferrer" aria-label="Read on Example Site (opens in new tab)">`
		source    = `<p class="reader-source">Full article loaded from its page on Example Site.</p>`
		checked   = "Checked its page on Example Site: this is the whole article."
	)
	summary := "<p>Just a summary.</p>"
	long := "<p>" + strings.Repeat("All of it. ", 60) + "</p>"
	loaded := `<p>The whole <a href="/b">story</a>, ` + strings.Repeat("and more of it, ", 10) + `.</p><script>x()</script>`
	// Neither ever says the feed sent only a summary: it may have sent a
	// whole short article.
	claims := []string{"feed sent", "only a summary"}
	for _, tt := range []struct {
		name    string
		article rss.Article
		full    rss.FullArticle
		want    []string
		unwant  []string
	}{
		{"a summary offers it", rss.Article{Title: "T", URL: "https://example.com/a", Summary: summary},
			rss.FullArticle{}, []string{summary, offer, offerText, about}, []string{fetching, failed, primary, source, checked, endMark}},
		{"no text offers it", rss.Article{Title: "T", URL: "https://example.com/a"},
			rss.FullArticle{}, []string{noText, offer}, []string{fetching, failed, endMark}},
		{"the whole article doesn't", rss.Article{Title: "T", URL: "https://example.com/a", Content: long},
			rss.FullArticle{}, []string{"All of it.", endMark, endLink}, []string{offer, fetching, failed, source, checked, primary}},
		{"no URL doesn't", rss.Article{Title: "T", Summary: summary},
			rss.FullArticle{}, []string{summary}, []string{offer, "Read on", "reader-end"}},
		{"fetching", rss.Article{Title: "T", URL: "https://example.com/a", Summary: summary},
			rss.FullArticle{State: rss.FullArticleFetching},
			[]string{summary, fetching, standIn, gaveUp, again, primary, checkLink, "data-page-fetching", "data-page-fetching-busy", refresh},
			[]string{offer, failed, source, endMark, "reader-status"}},
		{"fetching without text", rss.Article{Title: "T", URL: "https://example.com/a"},
			rss.FullArticle{State: rss.FullArticleFetching}, []string{fetching}, []string{noText, offer}},
		{"failed", rss.Article{Title: "T", URL: "https://example.com/a", Summary: summary},
			rss.FullArticle{State: rss.FullArticleFailed}, []string{summary, failed, primary}, []string{offer, fetching, refresh, source, endMark, "Check again"}},
		{"failed without text", rss.Article{Title: "T", URL: "https://example.com/a"},
			rss.FullArticle{State: rss.FullArticleFailed}, []string{failed, primary}, []string{noText, offer}},
		{"loaded, in place of the summary", rss.Article{Title: "T", URL: "https://example.com/a", Summary: summary},
			rss.FullArticle{State: rss.FullArticleLoaded, Content: loaded},
			[]string{`<p>The whole <a href="https://example.com/b"`, "story</a>, and more", source, endMark, endLink},
			[]string{summary, "<script>", offer, fetching, failed, primary, checked}},
		{"loaded, the same as the feed", rss.Article{Title: "T", URL: "https://example.com/a", Summary: "<p>A short post that was whole, with a sentence or two of text. It goes on a little, as a link blog does.</p>"},
			rss.FullArticle{State: rss.FullArticleLoaded, Content: "<p>A short post that was whole, with a sentence or two of text. It goes on a little, as a link blog does.</p><p>Share this.</p>"},
			[]string{"<p>A short post that was whole, with a sentence or two of text. It goes on a little, as a link blog does.</p>", checked, endMark, endLink},
			[]string{"Share this.", source, offer, fetching, failed, primary}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rr := serveArticle(t, fullArticleServer(t, tt.article, tt.full), testArticleID)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rr.Code)
			}
			assertContains(t, rr.Body.String(), tt.want...)
			assertNotContains(t, rr.Body.String(), append(tt.unwant, claims...)...)
		})
	}

	// A newsletter's links are personal and a clipping's text is already
	// extracted: neither offers it, nor asks for its state.
	for _, kind := range []rss.FeedKind{rss.FeedKindNewsletter, rss.FeedKindClippings} {
		t.Run(string(kind), func(t *testing.T) {
			s := articleServer(t, rss.Article{Title: "T", URL: "https://example.com/a", Summary: summary}, nil, nil, nil)
			s.services.FeedService = &fakeFeedStore{getVisibleFn: func(ctx context.Context, _, id string) (rss.Feed, error) {
				return rss.Feed{ID: id, Title: "Mine", Kind: kind, OwnerID: "user-1", SiteID: testSiteID}, nil
			}}
			s.services.ClippingService = &fakeClippingStore{}
			s.services.ArticleService.(*fakeArticleStore).fullArticleFn = func(context.Context, string) (rss.FullArticle, error) {
				t.Error("FullArticle called for an owned feed's article")
				return rss.FullArticle{}, nil
			}
			rr := serveArticle(t, s, testArticleID)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rr.Code)
			}
			assertNotContains(t, rr.Body.String(), offer)
		})
	}
}

func TestAddsLittle(t *testing.T) {
	short := "<p>" + strings.Repeat("word ", 20) + "</p>" // 100 characters
	for _, tt := range []struct {
		name      string
		raw, full string
		want      bool
	}{
		{"the same text", short, short, true},
		{"spaced differently", short, "<div>\n" + strings.ReplaceAll(short, " ", "\n  ") + "\n</div>", true},
		{"a little more", short, short + "<p>Share this post.</p>", true},
		{"without the summary's link", short + "<p>Read more</p>", short, true},
		{"a fifth more", short, short + "<p>" + strings.Repeat("x", 20) + "</p>", false},
		{"much more", short, short + "<p>" + strings.Repeat("More. ", 40) + "</p>", false},
		{"less", short, "<p>word word</p>", false},
		{"other text", short, "<p>" + strings.Repeat("cookie ", 15) + "</p>", false},
		{"no feed text", "", short, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := addsLittle(tt.raw, tt.full); got != tt.want {
				t.Errorf("addsLittle(%q, %q) = %v, want %v", tt.raw, tt.full, got, tt.want)
			}
		})
	}
}

func postLoadFull(t *testing.T, s *Server, id string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/articles/x/full", nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	ctx = context.WithValue(ctx, authenticatedUserIDContextKey, "user-1")
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(http.HandlerFunc(s.articleLoadFullHandler)).ServeHTTP(rr, req.WithContext(ctx))
	return rr
}

// loadFullServer is fullArticleServer whose LoadFullArticle counts its
// calls in calls and returns err.
func loadFullServer(t *testing.T, article rss.Article, full rss.FullArticle, calls *int, err error) *Server {
	t.Helper()
	s := fullArticleServer(t, article, full)
	s.services.ArticleService.(*fakeArticleStore).loadFullFn = func(ctx context.Context, id string) error {
		if id != testArticleID {
			t.Errorf("LoadFullArticle(%q), want %q", id, testArticleID)
		}
		*calls++
		return err
	}
	return s
}

func TestArticleLoadFullHandler(t *testing.T) {
	article := rss.Article{Title: "T", URL: "https://example.com/a", Summary: "<p>Just a summary.</p>"}
	assertBack := func(t *testing.T, rr *httptest.ResponseRecorder) {
		t.Helper()
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusSeeOther)
		}
		if got, want := rr.Header().Get("Location"), "/articles/"+testArticleID; got != want {
			t.Errorf("Location = %q, want %q", got, want)
		}
	}

	t.Run("queues it", func(t *testing.T) {
		var calls int
		rr := postLoadFull(t, loadFullServer(t, article, rss.FullArticle{}, &calls, nil), testArticleID)
		assertBack(t, rr)
		if calls != 1 {
			t.Errorf("LoadFullArticle calls = %d, want 1", calls)
		}
	})

	// Asked for before, it isn't queued again, nor counted.
	for _, state := range []rss.FullArticleState{rss.FullArticleFetching, rss.FullArticleFailed, rss.FullArticleLoaded} {
		t.Run(fmt.Sprintf("already, state %d", state), func(t *testing.T) {
			var calls int
			s := loadFullServer(t, article, rss.FullArticle{State: state}, &calls, nil)
			s.pageFetchLimiter = ratelimit.New(0, time.Hour)
			assertBack(t, postLoadFull(t, s, testArticleID))
			if calls != 0 {
				t.Errorf("LoadFullArticle calls = %d, want 0", calls)
			}
		})
	}

	t.Run("no URL", func(t *testing.T) {
		var calls int
		assertBack(t, postLoadFull(t, loadFullServer(t, rss.Article{Title: "T"}, rss.FullArticle{}, &calls, nil), testArticleID))
		if calls != 0 {
			t.Errorf("LoadFullArticle calls = %d, want 0", calls)
		}
	})

	t.Run("an owned feed's article", func(t *testing.T) {
		var calls int
		s := loadFullServer(t, article, rss.FullArticle{}, &calls, nil)
		s.services.FeedService = &fakeFeedStore{getVisibleFn: func(ctx context.Context, _, id string) (rss.Feed, error) {
			return rss.Feed{ID: id, Kind: rss.FeedKindNewsletter, OwnerID: "user-1"}, nil
		}}
		assertBack(t, postLoadFull(t, s, testArticleID))
		if calls != 0 {
			t.Errorf("LoadFullArticle calls = %d, want 0", calls)
		}
	})

	t.Run("rate limited", func(t *testing.T) {
		var calls int
		s := loadFullServer(t, article, rss.FullArticle{}, &calls, nil)
		s.pageFetchLimiter = ratelimit.New(1, time.Hour)
		assertBack(t, postLoadFull(t, s, testArticleID))
		rr := postLoadFull(t, s, testArticleID)
		if rr.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusTooManyRequests)
		}
		if rr.Header().Get("Retry-After") == "" {
			t.Error("no Retry-After")
		}
		assertContains(t, rr.Body.String(), "You&#39;ve clipped or loaded a lot of articles")
		if calls != 1 {
			t.Errorf("LoadFullArticle calls = %d, want 1", calls)
		}
	})

	t.Run("malformed id", func(t *testing.T) {
		s := newTestServer(t) // nil stores: any store call would panic
		assertNotFoundHTML(t, postLoadFull(t, s, "abc"))
	})

	t.Run("unknown article", func(t *testing.T) {
		var calls int
		assertNotFoundHTML(t, postLoadFull(t, loadFullServer(t, article, rss.FullArticle{}, &calls, rss.ErrNoRecord), testArticleID))
	})

	t.Run("store error", func(t *testing.T) {
		var calls int
		rr := postLoadFull(t, loadFullServer(t, article, rss.FullArticle{}, &calls, errors.New("db down")), testArticleID)
		if rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
		}
	})

	t.Run("cross-origin", func(t *testing.T) {
		s := newTestServer(t)
		req := httptest.NewRequest(http.MethodPost, "/articles/"+testArticleID+"/full", nil)
		req.Header.Set("Sec-Fetch-Site", "cross-site")
		rr := httptest.NewRecorder()

		s.router().ServeHTTP(rr, req)

		if rr.Code != http.StatusForbidden {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusForbidden)
		}
	})
}
