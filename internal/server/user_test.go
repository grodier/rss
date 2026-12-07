package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/token"
)

// testInviteToken is the token of the open invite newTestInviteStore has.
const testInviteToken = "test-invite-token-0123"

// newTestInviteStore returns a fake invite store with one usable open
// invite, testInviteToken.
func newTestInviteStore() *fakeInviteStore {
	return &fakeInviteStore{invites: map[string]rss.Invite{
		string(token.Hash(testInviteToken)): {ID: "invite-1", ExpiresAt: time.Now().Add(14 * 24 * time.Hour)},
	}}
}

// newSignupTestServer is newTestServerWith with the invites of
// newTestInviteStore when svc has none. Signup sends a confirmation email,
// so a nil TokenService or EmailQueue gets a fake.
func newSignupTestServer(t *testing.T, svc Services) *Server {
	t.Helper()
	if svc.InviteService == nil {
		svc.InviteService = newTestInviteStore()
	}
	if svc.TokenService == nil {
		svc.TokenService = &fakeTokenStore{}
	}
	if svc.EmailQueue == nil {
		svc.EmailQueue = &fakeEmailQueue{}
	}
	return newTestServerConfig(t, Config{Port: 4000, Env: "development"}, svc)
}

// getSignup sends GET target to s's router.
func getSignup(t *testing.T, s *Server, target string) *httptest.ResponseRecorder {
	t.Helper()
	rr := httptest.NewRecorder()
	s.router().ServeHTTP(rr, httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, nil))
	return rr
}

func TestSignupNoInvite(t *testing.T) {
	s := newSignupTestServer(t, Services{})
	rr := getSignup(t, s, "/signup")

	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}
	body := rr.Body.String()
	assertBodyContains(t, body, "Paper Round is invite-only for now", `<a class="btn" href="/">Join the waitlist</a>`)
	if strings.Contains(body, "<form") {
		t.Error("body has a form")
	}

	t.Run("POST", func(t *testing.T) {
		s := newSignupTestServer(t, Services{UserService: &fakeUserStore{
			createFromInviteFn: func(context.Context, []byte, string, string, string) (string, string, error) {
				t.Error("CreateFromInvite must not be called")
				return "", "", nil
			},
		}})
		form := url.Values{"name": {"Test User"}, "email": {"user@example.com"}, "password": {"correct-horse-battery"}}
		rr := postForm(t, s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)).ServeHTTP, "/signup", "192.0.2.1:1234", form)
		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
		}
		assertBodyContains(t, rr.Body.String(), "Paper Round is invite-only for now")
	})
}

func TestSignupInviteStates(t *testing.T) {
	now := time.Now()
	future := now.Add(time.Hour)
	tests := []struct {
		name   string
		invite *rss.Invite // nil: no invite has the token
		want   []string
	}{
		{"expired", &rss.Invite{ExpiresAt: now.Add(-time.Minute)},
			[]string{"This invite has expired", "Ask whoever invited you for a new one."}},
		{"used", &rss.Invite{ExpiresAt: future, RedeemedAt: now},
			[]string{"This invite has already been used", `<a class="btn" href="/login">Log in</a>`}},
		{"used and since expired", &rss.Invite{ExpiresAt: now.Add(-time.Minute), RedeemedAt: now.Add(-time.Hour)},
			[]string{"This invite has already been used"}},
		{"revoked", &rss.Invite{ExpiresAt: future, RevokedAt: now},
			[]string{"This invite is no longer valid"}},
		{"unknown", nil, []string{"This invite is no longer valid"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			invites := &fakeInviteStore{invites: map[string]rss.Invite{}}
			if tt.invite != nil {
				invites.invites[string(token.Hash(testInviteToken))] = *tt.invite
			}
			s := newSignupTestServer(t, Services{InviteService: invites, UserService: &fakeUserStore{
				createFromInviteFn: func(context.Context, []byte, string, string, string) (string, string, error) {
					t.Error("CreateFromInvite must not be called")
					return "", "", nil
				},
			}})

			rr := getSignup(t, s, "/signup?invite="+testInviteToken)
			if rr.Code != http.StatusGone {
				t.Fatalf("GET status = %d, want %d", rr.Code, http.StatusGone)
			}
			assertBodyContains(t, rr.Body.String(), tt.want...)
			if strings.Contains(rr.Body.String(), "<form") {
				t.Error("GET body has a form")
			}

			form := url.Values{"invite": {testInviteToken}, "name": {"Test User"}, "email": {"user@example.com"}, "password": {"correct-horse-battery"}}
			rr = postForm(t, s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)).ServeHTTP, "/signup", "192.0.2.1:1234", form)
			if rr.Code != http.StatusUnprocessableEntity {
				t.Fatalf("POST status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
			}
			assertBodyContains(t, rr.Body.String(), tt.want...)
		})
	}
}

