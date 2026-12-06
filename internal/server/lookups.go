package server

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/grodier/rss/internal/discovery"
	"github.com/grodier/rss/internal/ratelimit"
	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/validator"
)

const (
	lookupDoneTTL   = 24 * time.Hour
	lookupFailedTTL = time.Hour
	// lookupRetryCooldown is how soon after a lookup that failed or found no
	// feeds finished its Try again can re-run it. It holds however many
	// readers press it, as it's kept on the lookup's row, so retries can't
	// make the server hammer a site; it's short enough that a reader who
	// presses Try again on reading the failure rarely meets it.
	lookupRetryCooldown = 10 * time.Second
	lookupPollInterval  = 250 * time.Millisecond

	// ownerTimeout bounds the request that resolves a video's link to its
	// channel (discovery.Owner) before the lookup is keyed.
	ownerTimeout = 2 * time.Second
)

// appLinkMessage is shown in place of a lookup for an address on the app
// itself.
const appLinkMessage = "That's a Paper Round link. To follow a shared timeline, paste its link into another feed reader."

type lookupForm struct {
	Q                   string `form:"q"`
	validator.Validator `form:"-"`
}

// lookupCreateHandler queues a lookup of the site the user searched for and
// waits up to s.lookupWait for it to finish, counting the time spent
// resolving a video's link to its channel first (discovery.Owner), so the
// lookup is keyed, cached and shown as the channel's. It redirects to the
// site page if the lookup found one in time, and to the lookup's status page
// otherwise.
func (s *Server) lookupCreateHandler(w http.ResponseWriter, r *http.Request) {
	var form lookupForm
	if err := s.decodePostForm(w, r, &form); err != nil {
		s.formErrorResponse(w, r, err)
		return
	}

	u, err := discovery.ParseInput(form.Q)
	switch {
	case err != nil:
		form.AddFieldError("q", "Enter a website address like example.com")
	case s.isAppLink(u):
		// Refused before the limiter, so it isn't counted.
		form.AddFieldError("q", appLinkMessage)
	}
	if !form.Valid() {
		s.renderLookupForm(w, r, http.StatusUnprocessableEntity, form)
		return
	}

	userID, _ := s.authenticatedUserID(r)
	if ok, retryAfter := s.lookupLimiter.AllowWithRetry(userID); !ok {
		ratelimit.SetRetryAfter(w, retryAfter)
		form.AddFieldError("q", tooManyLookupsMessage(retryAfter))
		s.renderLookupForm(w, r, http.StatusTooManyRequests, form)
		return
	}

	start := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), ownerTimeout)
	u = discovery.Owner(ctx, s.services.Fetcher, u)
	cancel()

	lookup, err := s.services.LookupService.Request(r.Context(), discovery.SiteKey(u), u.String(), discovery.IsHomePage(u), lookupDoneTTL, lookupFailedTTL)
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}

	s.waitAndRedirect(w, r, lookup, s.lookupWait-time.Since(start))
}

// renderLookupForm shows Discover with form, the lookup it refused, and its
// error under the search box.
func (s *Server) renderLookupForm(w http.ResponseWriter, r *http.Request, status int, form lookupForm) {
	data := discoverData{
		Nav:   s.nav(r, "discover"),
		Form:  searchForm(form),
		Flash: s.sessionManager.PopString(r.Context(), "flash"),
		Box:   discoverBox(searchForm(form)),
	}
	if err := s.renderHTML(w, status, "discover.html", data); err != nil {
		s.serverErrorHTML(w, r, err)
	}
}

func tooManyLookupsMessage(retryAfter time.Duration) string {
	return "You've looked up a lot of sites recently. " + ratelimit.TryAgainIn(retryAfter)
}

// lookupRetryHandler is a failed or empty lookup's Try again: it re-runs the
// lookup on the address it ran on, bypassing its cached result, then waits
// and redirects as lookupCreateHandler does. It never re-runs a lookup that
// is in progress or found a site (those redirect to their page), nor one
// that finished less than lookupRetryCooldown ago; those clicks aren't
// counted by the lookup limiter, which every re-run is. Request applies the
// same rules in its one statement, so a race can't get past them (a click
// it doesn't re-run is refunded), except that if the row's address changed
// meanwhile it re-runs on this one at once, as a Look up of it would, and
// that is counted.
func (s *Server) lookupRetryHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := s.uuidParam(w, r, "id")
	if !ok {
		return
	}
	lookup, err := s.services.LookupService.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, rss.ErrNoRecord) {
			s.notFoundResponse(w, r)
		} else {
			s.serverErrorHTML(w, r, err)
		}
		return
	}

	if lookupInProgress(lookup) || lookupFound(lookup) {
		s.redirectToLookup(w, r, lookup)
		return
	}
	if lookupRetryWait(lookup) > 0 {
		s.retryCooldownResponse(w, r, lookup)
		return
	}
	userID, _ := s.authenticatedUserID(r)
	if ok, retryAfter := s.lookupLimiter.AllowWithRetry(userID); !ok {
		ratelimit.SetRetryAfter(w, retryAfter)
		s.renderLookup(w, r, http.StatusTooManyRequests, lookup, tooManyLookupsMessage(retryAfter))
		return
	}

	start := time.Now()
	lookup, err = s.services.LookupService.Request(r.Context(), lookup.SiteKey, lookup.URL, lookup.HomePage, lookupDoneTTL, lookupRetryCooldown)
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	if !lookupInProgress(lookup) {
		// Request kept the result (a race, or the database's clock ahead of
		// ours), so nothing was fetched.
		s.lookupLimiter.Refund(userID)
		if lookupFound(lookup) {
			s.redirectToLookup(w, r, lookup)
		} else {
			s.retryCooldownResponse(w, r, lookup)
		}
		return
	}
	s.waitAndRedirect(w, r, lookup, s.lookupWait-time.Since(start))
}

