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
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/grodier/rss/internal/rss"
)

// The notice of what waits for the reader, its ✕, and the confirmations
// in My feeds and Settings (#847).

const waitingTimelineID = "11111111-1111-4111-8111-111111111112"

// confirmedReader is newsletterSession with its email address confirmed,
// so the notice holds only what's under test.
var confirmedReader = func() rss.Session {
	s := newsletterSession
	s.User.EmailConfirmedAt = time.Now()
	return s
}()

// waitingStore holds n waiting confirmations for newsletterSession's
// reader, newest first, named "Letter 1" to "Letter n".
func waitingStore(n int) *fakeNewsletterStore {
	store := &fakeNewsletterStore{held: map[string]rss.HeldEmail{}}
	now := time.Now()
	for i := 1; i <= n; i++ {
		id := fmt.Sprintf("d0000000-0000-4000-8000-%012d", i)
		store.held[id] = rss.HeldEmail{ID: id, UserID: newsletterSession.User.ID, Kind: rss.HeldConfirmation,
			Sender: fmt.Sprintf("letter%d@example.com", i), FromName: fmt.Sprintf("Letter %d", i), FromAddress: fmt.Sprintf("letter%d@example.com", i),
			ActionURL: fmt.Sprintf("https://www.letter%d.example/confirm", i), ReceivedAt: now.Add(-time.Duration(i) * time.Minute)}
	}
	return store
}

// waitingServer is a server with store and empty timelines, and a custom
// timeline tab.
func waitingServer(t *testing.T, store *fakeNewsletterStore) *Server {
	t.Helper()
	timelines := &fakeTimelineStore{
		listFn: func(context.Context, string) ([]rss.Timeline, error) {
			return []rss.Timeline{{}, {ID: waitingTimelineID, Name: "Starred"}}, nil
		},
		getFn: func(ctx context.Context, userID, id string) (rss.Timeline, error) {
			return rss.Timeline{ID: waitingTimelineID, Name: "Starred"}, nil
		},
	}
	return newTestServerConfig(t, Config{Port: 4000, Env: "development", NewsletterDomain: "in.localhost"}, Services{
		NewsletterService: store, ArticleService: &fakeArticleStore{}, ReadService: &fakeReadStore{},
		SaveService: &fakeSaveStore{}, TimelineService: timelines,
		SubscriptionService: &fakeSubscriptionStore{listByUserFn: func(context.Context, string) ([]rss.Subscription, error) { return nil, nil }},
	})
}

// getPage serves h at target as sess, with flash in the session first if
// it isn't "", and returns the page.
func getPage(t *testing.T, s *Server, h http.HandlerFunc, target string, sess rss.Session, flash string) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", waitingTimelineID)
	req = req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if flash != "" {
			s.sessionManager.Put(r.Context(), "flash", flash)
		}
		h(w, r)
	})).ServeHTTP(rr, withSession(req, sess))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d", target, rr.Code)
	}
	return rr.Body.String()
}

