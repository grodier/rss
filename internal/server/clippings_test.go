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

	"github.com/grodier/rss/internal/rss"
)

// fakeClippingStore is a ClippingStore whose Find and Add call findFn and
// addFn, and record what they were given.
type fakeClippingStore struct {
	findFn func(ctx context.Context, userID, canonicalURL string) (rss.ClipMatch, error)
	addFn  func(ctx context.Context, userID string, u *url.URL, title string) (string, rss.ClipMatch, error)
	feedFn func(ctx context.Context, userID string) (rss.Feed, error)
	// fetching is what Fetching reports.
	fetching bool
	// saved and starred are what Marks reports; removeFn is Remove's
	// error, nil when it's nil.
	saved, starred bool
	removeFn       func(ctx context.Context, userID, articleID string) error

	removed []string // articles Remove was given, each as "user article"

	found []string // canonical URLs Find was given
	added []string // addresses Add was given, each with its title after a space
}

// Find finds nothing when findFn is nil.
func (f *fakeClippingStore) Find(ctx context.Context, userID, canonicalURL string) (rss.ClipMatch, error) {
	f.found = append(f.found, canonicalURL)
	if f.findFn == nil {
		return rss.ClipMatch{}, nil
	}
	return f.findFn(ctx, userID, canonicalURL)
}

// Add adds article "clip-1" when addFn is nil.
func (f *fakeClippingStore) Add(ctx context.Context, userID string, u *url.URL, title string) (string, rss.ClipMatch, error) {
	f.added = append(f.added, u.String()+" "+title)
	if f.addFn == nil {
		return "clip-1", rss.ClipMatch{ArticleID: "clip-1", InClippings: true}, nil
	}
	return f.addFn(ctx, userID, u, title)
}

// Feed finds no Clippings feed when feedFn is nil.
func (f *fakeClippingStore) Feed(ctx context.Context, userID string) (rss.Feed, error) {
	if f.feedFn == nil {
		return rss.Feed{}, rss.ErrNoRecord
	}
	return f.feedFn(ctx, userID)
}

// Fetching reports fetching.
func (f *fakeClippingStore) Fetching(ctx context.Context, articleID string) (bool, error) {
	return f.fetching, nil
}

// Marks reports saved and starred.
func (f *fakeClippingStore) Marks(ctx context.Context, userID, articleID string) (bool, bool, error) {
	return f.saved, f.starred, nil
}

// Remove keeps a clipping saved or starred beyond what saved and starred
// agree to lose, as rss.ErrClippingMarked; else it records what it was
// given, then calls removeFn.
func (f *fakeClippingStore) Remove(ctx context.Context, userID, articleID string, saved, starred bool) error {
	if (f.saved && !saved) || (f.starred && !starred) {
		return rss.ErrClippingMarked
	}
	f.removed = append(f.removed, userID+" "+articleID)
	if f.removeFn == nil {
		return nil
	}
	return f.removeFn(ctx, userID, articleID)
}

// serveClip serves a request to handler as user-1, with flash in the
// session first when it isn't "", and returns the response and the flash
// left in the session after it.
func serveClip(t *testing.T, s *Server, handler http.HandlerFunc, target string, form url.Values, flash string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if form != nil {
		req = httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req = req.WithContext(context.WithValue(req.Context(), authenticatedUserIDContextKey, "user-1"))
	rr := httptest.NewRecorder()
	var after string
	s.sessionManager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if flash != "" {
			s.sessionManager.Put(r.Context(), "flash", flash)
		}
		handler(w, r)
		after = s.sessionManager.GetString(r.Context(), "flash")
	})).ServeHTTP(rr, req)
	return rr, after
}

func assertContains(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("body does not contain %q:\n%s", want, body)
		}
	}
}

func assertNotContains(t *testing.T, body string, unwanted ...string) {
	t.Helper()
	for _, u := range unwanted {
		if strings.Contains(body, u) {
			t.Errorf("body contains %q:\n%s", u, body)
		}
	}
}

