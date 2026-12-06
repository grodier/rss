package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/token"
)

var (
	unconfirmedSession = rss.Session{
		ID:   testSessionID,
		User: rss.User{ID: "user-1", Name: "Ada Lovelace", Email: "ada@example.com"},
	}
	confirmedSession = rss.Session{
		ID:   testSessionID,
		User: rss.User{ID: "user-1", Name: "Ada Lovelace", Email: "ada@example.com", EmailConfirmedAt: time.Now()},
	}
)

// confirmLinkRX finds the token in a confirmation email's link.
var confirmLinkRX = regexp.MustCompile(`/confirm-email\?token=([A-Za-z0-9_-]{43})`)

// serveConfirm sends req to h as sess (anonymous when nil) and returns the
// response and the flash message left in the session.
func serveConfirm(t *testing.T, s *Server, h http.HandlerFunc, req *http.Request, sess *rss.Session) (*httptest.ResponseRecorder, string) {
	t.Helper()
	if sess != nil {
		req = req.WithContext(requestWithSession(*sess).Context())
	}
	rr := httptest.NewRecorder()
	var flash string
	s.sessionManager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h(w, r)
		flash = s.sessionManager.GetString(r.Context(), "flash")
	})).ServeHTTP(rr, req)
	return rr, flash
}

func postFormRequest(target string, form url.Values) *http.Request {
	req := httptest.NewRequest(http.MethodPost, target, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return req
}

func TestSignupSendsConfirmation(t *testing.T) {
	newServer := func(tokens *fakeTokenStore, queue *fakeEmailQueue) *Server {
		return newSignupTestServer(t, Services{UserService: &fakeUserStore{
			createFromInviteFn: func(context.Context, []byte, string, string, string) (string, string, error) {
				return "user-1", "", nil
			},
		}, SessionService: &fakeSessionStore{
			createFn: func(context.Context, string, time.Time) (string, error) {
				return testSessionID, nil
			},
		}, TokenService: tokens, EmailQueue: queue})
	}

	t.Run("queues one email with the link", func(t *testing.T) {
		tokens, queue := &fakeTokenStore{}, &fakeEmailQueue{}
		s := newServer(tokens, queue)

		rr := postSignup(t, s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)))

		assertRedirect(t, rr, "/")
		msgs := queue.messages()
		if len(msgs) != 1 {
			t.Fatalf("queued %d emails, want 1", len(msgs))
		}
		m := msgs[0]
		if m.To != "dup@example.com" {
			t.Errorf("To = %q, want dup@example.com", m.To)
		}
		if want := "Confirm your email address for Paper Round"; m.Subject != want {
			t.Errorf("Subject = %q, want %q", m.Subject, want)
		}
		match := confirmLinkRX.FindStringSubmatch(m.Text)
		if match == nil {
			t.Fatalf("Text has no confirmation link: %q", m.Text)
		}

		if len(tokens.created) != 1 {
			t.Fatalf("created %d tokens, want 1", len(tokens.created))
		}
		tok := tokens.created[0]
		if !bytes.Equal(token.Hash(match[1]), tok.Hash) {
			t.Error("the link's token doesn't hash to the stored hash")
		}
		if tok.UserID != "user-1" || tok.Purpose != rss.TokenConfirmEmail || tok.Email != "dup@example.com" {
			t.Errorf("token = %+v, want user-1, %s, dup@example.com", tok, rss.TokenConfirmEmail)
		}
		if d := time.Until(tok.ExpiresAt) - 7*24*time.Hour; d < -time.Minute || d > time.Minute {
			t.Errorf("ExpiresAt = %v, want about 7 days from now", tok.ExpiresAt)
		}
	})

	t.Run("a token failure still completes signup", func(t *testing.T) {
		queue := &fakeEmailQueue{}
		s := newServer(&fakeTokenStore{createErr: io.ErrUnexpectedEOF}, queue)

		rr := postSignup(t, s.sessionManager.LoadAndSave(http.HandlerFunc(s.signupFormHandler)))

		assertRedirect(t, rr, "/")
		if n := len(queue.messages()); n != 0 {
			t.Errorf("queued %d emails, want 0", n)
		}
	})
}