func TestWaitingNoticeOnHome(t *testing.T) {
	const label = `<h2 class="notice-label" id="notice-label">Waiting for you</h2>`
	home := func(t *testing.T, s *Server, sess rss.Session) string {
		return getPage(t, s, s.homeHandler, "/", sess, "")
	}

	t.Run("one confirmation: its sentence, Confirm and ✕", func(t *testing.T) {
		s := waitingServer(t, waitingStore(1))
		body := home(t, s, confirmedReader)
		id := "d0000000-0000-4000-8000-000000000001"
		assertBodyContains(t, body, label,
			`<a href="/settings/newsletters/held/`+id+`">Letter 1</a> sent a confirmation`,
			"If you signed up, confirm on <strong>letter1.example</strong>.",
			`<form action="/settings/newsletters/held/`+id+`/confirm" method="post" target="_blank" rel="noopener noreferrer">`,
			`<span aria-hidden="true">Confirm ↗</span><span class="visually-hidden">Confirm Letter 1 on letter1.example, in a new tab</span>`,
			`<form class="notice-close" action="/settings/newsletters/notice/hide" method="post">`,
			`<input type="hidden" name="shown_until" value="`,
			`<input type="hidden" name="return_to" value="/" />`)
		// No Dismiss beside ✕, so ✕ can't be read as one.
		if strings.Contains(body, "/done") {
			t.Error("the notice offers Dismiss")
		}
	})

	t.Run("two: both names; several: two and others, never a count", func(t *testing.T) {
		body := home(t, waitingServer(t, waitingStore(2)), confirmedReader)
		assertBodyContains(t, body, "<strong>Letter 1</strong> and <strong>Letter 2</strong> are waiting for you to confirm.",
			`<a class="btn btn-sm" href="/feeds?kind=newsletters">Confirm in My feeds</a>`)
		body = home(t, waitingServer(t, waitingStore(5)), confirmedReader)
		assertBodyContains(t, body, "<strong>Letter 1</strong>, <strong>Letter 2</strong> and others are waiting for you to confirm.")
		if strings.Contains(body, "Letter 3") || strings.Contains(body, "3 more") {
			t.Error("the notice lists or counts the others")
		}
	})

	t.Run("on every tab", func(t *testing.T) {
		s := waitingServer(t, waitingStore(1))
		body := getPage(t, s, s.timelineHandler, "/timelines/"+waitingTimelineID, confirmedReader, "")
		assertBodyContains(t, body, label, "Letter 1</a> sent a confirmation",
			`<input type="hidden" name="return_to" value="/timelines/`+waitingTimelineID+`" />`)
	})

	t.Run("opened and hidden confirmations leave it", func(t *testing.T) {
		store := waitingStore(3)
		for id, h := range store.held {
			switch h.FromName {
			case "Letter 1":
				h.OpenedAt = time.Now()
			case "Letter 2":
				h.NoticeHiddenAt = time.Now()
			}
			store.held[id] = h
		}
		body := home(t, waitingServer(t, store), confirmedReader)
		assertBodyContains(t, body, "Letter 3</a> sent a confirmation")
		for id := range store.held {
			store.held[id] = rss.HeldEmail{ID: id, UserID: newsletterSession.User.ID, Kind: rss.HeldConfirmation, OpenedAt: time.Now()}
		}
		if body := home(t, waitingServer(t, store), confirmedReader); strings.Contains(body, "notice-label") {
			t.Error("a notice with nothing waiting")
		}
	})

	t.Run("not on a script's fetch or an older page", func(t *testing.T) {
		s := waitingServer(t, waitingStore(1))
		fetch := func(target string) string {
			req := httptest.NewRequest(http.MethodGet, target, nil)
			req.Header.Set("Sec-Fetch-Mode", "cors")
			rr := httptest.NewRecorder()
			s.sessionManager.LoadAndSave(http.HandlerFunc(s.homeHandler)).ServeHTTP(rr, withSession(req, confirmedReader))
			return rr.Body.String()
		}
		cur := url.QueryEscape(encodeCursor(rss.ArticleCursor{At: time.Now(), ID: "123e4567-e89b-12d3-a456-426614174000"}))
		if strings.Contains(fetch("/"), "notice-label") {
			t.Error("Home's poll renders the notice")
		}
		if strings.Contains(getPage(t, s, s.homeHandler, "/?before="+cur, confirmedReader, ""), "notice-label") {
			t.Error("an older page shows the notice")
		}
	})

	t.Run("a flash wins the spot", func(t *testing.T) {
		s := waitingServer(t, waitingStore(1))
		body := getPage(t, s, s.homeHandler, "/", confirmedReader, "Following Example.")
		if strings.Contains(body, "notice-label") || !strings.Contains(body, "Following Example.") {
			t.Error("the notice shows beside a flash, or the flash is missing")
		}
	})

	t.Run("with the confirm-email request, both in one frame", func(t *testing.T) {
		unconfirmed := newsletterSession
		unconfirmed.User.EmailConfirmedAt = time.Time{}
		body := home(t, waitingServer(t, waitingStore(1)), unconfirmed)
		email := strings.Index(body, "Confirm your email address")
		letter := strings.Index(body, "Letter 1</a> sent a confirmation")
		if email < 0 || letter < email || strings.Count(body, `class="notice-label"`) != 1 {
			t.Errorf("want one frame, the email request then the newsletter's: %s", body)
		}
	})

	t.Run("without the feature, nothing is asked", func(t *testing.T) {
		store := waitingStore(1)
		store.waitingErr = errors.New("asked without the feature")
		without := confirmedReader
		without.User.Features = 0
		if body := home(t, waitingServer(t, store), without); strings.Contains(body, "notice-label") || strings.Contains(body, "Letter 1") {
			t.Error("a reader without newsletters gets the notice")
		}
	})

	t.Run("a store error leaves the notice out", func(t *testing.T) {
		store := waitingStore(1)
		store.waitingErr = errors.New("db down")
		if body := home(t, waitingServer(t, store), confirmedReader); strings.Contains(body, "notice-label") {
			t.Error("a notice despite the error")
		}
	})
}

func TestHideConfirmationNotice(t *testing.T) {
	store := waitingStore(1)
	s := newsletterServer(t, store)
	shown := time.Date(2026, 12, 1, 9, 30, 0, 123456789, time.UTC)
	hide := func(returnTo string) (*httptest.ResponseRecorder, string) {
		return serveNewsletters(t, s, s.hideConfirmationNoticeHandler, postFormRequest("/settings/newsletters/notice/hide",
			url.Values{"shown_until": {shown.Format(time.RFC3339Nano)}, "return_to": {returnTo}}), newsletterSession)
	}
	rr, flash := hide("/timelines/" + waitingTimelineID)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/timelines/"+waitingTimelineID {
		t.Errorf("hide: %d to %q, want 303 back to the tab", rr.Code, rr.Header().Get("Location"))
	}
	if want := "Hidden from Home. They still wait in My feeds."; flash != want {
		t.Errorf("flash = %q, want %q", flash, want)
	}
	if len(store.hid) != 1 || store.hid[0] != newsletterSession.User.ID || !store.hidUpTo.Equal(shown) {
		t.Errorf("hid = %v up to %v, want the reader's up to %v", store.hid, store.hidUpTo, shown)
	}
	// Without a valid time it hides nothing.
	rr, _ = serveNewsletters(t, s, s.hideConfirmationNoticeHandler, postFormRequest("/settings/newsletters/notice/hide", url.Values{"shown_until": {"yesterday"}}), newsletterSession)
	if rr.Code != http.StatusBadRequest || len(store.hid) != 1 {
		t.Errorf("an invalid shown_until: %d, hid %v; want 400 and nothing hidden", rr.Code, store.hid)
	}
	if rr, _ := hide("https://evil.example/"); rr.Header().Get("Location") != "/" {
		t.Errorf("unsafe return_to: to %q, want /", rr.Header().Get("Location"))
	}
}