func TestClipHandler(t *testing.T) {
	const address = "https://www.example.com/some-article"

	t.Run("no url shows the form", func(t *testing.T) {
		store := &fakeClippingStore{}
		s := newTestServerWith(t, Services{ClippingService: store})
		rr, _ := serveClip(t, s, s.clipHandler, "/clip", nil, "")
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		body := rr.Body.String()
		assertContains(t, body,
			"<title>Paper Round - Clip a link</title>",
			// The way up, above the heading.
			`<a class="head-kicker" href="/clippings">Clippings</a>`,
			`<label for="url">Address</label>`,
			`<p class="hint" id="url-hint">The article's web address. It goes to the top of your timeline, in Clippings.</p>`,
			`action="/clippings"`,
			"Add to Clippings",
			`name="save" value="1">Add and save`,
		)
		assertNotContains(t, body, "aria-invalid")
		if len(store.found) != 0 {
			t.Errorf("Find called with %v, want not called", store.found)
		}
	})

	t.Run("an invalid url is a 400 with the error", func(t *testing.T) {
		for _, raw := range []string{"not an address", "ftp://example.com/a", "https://example.com/" + strings.Repeat("a", rss.ClipMaxURLBytes)} {
			store := &fakeClippingStore{}
			s := newTestServerWith(t, Services{ClippingService: store})
			rr, _ := serveClip(t, s, s.clipHandler, "/clip?"+url.Values{"url": {raw}}.Encode(), nil, "")
			if rr.Code != http.StatusBadRequest {
				t.Fatalf("%q: status = %d, want 400", raw, rr.Code)
			}
			assertContains(t, rr.Body.String(),
				`<p class="error" id="url-error">Enter a web address, like https://example.com/article.</p>`,
				`aria-invalid="true"`,
				`aria-describedby="url-hint url-error"`,
				"autofocus",
			)
			if len(store.found) != 0 {
				t.Errorf("%q: Find called, want not", raw)
			}
		}
	})

	t.Run("a Paper Round link is a 400 with its own error", func(t *testing.T) {
		store := &fakeClippingStore{}
		s := newTestServerConfig(t, Config{Port: 4000, Env: "development", BaseURL: "https://paperround.app"}, Services{ClippingService: store})
		rr, _ := serveClip(t, s, s.clipHandler, "/clip?url="+url.QueryEscape("https://www.paperround.app/articles/x"), nil, "")
		if rr.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rr.Code)
		}
		assertContains(t, rr.Body.String(), `<p class="error" id="url-error">That&#39;s a Paper Round link. Clip the article&#39;s own address instead.</p>`)
		if len(store.found) != 0 {
			t.Error("Find called, want not")
		}
	})

	t.Run("a new link shows it with the buttons", func(t *testing.T) {
		store := &fakeClippingStore{}
		s := newTestServerWith(t, Services{ClippingService: store})
		// Without a scheme, and with a tracking parameter Find ignores.
		target := "/clip?" + url.Values{"url": {"www.example.com/some-article?utm_source=x"}, "title": {"Some article"}}.Encode()
		rr, _ := serveClip(t, s, s.clipHandler, target, nil, "")
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		if want := []string{address}; strings.Join(store.found, ",") != strings.Join(want, ",") {
			t.Errorf("Find given %v, want %v", store.found, want)
		}
		body := rr.Body.String()
		assertContains(t, body,
			`<p class="clip-host">example.com</p>`,
			`<p class="clip-title">Some article</p>`,
			`<input type="hidden" name="url" value="https://www.example.com/some-article?utm_source=x">`,
			`<input type="hidden" name="title" value="Some article">`,
			"Add to Clippings",
			"Add and save",
		)
		assertNotContains(t, body, `<label for="url">`)
	})

	t.Run("without a title, the address stands in", func(t *testing.T) {
		s := newTestServerWith(t, Services{ClippingService: &fakeClippingStore{}})
		rr, _ := serveClip(t, s, s.clipHandler, "/clip?url="+url.QueryEscape(address), nil, "")
		assertContains(t, rr.Body.String(), `<p class="clip-title">www.example.com/some-article</p>`)
	})

	t.Run("in Clippings", func(t *testing.T) {
		store := &fakeClippingStore{findFn: func(ctx context.Context, userID, canonicalURL string) (rss.ClipMatch, error) {
			return rss.ClipMatch{ArticleID: "art-1", InClippings: true, FeedTitle: "Clippings"}, nil
		}}
		articles := &fakeArticleStore{getVisibleFn: func(ctx context.Context, userID, id string) (rss.Article, error) {
			return rss.Article{ID: id, Title: "www.example.com/some-article", PageTitle: "The page's title"}, nil
		}}
		s := newTestServerWith(t, Services{ClippingService: store, ArticleService: articles})
		rr, _ := serveClip(t, s, s.clipHandler, "/clip?url="+url.QueryEscape(address), nil, "Added to Clippings.")
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		body := rr.Body.String()
		assertContains(t, body,
			`<div class="flash" role="status" data-flash>Added to Clippings.</div>`,
			"This is in your Clippings.",
			`<a class="btn btn-primary" href="/articles/art-1">Open it</a>`,
			`<a class="btn" href="https://www.example.com/some-article">Back to example.com</a>`,
		)
		assertNotContains(t, body, "Add to Clippings", "already in your timeline")
	})

	t.Run("in a followed feed", func(t *testing.T) {
		store := &fakeClippingStore{findFn: func(ctx context.Context, userID, canonicalURL string) (rss.ClipMatch, error) {
			return rss.ClipMatch{ArticleID: "art-2", FeedTitle: "Example Blog"}, nil
		}}
		articles := &fakeArticleStore{getVisibleFn: func(ctx context.Context, userID, id string) (rss.Article, error) {
			return rss.Article{ID: id, Title: "The feed's title"}, nil
		}}
		s := newTestServerWith(t, Services{ClippingService: store, ArticleService: articles})
		rr, _ := serveClip(t, s, s.clipHandler, "/clip?url="+url.QueryEscape(address), nil, "")
		body := rr.Body.String()
		assertContains(t, body,
			`<p class="clip-title">The feed&#39;s title</p>`,
			"This is already in your timeline, from Example Blog.",
			`href="/articles/art-2">Open it</a>`,
			`>Back to example.com</a>`,
		)
		assertNotContains(t, body, "Add to Clippings", "This is in your Clippings.")
	})

	t.Run("a store error is a 500", func(t *testing.T) {
		store := &fakeClippingStore{findFn: func(ctx context.Context, userID, canonicalURL string) (rss.ClipMatch, error) {
			return rss.ClipMatch{}, errors.New("boom")
		}}
		s := newTestServerWith(t, Services{ClippingService: store})
		rr, _ := serveClip(t, s, s.clipHandler, "/clip?url="+url.QueryEscape(address), nil, "")
		if rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rr.Code)
		}
	})
}

