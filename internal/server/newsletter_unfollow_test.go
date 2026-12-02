package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/grodier/rss/internal/fetch"
	"github.com/grodier/rss/internal/rss"
)

// unfollowNewsletter is a newsletter feed whose sender allows one-click
// unsubscribe.
var unfollowNewsletter = rss.Feed{
	Title:               "Field Notes",
	Url:                 "newsletter:notes@fieldnotes.example",
	Kind:                rss.FeedKindNewsletter,
	OwnerID:             "user-1",
	SenderAddress:       "notes@fieldnotes.example",
	UnsubscribeURL:      "https://fieldnotes.example/unsub?t=abc",
	UnsubscribeOneClick: true,
}

// newsletterUnfollowServer serves feed, which user-1 follows with sub's
// name and tags, recording Unsubscribe calls and the posts made to fetcher.
func newsletterUnfollowServer(t *testing.T, feed rss.Feed, sub rss.Subscription, fetcher *fakeFetcher, calls *[]subscriptionCall) *Server {
	t.Helper()
	feed.ID = testFeedID
	sub.Feed = feed
	s := subscriptionServer(t, feed, nil, &fakeSubscriptionStore{
		getFn: func(ctx context.Context, userID, feedID string) (rss.Subscription, error) {
			return sub, nil
		},
		unsubscribeFn: func(ctx context.Context, userID, feedID string) error {
			*calls = append(*calls, subscriptionCall{userID, feedID})
			return nil
		},
	})
	s.services.Fetcher = fetcher
	return s
}

// getUnfollow serves testFeedID's unfollow confirmation to user-1.
func getUnfollow(t *testing.T, s *Server, query string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/feeds/x/unfollow"+query, nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", testFeedID)
	ctx := context.WithValue(req.Context(), chi.RouteCtxKey, rctx)
	req = req.WithContext(context.WithValue(ctx, authenticatedUserIDContextKey, "user-1"))
	rr := httptest.NewRecorder()
	s.feedUnfollowHandler(rr, req)
	return rr
}

func TestNewsletterUnsubscribe(t *testing.T) {
	ok := &fetch.Response{StatusCode: http.StatusOK}
	linkOnly := unfollowNewsletter
	linkOnly.UnsubscribeOneClick = false
	forwarded := unfollowNewsletter
	forwarded.Forwarded = true
	confirmed := func(unsubscribe bool) url.Values {
		v := url.Values{"return_to": {"/feeds"}, "confirm": {"true"}}
		if unsubscribe {
			v.Set("unsubscribe", "true")
		}
		return v
	}
	const failed = "Unfollowed Field Notes. We couldn't reach Field Notes to unsubscribe, so its emails will be dropped instead."

	tests := []struct {
		name      string
		feed      rss.Feed
		form      url.Values
		postResp  *fetch.Response
		postErr   error
		wantPosts int
		wantFlash string
	}{
		{"one-click ticked posts, then unfollows", unfollowNewsletter, confirmed(true), ok, nil, 1, "Unfollowed Field Notes and unsubscribed from it."},
		{"unticked unfollows without posting", unfollowNewsletter, confirmed(false), ok, nil, 0, "Unfollowed Field Notes."},
		{"a failed post still unfollows", unfollowNewsletter, confirmed(true), nil, errors.New("dial tcp: i/o timeout"), 1, failed},
		{"an error status is a failure", unfollowNewsletter, confirmed(true), &fetch.Response{StatusCode: http.StatusInternalServerError}, nil, 1, failed},
		{"a redirect is a failure", unfollowNewsletter, confirmed(true), &fetch.Response{StatusCode: http.StatusFound}, nil, 1, failed},
		{"link-only never posts", linkOnly, confirmed(true), ok, nil, 0, "Unfollowed Field Notes."},
		{"forwarded never posts", forwarded, confirmed(true), ok, nil, 0, "Unfollowed Field Notes."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []subscriptionCall
			fetcher := &fakeFetcher{postResp: tt.postResp, postErr: tt.postErr}
			s := newsletterUnfollowServer(t, tt.feed, rss.Subscription{}, fetcher, &calls)

			rr, flash := postUnsubscribe(t, s, testFeedID, tt.form, "")

			if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/feeds" {
				t.Fatalf("response = %d to %q, want 303 to /feeds", rr.Code, rr.Header().Get("Location"))
			}
			if flash != tt.wantFlash {
				t.Errorf("flash = %q, want %q", flash, tt.wantFlash)
			}
			if len(calls) != 1 {
				t.Errorf("Unsubscribe calls = %+v, want 1", calls)
			}
			if len(fetcher.posts) != tt.wantPosts {
				t.Fatalf("posts = %+v, want %d", fetcher.posts, tt.wantPosts)
			}
			if tt.wantPosts > 0 {
				p := fetcher.posts[0]
				if p.URL != tt.feed.UnsubscribeURL || p.Form.Encode() != "List-Unsubscribe=One-Click" {
					t.Errorf("post = %s %q, want %s List-Unsubscribe=One-Click", p.URL, p.Form.Encode(), tt.feed.UnsubscribeURL)
				}
			}
		})
	}

	t.Run("without a name or tags it goes to the confirmation", func(t *testing.T) {
		var calls []subscriptionCall
		fetcher := &fakeFetcher{}
		s := newsletterUnfollowServer(t, unfollowNewsletter, rss.Subscription{}, fetcher, &calls)

		rr, _ := postUnsubscribe(t, s, testFeedID, url.Values{"return_to": {"/feeds"}}, "same-origin")

		want := "/feeds/" + testFeedID + "/unfollow?return_to=%2Ffeeds"
		if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != want {
			t.Errorf("response = %d to %q, want 303 to %q", rr.Code, rr.Header().Get("Location"), want)
		}
		if len(calls) != 0 || len(fetcher.posts) != 0 {
			t.Errorf("Unsubscribe calls = %+v, posts = %+v, want none", calls, fetcher.posts)
		}
	})
}

