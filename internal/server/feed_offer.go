package server

import (
	"cmp"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/grodier/rss/internal/httpserve"
	"github.com/grodier/rss/internal/rss"
)

// feedOffer is a newsletter's offer to follow, instead, the web feed whose
// posts its emails turned out to be: Follow the feed instead, which
// follows the feed, unsubscribes from the emails where it can and unfollows
// the newsletter, and Keep the emails, which dismisses the offer for good.
// The article page shows it at the end of the newsletter's articles, and
// the newsletter's feed page above its posts.
type feedOffer struct {
	NewsletterID string
	Name         string // the reader's name for the newsletter, else its title
	Web          rss.Feed
	WebName      string // the web feed's title, else its site's name
	// FollowsWeb is set when the reader already follows the web feed: the
	// offer only stops the emails.
	FollowsWeb bool
	// Unsubscribe is what happens to the emails: unsubscribed (OneClick),
	// stopped only here (Forwarded), or dropped as they arrive.
	Unsubscribe newsletterUnsubscribe
	ReturnTo    string
}

// feedOfferFor is newsletter's offer for userID, who follows it when
// following is set (a reader who unfollowed it has stopped its emails
// already), shown on the page at returnTo; nil when there's none: it isn't a
// newsletter matched with a web feed, the reader kept the emails, or the web
// feed is gone. The offer is decoration: a store error is logged and shows
// none.
func (s *Server) feedOfferFor(r *http.Request, newsletter rss.Feed, name string, following bool, returnTo string) *feedOffer {
	if !following || !newsletter.OffersFeed() {
		return nil
	}
	userID, _ := s.authenticatedUserID(r)
	web, err := s.services.FeedService.GetVisible(r.Context(), userID, newsletter.SameAsFeedID)
	if err != nil {
		if !errors.Is(err, rss.ErrNoRecord) {
			s.logError(r, err)
		}
		return nil
	}
	if web.IsOwned() || !web.GoneAt.IsZero() {
		return nil
	}
	webName := web.Title
	if webName == "" {
		site, err := s.services.SiteService.GetByID(r.Context(), web.SiteID)
		if err != nil {
			s.logError(r, err)
			return nil
		}
		webName = cmp.Or(siteName(site), web.Url)
	}
	follows, err := s.services.SubscriptionService.SubscribedFeedIDs(r.Context(), userID, []string{web.ID})
	if err != nil {
		s.logError(r, err)
		return nil
	}
	return &feedOffer{
		NewsletterID: newsletter.ID,
		Name:         cmp.Or(name, feedLabel(newsletter)),
		Web:          web,
		WebName:      webName,
		FollowsWeb:   follows[web.ID],
		Unsubscribe:  unsubscribeChoice(newsletter),
		ReturnTo:     returnTo,
	}
}

// feedFollowInsteadHandler is a newsletter's Follow the feed instead: it
// posts the newsletter's one-click unsubscribe when it allows one and isn't
// forwarded (a forwarded newsletter's unsubscribe would be the reader's own
// inbox's), then follows the web feed and unfollows the newsletter, which
// mutes it, in one transaction, and goes to the web feed's page, whose flash
// says what happened to the emails. The unsubscribe is sent outside the
// transaction, as unfollowing does (feedUnsubscribeHandler), and whether or
// not it reaches the sender the reader ends up following the feed.
// Another reader's newsletter, or one matched with no web feed, is a 404.
func (s *Server) feedFollowInsteadHandler(w http.ResponseWriter, r *http.Request) {
	var form returnForm
	feed, ok := s.subscriptionTarget(w, r, &form)
	if !ok {
		return
	}
	if !feed.IsNewsletter() || feed.SameAsFeedID == "" {
		s.notFoundResponse(w, r)
		return
	}
	userID, _ := s.authenticatedUserID(r)
	name := feedLabel(feed)
	if sub, err := s.services.SubscriptionService.Get(r.Context(), userID, feed.ID); err == nil {
		name = cmp.Or(sub.Title, name)
	}

	unsubscribed := false
	if oneClickUnsubscribe(feed) {
		if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(unsubscribeTimeout + 5*time.Second)); err != nil {
			// The post may still finish within WriteTimeout.
			s.logError(r, fmt.Errorf("extend write deadline: %w", err))
		}
		unsubscribed = s.unsubscribeNewsletter(r.Context(), feed)
	}

	web, err := s.services.SubscriptionService.FollowInstead(r.Context(), userID, feed.ID)
	if err != nil {
		if errors.Is(err, rss.ErrNoRecord) {
			s.notFoundResponse(w, r)
		} else {
			s.serverErrorHTML(w, r, err)
		}
		return
	}
	s.sessionManager.Put(r.Context(), "flash", followInsteadFlash(feed, name, feedLabel(web), unsubscribed))
	http.Redirect(w, r, "/feeds/"+web.ID, http.StatusSeeOther)
}

// followInsteadFlash is what Follow the feed instead says on the web feed's
// page, webName, about the newsletter called name: whether its emails were
// unsubscribed from (unfollowing's words when that failed), or, for a forwarded
// one, that they're only stopped here.
func followInsteadFlash(newsletter rss.Feed, name, webName string, unsubscribed bool) string {
	following := "Following " + webName + " instead of the emails."
	switch {
	case newsletter.Forwarded:
		return following + " We'll stop " + name + " here; to stop the emails, unsubscribe from your inbox."
	case unsubscribed:
		return following + " Unsubscribed from " + name + "."
	case oneClickUnsubscribe(newsletter):
		return following + " We couldn't reach " + name + " to unsubscribe, so its emails will be dropped instead."
	}
	return following + " Emails from " + name + " will be dropped when they arrive."
}

// feedKeepEmailsHandler is a newsletter's Keep the emails: the offer to
// follow its web feed instead goes for good, and the reader goes back to
// the page they were on, without it. Another reader's newsletter is a 404.
func (s *Server) feedKeepEmailsHandler(w http.ResponseWriter, r *http.Request) {
	var form returnForm
	feed, ok := s.subscriptionTarget(w, r, &form)
	if !ok {
		return
	}
	if !feed.IsNewsletter() {
		s.notFoundResponse(w, r)
		return
	}
	userID, _ := s.authenticatedUserID(r)
	if err := s.services.SubscriptionService.KeepEmails(r.Context(), userID, feed.ID); err != nil {
		if errors.Is(err, rss.ErrNoRecord) {
			s.notFoundResponse(w, r)
		} else {
			s.serverErrorHTML(w, r, err)
		}
		return
	}
	http.Redirect(w, r, httpserve.SafeReturnPath(form.ReturnTo, "/feeds/"+feed.ID), http.StatusSeeOther)
}