func TestClipCreateHandler(t *testing.T) {
	const address = "https://example.com/some-article"
	wantBack := "/clip?url=" + url.QueryEscape(address)

	t.Run("adds, then redirects with the flash", func(t *testing.T) {
		store := &fakeClippingStore{}
		var saved []string
		saves := &fakeSaveStore{saveFn: func(ctx context.Context, userID, articleID string) error {
			saved = append(saved, articleID)
			return nil
		}}
		s := newTestServerWith(t, Services{ClippingService: store, SaveService: saves})
		rr, flash := serveClip(t, s, s.clipCreateHandler, "/clippings", url.Values{"url": {"example.com/some-article"}, "title": {"Some article"}}, "")
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rr.Code)
		}
		if loc := rr.Header().Get("Location"); loc != wantBack {
			t.Errorf("Location = %q, want %q", loc, wantBack)
		}
		if flash != "Added to Clippings." {
			t.Errorf("flash = %q, want %q", flash, "Added to Clippings.")
		}
		if got := strings.Join(store.added, "|"); got != address+" Some article" {
			t.Errorf("Add given %q", got)
		}
		if len(saved) != 0 {
			t.Errorf("saved %v, want nothing", saved)
		}
	})

	t.Run("Add and save", func(t *testing.T) {
		var saved []string
		saves := &fakeSaveStore{saveFn: func(ctx context.Context, userID, articleID string) error {
			saved = append(saved, userID+" "+articleID)
			return nil
		}}
		s := newTestServerWith(t, Services{ClippingService: &fakeClippingStore{}, SaveService: saves})
		rr, flash := serveClip(t, s, s.clipCreateHandler, "/clippings", url.Values{"url": {address}, "save": {"1"}}, "")
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rr.Code)
		}
		if flash != "Added to Clippings and saved." {
			t.Errorf("flash = %q, want %q", flash, "Added to Clippings and saved.")
		}
		if strings.Join(saved, ",") != "user-1 clip-1" {
			t.Errorf("saved %v, want user-1's clip-1", saved)
		}
	})

	t.Run("an invalid address is a 422", func(t *testing.T) {
		store := &fakeClippingStore{}
		s := newTestServerWith(t, Services{ClippingService: store})
		rr, _ := serveClip(t, s, s.clipCreateHandler, "/clippings", url.Values{"url": {"javascript:alert(1)"}}, "")
		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422", rr.Code)
		}
		assertContains(t, rr.Body.String(),
			`<p class="error" id="url-error">Enter a web address, like https://example.com/article.</p>`,
			`aria-invalid="true"`,
		)
		if len(store.added) != 0 {
			t.Errorf("Add called with %v, want not", store.added)
		}
	})

	t.Run("a Paper Round link is a 422", func(t *testing.T) {
		store := &fakeClippingStore{}
		s := newTestServerConfig(t, Config{Port: 4000, Env: "development", BaseURL: "https://paperround.app"}, Services{ClippingService: store})
		rr, _ := serveClip(t, s, s.clipCreateHandler, "/clippings", url.Values{"url": {"paperround.app/feeds"}}, "")
		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want 422", rr.Code)
		}
		assertContains(t, rr.Body.String(), "That&#39;s a Paper Round link.")
		if len(store.added) != 0 {
			t.Errorf("Add called with %v, want not", store.added)
		}
	})

	t.Run("a duplicate redirects without a flash", func(t *testing.T) {
		store := &fakeClippingStore{addFn: func(ctx context.Context, userID string, u *url.URL, title string) (string, rss.ClipMatch, error) {
			return "", rss.ClipMatch{ArticleID: "art-1", InClippings: true}, rss.ErrDuplicateClipping
		}}
		saves := &fakeSaveStore{saveFn: func(ctx context.Context, userID, articleID string) error {
			t.Error("Save called for a duplicate")
			return nil
		}}
		s := newTestServerWith(t, Services{ClippingService: store, SaveService: saves})
		rr, flash := serveClip(t, s, s.clipCreateHandler, "/clippings", url.Values{"url": {address}, "save": {"1"}}, "")
		if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != wantBack {
			t.Errorf("response = %d to %q, want 303 to %q", rr.Code, rr.Header().Get("Location"), wantBack)
		}
		if flash != "" {
			t.Errorf("flash = %q, want none", flash)
		}
	})

	t.Run("the 31st clip in the window is a 429", func(t *testing.T) {
		store := &fakeClippingStore{}
		s := newTestServerWith(t, Services{ClippingService: store, SaveService: &fakeSaveStore{}})
		for i := range 30 {
			rr, _ := serveClip(t, s, s.clipCreateHandler, "/clippings", url.Values{"url": {address}}, "")
			if rr.Code != http.StatusSeeOther {
				t.Fatalf("clip %d: status = %d, want 303", i+1, rr.Code)
			}
		}
		rr, _ := serveClip(t, s, s.clipCreateHandler, "/clippings", url.Values{"url": {address}, "title": {"Some article"}}, "")
		if rr.Code != http.StatusTooManyRequests {
			t.Fatalf("status = %d, want 429", rr.Code)
		}
		if rr.Header().Get("Retry-After") == "" {
			t.Error("no Retry-After header")
		}
		assertContains(t, rr.Body.String(),
			`<div class="error" role="alert">You&#39;ve clipped or loaded a lot of articles in the last few minutes. Try again in a little while.</div>`,
			`<input type="hidden" name="url" value="`+address+`">`,
			`<p class="clip-title">Some article</p>`,
		)
		if len(store.added) != 30 {
			t.Errorf("Add called %d times, want 30", len(store.added))
		}
	})
}

// clippingsSub is user-1's subscription to their Clippings feed.
var clippingsSub = rss.Subscription{
	Feed: rss.Feed{ID: testFeedID, Title: "Clippings", Url: "clippings:user-1", Kind: rss.FeedKindClippings, OwnerID: "user-1", SiteID: testSiteID},
	Site: rss.Site{ID: testSiteID, Host: rss.ClippingsSiteHost, Title: "Clippings"},
}

