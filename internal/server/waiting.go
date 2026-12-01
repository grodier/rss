package server

import (
	"net/http"
	"time"

	"github.com/grodier/rss/internal/httpserve"
	"github.com/grodier/rss/internal/rss"
)

// What waits for the reader (#847; "Newsletters" in docs/decisions.md):
// Home's notice, which holds the request to confirm their email address
// and their waiting newsletter confirmations, and ✕, which hides the
// confirmations from it.

// waitingNotice is the notice above the first article on Home, and the
// email part of it on Settings: a labeled frame holding a request per
// part, each a sentence and then its actions.
type waitingNotice struct {
	// Email asks a reader who hasn't confirmed their email address to.
	Email *confirmNotice
	// Newsletters is the waiting newsletter confirmations not yet opened
	// or hidden from Home, newest first; nil on Settings.
	Newsletters []rss.HeldEmail
	// ReturnTo is where ✕ comes back to.
	ReturnTo string
}

// ShownUntil is when the newest confirmation shown arrived, which ✕ sends
// so it hides only what the reader saw (RFC 3339, to the nanosecond).
func (n *waitingNotice) ShownUntil() string {
	return n.Newsletters[0].ReceivedAt.UTC().Format(time.RFC3339Nano)
}

// Others reports whether more than two confirmations wait, which the
// notice says as "and others" rather than a count.
func (n *waitingNotice) Others() bool { return len(n.Newsletters) > 2 }

// waitingNotice returns the notice for the page, nil when nothing waits.
// With newsletters (Home), it adds a reader's waiting confirmations, one
// query for readers with the feature only; a failure to read them is
// logged and leaves the notice without them, as it's decoration.
func (s *Server) waitingNotice(r *http.Request, newsletters bool) *waitingNotice {
	n := &waitingNotice{Email: s.confirmNotice(r), ReturnTo: r.URL.RequestURI()}
	if newsletters && s.hasFeature(r, rss.FeatureNewsletters) {
		userID, _ := s.authenticatedUserID(r)
		held, err := s.services.NewsletterService.WaitingConfirmations(r.Context(), userID)
		if err != nil {
			s.logError(r, err)
		}
		for _, h := range held {
			if !h.Opened() && h.NoticeHiddenAt.IsZero() {
				n.Newsletters = append(n.Newsletters, h)
			}
		}
	}
	if n.Email == nil && len(n.Newsletters) == 0 {
		return nil
	}
	return n
}

// hideNoticeForm is ✕: when the newest confirmation the notice showed
// arrived, and where to go back to.
type hideNoticeForm struct {
	ShownUntil string `form:"shown_until"`
	ReturnTo   string `form:"return_to"`
}

// hideConfirmationNoticeHandler is the notice's ✕: it hides the waiting
// confirmations it showed from Home until another arrives, and goes back
// to its return_to. They still wait in My feeds.
func (s *Server) hideConfirmationNoticeHandler(w http.ResponseWriter, r *http.Request) {
	var form hideNoticeForm
	if err := s.decodePostForm(w, r, &form); err != nil {
		s.formErrorResponse(w, r, err)
		return
	}
	upTo, err := time.Parse(time.RFC3339Nano, form.ShownUntil)
	if err != nil {
		s.errorHTML(w, r, http.StatusBadRequest, "Bad request", "That button isn't valid. Go back and reload the page.")
		return
	}
	userID, _ := s.authenticatedUserID(r)
	if err := s.services.NewsletterService.HideConfirmationNotice(r.Context(), userID, upTo); err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	s.sessionManager.Put(r.Context(), "flash", "Hidden from Home. They still wait in My feeds.")
	http.Redirect(w, r, httpserve.SafeReturnPath(form.ReturnTo, "/"), http.StatusSeeOther)
}

// waitingRowView is a waiting confirmation as My feeds lists it, with
// where Dismiss comes back to.
type waitingRowView struct {
	Held     rss.HeldEmail
	ReturnTo string
}
