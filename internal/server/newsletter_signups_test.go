package server

import (
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/grodier/rss/internal/discovery"
	"github.com/grodier/rss/internal/rss"
)

// Sign up on a site's newsletter row, and where the sign-up stands (#902).

const ledgerSignupURL = "https://ledger.example/subscribe"

func TestNewsletterSignupHandler(t *testing.T) {
	newsletter := rss.SiteNewsletter{SiteID: testSiteID, Platform: discovery.NewsletterGhost, SignupURL: ledgerSignupURL}
	newServer := func() (*Server, *fakeNewsletterStore) {
		store := &fakeNewsletterStore{}
		s := newTestServerConfig(t, Config{Port: 4000, Env: "development", NewsletterDomain: "in.localhost"}, Services{
			NewsletterService: store,
			SiteService: &fakeSiteStore{newsletterFn: func(_ context.Context, siteID string) (rss.SiteNewsletter, error) {
				if siteID != testSiteID {
					return rss.SiteNewsletter{}, rss.ErrNoRecord
				}
				return newsletter, nil
			}},
		})
		return s, store
	}
	signup := func(s *Server, siteID string, sess rss.Session, form url.Values) *http.Response {
		rr, _ := serveNewsletters(t, s, s.newsletterSignupHandler, heldRequest(http.MethodPost, "/sites/x/newsletter/signup", siteID, form), sess)
		return rr.Result()
	}

	t.Run("records the press and goes on to the stored sign-up page", func(t *testing.T) {
		s, store := newServer()
		// A URL in the form is never followed.
		res := signup(s, testSiteID, newsletterSession, url.Values{"url": {"https://evil.example/"}})
		if res.StatusCode != http.StatusSeeOther || res.Header.Get("Location") != ledgerSignupURL {
			t.Errorf("signup: %d to %q, want 303 to %q", res.StatusCode, res.Header.Get("Location"), ledgerSignupURL)
		}
		if got := res.Header.Get("Referrer-Policy"); got != "no-referrer" {
			t.Errorf("Referrer-Policy = %q, want no-referrer", got)
		}
		if !slices.Equal(store.recorded, []string{testSiteID}) {
			t.Errorf("recorded %v, want the site", store.recorded)
		}
	})

	t.Run("a site without a newsletter, or no site", func(t *testing.T) {
		s, store := newServer()
		for _, id := range []string{"c0000000-0000-4000-8000-0000000000ff", "not-a-uuid"} {
			if res := signup(s, id, newsletterSession, url.Values{}); res.StatusCode != http.StatusNotFound {
				t.Errorf("signup to %s: %d, want 404", id, res.StatusCode)
			}
		}
		if len(store.recorded) != 0 {
			t.Errorf("recorded %v, want nothing", store.recorded)
		}
	})

	t.Run("a reader without newsletters", func(t *testing.T) {
		s, store := newServer()
		without := newsletterSession
		without.User.Features = 0
		if res := signup(s, testSiteID, without, url.Values{}); res.StatusCode != http.StatusNotFound {
			t.Errorf("signup without the feature: %d, want 404", res.StatusCode)
		}
		if len(store.recorded) != 0 {
			t.Errorf("recorded %v, want nothing", store.recorded)
		}
	})
}

// ledgerConfirmation is a confirmation for the newsletter signed up to at
// ledgerSignupURL.
func ledgerConfirmation(opened bool) rss.HeldEmail {
	h := rss.HeldEmail{ID: "d0000000-0000-4000-8000-000000000101", UserID: newsletterSession.User.ID, Kind: rss.HeldConfirmation,
		Sender: "hello@ledger.example", FromName: "The Ledger", FromAddress: "hello@ledger.example",
		ActionURL: "https://ledger.example/confirm?t=1", ReceivedAt: time.Now().Add(-5 * time.Minute)}
	if opened {
		h.OpenedAt = time.Now().Add(-time.Minute)
	}
	return h
}