// lookupRetryWait is how long until Try again can re-run lookup.
func lookupRetryWait(lookup rss.Lookup) time.Duration {
	return lookupRetryCooldown - time.Since(lookup.FinishedAt)
}

// retryCooldownResponse refuses a Try again within lookupRetryCooldown on
// the lookup's page.
func (s *Server) retryCooldownResponse(w http.ResponseWriter, r *http.Request, lookup rss.Lookup) {
	ratelimit.SetRetryAfter(w, max(lookupRetryWait(lookup), time.Second))
	s.renderLookup(w, r, http.StatusTooManyRequests, lookup, "We just checked "+lookup.SiteKey+". Try again in a few seconds.")
}

// waitAndRedirect waits up to wait for lookup to finish (waitForLookup),
// then redirects to its page (redirectToLookup).
func (s *Server) waitAndRedirect(w http.ResponseWriter, r *http.Request, lookup rss.Lookup, wait time.Duration) {
	lookup, err := s.waitForLookup(r, lookup, wait)
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	s.redirectToLookup(w, r, lookup)
}

// redirectToLookup redirects to the site lookup found, else to its status
// page.
func (s *Server) redirectToLookup(w http.ResponseWriter, r *http.Request, lookup rss.Lookup) {
	if lookupFound(lookup) {
		http.Redirect(w, r, "/sites/"+lookup.SiteID, http.StatusSeeOther)
		return
	}
	http.Redirect(w, r, "/lookups/"+lookup.ID, http.StatusSeeOther)
}

// waitForLookup polls lookup until it is done or failed, wait has passed, or
// the request is canceled, and returns its latest state.
func (s *Server) waitForLookup(r *http.Request, lookup rss.Lookup, wait time.Duration) (rss.Lookup, error) {
	deadline := time.Now().Add(wait)
	for lookupInProgress(lookup) {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			break
		}
		t := time.NewTimer(min(lookupPollInterval, remaining))
		select {
		case <-r.Context().Done():
			t.Stop()
			return lookup, nil
		case <-t.C:
		}

		var err error
		lookup, err = s.services.LookupService.GetByID(r.Context(), lookup.ID)
		if err != nil {
			return rss.Lookup{}, err
		}
	}
	return lookup, nil
}

func lookupInProgress(l rss.Lookup) bool {
	return l.Status == rss.LookupPending || l.Status == rss.LookupRunning
}

// lookupFound reports whether l found a site; its result is then kept for
// lookupDoneTTL and Try again never re-runs it.
func lookupFound(l rss.Lookup) bool {
	return l.Status == rss.LookupDone && l.SiteID != ""
}

// lookupHandler shows a lookup's status. While the lookup is in progress
// lookup-status.ts fetches the page again every 2 s (a meta refresh without
// JavaScript); once it has found a site it redirects there.
func (s *Server) lookupHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := s.uuidParam(w, r, "id")
	if !ok {
		return
	}

	lookup, err := s.services.LookupService.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, rss.ErrNoRecord) {
			s.notFoundResponse(w, r)
		} else {
			s.serverErrorHTML(w, r, err)
		}
		return
	}

	if lookupFound(lookup) {
		s.redirectToLookup(w, r, lookup)
		return
	}
	s.renderLookup(w, r, http.StatusOK, lookup, "")
}

// renderLookup shows lookup's status page, with message, a refused Try
// again's reason, if any.
func (s *Server) renderLookup(w http.ResponseWriter, r *http.Request, status int, lookup rss.Lookup, message string) {
	// lookup.Error is internal detail and must never reach the template.
	data := struct {
		Nav        navData
		ID         string
		SiteKey    string
		InProgress bool
		Failed     bool
		Refused    string
		Flash      string
	}{
		Nav:        s.nav(r, "discover"),
		ID:         lookup.ID,
		SiteKey:    lookup.SiteKey,
		InProgress: lookupInProgress(lookup),
		Failed:     lookup.Status == rss.LookupFailed,
		Refused:    message,
		Flash:      s.sessionManager.PopString(r.Context(), "flash"),
	}

	if err := s.renderHTML(w, status, "lookup.html", data); err != nil {
		s.serverErrorHTML(w, r, err)
	}
}
