package server

// PROTOTYPE for #847's design checkpoint: every option for how a waiting
// newsletter confirmation reaches the reader, switched by the "proto" cookie
// (a1, a2, a3, b, bdot, c), with "proto_state" for the states a screenshot
// can't reach by itself (waiting, confirmed). Not for merging: the
// implementation PR keeps only the approved option, loaded by the pages that
// show it rather than by nav.

import (
	"net/http"

	"github.com/grodier/rss/internal/rss"
)

type protoData struct {
	Variant string
	State   string
	Dot     string // "sunrise", or "" for the accent
	Pending []rss.HeldEmail
}

// Confirmations is the waiting newsletter confirmations, whose place is My
// feeds › Newsletters.
func (p *protoData) Confirmations() []rss.HeldEmail {
	var hs []rss.HeldEmail
	for _, h := range p.Pending {
		if h.Kind == rss.HeldConfirmation {
			hs = append(hs, h)
		}
	}
	return hs
}

// Forwarding is whether Gmail's forwarding confirmation waits, whose place
// is Settings › Newsletters.
func (p *protoData) Forwarding() bool {
	for _, h := range p.Pending {
		if h.Kind == rss.HeldForwarding {
			return true
		}
	}
	return false
}

// First is the newest waiting confirmation.
func (p *protoData) First() rss.HeldEmail { return p.Pending[0] }

// Is reports whether the variant is one of vs.
func (p *protoData) Is(vs ...string) bool {
	if p == nil {
		return false
	}
	for _, v := range vs {
		if p.Variant == v {
			return true
		}
	}
	return false
}

func (s *Server) protoNav(r *http.Request, user rss.User) *protoData {
	if user.ID == "" || !s.hasFeature(r, rss.FeatureNewsletters) {
		return nil
	}
	c, err := r.Cookie("proto")
	if err != nil || c.Value == "" {
		return nil
	}
	p := &protoData{Variant: c.Value}
	if st, err := r.Cookie("proto_state"); err == nil {
		p.State = st.Value
	}
	if d, err := r.Cookie("proto_dot"); err == nil {
		p.Dot = d.Value
	}
	held, err := s.services.NewsletterService.HeldEmails(r.Context(), user.ID)
	if err != nil {
		return nil
	}
	for _, h := range held {
		if h.Kind != rss.HeldOther {
			p.Pending = append(p.Pending, h)
		}
	}
	return p
}

// heldConfirmHandler marks the held confirmation done and sends the browser
// on to its link: Confirm as a form posted to a new tab, so every browser
// marks it done (Firefox sends no ping) and nothing needs a script.
func (s *Server) heldConfirmHandler(w http.ResponseWriter, r *http.Request) {
	id, ok := s.uuidParam(w, r, "id")
	if !ok {
		return
	}
	userID := s.nav(r, "").User.ID
	h, err := s.services.NewsletterService.HeldEmail(r.Context(), userID, id)
	if err != nil || h.ActionURL == "" || h.Kind == rss.HeldOther {
		s.notFoundResponse(w, r)
		return
	}
	if err := s.services.NewsletterService.HeldDone(r.Context(), userID, id); err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	http.Redirect(w, r, h.ActionURL, http.StatusSeeOther)
}