func TestNewsletterUnfollowPage(t *testing.T) {
	linkOnly := unfollowNewsletter
	linkOnly.UnsubscribeOneClick = false
	forwarded := unfollowNewsletter
	forwarded.Forwarded = true
	none := unfollowNewsletter
	none.UnsubscribeURL, none.UnsubscribeOneClick = "", false

	const checkbox = `<input type="checkbox" name="unsubscribe" value="true" aria-describedby="unsubscribe-hint" checked>`
	const forwardedLine = "This newsletter is forwarded from your inbox, so unfollowing only stops it here. To stop it altogether, unsubscribe from your inbox."
	tests := []struct {
		name    string
		feed    rss.Feed
		want    []string
		notWant []string
	}{
		{
			name: "one-click offers Also unsubscribe, ticked",
			feed: unfollowNewsletter,
			want: []string{
				"<h1>Unfollow Field Notes?</h1>",
				`Newsletter from <span class="sender-address">notes@fieldnotes.example</span>`,
				checkbox,
				`data-busy-label="Unfollowing…"><span data-busy-text>Unfollow</span>`,
				"Also unsubscribe from Field Notes",
				"We'll ask Field Notes to stop sending to your Paper Round address, and drop anything that still arrives.",
			},
			notWant: []string{"fieldnotes.example/unsub"},
		},
		{
			name: "link-only links to it, without a checkbox",
			feed: linkOnly,
			want: []string{
				"Field Notes can't be unsubscribed from here, so its emails will be dropped when they arrive.",
				`href="https://fieldnotes.example/unsub?t=abc" target="_blank" rel="noopener noreferrer">Unsubscribe on fieldnotes.example ↗</a>`,
			},
			notWant: []string{`name="unsubscribe"`},
		},
		{
			name:    "forwarded offers nothing, even with an unsubscribe URL",
			feed:    forwarded,
			want:    []string{forwardedLine},
			notWant: []string{`name="unsubscribe"`, "fieldnotes.example/unsub"},
		},
		{
			name:    "no unsubscribe says it's muted",
			feed:    none,
			want:    []string{"Field Notes doesn't offer a way to unsubscribe from here, so its emails will be dropped when they arrive."},
			notWant: []string{`name="unsubscribe"`, "Unsubscribe on"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var calls []subscriptionCall
			s := newsletterUnfollowServer(t, tt.feed, rss.Subscription{}, &fakeFetcher{}, &calls)
			rr := getUnfollow(t, s, "?return_to=/feeds")
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rr.Code)
			}
			body := rr.Body.String()
			assertBodyContains(t, body, tt.want...)
			for _, w := range tt.notWant {
				if strings.Contains(body, w) {
					t.Errorf("body contains %q", w)
				}
			}
		})
	}

	t.Run("a web feed's confirmation is unchanged", func(t *testing.T) {
		var calls []subscriptionCall
		web := rss.Feed{Title: "NBC Sports", Url: "https://example.com/feed.xml", UnsubscribeURL: "https://example.com/unsub", UnsubscribeOneClick: true}
		s := newsletterUnfollowServer(t, web, rss.Subscription{Title: "Pro Football Talk"}, &fakeFetcher{}, &calls)
		rr := getUnfollow(t, s, "")
		body := rr.Body.String()
		assertBodyContains(t, body, "Your name for it will be removed.")
		for _, w := range []string{`name="unsubscribe"`, "Newsletter from", "unsubscribe from"} {
			if strings.Contains(body, w) {
				t.Errorf("body contains %q", w)
			}
		}
	})
}

// TestNewsletterSubscriptionEditUnfollow checks Edit subscription's Unfollow
// for a newsletter leads to its confirmation, which offers the unsubscribe,
// instead of posting confirm=true.
func TestNewsletterSubscriptionEditUnfollow(t *testing.T) {
	var renames []renameCall
	feed := unfollowNewsletter
	feed.SiteID = testSiteID
	s := editSubscriptionServer(t, rss.Subscription{Feed: feed}, &renames)
	rr, _ := serveSubscriptionEdit(t, s, s.subscriptionEditHandler, testFeedID, "", nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	assertBodyContains(t, body, `href="/feeds/`+testFeedID+`/unfollow?return_to=%2Ffeeds" aria-label="Unfollow Field Notes">Unfollow</a>`)
	if strings.Contains(body, `name="confirm"`) {
		t.Error("a newsletter's Edit subscription posts confirm=true, skipping the unsubscribe")
	}
}

// TestWithoutURL checks a failed unsubscribe's log leaves out the URL,
// which identifies the reader, that net/http's errors quote.
func TestWithoutURL(t *testing.T) {
	inner := errors.New("dial tcp: i/o timeout")
	err := &url.Error{Op: "Post", URL: "https://fieldnotes.example/unsub?t=secret", Err: inner}
	if got := withoutURL(fmt.Errorf("wrapped: %w", err)); got != inner {
		t.Errorf("withoutURL = %v, want %v", got, inner)
	}
	if got := withoutURL(inner); got != inner {
		t.Errorf("withoutURL(no URL) = %v, want it unchanged", got)
	}
	if withoutURL(nil) != nil {
		t.Error("withoutURL(nil) != nil")
	}
}