func TestClippingsFeedPage(t *testing.T) {
	feed := clippingsSub.Feed

	for _, tt := range []struct {
		name   string
		method string
		path   string
		h      func(s *Server) http.HandlerFunc
	}{
		{"unsubscribe", http.MethodPost, "/feeds/" + feed.ID + "/unsubscribe", func(s *Server) http.HandlerFunc { return s.feedUnsubscribeHandler }},
		{"unfollow", http.MethodGet, "/feeds/" + feed.ID + "/unfollow", func(s *Server) http.HandlerFunc { return s.feedUnfollowHandler }},
	} {
		t.Run(tt.name+" is a 404", func(t *testing.T) {
			s := newTestServerWith(t, Services{
				FeedService: &fakeFeedStore{getVisibleFn: func(ctx context.Context, userID, id string) (rss.Feed, error) { return feed, nil }},
				SubscriptionService: &fakeSubscriptionStore{
					getFn: func(ctx context.Context, userID, feedID string) (rss.Subscription, error) { return clippingsSub, nil },
					unsubscribeFn: func(ctx context.Context, userID, feedID string) error {
						t.Error("Unsubscribe called")
						return nil
					},
				},
			})
			rr, _ := serveAs(t, s, tt.h(s), tt.method, tt.path, feed.ID, "user-1", false)
			if rr.Code != http.StatusNotFound {
				t.Errorf("status = %d, want 404", rr.Code)
			}
		})
	}

	t.Run("Edit has no Name field", func(t *testing.T) {
		var renames []renameCall
		s := editSubscriptionServerWithTags(t, clippingsSub, &renames, &fakeTagStore{listFn: listUserTags})
		rr, _ := serveSubscriptionEdit(t, s, s.subscriptionEditHandler, testFeedID, "", nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		body := rr.Body.String()
		assertContains(t, body, "<legend>Tags</legend>")
		assertNotContains(t, body, `name="title"`, "Unfollow")
	})

	t.Run("Edit ignores a posted name", func(t *testing.T) {
		var renames []renameCall
		s := editSubscriptionServer(t, clippingsSub, &renames)
		rr, _ := serveSubscriptionEdit(t, s, s.subscriptionEditPostHandler, testFeedID, "", url.Values{"title": {strings.Repeat("x", 200)}})
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rr.Code)
		}
		if want := []renameCall{{"user-1", testFeedID, ""}}; len(renames) != 1 || renames[0] != want[0] {
			t.Errorf("Rename calls = %v, want %v", renames, want)
		}
	})
}

func TestClippingsFeedRedirect(t *testing.T) {
	t.Run("the reader's Clippings is a 303 to /clippings", func(t *testing.T) {
		s := newTestServerWith(t, Services{FeedService: &fakeFeedStore{
			getVisibleFn: func(ctx context.Context, userID, id string) (rss.Feed, error) { return clippingsSub.Feed, nil },
		}})
		rr := serveFeed(t, s, testFeedID)
		if rr.Code != http.StatusSeeOther {
			t.Fatalf("status = %d, want 303", rr.Code)
		}
		if got := rr.Header().Get("Location"); got != "/clippings" {
			t.Errorf("Location = %q, want /clippings", got)
		}
	})

	t.Run("another reader's is a 404", func(t *testing.T) {
		s := newTestServerWith(t, Services{FeedService: &fakeFeedStore{
			getVisibleFn: func(ctx context.Context, userID, id string) (rss.Feed, error) { return rss.Feed{}, rss.ErrNoRecord },
		}})
		assertNotFoundHTML(t, serveFeed(t, s, testFeedID))
	})
}

// clipping returns clipping n of the reader's Clippings, of address u.
func clipping(n int, u string) rss.Article {
	return rss.Article{
		ID: fmt.Sprintf("clip-%d", n), FeedID: testFeedID, URL: u, CanonicalURL: u,
		Title:     fmt.Sprintf("Clipping %d", n),
		CreatedAt: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC).Add(-time.Duration(n) * time.Minute),
	}
}

// clippingsServer serves /clippings for user-1 whose Clippings feed is
// feed (zero for none) with articles, and records ListByFeed's calls.
func clippingsServer(t *testing.T, feed rss.Feed, articles []rss.Article, listed *[]string) *Server {
	t.Helper()
	return newTestServerWith(t, Services{
		ClippingService: &fakeClippingStore{feedFn: func(ctx context.Context, userID string) (rss.Feed, error) {
			if userID != "user-1" || feed.ID == "" {
				return rss.Feed{}, rss.ErrNoRecord
			}
			return feed, nil
		}},
		ArticleService: &fakeArticleStore{listByFeedFn: func(ctx context.Context, feedID string, before rss.ArticleCursor, limit int) ([]rss.Article, error) {
			*listed = append(*listed, fmt.Sprintf("%s %d %t", feedID, limit, before.IsZero()))
			return articles[:min(len(articles), limit)], nil
		}},
		SiteService: &fakeSiteStore{byHostsFn: func(ctx context.Context, hosts []string) (map[string]rss.Site, error) {
			return map[string]rss.Site{"known.example": {ID: testSiteID, Host: "known.example", Title: "Known Site"}}, nil
		}},
		ReadService: &fakeReadStore{},
		SaveService: &fakeSaveStore{},
		StarService: &fakeStarStore{},
	})
}

func TestClippingsPage(t *testing.T) {
	t.Run("no Clippings feed: the empty state, with the field", func(t *testing.T) {
		var listed []string
		s := clippingsServer(t, rss.Feed{}, nil, &listed)
		rr, _ := serveClip(t, s, s.clippingsHandler, "/clippings", nil, "")
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		body := rr.Body.String()
		assertContains(t, body,
			"<h1>Clippings</h1>",
			"Nothing clipped yet",
			`<form class="add-link" action="/clippings" method="post">`,
			`<input type="hidden" name="return_to" value="/clippings" />`,
			`<label for="add-link-url">Add a link</label>`,
		)
		assertNotContains(t, body, "/edit?return_to", "article-row")
		if len(listed) != 0 {
			t.Errorf("ListByFeed called: %v", listed)
		}
	})

	t.Run("clippings in the store's order, paged, each naming its site", func(t *testing.T) {
		articles := []rss.Article{clipping(1, "https://known.example/a"), clipping(2, "https://www.unknown.example/b")}
		for n := 3; n <= feedPageSize+1; n++ {
			articles = append(articles, clipping(n, fmt.Sprintf("https://known.example/%d", n)))
		}
		var listed []string
		s := clippingsServer(t, clippingsSub.Feed, articles, &listed)
		rr, _ := serveClip(t, s, s.clippingsHandler, "/clippings", nil, "Added to Clippings.")
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		body := rr.Body.String()
		if want := []string{fmt.Sprintf("%s %d true", testFeedID, feedPageSize+1)}; !slices.Equal(listed, want) {
			t.Errorf("ListByFeed calls = %v, want %v", listed, want)
		}
		assertContains(t, body,
			`<div class="flash" role="status" data-flash>Added to Clippings.</div>`,
			`href="/feeds/`+testFeedID+`/edit?return_to=/clippings"`,
			`<a class="clip-source-name" href="/sites/`+testSiteID+`">Known Site</a>`,
			`<span class="clip-source-name">unknown.example</span>`,
			`rel="next" href="/clippings?before=`,
		)
		first, second := strings.Index(body, "Clipping 1<"), strings.Index(body, "Clipping 2<")
		if first < 0 || second < 0 || first > second {
			t.Errorf("Clipping 1 at %d, Clipping 2 at %d: want both, in the store's order", first, second)
		}
		if strings.Contains(body, fmt.Sprintf("Clipping %d<", feedPageSize+1)) {
			t.Error("the page shows one clipping past its size")
		}
		// Every row here is a clipping, so none has the clip mark.
		assertNotContains(t, body, "clip-mark", "Nothing clipped yet")
	})

	t.Run("a bad cursor is a 400", func(t *testing.T) {
		var listed []string
		s := clippingsServer(t, clippingsSub.Feed, nil, &listed)
		rr, _ := serveClip(t, s, s.clippingsHandler, "/clippings?before=nope", nil, "")
		if rr.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", rr.Code)
		}
	})

	t.Run("a store error is a 500", func(t *testing.T) {
		s := newTestServerWith(t, Services{ClippingService: &fakeClippingStore{feedFn: func(ctx context.Context, userID string) (rss.Feed, error) {
			return rss.Feed{}, errors.New("boom")
		}}})
		rr, _ := serveClip(t, s, s.clippingsHandler, "/clippings", nil, "")
		if rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rr.Code)
		}
	})
}