func TestSignupOpenInvite(t *testing.T) {
	var gotHash []byte
	var gotEmail string
	queue := &fakeEmailQueue{}
	s := newSignupTestServer(t, Services{UserService: &fakeUserStore{
		createFromInviteFn: func(_ context.Context, tokenHash []byte, _, email, _ string) (string, string, error) {
			gotHash, gotEmail = tokenHash, email
			return "user-1", "", nil
		},
	}, SessionService: &fakeSessionStore{
		createFn: func(context.Context, string, time.Time) (string, error) { return testSessionID, nil },
	}, EmailQueue: queue})

	rr := getSignup(t, s, "/signup?invite="+testInviteToken)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want %d", rr.Code, http.StatusOK)
	}
	body := rr.Body.String()
	assertBodyContains(t, body, `<input type="hidden" name="invite" value="`+testInviteToken+`" />`, `name="email" value=""`)
	if strings.Contains(body, "readonly") || strings.Contains(body, "This invite is for this address.") {
		t.Error("an open invite's email field is locked")
	}

	form := url.Values{"invite": {testInviteToken}, "name": {"Test User"}, "email": {"typed@example.com"}, "password": {"correct-horse-battery"}}
	rr = postForm(t, s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)).ServeHTTP, "/signup", "192.0.2.1:1234", form)
	assertRedirect(t, rr, "/")
	if string(gotHash) != string(token.Hash(testInviteToken)) {
		t.Error("CreateFromInvite didn't get the invite's token hash")
	}
	if gotEmail != "typed@example.com" {
		t.Errorf("CreateFromInvite got email %q, want typed@example.com", gotEmail)
	}
	if msgs := queue.messages(); len(msgs) != 1 || msgs[0].To != "typed@example.com" {
		t.Errorf("queued %+v, want one confirmation to typed@example.com", msgs)
	}
}

func TestSignupRefusesNewsletterAddress(t *testing.T) {
	created := false
	s := newSignupTestServer(t, Services{UserService: &fakeUserStore{
		createFromInviteFn: func(context.Context, []byte, string, string, string) (string, string, error) {
			created = true
			return "user-1", "", nil
		},
	}})
	s.config.NewsletterDomain = "in.localhost"

	form := url.Values{"invite": {testInviteToken}, "name": {"Test User"}, "email": {"test.abc234@in.localhost"}, "password": {"correct-horse-battery"}}
	rr := postForm(t, s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)).ServeHTTP, "/signup", "192.0.2.1:1234", form)
	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
	}
	assertBodyContains(t, rr.Body.String(), `<p class="error" id="email-error">Use your own email address; this one is for newsletters.</p>`)
	if created {
		t.Error("the account was created")
	}
}

func TestSignupBoundInvite(t *testing.T) {
	const bound = "invite-bound-token-0123"
	invites := &fakeInviteStore{invites: map[string]rss.Invite{
		string(token.Hash(bound)): {ID: "invite-2", Email: "ada@example.com", Name: "Ada", WaitlistID: "entry-1", ExpiresAt: time.Now().Add(time.Hour)},
	}}
	var gotEmail string
	queue := &fakeEmailQueue{}
	s := newSignupTestServer(t, Services{InviteService: invites, UserService: &fakeUserStore{
		createFromInviteFn: func(_ context.Context, _ []byte, _, email, _ string) (string, string, error) {
			gotEmail = email
			return "user-1", "", nil
		},
	}, SessionService: &fakeSessionStore{
		createFn: func(context.Context, string, time.Time) (string, error) { return testSessionID, nil },
	}, EmailQueue: queue})

	rr := getSignup(t, s, "/signup?invite="+bound)
	if rr.Code != http.StatusOK {
		t.Fatalf("GET status = %d, want %d", rr.Code, http.StatusOK)
	}
	assertBodyContains(t, rr.Body.String(),
		`name="name" value="Ada"`,
		`name="email" value="ada@example.com"`,
		`readonly aria-describedby="email-hint"`,
		`<p class="hint" id="email-hint">This invite is for this address.</p>`,
	)

	// The submitted email is ignored for the invite's.
	form := url.Values{"invite": {bound}, "name": {"Ada"}, "email": {"other@example.com"}, "password": {"correct-horse-battery"}}
	h := s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)).ServeHTTP
	rr = postForm(t, h, "/signup", "192.0.2.1:1234", form)
	assertRedirect(t, rr, "/")
	if gotEmail != "ada@example.com" {
		t.Errorf("CreateFromInvite got email %q, want ada@example.com", gotEmail)
	}
	if msgs := queue.messages(); len(msgs) != 0 {
		t.Errorf("queued %d emails, want none: the account starts confirmed", len(msgs))
	}

	t.Run("invalid form keeps the email locked", func(t *testing.T) {
		form := url.Values{"invite": {bound}, "name": {""}, "email": {"other@example.com"}, "password": {"correct-horse-battery"}}
		rr := postForm(t, h, "/signup", "192.0.2.3:1234", form)
		if rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
		}
		assertBodyContains(t, rr.Body.String(), `name="email" value="ada@example.com"`, `This invite is for this address.`)
	})
}