func TestConfirmEmailHandler(t *testing.T) {
	const plain = "valid-token"
	tokens := &fakeTokenStore{getFn: func(ctx context.Context, hash []byte, purpose string) (rss.Token, error) {
		if purpose != rss.TokenConfirmEmail {
			t.Errorf("purpose = %q, want %q", purpose, rss.TokenConfirmEmail)
		}
		if !bytes.Equal(hash, token.Hash(plain)) {
			return rss.Token{}, rss.ErrNoRecord
		}
		return rss.Token{UserID: "user-1", Purpose: purpose, Email: "ada@example.com"}, nil
	}}
	s := newTestServerWith(t, Services{TokenService: tokens})

	t.Run("valid", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/confirm-email?token="+plain, nil)
		rr, _ := serveConfirm(t, s, s.confirmEmailHandler, req, nil)

		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
		}
		assertBodyContains(t, rr.Body.String(),
			"<h1>Confirm your email address</h1>",
			"Confirm ada@example.com for your Paper Round account.",
			`<form action="/confirm-email" method="post">`,
			`<input type="hidden" name="token" value="valid-token" />`,
			"Confirm email address</button>",
		)
	})

	tests := []struct {
		name   string
		sess   *rss.Session
		want   []string
		absent []string
	}{
		{
			name:   "anonymous",
			want:   []string{`<a class="btn" href="/login">Log in to get a new link</a>`},
			absent: []string{"/confirm-email/resend"},
		},
		{
			name:   "unconfirmed",
			sess:   &unconfirmedSession,
			want:   []string{`<form action="/confirm-email/resend" method="post">`, "Send a new link</button>"},
			absent: []string{"Log in to get a new link", "already confirmed"},
		},
		{
			name:   "confirmed",
			sess:   &confirmedSession,
			want:   []string{"Your email address is already confirmed.", `href="/settings"`},
			absent: []string{"/confirm-email/resend", "Log in to get a new link"},
		},
	}
	for _, tt := range tests {
		t.Run("not valid, "+tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/confirm-email?token=used-token", nil)
			rr, _ := serveConfirm(t, s, s.confirmEmailHandler, req, tt.sess)

			if rr.Code != http.StatusGone {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusGone)
			}
			body := rr.Body.String()
			assertBodyContains(t, body, "<h1>This link has expired</h1>", "Confirmation links work for 7 days and only once.")
			assertBodyContains(t, body, tt.want...)
			for _, a := range tt.absent {
				if strings.Contains(body, a) {
					t.Errorf("body contains %q: %s", a, body)
				}
			}
		})
	}

	t.Run("store error", func(t *testing.T) {
		s := newTestServerWith(t, Services{TokenService: &fakeTokenStore{
			getFn: func(context.Context, []byte, string) (rss.Token, error) { return rss.Token{}, io.ErrUnexpectedEOF },
		}})
		req := httptest.NewRequest(http.MethodGet, "/confirm-email?token="+plain, nil)
		rr, _ := serveConfirm(t, s, s.confirmEmailHandler, req, nil)
		if rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
		}
	})
}

func TestConfirmEmailFormHandler(t *testing.T) {
	const plain = "valid-token"
	var gotHash []byte
	s := newTestServerWith(t, Services{UserService: &fakeUserStore{
		confirmEmailFn: func(ctx context.Context, hash []byte) (string, error) {
			gotHash = hash
			if !bytes.Equal(hash, token.Hash(plain)) {
				return "", rss.ErrNoRecord
			}
			return "user-1", nil
		},
	}})

	otherSession := rss.Session{ID: testSessionID, User: rss.User{ID: "user-2", Name: "Grace", Email: "grace@example.com"}}
	tests := []struct {
		name      string
		sess      *rss.Session
		want      string
		wantFlash string
	}{
		{"logged in", &unconfirmedSession, "/", "Thanks, your email address is confirmed."},
		{"anonymous", nil, "/confirm-email/done", ""},
		{"logged in as another account", &otherSession, "/confirm-email/done", ""},
	}
	for _, tt := range tests {
		t.Run("valid, "+tt.name, func(t *testing.T) {
			req := postFormRequest("/confirm-email", url.Values{"token": {plain}})
			rr, flash := serveConfirm(t, s, s.confirmEmailFormHandler, req, tt.sess)

			assertRedirect(t, rr, tt.want)
			if flash != tt.wantFlash {
				t.Errorf("flash = %q, want %q", flash, tt.wantFlash)
			}
			if !bytes.Equal(gotHash, token.Hash(plain)) {
				t.Error("ConfirmEmail wasn't given the token's hash")
			}
		})
	}

	t.Run("not valid", func(t *testing.T) {
		req := postFormRequest("/confirm-email", url.Values{"token": {"used-token"}})
		rr, flash := serveConfirm(t, s, s.confirmEmailFormHandler, req, nil)

		if rr.Code != http.StatusGone {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusGone)
		}
		assertBodyContains(t, rr.Body.String(), "<h1>This link has expired</h1>")
		if flash != "" {
			t.Errorf("flash = %q, want none", flash)
		}
	})

	t.Run("store error", func(t *testing.T) {
		s := newTestServerWith(t, Services{UserService: &fakeUserStore{
			confirmEmailFn: func(context.Context, []byte) (string, error) { return "", errors.New("boom") },
		}})
		req := postFormRequest("/confirm-email", url.Values{"token": {plain}})
		rr, _ := serveConfirm(t, s, s.confirmEmailFormHandler, req, nil)
		if rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
		}
	})
}