func TestClipCreateReturnTo(t *testing.T) {
	const address = "https://example.com/article"
	back := "/clip?" + url.Values{"url": {address}}.Encode()
	tests := []struct {
		name      string
		returnTo  string
		dup       bool
		wantLoc   string
		wantFlash string
	}{
		{"from /clippings, back there with the flash", "/clippings", false, "/clippings", "Added to Clippings."},
		{"an outside return_to is ignored", "https://evil.example/", false, back, "Added to Clippings."},
		{"a protocol-relative one too", "//evil.example/", false, back, "Added to Clippings."},
		{"a duplicate goes to /clip", "/clippings", true, back, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := &fakeClippingStore{}
			if tt.dup {
				store.addFn = func(ctx context.Context, userID string, u *url.URL, title string) (string, rss.ClipMatch, error) {
					return "", rss.ClipMatch{ArticleID: "a1", InClippings: true}, rss.ErrDuplicateClipping
				}
			}
			s := newTestServerWith(t, Services{ClippingService: store, SaveService: &fakeSaveStore{}})
			rr, flash := serveClip(t, s, s.clipCreateHandler, "/clippings", url.Values{"url": {address}, "return_to": {tt.returnTo}}, "")
			if rr.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want 303", rr.Code)
			}
			if got := rr.Header().Get("Location"); got != tt.wantLoc {
				t.Errorf("Location = %q, want %q", got, tt.wantLoc)
			}
			if flash != tt.wantFlash {
				t.Errorf("flash = %q, want %q", flash, tt.wantFlash)
			}
		})
	}
}

func TestFeedsClippingsRow(t *testing.T) {
	const blogID, videoID = "33333333-3333-4333-8333-333333333333", "44444444-4444-4444-8444-444444444444"
	blog := rss.Subscription{Site: rss.Site{ID: "s-blog", Host: "blog.example"}, Feed: rss.Feed{ID: blogID, Title: "Blog"}}
	video := rss.Subscription{Site: rss.Site{ID: "s-video", Host: "youtube.com/@chan"}, Feed: rss.Feed{ID: videoID, Title: "Chan"}}
	clips := clippingsSub
	clips.LatestArticleAt = time.Now().Add(-2 * time.Hour)

	// before reports whether the Clippings row comes before marker, which
	// the body must have.
	before := func(t *testing.T, body, marker string) {
		t.Helper()
		row, at := strings.Index(body, `<section class="my-feeds-yours"`), strings.Index(body, marker)
		if row < 0 || at < 0 || row > at {
			t.Errorf("Clippings row at %d, %q at %d: want the row first", row, marker, at)
		}
	}

	t.Run("before the first clip", func(t *testing.T) {
		_, body := getFeeds(t, listing(blog))
		assertContains(t, body,
			`<h2 id="yours-title">Yours</h2>`,
			`<span class="avatar avatar-clippings tone-`,
			`<a class="feed-row-title" href="/clippings">Clippings</a>`,
			"<p>Articles you clip from the web</p>",
		)
		before(t, body, "<h2>Following</h2>")
		assertNotContains(t, body, `aria-label="Edit Clippings"`, "Latest clip")
		before(t, body, `href="/feeds/`+blogID+`"`)
	})

	t.Run("with a Clippings feed", func(t *testing.T) {
		_, body := getFeeds(t, listing(clips, blog))
		assertContains(t, body,
			`<a class="feed-row-title" href="/clippings">Clippings</a>`,
			"<p>Latest clip <time",
			`href="/feeds/`+testFeedID+`/edit?return_to=%2ffeeds" aria-label="Edit Clippings"`,
		)
		// Not a row of the list, and not a kind: one web feed has no tabs.
		assertNotContains(t, body, `href="/feeds/`+testFeedID+`"`, "data-kind-link", `data-filter="clippings`)
		before(t, body, `href="/feeds/`+blogID+`"`)
	})

	t.Run("Clippings alone isn't a followed feed", func(t *testing.T) {
		_, body := getFeeds(t, listing(clips))
		assertContains(t, body, `href="/clippings">Clippings</a>`, "You&#39;re not following any feeds yet.")
		assertNotContains(t, body, "data-feeds-filter")
	})

	for _, target := range []string{"/feeds", "/feeds?kind=videos", "/feeds?kind=websites&sort=updated", "/feeds?sort=updated&q=chan"} {
		t.Run("first in "+target, func(t *testing.T) {
			_, body := getFeedsURL(t, listing(clips, blog, video), target)
			before(t, body, `aria-label="Kind of feed"`)
			assertContains(t, body, `href="/clippings">Clippings</a>`)
		})
	}
}

