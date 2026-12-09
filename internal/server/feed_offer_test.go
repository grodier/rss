package server

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/grodier/rss/internal/fetch"
	"github.com/grodier/rss/internal/rss"
)

// A newsletter's offer to follow the web feed with the same posts instead,
// its two POSTs, and Share on its matched articles.

const testWebFeedID = "55555555-5555-4555-8555-555555555555"

// matchedNewsletter is testNewsletter matched with testWebFeedID, whose
// sender allows one-click unsubscribe.
func matchedNewsletter() rss.Feed {
	f := testNewsletter()
	f.SameAsFeedID = testWebFeedID
	f.UnsubscribeURL = "https://fieldnotes.example/unsub?t=abc"
	f.UnsubscribeOneClick = true
	return f
}

// webFeed is the web feed matchedNewsletter is the same as.
var webFeed = rss.Feed{ID: testWebFeedID, Title: "Field Notes Blog", Url: "https://fieldnotes.example/feed", SiteID: testSiteID}

// offerFeeds is a feed store with newsletter and webFeed by ID.
func offerFeeds(newsletter rss.Feed) *fakeFeedStore {
	return &fakeFeedStore{getVisibleFn: func(_ context.Context, _, id string) (rss.Feed, error) {
		switch id {
		case newsletter.ID, testFeedID: // testFeedID: the article's (articleServer)
			return newsletter, nil
		case webFeed.ID:
			return webFeed, nil
		}
		return rss.Feed{}, rss.ErrNoRecord
	}}
}

// offerSubscriptions is a subscription store where the reader follows the
// newsletter when following is set, and the web feed when followsWeb is.
func offerSubscriptions(newsletter rss.Feed, following, followsWeb bool) *fakeSubscriptionStore {
	return &fakeSubscriptionStore{
		getFn: func(_ context.Context, _, feedID string) (rss.Subscription, error) {
			if following && feedID == newsletter.ID {
				return rss.Subscription{Feed: newsletter}, nil
			}
			return rss.Subscription{}, rss.ErrNoRecord
		},
		subscribedFeedIDsFn: func(context.Context, string, []string) (map[string]bool, error) {
			return map[string]bool{webFeed.ID: followsWeb}, nil
		},
	}
}

func offerArticlePage(t *testing.T, newsletter rss.Feed, following, followsWeb bool, public bool) string {
	t.Helper()
	article := rss.Article{Title: "Winter birds", Content: "<p>Hello.</p>", URL: "https://fieldnotes.example/p/1", CanonicalURL: "https://fieldnotes.example/p/1"}
	s := newsletterArticleServer(t, newsletter, article)
	s.services.FeedService = offerFeeds(newsletter)
	s.services.SubscriptionService = offerSubscriptions(newsletter, following, followsWeb)
	s.services.ArticleService.(*fakeArticleStore).publicCopiesFn = func(_ context.Context, urls []string) (map[string]bool, error) {
		return map[string]bool{"https://fieldnotes.example/p/1": public}, nil
	}
	rr := serveArticle(t, s, testArticleID)
	if rr.Code != http.StatusOK {
		t.Fatalf("article page: %d", rr.Code)
	}
	return rr.Body.String()
}

func offerFeedPage(t *testing.T, newsletter rss.Feed, following bool, public bool) string {
	t.Helper()
	s := newsletterFeedServer(t, newsletter, []rss.Article{{ID: testArticleID, Title: "Winter birds", CanonicalURL: "https://fieldnotes.example/p/1"}})
	s.services.FeedService = offerFeeds(newsletter)
	s.services.SubscriptionService = offerSubscriptions(newsletter, following, false)
	s.services.ArticleService.(*fakeArticleStore).publicCopiesFn = func(_ context.Context, urls []string) (map[string]bool, error) {
		return map[string]bool{"https://fieldnotes.example/p/1": public}, nil
	}
	rr := serveFeed(t, s, testNewsletterID)
	if rr.Code != http.StatusOK {
		t.Fatalf("feed page: %d", rr.Code)
	}
	return rr.Body.String()
}

const (
	followInsteadForm = `<form action="/feeds/` + testNewsletterID + `/follow-instead" method="post" data-busy>`
	keepEmailsForm    = `<form action="/feeds/` + testNewsletterID + `/keep-emails" method="post">`
)

