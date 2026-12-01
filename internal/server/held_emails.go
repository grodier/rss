package server

import (
	"errors"
	"html/template"
	"net/http"

	"github.com/grodier/rss/internal/httpserve"
	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/sanitize"
)

// Mail held for the reader on Settings › Newsletters (#833; "Newsletters" in
// docs/decisions.md): a held email's page, Confirm and Dismiss,
// Follow sender, Block, and the Blocked senders page.

// heldEmailPage is a held email's page.
type heldEmailPage struct {
	Nav   navData
	Flash string
	Held  rss.HeldEmail
	Body  template.HTML // the email's HTML through sanitize.Email
	// Debug is the debug panel's fields, in debug mode.
	Debug []debugField
}

// heldEmailHandler shows a held email like an article, with what can be
// done about it: Confirm for a confirmation, Follow sender, Block, or Go to
// its feed. A held email that's done, expired or another reader's is a 404.
func (s *Server) heldEmailHandler(w http.ResponseWriter, r *http.Request) {
	h, ok := s.heldEmail(w, r)
	if !ok {
		return
	}
	nav := s.nav(r, "settings")
	data := heldEmailPage{
		Nav:   nav,
		Flash: s.sessionManager.PopString(r.Context(), "flash"),
		Held:  h,
		Body:  sanitize.Email(h.Content, h.Subject).HTML,
	}
	if nav.Debug {
		data.Debug = heldDebugFields(h)
	}
	if err := s.renderHTML(w, http.StatusOK, "settings_newsletter_held.html", data); err != nil {
		s.serverErrorHTML(w, r, err)
	}
}

// heldEmail returns the reader's held email the URL's {id} names. If ok is
// false it has already answered: 404 for an id that isn't a UUID, or a held
// email that's done, expired, another reader's, or doesn't exist.
func (s *Server) heldEmail(w http.ResponseWriter, r *http.Request) (rss.HeldEmail, bool) {
	id, ok := s.uuidParam(w, r, "id")
	if !ok {
		return rss.HeldEmail{}, false
	}
	userID, _ := s.authenticatedUserID(r)
	h, err := s.services.NewsletterService.HeldEmail(r.Context(), userID, id)
	switch {
	case errors.Is(err, rss.ErrNoRecord):
		s.notFoundResponse(w, r)
		return rss.HeldEmail{}, false
	case err != nil:
		s.serverErrorHTML(w, r, err)
		return rss.HeldEmail{}, false
	}
	return h, true
}

// heldDoneHandler is Dismiss: it marks a held email done, which takes it
// off every list, and goes back to its return_to. Done twice (a double
// submit, a second tab) is fine. A confirmation's flash says how to undo
// it, since ignoring a double opt-in link is refusing it.
func (s *Server) heldDoneHandler(w http.ResponseWriter, r *http.Request) {
	var form returnForm
	if err := s.decodePostForm(w, r, &form); err != nil {
		s.formErrorResponse(w, r, err)
		return
	}
	id, ok := s.uuidParam(w, r, "id")
	if !ok {
		return
	}
	userID, _ := s.authenticatedUserID(r)
	h, err := s.services.NewsletterService.HeldDone(r.Context(), userID, id)
	switch {
	case errors.Is(err, rss.ErrNoRecord):
		s.notFoundResponse(w, r)
		return
	case err != nil:
		s.serverErrorHTML(w, r, err)
		return
	}
	flash := "Dismissed."
	if h.Kind == rss.HeldConfirmation {
		flash = "Dismissed " + h.Name() + ". Sign up again if you change your mind."
	}
	s.sessionManager.Put(r.Context(), "flash", flash)
	http.Redirect(w, r, httpserve.SafeReturnPath(form.ReturnTo, "/settings/newsletters"), http.StatusSeeOther)
}

// heldConfirmHandler is Confirm, a form posted to a new tab: it records the
// press and sends the tab on to the email's link, the stored ActionURL,
// never one from the form, without a Referer (as the link's noreferrer
// did). We never open the link ourselves. A newsletter confirmation is
// only recorded as opened, since the reader may not finish on the
// publisher's page: it waits until its newsletter arrives, or for
// rss.HeldOpenedFor (#847). Gmail's forwarding confirmation is done once
// opened, as nothing arrives to show it worked; pressed again, from a tab
// left open, it still goes to the link. It replaces the link's ping, which
// Firefox never sent.
func (s *Server) heldConfirmHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := s.uuidParam(w, r, "id")
	if !ok {
		return
	}
	userID, _ := s.authenticatedUserID(r)
	store := s.services.NewsletterService
	h, err := store.HeldEmail(r.Context(), userID, id)
	switch {
	case err == nil && h.Kind == rss.HeldOther:
		err = rss.ErrNoRecord // nothing to confirm
	case err == nil && h.Kind == rss.HeldConfirmation:
		err = store.HeldOpened(r.Context(), userID, id)
	case err == nil, errors.Is(err, rss.ErrNoRecord):
		// Forwarding's first press, or a held email already done.
		h, err = store.HeldDone(r.Context(), userID, id)
	}
	switch {
	case errors.Is(err, rss.ErrNoRecord):
		s.notFoundResponse(w, r)
		return
	case err != nil:
		s.serverErrorHTML(w, r, err)
		return
	}
	if h.Kind == rss.HeldOther || h.ActionURL == "" {
		s.notFoundResponse(w, r)
		return
	}
	w.Header().Set("Referrer-Policy", "no-referrer")
	http.Redirect(w, r, h.ActionURL, http.StatusSeeOther)
}