func TestSignupFollowsWaitlistSites(t *testing.T) {
	// sites are what the fake store matches each candidate to: a site with
	// a feed is followed, one without needs a choice, and a name it doesn't
	// have isn't found.
	site := func(id, title string, feed bool) rss.SignupMatch {
		m := rss.SignupMatch{Site: &rss.Site{ID: id, Host: id + ".example", Title: title}}
		if feed {
			m.Feed = &rss.Feed{ID: "feed-" + id, SiteID: id}
		}
		return m
	}
	sites := map[string]rss.SignupMatch{
		"quarkside.net":     site("quarkside", "Quarkside", true),
		"www.quarkside.net": site("quarkside", "Quarkside", true),
		"gopher days":       site("gopher", "Gopher Days", true),
		"paper.example":     site("paper", "Paper Tiger", true),
		"the long field":    site("field", "The Long Field", false),
		"wide sky":          site("sky", "Wide Sky", false),
		"broken.example":    site("broken", "Broken", true),
	}

	type result struct {
		rr         *httptest.ResponseRecorder
		flash      string
		subscribed []string
		candidates []string // what MatchForSignup got; nil if not called
		logs       string
	}
	signUp := func(t *testing.T, answer string, matchErr error) result {
		t.Helper()
		var res result
		var logs bytes.Buffer
		s := newSignupTestServer(t, Services{UserService: &fakeUserStore{
			createFromInviteFn: func(context.Context, []byte, string, string, string) (string, string, error) {
				return "user-1", answer, nil
			},
		}, SessionService: &fakeSessionStore{
			createFn: func(context.Context, string, time.Time) (string, error) { return testSessionID, nil },
		}, SiteService: &fakeSiteStore{
			matchFn: func(_ context.Context, candidates []string) ([]rss.SignupMatch, error) {
				res.candidates = candidates
				if matchErr != nil {
					return nil, matchErr
				}
				out := make([]rss.SignupMatch, len(candidates))
				for i, c := range candidates {
					out[i] = sites[strings.ToLower(c)]
					out[i].Candidate = c
				}
				return out, nil
			},
		}, SubscriptionService: &fakeSubscriptionStore{
			subscribeFn: func(_ context.Context, userID, feedID string) error {
				if userID != "user-1" {
					t.Errorf("Subscribe got user %q, want user-1", userID)
				}
				if feedID == "feed-broken" {
					return errors.New("subscribe failed")
				}
				res.subscribed = append(res.subscribed, feedID)
				return nil
			},
		}})
		s.logger = slog.New(slog.NewTextHandler(&logs, nil))
		form := url.Values{"invite": {testInviteToken}, "name": {"Ada"}, "email": {"ada@example.com"}, "password": {"correct-horse-battery"}}
		res.rr, res.flash = serveConfirm(t, s, s.signupFormHandler, postFormRequest("/signup", form), nil)
		assertRedirect(t, res.rr, "/")
		res.logs = logs.String()
		return res
	}

	tests := []struct {
		name       string
		answer     string
		flash      string
		subscribed []string
	}{
		{"followed", "quarkside.net, Gopher Days",
			"You're following Quarkside and Gopher Days, from when you joined.",
			[]string{"feed-quarkside", "feed-gopher"}},
		{"three followed", "quarkside.net; Gopher Days\npaper.example",
			"You're following Quarkside, Gopher Days and Paper Tiger, from when you joined.",
			[]string{"feed-quarkside", "feed-gopher", "feed-paper"}},
		{"a site named twice is followed once", "quarkside.net, www.quarkside.net",
			"You're following Quarkside, from when you joined.",
			[]string{"feed-quarkside"}},
		{"needs a choice", "quarkside.net, The Long Field",
			"You're following Quarkside, from when you joined. The Long Field has several feeds: choose one in Discover.",
			[]string{"feed-quarkside"}},
		{"several need a choice", "quarkside.net, The Long Field, Wide Sky",
			"You're following Quarkside, from when you joined. The Long Field and Wide Sky have several feeds: choose in Discover.",
			[]string{"feed-quarkside"}},
		{"not found", "quarkside.net, the long feild",
			"You're following Quarkside, from when you joined. We couldn't find “the long feild”. Search for it in Discover.",
			[]string{"feed-quarkside"}},
		{"several not found", "quarkside.net, x, y, X",
			"You're following Quarkside, from when you joined. We couldn't find “x” or “y”. Search for them in Discover.",
			[]string{"feed-quarkside"}},
		{"all three", "quarkside.net, The Long Field, nonsense",
			"You're following Quarkside, from when you joined. The Long Field has several feeds: choose one in Discover. We couldn't find “nonsense”. Search for it in Discover.",
			[]string{"feed-quarkside"}},
		{"nothing followed", "The Long Field, nonsense",
			"The Long Field has several feeds: choose one in Discover. We couldn't find “nonsense”. Search for it in Discover.",
			nil},
		{"nothing found", "nonsense",
			"We couldn't find “nonsense”. Search for it in Discover.",
			nil},
		{"a feed that can't be followed isn't named", "broken.example, quarkside.net",
			"You're following Quarkside, from when you joined.",
			[]string{"feed-quarkside"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res := signUp(t, tt.answer, nil)
			if res.flash != tt.flash {
				t.Errorf("flash = %q, want %q", res.flash, tt.flash)
			}
			if !slices.Equal(res.subscribed, tt.subscribed) {
				t.Errorf("subscribed %q, want %q", res.subscribed, tt.subscribed)
			}
		})
	}

	t.Run("a feed that can't be followed is logged", func(t *testing.T) {
		res := signUp(t, "broken.example", nil)
		if res.flash != "" {
			t.Errorf("flash = %q, want none", res.flash)
		}
		if !strings.Contains(res.logs, "subscribe failed") {
			t.Errorf("logs = %q, want the error", res.logs)
		}
	})

	t.Run("at most 10 sites", func(t *testing.T) {
		res := signUp(t, "a, b, c, d, e, f, g, h, i, j, k, l", nil)
		if want := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}; !slices.Equal(res.candidates, want) {
			t.Errorf("MatchForSignup got %q, want %q", res.candidates, want)
		}
	})

	t.Run("a matching error still signs up, with no flash", func(t *testing.T) {
		res := signUp(t, "quarkside.net", errors.New("match failed"))
		if res.flash != "" {
			t.Errorf("flash = %q, want none", res.flash)
		}
		if res.subscribed != nil {
			t.Errorf("subscribed %q, want none", res.subscribed)
		}
		if !strings.Contains(res.logs, "match failed") {
			t.Errorf("logs = %q, want the error", res.logs)
		}
	})

	t.Run("no answer does nothing", func(t *testing.T) {
		// An open invite has no waitlist entry, so no answer either.
		for _, answer := range []string{"", " , ;\n"} {
			res := signUp(t, answer, nil)
			if res.candidates != nil || res.flash != "" {
				t.Errorf("answer %q: matched %q with flash %q, want neither", answer, res.candidates, res.flash)
			}
		}
	})
}