func TestFeedOffer(t *testing.T) {
	dismissed := matchedNewsletter()
	dismissed.FeedOfferDismissedAt = time.Now()
	forwarded := matchedNewsletter()
	forwarded.Forwarded = true
	linkOnly := matchedNewsletter()
	linkOnly.UnsubscribeOneClick = false

	t.Run("on a matched newsletter's article, at the end", func(t *testing.T) {
		body := offerArticlePage(t, matchedNewsletter(), true, false, false)
		assertBodyContains(t, body,
			`<strong><a href="/feeds/`+testWebFeedID+`">Field Notes also has a feed</a></strong> with the same posts. Follow it instead, and we'll unsubscribe this address from them.`,
			followInsteadForm, "Follow the feed instead", keepEmailsForm, "Keep the emails",
			`<input type="hidden" name="return_to" value="/articles/x" />`,
		)
		if offer, end := strings.Index(body, "feed-offer"), strings.Index(body, `class="end-link"`); offer > end {
			t.Errorf("the offer is after Open web version")
		}
	})

	t.Run("on a matched newsletter's feed page", func(t *testing.T) {
		body := offerFeedPage(t, matchedNewsletter(), true, false)
		assertBodyContains(t, body, "Field Notes also has a feed", followInsteadForm, keepEmailsForm,
			`<input type="hidden" name="return_to" value="/feeds/`+testNewsletterID+`" />`)
		if offer, posts := strings.Index(body, "feed-offer"), strings.Index(body, "Recent posts"); offer > posts {
			t.Errorf("the offer is after Recent posts")
		}
	})

	t.Run("forwarded: stopped here, the inbox unsubscribes", func(t *testing.T) {
		body := offerArticlePage(t, forwarded, true, false, false)
		assertBodyContains(t, body, "Follow it instead, and we'll stop Field Notes here; to stop the emails, unsubscribe from your inbox.")
		if strings.Contains(body, "unsubscribe this address") {
			t.Errorf("a forwarded newsletter's offer unsubscribes: %s", body)
		}
	})

	t.Run("without one-click: dropped", func(t *testing.T) {
		body := offerArticlePage(t, linkOnly, true, false, false)
		assertBodyContains(t, body, "Follow it instead, and we'll drop them when they arrive.")
	})

	t.Run("already following the web feed", func(t *testing.T) {
		body := offerArticlePage(t, matchedNewsletter(), true, true, false)
		assertBodyContains(t, body, `You follow <a href="/feeds/`+testWebFeedID+`">Field Notes Blog</a></strong>, which has the same posts as Field Notes.`, "Stop the emails")
	})

	for _, tt := range []struct {
		name      string
		feed      rss.Feed
		following bool
	}{
		{"not matched", testNewsletter(), true},
		{"dismissed", dismissed, true},
		{"not following the newsletter", matchedNewsletter(), false},
	} {
		t.Run("none when "+tt.name, func(t *testing.T) {
			for page, body := range map[string]string{
				"article": offerArticlePage(t, tt.feed, tt.following, false, false),
				"feed":    offerFeedPage(t, tt.feed, tt.following, false),
			} {
				if strings.Contains(body, "feed-offer") || strings.Contains(body, "follow-instead") {
					t.Errorf("%s page has the offer: %s", page, body)
				}
			}
		})
	}

	t.Run("none when the web feed is gone", func(t *testing.T) {
		gone := webFeed
		webFeed.GoneAt = time.Now()
		t.Cleanup(func() { webFeed = gone })
		if body := offerArticlePage(t, matchedNewsletter(), true, false, false); strings.Contains(body, "feed-offer") {
			t.Errorf("the offer names a gone feed: %s", body)
		}
	})
}

// postOffer posts form to h for feed id as user-1, returning the response
// and the flash.
func postOffer(t *testing.T, s *Server, h http.HandlerFunc, id string, form url.Values) (*httptest.ResponseRecorder, string) {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/feeds/x/offer", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	req = req.WithContext(context.WithValue(ctx, authenticatedUserIDContextKey, "user-1"))
	rr := httptest.NewRecorder()
	var flash string
	s.sessionManager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h(w, r)
		flash = s.sessionManager.GetString(r.Context(), "flash")
	})).ServeHTTP(rr, req)
	return rr, flash
}