// heldFollowHandler is Follow sender: it makes and follows the sender's
// feed, with the email as its first article, and goes to the feed.
func (s *Server) heldFollowHandler(w http.ResponseWriter, r *http.Request) {
	h, ok := s.heldEmail(w, r)
	if !ok {
		return
	}
	userID, _ := s.authenticatedUserID(r)
	feedID, err := s.services.NewsletterService.FollowHeld(r.Context(), userID, h.ID)
	switch {
	case errors.Is(err, rss.ErrNoRecord):
		s.notFoundResponse(w, r)
		return
	case errors.Is(err, rss.ErrCannotFollow):
		s.sessionManager.Put(r.Context(), "flash", "You can't follow this sender.")
		http.Redirect(w, r, "/settings/newsletters/held/"+h.ID, http.StatusSeeOther)
		return
	case err != nil:
		s.serverErrorHTML(w, r, err)
		return
	}
	s.sessionManager.Put(r.Context(), "flash", "Following "+h.Name()+". Their mail now arrives in your timeline.")
	http.Redirect(w, r, "/feeds/"+feedID, http.StatusSeeOther)
}

// heldBlockHandler is Block: it blocks the sender, deleting their held
// mail, and goes back to its return_to. A sender with a feed is stopped by
// unfollowing it, so Block goes to the feed instead.
func (s *Server) heldBlockHandler(w http.ResponseWriter, r *http.Request) {
	var form returnForm
	if err := s.decodePostForm(w, r, &form); err != nil {
		s.formErrorResponse(w, r, err)
		return
	}
	h, ok := s.heldEmail(w, r)
	if !ok {
		return
	}
	userID, _ := s.authenticatedUserID(r)
	err := s.services.NewsletterService.BlockHeld(r.Context(), userID, h.ID)
	switch {
	case errors.Is(err, rss.ErrNoRecord):
		s.notFoundResponse(w, r)
		return
	case errors.Is(err, rss.ErrSenderHasFeed) && h.FeedID != "":
		http.Redirect(w, r, "/feeds/"+h.FeedID, http.StatusSeeOther)
		return
	case errors.Is(err, rss.ErrSenderHasFeed):
		// The feed was made since the email was loaded: its page now says so.
		http.Redirect(w, r, "/settings/newsletters/held/"+h.ID, http.StatusSeeOther)
		return
	case errors.Is(err, rss.ErrCannotBlock):
		s.sessionManager.Put(r.Context(), "flash", "You can't block this sender.")
		http.Redirect(w, r, "/settings/newsletters/held/"+h.ID, http.StatusSeeOther)
		return
	case err != nil:
		s.serverErrorHTML(w, r, err)
		return
	}
	s.sessionManager.Put(r.Context(), "flash", "Blocked "+h.Name()+". Their mail won't reach you.")
	back := httpserve.SafeReturnPath(form.ReturnTo, "/settings/newsletters")
	if back == "/settings/newsletters/held/"+h.ID {
		back = "/settings/newsletters" // its page is gone with its mail
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// blockedPage is the Blocked senders page.
type blockedPage struct {
	Nav        navData
	Flash      string
	Blocked    []rss.BlockedSender
	Unfollowed []rss.Feed // newsletters the reader unfollowed, whose mail is muted
}

// blockedSendersHandler lists the reader's blocked senders, with Unblock,
// and the newsletters they unfollowed, with Follow again, so either can be
// undone from one place.
func (s *Server) blockedSendersHandler(w http.ResponseWriter, r *http.Request) {
	nav := s.nav(r, "settings")
	blocked, err := s.services.NewsletterService.BlockedSenders(r.Context(), nav.User.ID)
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	unfollowed, err := s.services.NewsletterService.UnfollowedNewsletters(r.Context(), nav.User.ID)
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	data := blockedPage{
		Nav:        nav,
		Flash:      s.sessionManager.PopString(r.Context(), "flash"),
		Blocked:    blocked,
		Unfollowed: unfollowed,
	}
	if err := s.renderHTML(w, http.StatusOK, "settings_newsletters_blocked.html", data); err != nil {
		s.serverErrorHTML(w, r, err)
	}
}

// unblockForm is Unblock's form.
type unblockForm struct {
	Sender string `form:"sender"`
}

// unblockHandler removes a sender from the reader's blocks and goes back to
// the Blocked senders page.
func (s *Server) unblockHandler(w http.ResponseWriter, r *http.Request) {
	var form unblockForm
	if err := s.decodePostForm(w, r, &form); err != nil {
		s.formErrorResponse(w, r, err)
		return
	}
	if form.Sender != "" {
		userID, _ := s.authenticatedUserID(r)
		if err := s.services.NewsletterService.Unblock(r.Context(), userID, form.Sender); err != nil {
			s.serverErrorHTML(w, r, err)
			return
		}
		s.sessionManager.Put(r.Context(), "flash", "Unblocked "+form.Sender+".")
	}
	http.Redirect(w, r, "/settings/newsletters/blocked", http.StatusSeeOther)
}
