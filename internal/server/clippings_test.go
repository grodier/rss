package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/grodier/rss/internal/rss"
)

// fakeClippingStore is a ClippingStore whose Find and Add call findFn and
// addFn, and record what they were given.
type fakeClippingStore struct {
	findFn func(ctx context.Context, userID, canonicalURL string) (rss.ClipMatch, error)
	addFn  func(ctx context.Context, userID string, u *url.URL, title string) (string, rss.ClipMatch, error)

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
			`<div class="flash">Added to Clippings.</div>`,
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
			`<div class="error" role="alert">You&#39;ve clipped a lot in the last few minutes. Try again in a little while.</div>`,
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

	t.Run("no Follow or Refresh", func(t *testing.T) {
		s := newTestServerWith(t, Services{
			FeedService: &fakeFeedStore{getVisibleFn: func(ctx context.Context, userID, id string) (rss.Feed, error) { return feed, nil }},
			ArticleService: &fakeArticleStore{listByFeedFn: func(ctx context.Context, feedID string, before rss.ArticleCursor, limit int) ([]rss.Article, error) {
				return nil, nil
			}},
			SubscriptionService: &fakeSubscriptionStore{getFn: func(ctx context.Context, userID, feedID string) (rss.Subscription, error) { return clippingsSub, nil }},
			SiteService:         &fakeSiteStore{getByIDFn: func(ctx context.Context, id string) (rss.Site, error) { return clippingsSub.Site, nil }},
			ReadService:         &fakeReadStore{},
			SaveService:         &fakeSaveStore{},
		})
		rr, _ := serveAs(t, s, s.feedHandler, http.MethodGet, "/feeds/"+feed.ID, feed.ID, "user-1", false)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200: %s", rr.Code, rr.Body.String())
		}
		body := rr.Body.String()
		assertContains(t, body, "<h1>Clippings</h1>", `href="/feeds/`+feed.ID+`/edit`)
		assertNotContains(t, body, "follow-button", "/unsubscribe", "/subscribe", "/refresh")
	})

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