func TestSignupInviteRace(t *testing.T) {
	var creates int
	s := newSignupTestServer(t, Services{UserService: &fakeUserStore{
		createFromInviteFn: func(context.Context, []byte, string, string, string) (string, string, error) {
			return "", "", rss.ErrInviteUnusable
		},
	}, SessionService: &fakeSessionStore{
		createFn: func(context.Context, string, time.Time) (string, error) {
			creates++
			return testSessionID, nil
		},
	}})

	rr := postSignup(t, s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)))

	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
	}
	assertBodyContains(t, rr.Body.String(), "This invite has already been used")
	if creates != 0 {
		t.Errorf("session Create called %d times, want 0", creates)
	}
}

func TestSignupFormHandlerTrimsName(t *testing.T) {
	var gotName string
	s := newSignupTestServer(t, Services{UserService: &fakeUserStore{
		createFromInviteFn: func(ctx context.Context, tokenHash []byte, name, email, password string) (string, string, error) {
			gotName = name
			return "user-1", "", nil
		},
	}, SessionService: &fakeSessionStore{
		createFn: func(context.Context, string, time.Time) (string, error) {
			return testSessionID, nil
		},
	}})
	h := s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)).ServeHTTP
	form := url.Values{
		"invite":   {testInviteToken},
		"name":     {"  Ann  "},
		"email":    {"user@example.com"},
		"password": {"correct-horse-battery"},
	}

	rr := postForm(t, h, "/signup", "192.0.2.1:1234", form)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusSeeOther)
	}
	if gotName != "Ann" {
		t.Errorf("CreateFromInvite got name %q, want %q", gotName, "Ann")
	}
}

func TestSignupFormHandlerPasswordTooLong(t *testing.T) {
	s := newSignupTestServer(t, Services{})

	form := url.Values{
		"invite":   {testInviteToken},
		"name":     {"a"},
		"email":    {"a@b.co"},
		"password": {strings.Repeat("a", 257)},
	}
	req := httptest.NewRequest(http.MethodPost, "/signup", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()

	s.signupFormHandler(rr, req)

	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
	}
	if !strings.Contains(rr.Body.String(), "256 characters") {
		t.Errorf("body does not contain %q", "256 characters")
	}
}

func TestLoginFormHandlerPasswordTooLong(t *testing.T) {
	s := newTestServer(t)

	form := url.Values{
		"email":    {"a@b.co"},
		"password": {strings.Repeat("a", 257)},
	}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()

	s.loginFormHandler(rr, req)

	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
	}
	if !strings.Contains(rr.Body.String(), "Password is too long") {
		t.Errorf("body does not contain %q", "Password is too long")
	}
}

// testSessionID is the user_sessions ID fake session stores return.
const testSessionID = "8f14e45f-ceea-4e7a-9b1d-3c2f0a1b2c3d"

func TestSignupFormHandlerLogsIn(t *testing.T) {
	var calls []string
	s := newSignupTestServer(t, Services{UserService: &fakeUserStore{
		createFromInviteFn: func(context.Context, []byte, string, string, string) (string, string, error) {
			calls = append(calls, "user Create")
			return "user-1", "", nil
		},
	}, SessionService: &fakeSessionStore{
		createFn: func(ctx context.Context, userID string, idleBefore time.Time) (string, error) {
			calls = append(calls, "session Create "+userID)
			return testSessionID, nil
		},
	}})

	var sessionID string
	rr := postSignup(t, s.sessionManager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.signupFormHandler(w, r)
		sessionID = s.sessionManager.GetString(r.Context(), "sessionID")
	})))

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusSeeOther)
	}
	if loc := rr.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, want /", loc)
	}
	if want := []string{"user Create", "session Create user-1"}; !slices.Equal(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
	if sessionID != testSessionID {
		t.Errorf("sessionID = %q, want %q", sessionID, testSessionID)
	}
}