func TestFeedFollowInstead(t *testing.T) {
	ok := &fetch.Response{StatusCode: http.StatusOK}
	forwarded := matchedNewsletter()
	forwarded.Forwarded = true
	linkOnly := matchedNewsletter()
	linkOnly.UnsubscribeOneClick = false

	tests := []struct {
		name      string
		feed      rss.Feed
		postResp  *fetch.Response
		postErr   error
		wantPosts int
		wantFlash string
	}{
		{"one-click posts, then follows instead", matchedNewsletter(), ok, nil, 1,
			"Following Field Notes Blog instead of the emails. Unsubscribed from Field Notes."},
		{"a failed post still follows instead", matchedNewsletter(), nil, errors.New("dial tcp: i/o timeout"), 1,
			"Following Field Notes Blog instead of the emails. We couldn't reach Field Notes to unsubscribe, so its emails will be dropped instead."},
		{"forwarded never posts", forwarded, ok, nil, 0,
			"Following Field Notes Blog instead of the emails. We'll stop Field Notes here; to stop the emails, unsubscribe from your inbox."},
		{"link-only never posts", linkOnly, ok, nil, 0,
			"Following Field Notes Blog instead of the emails. Emails from Field Notes will be dropped when they arrive."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fetcher := &fakeFetcher{postResp: tt.postResp, postErr: tt.postErr}
			var calls []subscriptionCall
			subs := offerSubscriptions(tt.feed, true, false)
			subs.followInsteadFn = func(_ context.Context, userID, newsletterID string) (rss.Feed, error) {
				calls = append(calls, subscriptionCall{userID, newsletterID})
				if len(fetcher.posts) != tt.wantPosts {
					t.Errorf("FollowInstead before the unsubscribe was posted")
				}
				return webFeed, nil
			}
			s := newTestServerWith(t, Services{FeedService: offerFeeds(tt.feed), SubscriptionService: subs, Fetcher: fetcher})

			rr, flash := postOffer(t, s, s.feedFollowInsteadHandler, testNewsletterID, url.Values{"return_to": {"/articles/x"}})

			if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/feeds/"+testWebFeedID {
				t.Fatalf("response = %d to %q, want 303 to the web feed", rr.Code, rr.Header().Get("Location"))
			}
			if flash != tt.wantFlash {
				t.Errorf("flash = %q, want %q", flash, tt.wantFlash)
			}
			if len(calls) != 1 || calls[0] != (subscriptionCall{"user-1", testNewsletterID}) {
				t.Errorf("FollowInstead calls = %+v, want one for user-1's newsletter", calls)
			}
			if len(fetcher.posts) != tt.wantPosts {
				t.Fatalf("posts = %+v, want %d", fetcher.posts, tt.wantPosts)
			}
			if tt.wantPosts > 0 {
				if p := fetcher.posts[0]; p.URL != tt.feed.UnsubscribeURL || p.Form.Encode() != "List-Unsubscribe=One-Click" {
					t.Errorf("post = %s %q, want %s List-Unsubscribe=One-Click", p.URL, p.Form.Encode(), tt.feed.UnsubscribeURL)
				}
			}
		})
	}

	t.Run("a newsletter matched with no feed is a 404", func(t *testing.T) {
		fetcher := &fakeFetcher{}
		s := newTestServerWith(t, Services{FeedService: offerFeeds(testNewsletter()), SubscriptionService: offerSubscriptions(testNewsletter(), true, false), Fetcher: fetcher})
		rr, _ := postOffer(t, s, s.feedFollowInsteadHandler, testNewsletterID, url.Values{})
		if rr.Code != http.StatusNotFound || len(fetcher.posts) != 0 {
			t.Errorf("response = %d with %d posts, want 404 and none", rr.Code, len(fetcher.posts))
		}
	})
}

