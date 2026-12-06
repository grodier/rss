package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/grodier/rss/internal/httpserve"
	"github.com/grodier/rss/internal/metrics"
	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/validator"
)

func (s *Server) recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if err := recover(); err != nil {
				w.Header().Set("Connection", "close")
				s.serverErrorHTML(w, r, panicError{err})
			}
		}()

		next.ServeHTTP(w, r)
	})
}

// redirectToCanonicalHost sends requests for any host but -base-url's to the
// same path there, in production. /healthcheck is served on every host, for
// Render's health checks.
func (s *Server) redirectToCanonicalHost(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.config.Env != "production" || r.URL.Path == "/healthcheck" {
			next.ServeHTTP(w, r)
			return
		}
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		if strings.EqualFold(host, s.canonicalHost) {
			next.ServeHTTP(w, r)
			return
		}
		// 308 keeps the method, so feed readers and form posts follow it.
		http.Redirect(w, r, s.config.BaseURL+r.URL.RequestURI(), http.StatusPermanentRedirect)
	})
}

func (s *Server) commonHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// No form-action: Confirm on a held email posts to our route, which
		// redirects to the publisher's link (heldConfirmHandler), and
		// form-action 'self' would make Chrome block that redirect.
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https:; frame-src https://www.youtube-nocookie.com https://player.vimeo.com")
		w.Header().Set("Referrer-Policy", "origin-when-cross-origin")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "deny")
		w.Header().Set("X-XSS-Protection", "0")
		// Only the canonical host gets here in production (see
		// redirectToCanonicalHost), so no other host is pinned to HTTPS.
		if s.config.Env == "production" {
			w.Header().Set("Strict-Transport-Security", "max-age=31536000")
		}

		next.ServeHTTP(w, r)
	})
}

// logRequest logs every request (see httpserve.LogRequests).
func (s *Server) logRequest(next http.Handler) http.Handler {
	return httpserve.LogRequests(s.logger, s.clientIP)(next)
}

// recordRequest counts every request in the request metrics, by its chi
// route pattern, never its URL, so no IDs or tokens are stored. It runs
// right after logRequest, so recovered panics and CrossOriginProtection's
// 403s are counted.
func (s *Server) recordRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)

		// The router's context is filled in as the request is routed, and
		// still holds the pattern when the handlers return.
		route := ""
		if rctx := chi.RouteContext(r.Context()); rctx != nil {
			route = rctx.RoutePattern()
		}
		if route == "" {
			route = metrics.Unmatched
		}
		s.services.Metrics.Observe(route, r.Method, ww.Status(), time.Since(start), ww.BytesWritten())
	})
}

// serverTiming sends HTML pages with a Server-Timing header giving the
// server's time until the headers were written, so the browser can split
// its time to first byte into server and network. It carries durations
// only.
func (s *Server) serverTiming(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&timingWriter{ResponseWriter: w, start: time.Now()}, r)
	})
}

// timingWriter adds Server-Timing to an HTML response when its headers are
// written.
type timingWriter struct {
	http.ResponseWriter
	start       time.Time
	wroteHeader bool
}

func (w *timingWriter) WriteHeader(code int) {
	// 1xx responses are followed by the real one.
	if !w.wroteHeader && code >= 200 {
		w.wroteHeader = true
		if strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") {
			ms := float64(time.Since(w.start)) / float64(time.Millisecond)
			w.Header().Set("Server-Timing", fmt.Sprintf("app;dur=%.1f", ms))
		}
	}
	w.ResponseWriter.WriteHeader(code)
}

func (w *timingWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (w *timingWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// redirectToLogin sends a logged-out reader to the login page, with a flash
// that says why, and remembers where to bring them back after login
// (popReturnTo): a GET's own page, or for a post the page of this site it
// was sent from, never the post itself, as replaying it as a GET would give
// a 405. A script's request records neither, as it doesn't show the login
// page: when it fails, the script falls back to a navigation or a normal
// submit, which does.
func (s *Server) redirectToLogin(w http.ResponseWriter, r *http.Request) {
	if !scripted(r) {
		ctx := r.Context()
		returnTo := r.URL.RequestURI()
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			returnTo = refererPath(r)
		}
		s.sessionManager.Put(ctx, "returnTo", returnTo)
		flash := "Log in to continue."
		if s.sessionManager.PopBool(ctx, "sessionEnded") {
			flash = "You were logged out. Log in again to continue."
		}
		s.sessionManager.Put(ctx, "flash", flash)
	}
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

func (s *Server) requireAuthentication(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.isAuthenticated(r) {
			s.redirectToLogin(w, r)
			return
		}

		next.ServeHTTP(w, r)
	})
}

// privateCache keeps a page that depends on the session out of every cache:
// no-store on navigations, and private, no-cache on a script's requests,
// since a no-store response to a script makes Chrome drop the page that
// sent it from the back/forward cache. The scripts' fetches ask for no copy
// themselves (cache: "no-store").
func (s *Server) privateCache(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if scripted(r) {
			w.Header().Set("Cache-Control", "private, no-cache")
		} else {
			w.Header().Set("Cache-Control", "no-store")
		}

		next.ServeHTTP(w, r)
	})
}

// emailLink keeps an email link's token, in its URL or its page, out of
// Referer headers and caches. The router applies it to every route an
// email link opens, GET and POST, so every response of those routes gets
// both headers, even one that carries no token.
func (s *Server) emailLink(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Cache-Control", "no-store")

		next.ServeHTTP(w, r)
	})
}

// sessionTouchInterval is how out of date last_seen_at may get before a
// request updates it.
const sessionTouchInterval = 24 * time.Hour

// authenticate loads the logged-in device's session (see startSession) and
// puts it and its user's ID in the request context. Requests without a
// session, or whose session is gone or idle, continue as anonymous.
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		id := s.sessionManager.GetString(ctx, "sessionID")
		if id == "" {
			next.ServeHTTP(w, r)
			return
		}
		if !validator.Matches(id, validator.UUIDRX) {
			s.sessionManager.Remove(ctx, "sessionID")
			next.ServeHTTP(w, r)
			return
		}

		sess, err := s.services.SessionService.Get(ctx, id)
		if errors.Is(err, rss.ErrNoRecord) {
			s.endSession(ctx)
			next.ServeHTTP(w, r)
			return
		}
		if err != nil {
			s.serverErrorHTML(w, r, err)
			return
		}

		idle := time.Since(sess.LastSeenAt)
		if idle > rss.SessionIdleTimeout {
			if err := s.services.SessionService.Delete(ctx, id); err != nil {
				s.logError(r, err)
			}
			s.endSession(ctx)
			next.ServeHTTP(w, r)
			return
		}
		if idle > sessionTouchInterval {
			// Documented upkeep write on any request, GETs included: it's
			// idempotent, changes nothing the user sees, and happens at most
			// once a day per device.
			if err := s.services.SessionService.Touch(ctx, id); err != nil {
				s.logError(r, err)
			}
		}

		ctx = context.WithValue(ctx, authenticatedUserIDContextKey, sess.User.ID)
		ctx = context.WithValue(ctx, authenticatedSessionContextKey, sess)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// endSession forgets a session that was logged out elsewhere or went idle,
// and notes that it ended, for the login page's flash (redirectToLogin) and
// for / to send the reader to log in rather than to the landing page. The
// note is forgotten at the next login (startSession).
func (s *Server) endSession(ctx context.Context) {
	s.sessionManager.Remove(ctx, "sessionID")
	s.sessionManager.Put(ctx, "sessionEnded", true)
}