func TestSiteNewsletterStates(t *testing.T) {
	feeds := []rss.Feed{{ID: testFeedID, Title: "Example", Url: "https://example.com/feed"}}
	newsletter := rss.SiteNewsletter{SiteID: testSiteID, Platform: discovery.NewsletterGhost, SignupURL: ledgerSignupURL}
	signedUp := []rss.NewsletterSignup{{SiteID: testSiteID, SignupURL: ledgerSignupURL, SignedUpAt: time.Now().Add(-10 * time.Minute)}}
	signupForm := `<form action="/sites/` + testSiteID + `/newsletter/signup" method="post" target="_blank" rel="noopener noreferrer">`
	copyAddress := `value="sam.k7x2m9@in.localhost"`
	confirmForm := `/confirm" method="post" target="_blank" rel="noopener noreferrer">`
	const waiting = "Waiting for its email: Confirm shows up here when it arrives."

	page := func(t *testing.T, signups []rss.NewsletterSignup, held []rss.HeldEmail, feedIDs map[string]string) string {
		t.Helper()
		s := siteNewsletterServer(t, feeds, newsletter, "sam.k7x2m9")
		store := s.services.NewsletterService.(*fakeNewsletterStore)
		store.signups, store.signupFeeds = signups, feedIDs
		store.held = map[string]rss.HeldEmail{}
		for _, h := range held {
			store.held[h.ID] = h
		}
		return siteBodyFor(t, s, newsletterSession)
	}
	refute := func(t *testing.T, body string, unwanted ...string) {
		t.Helper()
		for _, u := range unwanted {
			if strings.Contains(body, u) {
				t.Errorf("body contains %q", u)
			}
		}
	}

	t.Run("1: before Sign up", func(t *testing.T) {
		body := page(t, nil, nil, nil)
		assertBodyContains(t, body, "Sends the same posts as the feed, though paid posts may arrive in full only by email.</p>", copyAddress, signupForm)
		refute(t, body, waiting, confirmForm)
	})

	t.Run("2: waiting for its email", func(t *testing.T) {
		body := page(t, signedUp, nil, nil)
		assertBodyContains(t, body, "Sends the same posts as the feed, though paid posts may arrive in full only by email. "+waiting+"</p>",
			copyAddress, signupForm)
		refute(t, body, confirmForm)
	})

	t.Run("3: an expected confirmation", func(t *testing.T) {
		h := ledgerConfirmation(false)
		body := page(t, signedUp, []rss.HeldEmail{h}, nil)
		assertBodyContains(t, body,
			"You opened its sign-up page", "Confirm on <strong>ledger.example</strong>, and it arrives as a feed.",
			`<form action="/settings/newsletters/held/`+h.ID+`/confirm" method="post" target="_blank" rel="noopener noreferrer">`,
			`<button class="btn-sm btn-primary" type="submit"><span aria-hidden="true">Confirm ↗</span>`,
			`<form action="/settings/newsletters/held/`+h.ID+`/done" method="post">`,
			`<input type="hidden" name="return_to" value="/sites/`+testSiteID+`" />`)
		refute(t, body, waiting, signupForm, copyAddress)
	})

	t.Run("3: an unexpected confirmation", func(t *testing.T) {
		body := page(t, nil, []rss.HeldEmail{ledgerConfirmation(false)}, nil)
		assertBodyContains(t, body, "If you signed up, confirm on <strong>ledger.example</strong>.",
			`<button class="btn-sm btn-primary" type="submit"><span aria-hidden="true">Confirm ↗</span>`)
		refute(t, body, "You opened its sign-up page", signupForm)
	})

	// Expected wherever it's shown: a press of Sign up on another site
	// whose sign-up page it matches makes it expected here too, as on Home.
	t.Run("3: expected by another site's sign-up", func(t *testing.T) {
		other := []rss.NewsletterSignup{{SiteID: "5a000000-0000-4000-8000-0000000000ff", SignupURL: "https://news.ledger.example/join", SignedUpAt: time.Now().Add(-time.Hour)}}
		body := page(t, other, []rss.HeldEmail{ledgerConfirmation(false)}, nil)
		assertBodyContains(t, body, "You opened its sign-up page")
		refute(t, body, "If you signed up")
	})

	t.Run("4: Confirm pressed", func(t *testing.T) {
		body := page(t, signedUp, []rss.HeldEmail{ledgerConfirmation(true)}, nil)
		assertBodyContains(t, body, "Finish confirming on <strong>ledger.example</strong>, and its issues arrive in Home.</p>",
			copyAddress, signupForm)
		refute(t, body, confirmForm, waiting)
	})

	t.Run("5: its first issue has arrived", func(t *testing.T) {
		body := page(t, signedUp, nil, map[string]string{testSiteID: testFeedID})
		assertBodyContains(t, body, "You get it by email. Its issues arrive in Home.",
			`<a class="btn btn-sm" href="/feeds/`+testFeedID+`">Go to its feed</a>`)
		refute(t, body, signupForm, confirmForm, waiting)
	})

	t.Run("a confirmation for another site doesn't show", func(t *testing.T) {
		other := ledgerConfirmation(false)
		other.FromAddress, other.ActionURL = "hello@elsewhere.example", "https://elsewhere.example/confirm"
		body := page(t, signedUp, []rss.HeldEmail{other}, nil)
		assertBodyContains(t, body, waiting, signupForm)
		refute(t, body, confirmForm, "elsewhere.example")
	})
}