func TestConfirmEmailDoneHandler(t *testing.T) {
	s := newTestServer(t)
	tests := []struct {
		name     string
		sess     *rss.Session
		wantLink string
	}{
		{"logged out", nil, `href="/login">Log in on this device</a>`},
		{"logged in", &confirmedSession, `href="/">Go to Home</a>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/confirm-email/done", nil)
			rr, _ := serveConfirm(t, s, s.confirmEmailDoneHandler, req, tt.sess)

			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
			}
			body := rr.Body.String()
			assertBodyContains(t, body, "<h1>Email address confirmed</h1>")
			assertBodyContains(t, body, tt.wantLink)
		})
	}
}

func TestConfirmResendHandler(t *testing.T) {
	newServer := func() (*Server, *fakeTokenStore, *fakeEmailQueue) {
		tokens, queue := &fakeTokenStore{}, &fakeEmailQueue{}
		return newTestServerWith(t, Services{TokenService: tokens, EmailQueue: queue}), tokens, queue
	}
	resend := func(s *Server, sess rss.Session, returnTo string) (*httptest.ResponseRecorder, string) {
		req := postFormRequest("/confirm-email/resend", url.Values{"return_to": {returnTo}})
		return serveConfirm(t, s, s.confirmResendHandler, req, &sess)
	}

	t.Run("sends a new link", func(t *testing.T) {
		s, tokens, queue := newServer()
		rr, flash := resend(s, unconfirmedSession, "/feeds")

		assertRedirect(t, rr, "/feeds")
		if want := "We sent a new link to ada@example.com."; flash != want {
			t.Errorf("flash = %q, want %q", flash, want)
		}
		msgs := queue.messages()
		if len(msgs) != 1 || msgs[0].To != "ada@example.com" {
			t.Fatalf("queued %+v, want one email to ada@example.com", msgs)
		}
		if len(tokens.created) != 1 || tokens.created[0].UserID != "user-1" {
			t.Errorf("created %+v, want one token for user-1", tokens.created)
		}
	})

	t.Run("already confirmed", func(t *testing.T) {
		s, _, queue := newServer()
		rr, flash := resend(s, confirmedSession, "")

		assertRedirect(t, rr, "/settings")
		if want := "Your email address is already confirmed."; flash != want {
			t.Errorf("flash = %q, want %q", flash, want)
		}
		if n := len(queue.messages()); n != 0 {
			t.Errorf("queued %d emails, want 0", n)
		}
	})

	t.Run("a fourth resend within the hour", func(t *testing.T) {
		s, _, queue := newServer()
		for range 3 {
			resend(s, unconfirmedSession, "/")
		}
		rr, flash := resend(s, unconfirmedSession, "/")

		assertRedirect(t, rr, "/")
		if want := "We've already sent you several links. Check your spam folder, or try again in an hour."; flash != want {
			t.Errorf("flash = %q, want %q", flash, want)
		}
		if n := len(queue.messages()); n != 3 {
			t.Errorf("queued %d emails, want 3", n)
		}
	})

	t.Run("email over the outbox's per-address cap", func(t *testing.T) {
		s, _, queue := newServer()
		queue.err = fmt.Errorf("enqueue: %w", rss.ErrTooManyEmails)
		rr, flash := resend(s, unconfirmedSession, "/feeds")

		assertRedirect(t, rr, "/feeds")
		if want := tooManyEmailsMessage("ada@example.com"); flash != want {
			t.Errorf("flash = %q, want %q", flash, want)
		}
	})

	t.Run("return_to that isn't a local path", func(t *testing.T) {
		s, _, _ := newServer()
		rr, _ := resend(s, unconfirmedSession, "//evil.example")
		assertRedirect(t, rr, "/settings")
	})
}

func TestConfirmNotice(t *testing.T) {
	const notice = "Confirm your email address: we sent a link to <strong>ada@example.com</strong>."
	pages := []struct {
		name    string
		target  string
		handler func(s *Server) http.HandlerFunc
	}{
		{"timeline", "/", func(s *Server) http.HandlerFunc { return s.homeHandler }},
		{"settings", "/settings", func(s *Server) http.HandlerFunc { return s.settingsHandler }},
		{"settings account", "/settings/account", func(s *Server) http.HandlerFunc { return s.settingsAccountHandler }},
	}
	for _, p := range pages {
		t.Run(p.name, func(t *testing.T) {
			s := newTestServerWith(t, Services{ArticleService: &fakeArticleStore{}, ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}})
			get := func(sess rss.Session) string {
				rr, _ := serveConfirm(t, s, p.handler(s), httptest.NewRequest(http.MethodGet, p.target, nil), &sess)
				if rr.Code != http.StatusOK {
					t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
				}
				return rr.Body.String()
			}

			body := get(unconfirmedSession)
			assertBodyContains(t, body,
				notice,
				`<form action="/confirm-email/resend" method="post">`,
				`<input type="hidden" name="return_to" value="`+p.target+`" />`,
				"Resend</button>",
				`<a class="btn btn-sm" href="/settings/email">Change address</a>`,
			)

			if body := get(confirmedSession); strings.Contains(body, "confirm-email/resend") {
				t.Errorf("confirmed user sees the notice: %s", body)
			}
		})
	}
}

// TestConfirmNoticeWaitsForFlash checks that Home doesn't show the confirm
// notice beside a flash (signup's about the sites it followed), and shows it
// on the next load.
func TestConfirmNoticeWaitsForFlash(t *testing.T) {
	const notice = "Confirm your email address"
	const flash = "You're following Quarkside, from when you joined."
	s := newTestServerWith(t, Services{ArticleService: &fakeArticleStore{}, ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}})

	var cookies []*http.Cookie
	get := func(h http.HandlerFunc) string {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		for _, c := range cookies {
			req.AddCookie(c)
		}
		rr, _ := serveConfirm(t, s, h, req, &unconfirmedSession)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
		}
		if c := rr.Result().Cookies(); len(c) > 0 {
			cookies = c
		}
		return rr.Body.String()
	}

	// Signup leaves the flash in the session.
	get(func(w http.ResponseWriter, r *http.Request) {
		s.sessionManager.Put(r.Context(), "flash", flash)
	})
	body := get(s.homeHandler)
	assertBodyContains(t, body, `<div class="flash" role="status" data-flash>`+html.EscapeString(flash)+`</div>`)
	if strings.Contains(body, notice) {
		t.Error("the notice shows beside the flash")
	}

	body = get(s.homeHandler)
	assertBodyContains(t, body, notice)
	if strings.Contains(body, `class="flash"`) {
		t.Error("the flash shows again")
	}
}

// TestSettingsNotConfirmedTag checks the tag beside the email on the
// Settings home's account row and on Account's Email row.
func TestSettingsNotConfirmedTag(t *testing.T) {
	s := newTestServer(t)
	pages := []struct {
		target  string
		handler http.HandlerFunc
	}{
		{"/settings", s.settingsHandler},
		{"/settings/account", s.settingsAccountHandler},
	}
	for _, p := range pages {
		for _, tt := range []struct {
			name string
			sess rss.Session
			want bool
		}{
			{"unconfirmed", unconfirmedSession, true},
			{"confirmed", confirmedSession, false},
		} {
			t.Run(p.target+" "+tt.name, func(t *testing.T) {
				rr, _ := serveConfirm(t, s, p.handler, httptest.NewRequest(http.MethodGet, p.target, nil), &tt.sess)
				if got := strings.Contains(rr.Body.String(), `<span class="chip">Not confirmed</span>`); got != tt.want {
					t.Errorf("Not confirmed tag shown = %v, want %v", got, tt.want)
				}
			})
		}
	}
}

func TestTimelineFlash(t *testing.T) {
	s := newTestServerWith(t, Services{ArticleService: &fakeArticleStore{}, ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}})
	rr := httptest.NewRecorder()
	var flashLeft bool
	s.sessionManager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.sessionManager.Put(r.Context(), "flash", "Thanks, your email address is confirmed.")
		s.homeHandler(w, r)
		flashLeft = s.sessionManager.Exists(r.Context(), "flash")
	})).ServeHTTP(rr, requestWithSession(confirmedSession))

	assertBodyContains(t, rr.Body.String(), `<div class="flash" role="status" data-flash>Thanks, your email address is confirmed.</div>`)
	if flashLeft {
		t.Error("flash is still in the session after the timeline showed it")
	}
}