// TestArticleRowClippingSource checks a clipping's row names its site, a
// known one by its title, linking to its page, an unknown one by its
// host, as text, with the clip mark linking to /clippings beside its time
// except on /clippings; and that a web feed's row is unchanged.
func TestArticleRowClippingSource(t *testing.T) {
	s := newTestServer(t)
	ts := s.templates["timeline.html"]
	published := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	clipped := time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)
	known := rss.Site{ID: testSiteID, Host: "known.example", Title: "Known Site"}
	tests := []struct {
		name   string
		row    articleRow
		want   []string
		unwant []string
	}{
		{
			"a known site",
			articleRow{Article: rss.Article{ID: "a1", Title: "T", URL: "https://known.example/a", CreatedAt: clipped}, Feed: clippingsSub.Feed, Clip: &clipSource{Site: known, Host: "known.example"}},
			[]string{
				`<span class="article-feed clip-source"><a class="clip-source-name" href="/sites/` + testSiteID + `">Known Site</a> <a class="clip-mark" href="/clippings" title="In Clippings">`,
				`avatar tone-`,
				// No published date: the time is when it was clipped.
				`<time data-local datetime="2026-11-30T12:00:00Z">`,
			},
			[]string{`href="/feeds/` + testFeedID + `"`, ">Clippings</a>"},
		},
		{
			"an unknown host, dated",
			articleRow{Article: rss.Article{ID: "a1", Title: "T", URL: "https://www.unknown.example/a", PublishedAt: published, CreatedAt: clipped}, Feed: clippingsSub.Feed, Clip: &clipSource{Host: "unknown.example"}},
			[]string{
				`<span class="clip-source-name">unknown.example</span> <a class="clip-mark" href="/clippings" title="In Clippings">`,
				// Its own date, not when it was clipped.
				`<time data-local datetime="2026-11-02T09:00:00Z">`,
			},
			[]string{`href="/sites/`, `href="/feeds/`, "2026-11-30T12:00:00Z"},
		},
		{
			"a known site's icon",
			articleRow{Article: rss.Article{ID: "a1", Title: "T", URL: "https://known.example/a"}, Feed: clippingsSub.Feed, Clip: &clipSource{Site: known, Host: "known.example", Icon: "/icons/k.png"}},
			[]string{`<img src="/icons/k.png"`},
			nil,
		},
		{
			"on /clippings, no clip mark",
			articleRow{Article: rss.Article{ID: "a1", Title: "T", URL: "https://known.example/a"}, Feed: clippingsSub.Feed, OnClippings: true, Clip: &clipSource{Site: known, Host: "known.example"}},
			[]string{`<span class="article-feed clip-source"><a class="clip-source-name" href="/sites/` + testSiteID + `">Known Site</a></span>`},
			[]string{"clip-mark"},
		},
		{
			"a web feed's row",
			articleRow{Article: rss.Article{ID: "a1", Title: "T", URL: "https://known.example/a", CreatedAt: clipped}, Feed: rss.Feed{ID: "feed-9", Title: "A Feed"}},
			[]string{`<a class="article-feed" href="/feeds/feed-9">A Feed</a>`},
			// An undated feed article still shows no time.
			[]string{"clip-mark", `href="/sites/`, "<time"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var b strings.Builder
			if err := ts.ExecuteTemplate(&b, "article-row", tt.row); err != nil {
				t.Fatal(err)
			}
			assertContains(t, b.String(), tt.want...)
			assertNotContains(t, b.String(), tt.unwant...)
		})
	}
}

// TestFillIconsClippings checks fillSources names each clipping by the site
// its address keys to, looking the page's sites up once, and a clipping
// whose site Paper Round doesn't know by its host.
func TestFillIconsClippings(t *testing.T) {
	var asked [][]string
	s := newTestServerWith(t, Services{SiteService: &fakeSiteStore{
		byHostsFn: func(ctx context.Context, hosts []string) (map[string]rss.Site, error) {
			asked = append(asked, hosts)
			return map[string]rss.Site{
				"known.example":     {ID: testSiteID, Host: "known.example", Title: "Known"},
				"medium.com/@alice": {ID: "s-alice", Host: "medium.com/@alice", Title: "Alice"},
			}, nil
		},
	}})
	rows := []articleRow{
		{Article: rss.Article{URL: "https://www.known.example/a"}, Feed: clippingsSub.Feed},
		{Article: rss.Article{URL: "https://medium.com/@alice/a-post"}, Feed: clippingsSub.Feed},
		{Article: rss.Article{URL: "https://unknown.example/b"}, Feed: clippingsSub.Feed},
		{Article: rss.Article{URL: "https://known.example/c"}, Feed: rss.Feed{ID: "feed-9", SiteID: "s-9"}},
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	s.fillSources(req, rows)

	if want := [][]string{{"known.example", "medium.com/@alice", "unknown.example"}}; len(asked) != 1 || !slices.Equal(asked[0], want[0]) {
		t.Errorf("GetByHosts calls = %v, want %v", asked, want)
	}
	for i, want := range []string{"Known", "Alice · Medium", "unknown.example"} {
		if rows[i].Clip == nil {
			t.Fatalf("row %d: no Clip", i)
		}
		if got := rows[i].Clip.Name(); got != want {
			t.Errorf("row %d: Name() = %q, want %q", i, got, want)
		}
	}
	if rows[3].Clip != nil {
		t.Errorf("a web feed's row has Clip %+v", rows[3].Clip)
	}
}

// TestArticleHandlerClipping checks a clipping's page names its site as
// its row does, with the clip mark, not Clippings.
func TestArticleHandlerClipping(t *testing.T) {
	for _, tt := range []struct {
		name, url string
		want      []string
	}{
		{"a known site", "https://known.example/a", []string{`<a href="/sites/` + testSiteID + `">Known Site</a>`}},
		{"an unknown host", "https://www.unknown.example/a", []string{`<span>unknown.example</span>`}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := articleServer(t, rss.Article{Title: "A clipping", URL: tt.url, CreatedAt: time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC)}, nil, nil, nil)
			clippingArticleServer(s, false)
			rr := serveArticle(t, s, testArticleID)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rr.Code)
			}
			body := rr.Body.String()
			assertContains(t, body, tt.want...)
			assertContains(t, body,
				`<a class="clip-mark" href="/clippings" title="In Clippings">`,
				// No date of its own, and no text: when it was clipped, and
				// the site as the way to read it.
				`Clipped <time data-local datetime="2026-11-30T12:00:00Z">`,
				"We couldn't get this article's text from its page, so read it on",
				`class="btn btn-primary btn-truncate"`,
			)
			assertNotContains(t, body, "no text in its feed")
			assertNotContains(t, body, `href="/feeds/`+testFeedID+`"`)
		})
	}
}