func TestLoginFormHandlerErrors(t *testing.T) {
	tests := []struct {
		name      string
		err       error
		wantError string
	}{
		{"no account", rss.ErrNoAccount, `<p class="error" id="email-error">There&#39;s no account with this email.</p>`},
		{"wrong password", rss.ErrWrongPassword, `<p class="error" id="password-error">That password isn&#39;t right.</p>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var creates int
			s := newTestServerWith(t, Services{UserService: &fakeUserStore{
				authenticateFn: func(ctx context.Context, email, password string) (string, error) {
					return "", tt.err
				},
			}, SessionService: &fakeSessionStore{
				createFn: func(context.Context, string, time.Time) (string, error) {
					creates++
					return testSessionID, nil
				},
			}})

			form := url.Values{"email": {"user@example.com"}, "password": {"wrong-password"}}
			rr := postForm(t, s.sessionManager.LoadAndSave(http.HandlerFunc(s.loginFormHandler)).ServeHTTP, "/login", "192.0.2.1:1234", form)

			if rr.Code != http.StatusUnprocessableEntity {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
			}
			body := rr.Body.String()
			if !strings.Contains(body, tt.wantError) {
				t.Errorf("body does not contain %q: %s", tt.wantError, body)
			}
			if want := `name="email" value="user@example.com"`; !strings.Contains(body, want) {
				t.Errorf("body does not contain %q", want)
			}
			if creates != 0 {
				t.Errorf("session Create called %d times, want 0", creates)
			}
		})
	}
}

func postForm(t *testing.T, h http.HandlerFunc, target, remoteAddr string, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.RemoteAddr = remoteAddr
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func assertRateLimitedForm(t *testing.T, rr *httptest.ResponseRecorder, email string) {
	t.Helper()
	if rr.Code != http.StatusTooManyRequests {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusTooManyRequests)
	}
	if secs, err := strconv.Atoi(rr.Header().Get("Retry-After")); err != nil || secs < 1 {
		t.Errorf("Retry-After = %q, want a positive number of seconds", rr.Header().Get("Retry-After"))
	}
	body := rr.Body.String()
	if !strings.Contains(body, "Too many attempts. Try again in") {
		t.Errorf("body does not contain the rate-limit message: %s", body)
	}
	wantInput := `name="email" value="` + email + `"`
	if !strings.Contains(body, wantInput) {
		t.Errorf("body does not contain %q: %s", wantInput, body)
	}
}

func TestLoginFormHandlerRateLimited(t *testing.T) {
	calls := 0
	s := newTestServerWith(t, Services{UserService: &fakeUserStore{
		authenticateFn: func(ctx context.Context, email, password string) (string, error) {
			calls++
			return "", rss.ErrWrongPassword
		},
	}})
	h := s.sessionManager.LoadAndSave(http.HandlerFunc(s.loginFormHandler)).ServeHTTP

	// A different email each time, so the per-email failure limit doesn't trip.
	for i := 1; i <= 20; i++ {
		form := url.Values{"email": {fmt.Sprintf("user%d@example.com", i)}, "password": {"wrong-password"}}
		if rr := postForm(t, h, "/login", "192.0.2.1:1234", form); rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("attempt %d: status = %d, want %d", i, rr.Code, http.StatusUnprocessableEntity)
		}
	}

	form := url.Values{"email": {"user@example.com"}, "password": {"wrong-password"}}
	rr := postForm(t, h, "/login", "192.0.2.1:1234", form)
	assertRateLimitedForm(t, rr, "user@example.com")
	assertBodyContains(t, rr.Body.String(), `Forgot your password? <a href="/password/forgot?email=user%40example.com">Reset it</a>.`)
	if calls != 20 {
		t.Errorf("Authenticate called %d times, want 20", calls)
	}

	if rr := postForm(t, h, "/login", "192.0.2.2:1234", form); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("other IP: status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
	}
}

func TestLoginLimitPerForwardedClient(t *testing.T) {
	s := newTestServerConfig(t,
		Config{Port: 4000, Env: "development", ProxyHops: 1},
		Services{UserService: &fakeUserStore{
			authenticateFn: func(ctx context.Context, email, password string) (string, error) {
				return "", rss.ErrWrongPassword
			},
		}})
	h := s.router()

	post := func(xff string, i int) *httptest.ResponseRecorder {
		form := url.Values{"email": {fmt.Sprintf("user%d@example.com", i)}, "password": {"wrong-password"}}
		req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		req.Header.Set("X-Forwarded-For", xff)
		req.RemoteAddr = "10.0.0.1:1234"
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, req)
		return rr
	}

	for i := 1; i <= 20; i++ {
		post("1.2.3.4", i)
	}
	if rr := post("1.2.3.4", 21); rr.Code != http.StatusTooManyRequests {
		t.Fatalf("1.2.3.4: status = %d, want %d", rr.Code, http.StatusTooManyRequests)
	}
	if rr := post("1.2.3.5", 22); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("1.2.3.5: status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
	}
}

func TestLoginFormHandlerFailureLimit(t *testing.T) {
	const (
		email    = "user@example.com"
		password = "correct-horse-battery"
	)
	// newServer returns a login handler whose fake store accepts only email
	// with password, and a count of the calls to Authenticate.
	newServer := func(t *testing.T) (http.HandlerFunc, *int) {
		calls := 0
		s := newTestServerWith(t, Services{UserService: &fakeUserStore{
			authenticateFn: func(ctx context.Context, e, p string) (string, error) {
				calls++
				switch {
				case p == "db-down":
					return "", errors.New("db down")
				case !strings.EqualFold(e, email):
					return "", rss.ErrNoAccount
				case p == password:
					return "user-1", nil
				}
				return "", rss.ErrWrongPassword
			},
		}, SessionService: &fakeSessionStore{
			createFn: func(ctx context.Context, userID string, idleBefore time.Time) (string, error) {
				return "session-1", nil
			},
		}})
		return s.sessionManager.LoadAndSave(http.HandlerFunc(s.loginFormHandler)).ServeHTTP, &calls
	}
	// Each request comes from a new IP, so the per-IP limit doesn't trip.
	ip := 0
	post := func(t *testing.T, h http.HandlerFunc, e, p string) *httptest.ResponseRecorder {
		t.Helper()
		ip++
		form := url.Values{"email": {e}, "password": {p}}
		return postForm(t, h, "/login", fmt.Sprintf("10.0.%d.%d:1234", ip/256, ip%256), form)
	}
	fail10 := func(t *testing.T, h http.HandlerFunc, e string) {
		t.Helper()
		for i := 1; i <= 10; i++ {
			if rr := post(t, h, e, "wrong-password"); rr.Code != http.StatusUnprocessableEntity {
				t.Fatalf("failure %d: status = %d, want %d", i, rr.Code, http.StatusUnprocessableEntity)
			}
		}
	}

	t.Run("limits after 10 failures", func(t *testing.T) {
		h, calls := newServer(t)
		fail10(t, h, email)

		rr := post(t, h, email, password)
		assertRateLimitedForm(t, rr, email)
		if *calls != 10 {
			t.Errorf("Authenticate called %d times, want 10", *calls)
		}

		rr = post(t, h, "USER@example.com", password)
		assertRateLimitedForm(t, rr, "USER@example.com")

		if rr := post(t, h, "other@example.com", "wrong-password"); rr.Code != http.StatusUnprocessableEntity {
			t.Errorf("other email: status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
		}
	})

	t.Run("successes don't count", func(t *testing.T) {
		h, _ := newServer(t)
		for i := 1; i <= 15; i++ {
			rr := post(t, h, email, password)
			if rr.Code != http.StatusSeeOther {
				t.Fatalf("login %d: status = %d, want %d", i, rr.Code, http.StatusSeeOther)
			}
		}
	})

	t.Run("server errors don't count", func(t *testing.T) {
		h, _ := newServer(t)
		for i := 1; i <= 15; i++ {
			rr := post(t, h, email, "db-down")
			if rr.Code != http.StatusInternalServerError {
				t.Fatalf("login %d: status = %d, want %d", i, rr.Code, http.StatusInternalServerError)
			}
		}
		if rr := post(t, h, email, "wrong-password"); rr.Code != http.StatusUnprocessableEntity {
			t.Errorf("wrong password: status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
		}
	})

	t.Run("emails with no account don't count", func(t *testing.T) {
		h, calls := newServer(t)
		for i := 1; i <= 15; i++ {
			rr := post(t, h, "nobody@example.com", "wrong-password")
			if rr.Code != http.StatusUnprocessableEntity {
				t.Fatalf("attempt %d: status = %d, want %d", i, rr.Code, http.StatusUnprocessableEntity)
			}
		}
		if *calls != 15 {
			t.Errorf("Authenticate called %d times, want 15", *calls)
		}
	})
}

func TestLoginFormHandlerFailureLimitConcurrent(t *testing.T) {
	const email = "user@example.com"
	var calls atomic.Int32
	release := make(chan struct{})
	s := newTestServerWith(t, Services{UserService: &fakeUserStore{
		authenticateFn: func(ctx context.Context, e, p string) (string, error) {
			calls.Add(1)
			<-release
			return "", rss.ErrWrongPassword
		},
	}})
	h := s.sessionManager.LoadAndSave(http.HandlerFunc(s.loginFormHandler)).ServeHTTP

	// Each request comes from its own IP, so only the per-email limit applies.
	codes := make(chan int)
	form := url.Values{"email": {email}, "password": {"wrong-password"}}
	for i := range 20 {
		go func() {
			codes <- postForm(t, h, "/login", fmt.Sprintf("10.0.0.%d:1234", i+1), form).Code
		}()
	}

	// Requests over the limit return without reaching Authenticate.
	timeout := time.After(5 * time.Second)
	for i := 1; i <= 10; i++ {
		select {
		case code := <-codes:
			if code != http.StatusTooManyRequests {
				t.Errorf("early response %d: status = %d, want %d", i, code, http.StatusTooManyRequests)
			}
		case <-timeout:
			close(release)
			t.Fatalf("timed out waiting for 429s: got %d of 10", i-1)
		}
	}

	close(release)
	for i := 1; i <= 10; i++ {
		if code := <-codes; code != http.StatusUnprocessableEntity {
			t.Errorf("released response %d: status = %d, want %d", i, code, http.StatusUnprocessableEntity)
		}
	}
	if n := calls.Load(); n != 10 {
		t.Errorf("Authenticate called %d times, want 10", n)
	}
}

func TestSignupFormHandlerRateLimited(t *testing.T) {
	s := newSignupTestServer(t, Services{UserService: &fakeUserStore{
		createFromInviteFn: func(ctx context.Context, tokenHash []byte, name, email, password string) (string, string, error) {
			t.Error("CreateFromInvite must not be called")
			return "", "", nil
		},
	}})
	h := s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)).ServeHTTP
	// An unknown invite token is refused before the account is made, and the
	// limit counts guesses at tokens.
	form := url.Values{"invite": {"wrong-invite-token-0123"}, "name": {"Test User"}, "email": {"user@example.com"}, "password": {"correct-horse-battery"}}

	for i := 1; i <= 10; i++ {
		if rr := postForm(t, h, "/signup", "192.0.2.1:1234", form); rr.Code != http.StatusUnprocessableEntity {
			t.Fatalf("attempt %d: status = %d, want %d", i, rr.Code, http.StatusUnprocessableEntity)
		}
	}

	rr := postForm(t, h, "/signup", "192.0.2.1:1234", form)
	assertRateLimitedForm(t, rr, "user@example.com")
	if strings.Contains(rr.Body.String(), "This invite is no longer valid") {
		t.Error("the rate-limited response looked up the invite")
	}

	if rr := postForm(t, h, "/signup", "192.0.2.2:1234", form); rr.Code != http.StatusUnprocessableEntity {
		t.Errorf("other IP: status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
	}
}

func TestSignupFormHandlerDuplicateEmail(t *testing.T) {
	var creates int
	s := newSignupTestServer(t, Services{UserService: &fakeUserStore{
		createFromInviteFn: func(context.Context, []byte, string, string, string) (string, string, error) {
			return "", "", rss.ErrDuplicateEmail
		},
	}, SessionService: &fakeSessionStore{
		createFn: func(context.Context, string, time.Time) (string, error) {
			creates++
			return testSessionID, nil
		},
	}})

	rr := postSignup(t, s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)))

	if rr.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusUnprocessableEntity)
	}
	body := rr.Body.String()
	for _, want := range []string{
		`<p class="error" id="email-error">There&#39;s already an account with this email.</p>`,
		`<a href="/login">Log in instead</a>, or <a href="/password/forgot?email=dup%40example.com">reset your password</a>.`,
		`name="name" value="Test User"`,
		`name="email" value="dup@example.com"`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("body does not contain %q", want)
		}
	}
	if strings.Contains(body, "correct-horse-battery") {
		t.Error("body echoes the password")
	}
	if creates != 0 {
		t.Errorf("session Create called %d times, want 0", creates)
	}
}