func TestFeedKeepEmails(t *testing.T) {
	var calls []subscriptionCall
	subs := offerSubscriptions(matchedNewsletter(), true, false)
	subs.keepEmailsFn = func(_ context.Context, userID, feedID string) error {
		calls = append(calls, subscriptionCall{userID, feedID})
		return nil
	}
	s := newTestServerWith(t, Services{FeedService: offerFeeds(matchedNewsletter()), SubscriptionService: subs})

	rr, _ := postOffer(t, s, s.feedKeepEmailsHandler, testNewsletterID, url.Values{"return_to": {"/articles/" + testArticleID}})

	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/articles/"+testArticleID {
		t.Errorf("response = %d to %q, want 303 back to the article", rr.Code, rr.Header().Get("Location"))
	}
	if len(calls) != 1 || calls[0] != (subscriptionCall{"user-1", testNewsletterID}) {
		t.Errorf("KeepEmails calls = %+v, want one for user-1's newsletter", calls)
	}
}

// TestFeedOfferOtherReader checks that another reader's newsletter is a
// 404 for both POSTs: GetVisible doesn't find it, and nothing is changed or
// posted.
func TestFeedOfferOtherReader(t *testing.T) {
	fetcher := &fakeFetcher{}
	subs := &fakeSubscriptionStore{
		followInsteadFn: func(context.Context, string, string) (rss.Feed, error) {
			t.Error("FollowInstead called for another reader's newsletter")
			return rss.Feed{}, nil
		},
		keepEmailsFn: func(context.Context, string, string) error {
			t.Error("KeepEmails called for another reader's newsletter")
			return nil
		},
	}
	feeds := &fakeFeedStore{getVisibleFn: func(context.Context, string, string) (rss.Feed, error) { return rss.Feed{}, rss.ErrNoRecord }}
	s := newTestServerWith(t, Services{FeedService: feeds, SubscriptionService: subs, Fetcher: fetcher})

	for name, h := range map[string]http.HandlerFunc{"follow-instead": s.feedFollowInsteadHandler, "keep-emails": s.feedKeepEmailsHandler} {
		if rr, _ := postOffer(t, s, h, testNewsletterID, url.Values{}); rr.Code != http.StatusNotFound {
			t.Errorf("%s: response = %d, want 404", name, rr.Code)
		}
	}
	if len(fetcher.posts) != 0 {
		t.Errorf("posts = %+v, want none", fetcher.posts)
	}
}

func TestNewsletterShare(t *testing.T) {
	const share = `data-share-url="https://fieldnotes.example/p/1"`

	t.Run("article page", func(t *testing.T) {
		assertBodyContains(t, offerArticlePage(t, testNewsletter(), true, false, true), share)
		if body := offerArticlePage(t, testNewsletter(), true, false, false); strings.Contains(body, "share-button") {
			t.Errorf("an unmatched newsletter article has Share: %s", body)
		}
	})

	t.Run("feed page rows", func(t *testing.T) {
		assertBodyContains(t, offerFeedPage(t, testNewsletter(), true, true), share)
		if body := offerFeedPage(t, testNewsletter(), true, false); strings.Contains(body, "share-button") {
			t.Errorf("an unmatched newsletter row has Share: %s", body)
		}
	})

	t.Run("Home rows", func(t *testing.T) {
		article := rss.Article{ID: testArticleID, Title: "Winter birds", URL: "https://fieldnotes.example/p/1?token=me", CanonicalURL: "https://fieldnotes.example/p/1"}
		home := func(public bool) string {
			s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, ArticleService: &fakeArticleStore{
				listTimelineFn: func(context.Context, string, rss.TimelineFilter, rss.ArticleCursor, int) ([]rss.ArticleWithFeed, error) {
					return []rss.ArticleWithFeed{{Article: article, Feed: testNewsletter()}}, nil
				},
				publicCopiesFn: func(context.Context, []string) (map[string]bool, error) {
					return map[string]bool{article.CanonicalURL: public}, nil
				},
			}})
			return getHome(t, s, "/", true).Body.String()
		}
		body := home(true)
		assertBodyContains(t, body, share)
		if strings.Contains(body, "token=me") && strings.Contains(body, `data-share-url="https://fieldnotes.example/p/1?token=me"`) {
			t.Errorf("Share shares the personal link: %s", body)
		}
		if body := home(false); strings.Contains(body, "share-button") {
			t.Errorf("an unmatched newsletter row has Share: %s", body)
		}
	})
}