func TestWaitingExpected(t *testing.T) {
	// waitingStore's Letter 1 confirms on letter1.example; the reader
	// pressed Sign up on its site's row.
	expected := func() *fakeNewsletterStore {
		store := waitingStore(1)
		store.signups = []rss.NewsletterSignup{{SiteID: testSiteID, SignupURL: "https://letter1.example/signup", SignedUpAt: time.Now().Add(-time.Hour)}}
		return store
	}
	id := "d0000000-0000-4000-8000-000000000001"
	primary := `<button class="btn-sm btn-primary" type="submit"><span aria-hidden="true">Confirm ↗</span>`
	plain := `<button class="btn-sm" type="submit"><span aria-hidden="true">Confirm ↗</span>`

	t.Run("Home", func(t *testing.T) {
		s := waitingServer(t, expected())
		body := getPage(t, s, s.homeHandler, "/", confirmedReader, "")
		assertBodyContains(t, body, `You opened <a href="/settings/newsletters/held/`+id+`">Letter 1</a>'s sign-up page`,
			"Confirm on <strong>letter1.example</strong>.", primary)
		if strings.Contains(body, "If you signed up") {
			t.Error("an expected confirmation reads as unexpected")
		}

		s = waitingServer(t, waitingStore(1))
		body = getPage(t, s, s.homeHandler, "/", confirmedReader, "")
		assertBodyContains(t, body, "sent a confirmation", "If you signed up, confirm on", plain)
		if strings.Contains(body, primary) {
			t.Error("an unexpected confirmation's Confirm is primary")
		}
	})

	t.Run("My feeds", func(t *testing.T) {
		s := waitingServer(t, expected())
		body := getPage(t, s, s.feedsHandler, "/feeds?kind=newsletters", newsletterSession, "")
		assertBodyContains(t, body, "You opened its sign-up page",
			`Confirm on <strong class="waiting-host">letter1.example</strong>.`, primary)

		s = waitingServer(t, waitingStore(1))
		body = getPage(t, s, s.feedsHandler, "/feeds?kind=newsletters", newsletterSession, "")
		assertBodyContains(t, body, "Arrived", "If you signed up, confirm on", plain)
	})

	t.Run("a sign-up for another newsletter", func(t *testing.T) {
		store := waitingStore(1)
		store.signups = []rss.NewsletterSignup{{SiteID: testSiteID, SignupURL: "https://elsewhere.example/signup", SignedUpAt: time.Now()}}
		s := waitingServer(t, store)
		body := getPage(t, s, s.feedsHandler, "/feeds?kind=newsletters", newsletterSession, "")
		assertBodyContains(t, body, "If you signed up, confirm on", plain)
	})
}