func TestSignupFormHandlerCreateError(t *testing.T) {
	s := newSignupTestServer(t, Services{UserService: &fakeUserStore{
		createFromInviteFn: func(context.Context, []byte, string, string, string) (string, string, error) {
			return "", "", io.ErrUnexpectedEOF
		},
	}})

	rr := postSignup(t, s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)))

	if rr.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
	}
}

func postSignup(t *testing.T, h http.Handler) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{
		"invite":   {testInviteToken},
		"name":     {"Test User"},
		"email":    {"dup@example.com"},
		"password": {"correct-horse-battery"},
	}
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/signup", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	return rr
}

func TestLoginFormHandlerSuccess(t *testing.T) {
	var creates int
	s := newTestServerWith(t, Services{UserService: &fakeUserStore{
		authenticateFn: func(ctx context.Context, email, password string) (string, error) {
			return "user-id", nil
		},
	}, SessionService: &fakeSessionStore{
		createFn: func(ctx context.Context, userID string, idleBefore time.Time) (string, error) {
			creates++
			if userID != "user-id" {
				t.Errorf("Create userID = %q, want user-id", userID)
			}
			if d := time.Since(idleBefore) - 90*24*time.Hour; d < 0 || d > time.Minute {
				t.Errorf("Create idleBefore = %v, want about 90 days ago", idleBefore)
			}
			return "8f14e45f-ceea-4e7a-9b1d-3c2f0a1b2c3d", nil
		},
	}})

	form := url.Values{"email": {"user@example.com"}, "password": {"correct-password"}}
	req := httptest.NewRequest(http.MethodPost, "/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	rr := httptest.NewRecorder()
	s.router().ServeHTTP(rr, req)

	if rr.Code != http.StatusSeeOther {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusSeeOther)
	}
	if loc := rr.Header().Get("Location"); loc != "/" {
		t.Errorf("Location = %q, want %q", loc, "/")
	}
	if creates != 1 {
		t.Errorf("Create called %d times, want 1", creates)
	}
	if len(rr.Result().Cookies()) == 0 {
		t.Error("no session cookie in the response")
	}
}