func TestWaitingInMyFeeds(t *testing.T) {
	const head = `<h2 id="waiting-title">Waiting for you</h2>`
	feeds := func(t *testing.T, store *fakeNewsletterStore, target string) string {
		s := waitingServer(t, store)
		return getPage(t, s, s.feedsHandler, target, newsletterSession, "")
	}

	t.Run("on All and Newsletters, not on another kind", func(t *testing.T) {
		store := waitingStore(1)
		id := "d0000000-0000-4000-8000-000000000001"
		for _, target := range []string{"/feeds", "/feeds?kind=newsletters"} {
			body := feeds(t, store, target)
			assertBodyContains(t, body, head,
				`<a class="feed-row-title" href="/settings/newsletters/held/`+id+`">Letter 1 <span class="newsletter-mark">`,
				`If you signed up, confirm on <strong class="waiting-host">letter1.example</strong>.`,
				`/settings/newsletters/held/`+id+`/confirm`,
				`<form action="/settings/newsletters/held/`+id+`/done" method="post">`,
				`<input type="hidden" name="return_to" value="`+target+`" />`,
				"Dismiss Letter 1's confirmation")
		}
		if body := feeds(t, store, "/feeds?kind=websites"); strings.Contains(body, head) {
			t.Error("Websites lists waiting confirmations")
		}
	})

	t.Run("the first three, then the rest behind a disclosure", func(t *testing.T) {
		body := feeds(t, waitingStore(5), "/feeds?kind=newsletters")
		more := strings.Index(body, "<summary>Show 2 more</summary>")
		if more < 0 || strings.Index(body, "Letter 3 <span") > more || strings.Index(body, "Letter 4 <span") < more {
			t.Errorf("want Letters 1–3 shown, then Show 2 more with 4 and 5: %s", body)
		}
	})

	t.Run("an opened one says so and offers it again", func(t *testing.T) {
		store := waitingStore(1)
		for id, h := range store.held {
			h.OpenedAt = time.Now()
			store.held[id] = h
		}
		assertBodyContains(t, feeds(t, store, "/feeds?kind=newsletters"),
			`Finish confirming on <strong class="waiting-host">letter1.example</strong>, and its issues arrive in Home.`,
			`<span aria-hidden="true">Open it again ↗</span>`)
	})

	t.Run("a store error leaves the section out", func(t *testing.T) {
		store := waitingStore(1)
		store.waitingErr = errors.New("db down")
		if body := feeds(t, store, "/feeds?kind=newsletters"); strings.Contains(body, head) {
			t.Error("the section shows despite the error")
		}
	})
}

func TestWaitingInSettings(t *testing.T) {
	settings := func(t *testing.T, store *fakeNewsletterStore) string {
		store.currentFn = addressOf("sam.k7x2m9")
		s := newsletterServer(t, store)
		return getPage(t, s, s.settingsHandler, "/settings", newsletterSession, "")
	}
	// The address stays; what waits goes under it.
	assertBodyContains(t, settings(t, waitingStore(1)), "sam.k7x2m9@in.localhost",
		`<span class="hint settings-waiting">Letter 1 is waiting for you to confirm</span>`)
	assertBodyContains(t, settings(t, waitingStore(3)), `<span class="hint settings-waiting">Letter 1 and others are waiting for you to confirm</span>`)

	forwarding := &fakeNewsletterStore{held: map[string]rss.HeldEmail{"f": {ID: "f", UserID: newsletterSession.User.ID, Kind: rss.HeldForwarding, FromName: "Gmail Team"}}}
	assertBodyContains(t, settings(t, forwarding), "Gmail is waiting for you to allow forwarding")

	// Opened ones and other mail don't wait on the reader.
	store := waitingStore(1)
	for id, h := range store.held {
		h.OpenedAt = time.Now()
		store.held[id] = h
	}
	store.held["o"] = rss.HeldEmail{ID: "o", UserID: newsletterSession.User.ID, Kind: rss.HeldOther, FromName: "Jordan"}
	if body := settings(t, store); strings.Contains(body, "settings-waiting") {
		t.Error("Settings names an opened confirmation or other mail")
	}
}