// TestArticleHandlerUntitledClipping checks an untitled clipping's hidden
// heading names its site, not Clippings.
func TestArticleHandlerUntitledClipping(t *testing.T) {
	s := articleServer(t, rss.Article{URL: "https://known.example/a"}, nil, nil, nil)
	clippingArticleServer(s, false)
	rr := serveArticle(t, s, testArticleID)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	assertContains(t, rr.Body.String(), `<h1 class="visually-hidden">Post by Known Site</h1>`)
}

// clippingArticleServer makes s's article a clipping of user-1's
// Clippings, whose page Fetching reports as fetching.
func clippingArticleServer(s *Server, fetching bool) {
	s.services.FeedService = &fakeFeedStore{getVisibleFn: func(ctx context.Context, _, id string) (rss.Feed, error) {
		return clippingsSub.Feed, nil
	}}
	s.services.SiteService = &fakeSiteStore{
		getByIDFn: func(ctx context.Context, id string) (rss.Site, error) { return clippingsSub.Site, nil },
		byHostsFn: func(ctx context.Context, hosts []string) (map[string]rss.Site, error) {
			return map[string]rss.Site{"known.example": {ID: testSiteID, Host: "known.example", Title: "Known Site"}}, nil
		},
	}
	s.services.ClippingService = &fakeClippingStore{fetching: fetching}
}

// TestArticleHandlerClipFetching checks a clipping with nothing to show
// says it's getting the article while its page is fetched, and checks
// again, and once it isn't, that it couldn't; a clipping with a
// description shows that.
func TestArticleHandlerClipFetching(t *testing.T) {
	fetchingMarks := []string{
		"data-page-fetching",
		"Getting this article from known.example…",
		`<noscript><meta http-equiv="refresh" content="3" /></noscript>`,
	}
	for _, tt := range []struct {
		name        string
		description string
		fetching    bool
		want        []string
		unwant      []string
	}{
		{"still fetching", "", true, fetchingMarks, []string{"We couldn't get", "btn-primary"}},
		{"fetched, or failed, with nothing", "", false, []string{"We couldn't get this article's text", `btn btn-primary btn-truncate`}, fetchingMarks},
		{"a description, whatever the job", "The page's description.", true, []string{"<p>The page&#39;s description.</p>", `<a class="end-link"`}, append(fetchingMarks, "We couldn't get", "btn-primary", "end-mark")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s := articleServer(t, rss.Article{Title: "A clipping", URL: "https://known.example/a", PageDescription: tt.description}, nil, nil, nil)
			clippingArticleServer(s, tt.fetching)
			rr := serveArticle(t, s, testArticleID)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rr.Code)
			}
			assertContains(t, rr.Body.String(), tt.want...)
			assertNotContains(t, rr.Body.String(), tt.unwant...)
		})
	}
}

// serveRemove serves a request for testArticleID's /remove to h as
// user-1: a GET without form, else a POST of form. It returns the
// response and the flash left in the session.
func serveRemove(t *testing.T, s *Server, h http.HandlerFunc, form url.Values) (*httptest.ResponseRecorder, string) {
	t.Helper()
	target := "/articles/" + testArticleID + "/remove"
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if form != nil {
		req = postFormRequest(target, form)
	}
	// The session first: serveConfirm's would replace the route's context.
	req = req.WithContext(requestWithSession(rss.Session{User: rss.User{ID: "user-1"}}).Context())
	return serveConfirm(t, s, h, withRouteID(req, testArticleID), nil)
}

// clippingRemoveServer is a server whose article is user-1's clipping,
// saved and starred as given, and the store it removes it from.
func clippingRemoveServer(t *testing.T, saved, starred bool) (*Server, *fakeClippingStore) {
	t.Helper()
	s := articleServer(t, rss.Article{Title: "A clipping", URL: "https://known.example/a"}, nil, nil, nil)
	clippingArticleServer(s, false)
	store := s.services.ClippingService.(*fakeClippingStore)
	store.saved, store.starred = saved, starred
	return s, store
}