func TestLogoutDeletesSession(t *testing.T) {
	sess := rss.Session{ID: "8f14e45f-ceea-4e7a-9b1d-3c2f0a1b2c3d", User: rss.User{ID: "user-1"}, LastSeenAt: time.Now()}

	tests := []struct {
		name       string
		req        *http.Request
		wantDelete []string
	}{
		{"logged in", requestWithSession(sess), []string{sess.ID}},
		{"anonymous", httptest.NewRequest(http.MethodPost, "/logout", nil), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var deleted []string
			s := newTestServerWith(t, Services{SessionService: &fakeSessionStore{
				deleteFn: func(ctx context.Context, id string) error {
					deleted = append(deleted, id)
					return nil
				},
			}})

			req := tt.req
			req.Method = http.MethodPost
			rr := httptest.NewRecorder()
			// Logging out after the session ended elsewhere forgets that it
			// ended, so / shows the landing page, not Log in.
			var ended bool
			s.sessionManager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				s.sessionManager.Put(r.Context(), "sessionEnded", true)
				s.logoutHandler(w, r)
				ended = s.sessionManager.Exists(r.Context(), "sessionEnded")
			})).ServeHTTP(rr, req)

			if rr.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusSeeOther)
			}
			if loc := rr.Header().Get("Location"); loc != "/login" {
				t.Errorf("Location = %q, want /login", loc)
			}
			if !slices.Equal(deleted, tt.wantDelete) {
				t.Errorf("Delete called with %q, want %q", deleted, tt.wantDelete)
			}
			if ended {
				t.Error("sessionEnded still in the session")
			}
		})
	}
}

func TestStartSessionForgetsSessionEnded(t *testing.T) {
	s := newTestServerWith(t, Services{SessionService: &fakeSessionStore{
		createFn: func(context.Context, string, time.Time) (string, error) {
			return "8f14e45f-ceea-4e7a-9b1d-3c2f0a1b2c3d", nil
		},
	}})
	var ended bool
	h := s.sessionManager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.sessionManager.Put(r.Context(), "sessionEnded", true)
		if err := s.startSession(r, "user-1"); err != nil {
			t.Error(err)
		}
		ended = s.sessionManager.Exists(r.Context(), "sessionEnded")
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/login", nil))
	if ended {
		t.Error("sessionEnded still in the session after login")
	}
}

