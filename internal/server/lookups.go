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
	lookupDoneTTL      = 24 * time.Hour
	lookupFailedTTL    = time.Hour
	lookupPollInterval = 250 * time.Millisecond

	// ownerTimeout bounds the request that resolves a video's link to its
	// channel (discovery.Owner) before the lookup is keyed.
	ownerTimeout = 2 * time.Second
)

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
		data := discoverData{
			Nav:   s.nav(r, "discover"),
			Form:  searchForm(form),
			Flash: s.sessionManager.PopString(r.Context(), "flash"),
			Box:   discoverBox(searchForm(form)),
		}
		if err := s.renderHTML(w, http.StatusUnprocessableEntity, "discover.html", data); err != nil {
			s.serverErrorHTML(w, r, err)
		}
		return
	}

	userID, _ := s.authenticatedUserID(r)
	if ok, retryAfter := s.lookupLimiter.AllowWithRetry(userID); !ok {
		ratelimit.SetRetryAfter(w, retryAfter)
		s.tooManyLookupsResponse(w, r)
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

	lookup, err = s.waitForLookup(r, lookup, s.lookupWait-time.Since(start))
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}

	if lookup.Status == rss.LookupDone && lookup.SiteID != "" {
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

	if lookup.Status == rss.LookupDone && lookup.SiteID != "" {
		http.Redirect(w, r, "/sites/"+lookup.SiteID, http.StatusSeeOther)
		return
	}

	// lookup.Error is internal detail and must never reach the template.
	data := struct {
		Nav        navData
		ID         string
		SiteKey    string
		InProgress bool
		Failed     bool
		Flash      string
	}{
		Nav:        s.nav(r, "discover"),
		ID:         lookup.ID,
		SiteKey:    lookup.SiteKey,
		InProgress: lookupInProgress(lookup),
		Failed:     lookup.Status == rss.LookupFailed,
		Flash:      s.sessionManager.PopString(r.Context(), "flash"),
	}

	if err := s.renderHTML(w, http.StatusOK, "lookup.html", data); err != nil {
		s.serverErrorHTML(w, r, err)
	}
}