func TestClippingRemoveHandler(t *testing.T) {
	// saved and starred are the clipping's; post is what the form agrees
	// to lose: the article page's button posts nothing, the confirmation
	// what it said.
	for _, tt := range []struct {
		name           string
		saved, starred bool
		post           url.Values
		asks           bool
	}{
		{"a plain clipping is removed", false, false, url.Values{}, false},
		{"a saved one asks first", true, false, url.Values{}, true},
		{"a starred one asks first", false, true, url.Values{}, true},
		{"a saved and starred one asks first", true, true, url.Values{}, true},
		{"confirmed, a saved and starred one is removed", true, true, url.Values{"saved": {"true"}, "starred": {"true"}}, false},
		{"confirmed for its save, one starred since asks again", true, true, url.Values{"saved": {"true"}}, true},
		{"confirmed for its save, one unsaved since is removed", false, false, url.Values{"saved": {"true"}}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, store := clippingRemoveServer(t, tt.saved, tt.starred)
			rr, flash := serveRemove(t, s, s.clippingRemoveHandler, tt.post)
			if rr.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want 303: %s", rr.Code, rr.Body)
			}
			wantLocation, wantRemoved, wantFlash := "/clippings", []string{"user-1 " + testArticleID}, "Removed from Clippings."
			if tt.asks {
				wantLocation, wantRemoved, wantFlash = "/articles/"+testArticleID+"/remove", nil, ""
			}
			if loc := rr.Header().Get("Location"); loc != wantLocation {
				t.Errorf("Location = %q, want %q", loc, wantLocation)
			}
			if !slices.Equal(store.removed, wantRemoved) {
				t.Errorf("removed %v, want %v", store.removed, wantRemoved)
			}
			if flash != wantFlash {
				t.Errorf("flash = %q, want %q", flash, wantFlash)
			}
		})
	}

	t.Run("a web feed's article is a 404", func(t *testing.T) {
		s := articleServer(t, rss.Article{Title: "In a feed"}, nil, nil, nil)
		store := &fakeClippingStore{}
		s.services.ClippingService = store
		rr, _ := serveRemove(t, s, s.clippingRemoveHandler, url.Values{"saved": {"true"}, "starred": {"true"}})
		assertNotFoundHTML(t, rr)
		if len(store.removed) != 0 {
			t.Errorf("removed %v, want nothing", store.removed)
		}
	})

	t.Run("another reader's clipping is a 404", func(t *testing.T) {
		// GetVisible refuses another reader's owned feed's articles.
		s := articleServer(t, rss.Article{}, rss.ErrNoRecord, nil, nil)
		store := &fakeClippingStore{}
		s.services.ClippingService = store
		rr, _ := serveRemove(t, s, s.clippingRemoveHandler, url.Values{"saved": {"true"}, "starred": {"true"}})
		assertNotFoundHTML(t, rr)
		if len(store.removed) != 0 {
			t.Errorf("removed %v, want nothing", store.removed)
		}
	})

	t.Run("already removed, in another tab, is a 404", func(t *testing.T) {
		s, store := clippingRemoveServer(t, false, false)
		store.removeFn = func(context.Context, string, string) error { return rss.ErrNoRecord }
		rr, flash := serveRemove(t, s, s.clippingRemoveHandler, url.Values{})
		assertNotFoundHTML(t, rr)
		if flash != "" {
			t.Errorf("flash = %q, want none", flash)
		}
	})

	t.Run("already removed, confirmed, is a 404", func(t *testing.T) {
		s, store := clippingRemoveServer(t, true, false)
		store.removeFn = func(context.Context, string, string) error { return rss.ErrNoRecord }
		rr, _ := serveRemove(t, s, s.clippingRemoveHandler, url.Values{"saved": {"true"}, "starred": {"true"}})
		assertNotFoundHTML(t, rr)
	})

	t.Run("a store error is a 500", func(t *testing.T) {
		s, store := clippingRemoveServer(t, false, false)
		store.removeFn = func(context.Context, string, string) error { return errors.New("db down") }
		rr, _ := serveRemove(t, s, s.clippingRemoveHandler, url.Values{})
		if rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rr.Code)
		}
	})
}

func TestClippingRemoveConfirm(t *testing.T) {
	for _, tt := range []struct {
		name           string
		saved, starred bool
		want           string
	}{
		{"saved", true, false, "It's also in Saved."},
		{"starred", false, true, "It's also starred."},
		{"both", true, true, "It's also saved and starred."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			s, store := clippingRemoveServer(t, tt.saved, tt.starred)
			rr, _ := serveRemove(t, s, s.clippingRemoveConfirmHandler, nil)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rr.Code)
			}
			body := rr.Body.String()
			assertContains(t, body,
				"<h1>Remove this clipping?</h1>",
				`<p class="form-intro">`+tt.want+` Removing it removes it from there too.</p>`,
				`<a class="feed-row-title" href="/articles/`+testArticleID+`">A clipping</a>`,
				"<p>From Known Site</p>",
				`action="/articles/`+testArticleID+`/remove" method="post"`,
				`<button class="btn-danger-quiet" type="submit" data-busy-label="Removing…"><span data-busy-text>Remove</span></button>`,
				`<a class="btn" href="/articles/`+testArticleID+`">Cancel</a>`,
			)
			// Remove agrees to lose what the page said goes, and only that.
			for name, want := range map[string]bool{"saved": tt.saved, "starred": tt.starred} {
				input := `<input type="hidden" name="` + name + `" value="true">`
				if got := strings.Contains(body, input); got != want {
					t.Errorf("has %s = %t, want %t", input, got, want)
				}
			}
			if len(store.removed) != 0 {
				t.Errorf("removed %v, want nothing: the confirmation writes nothing", store.removed)
			}
		})
	}

	t.Run("nothing else lost says nothing of it", func(t *testing.T) {
		s, _ := clippingRemoveServer(t, false, false)
		rr, _ := serveRemove(t, s, s.clippingRemoveConfirmHandler, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		assertNotContains(t, rr.Body.String(), "It's also", `class="form-intro"`)
	})

	t.Run("a web feed's article is a 404", func(t *testing.T) {
		s := articleServer(t, rss.Article{Title: "In a feed"}, nil, nil, nil)
		s.services.ClippingService = &fakeClippingStore{}
		rr, _ := serveRemove(t, s, s.clippingRemoveConfirmHandler, nil)
		assertNotFoundHTML(t, rr)
	})
}

// TestArticlePageRemove checks "Remove from Clippings" is on the reader's
// clippings' pages only.
func TestArticlePageRemove(t *testing.T) {
	button := `<form class="reader-remove" action="/articles/` + testArticleID + `/remove" method="post" data-busy>`

	t.Run("a clipping", func(t *testing.T) {
		s, _ := clippingRemoveServer(t, false, false)
		rr := serveArticle(t, s, testArticleID)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		assertContains(t, rr.Body.String(), button, "<span data-busy-text>Remove from Clippings</span></button>")
	})

	t.Run("a web feed's article", func(t *testing.T) {
		s := articleServer(t, rss.Article{Title: "In a feed", URL: "https://example.com/a"}, nil, nil, nil)
		rr := serveArticle(t, s, testArticleID)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		assertNotContains(t, rr.Body.String(), "/remove", "Remove from Clippings")
	})
}