func TestReturnTo(t *testing.T) {
	const feedPath = "/feeds/" + testFeedID
	s := newSignupTestServer(t, Services{UserService: &fakeUserStore{
		createFromInviteFn: func(context.Context, []byte, string, string, string) (string, string, error) {
			return "user-1", "", nil
		},
		authenticateFn: func(context.Context, string, string) (string, error) {
			return "user-1", nil
		},
	}, SessionService: &fakeSessionStore{
		createFn: func(context.Context, string, time.Time) (string, error) {
			return testSessionID, nil
		},
		getFn: func(context.Context, string) (rss.Session, error) {
			return rss.Session{ID: testSessionID, User: rss.User{ID: "user-1"}, LastSeenAt: time.Now()}, nil
		},
	}})
	ts := httptest.NewServer(s.router())
	t.Cleanup(ts.Close)

	// newClient returns a client with its own cookie jar that doesn't follow
	// redirects.
	newClient := func(t *testing.T) *http.Client {
		jar, err := cookiejar.New(nil)
		if err != nil {
			t.Fatal(err)
		}
		return &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}}
	}
	// do sends a request, with referer as its Referer unless it's "", and
	// returns its Location header, checking for a 303.
	do := func(t *testing.T, c *http.Client, method, target string, form url.Values, referer string) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), method, ts.URL+target, strings.NewReader(form.Encode()))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if referer != "" {
			req.Header.Set("Referer", strings.ReplaceAll(referer, "{app}", ts.URL))
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusSeeOther {
			t.Fatalf("%s %s: status = %d, want %d", method, target, resp.StatusCode, http.StatusSeeOther)
		}
		return resp.Header.Get("Location")
	}
	// getBody GETs target and returns its body, checking for a 200.
	getBody := func(t *testing.T, c *http.Client, target string) string {
		t.Helper()
		req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, ts.URL+target, nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := c.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want 200", target, resp.StatusCode)
		}
		return string(b)
	}
	login := url.Values{"email": {"user@example.com"}, "password": {"correct-horse-battery"}}

	tests := []struct {
		name    string
		method  string
		target  string
		referer string // {app} is the test server's origin
		want    string
	}{
		{"GET", http.MethodGet, feedPath, "", feedPath},
		{"GET with a query", http.MethodGet, "/discover?q=go", "", "/discover?q=go"},
		{"HEAD", http.MethodHead, feedPath, "", feedPath},
		{"POST without a Referer", http.MethodPost, feedPath + "/subscribe", "", "/"},
		{"POST returns to the page it was sent from", http.MethodPost, feedPath + "/subscribe", "{app}/sites/abc?tab=feeds", "/sites/abc?tab=feeds"},
		{"POST from another site", http.MethodPost, feedPath + "/subscribe", "https://evil.example/sites/abc", "/"},
		{"POST, Referer with a protocol-relative path", http.MethodPost, feedPath + "/subscribe", "{app}//evil.example/", "/"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := newClient(t)
			if loc := do(t, c, tt.method, tt.target, nil, tt.referer); loc != "/login" {
				t.Fatalf("%s %s: Location = %q, want /login", tt.method, tt.target, loc)
			}
			if body := getBody(t, c, "/login"); !strings.Contains(body, `<div class="flash" role="status" data-flash>Log in to continue.</div>`) {
				t.Errorf("login page doesn't say why: %s", body)
			}
			if loc := do(t, c, http.MethodPost, "/login", login, ""); loc != tt.want {
				t.Errorf("login: Location = %q, want %q", loc, tt.want)
			}
			if loc := do(t, c, http.MethodPost, "/login", login, ""); loc != "/" {
				t.Errorf("second login: Location = %q, want / (returnTo should be forgotten)", loc)
			}
		})
	}

	t.Run("signup", func(t *testing.T) {
		c := newClient(t)
		do(t, c, http.MethodGet, feedPath, nil, "")
		signup := url.Values{
			"invite":   {testInviteToken},
			"name":     {"Test User"},
			"email":    {"new@example.com"},
			"password": {"correct-horse-battery"},
		}
		if loc := do(t, c, http.MethodPost, "/signup", signup, ""); loc != feedPath {
			t.Errorf("signup: Location = %q, want %q", loc, feedPath)
		}
	})

	t.Run("not a local path", func(t *testing.T) {
		h := s.sessionManager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.sessionManager.Put(r.Context(), "returnTo", "//evil.example")
			s.loginFormHandler(w, r)
		}))
		rr := postForm(t, h.ServeHTTP, "/login", "192.0.2.1:1234", login)
		if loc := rr.Header().Get("Location"); loc != "/" {
			t.Errorf("Location = %q, want /", loc)
		}
	})
}

func TestLoggedInRedirect(t *testing.T) {
	sess := rss.Session{ID: testSessionID, User: rss.User{ID: "user-1"}, LastSeenAt: time.Now()}
	s := newSignupTestServer(t, Services{})

	for _, tt := range []struct {
		path    string
		handler http.HandlerFunc
	}{
		{"/login", s.loginHandler},
		{"/signup", s.signupHandler},
	} {
		t.Run(tt.path, func(t *testing.T) {
			req := requestWithSession(sess)
			req.URL.Path = tt.path
			rr := httptest.NewRecorder()
			tt.handler(rr, req)

			if rr.Code != http.StatusSeeOther {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusSeeOther)
			}
			if loc := rr.Header().Get("Location"); loc != "/" {
				t.Errorf("Location = %q, want /", loc)
			}
		})
	}
}

func TestLoginPageSaysLogIn(t *testing.T) {
	s := newSignupTestServer(t, Services{})
	get := func(target string) string {
		rec := httptest.NewRecorder()
		s.router().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("GET %s: status = %d, want %d", target, rec.Code, http.StatusOK)
		}
		return rec.Body.String()
	}

	login := get("/login")
	assertBodyContains(t, login, `<h1>Log in</h1>`, `>Log in</span></button>`,
		`<p class="alt">No account yet? <a href="/">Join the waitlist</a></p>`)
	if strings.Contains(login, ">Login<") {
		t.Error("GET /login contains >Login<")
	}
	assertBodyContains(t, get("/"), `href="/login">Log in</a>`)
	assertBodyContains(t, get("/signup?invite="+testInviteToken), `<a href="/login">Log in</a>`)
}
