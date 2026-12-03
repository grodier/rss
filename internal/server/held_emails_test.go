package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/grodier/rss/internal/rss"
)

const (
	heldConfirmID = "c0000000-0000-4000-8000-000000000001"
	heldOtherID   = "c0000000-0000-4000-8000-000000000002"
	heldFeedID    = "c0000000-0000-4000-8000-000000000003"
	heldOthersID  = "c0000000-0000-4000-8000-000000000004" // another reader's
)

// heldStore holds a confirmation, other mail, and other mail from a
// sender with a feed for newsletterSession's reader, and another reader's
// email.
func heldStore() *fakeNewsletterStore {
	reader := newsletterSession.User.ID
	now := time.Now()
	return &fakeNewsletterStore{held: map[string]rss.HeldEmail{
		heldConfirmID: {ID: heldConfirmID, UserID: reader, Kind: rss.HeldConfirmation, Sender: "ledger@substack.com",
			FromName: "The Morning Ledger", FromAddress: "ledger@substack.com", Subject: "Confirm your subscription",
			Content: "<p>Please confirm.</p>", ActionURL: "https://www.ledger.substack.com/confirm?t=1", ReceivedAt: now},
		heldOtherID: {ID: heldOtherID, UserID: reader, Kind: rss.HeldOther, Sender: "jordan@friends.example",
			FromName: "Jordan", FromAddress: "jordan@friends.example", Subject: "Lunch next week?",
			Content: "<p>Free Tuesday?</p><script>alert(1)</script>", Reason: "No unsubscribe header; verdict=pass", ReceivedAt: now.Add(-time.Hour)},
		heldFeedID: {ID: heldFeedID, UserID: reader, Kind: rss.HeldOther, Sender: "news@saas.example",
			FromAddress: "news@saas.example", Subject: "Your invoice", FeedID: "f0000000-0000-4000-8000-000000000001", ReceivedAt: now.Add(-2 * time.Hour)},
		heldOthersID: {ID: heldOthersID, UserID: "someone-else", Kind: rss.HeldOther, Sender: "x@x.example", FromAddress: "x@x.example", Subject: "Not yours"},
	}}
}

// heldRequest is a request to path with the URL's {id} set to id.
func heldRequest(method, path, id string, form url.Values) *http.Request {
	var req *http.Request
	if method == http.MethodGet {
		req = httptest.NewRequest(method, path, nil)
	} else {
		req = postFormRequest(path, form)
	}
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	return req.WithContext(context.WithValue(req.Context(), chi.RouteCtxKey, rctx))
}

func TestHeldRoutesNeedTheFeature(t *testing.T) {
	without := newsletterSession
	without.User.Features = 0
	store := heldStore()
	s := newsletterServer(t, store)
	routes := []struct {
		h    http.HandlerFunc
		req  *http.Request
		name string
	}{
		{s.heldEmailHandler, heldRequest(http.MethodGet, "/settings/newsletters/held/x", heldOtherID, nil), "held email"},
		{s.heldDoneHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/done", heldOtherID, nil), "done"},
		{s.heldConfirmHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/confirm", heldConfirmID, nil), "confirm"},
		{s.hideConfirmationNoticeHandler, postFormRequest("/settings/newsletters/notice/hide", url.Values{}), "hide notice"},
		{s.heldFollowHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/follow", heldOtherID, nil), "follow"},
		{s.heldBlockHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/block", heldOtherID, nil), "block"},
		{s.blockedSendersHandler, httptest.NewRequest(http.MethodGet, "/settings/newsletters/blocked", nil), "blocked"},
		{s.unblockHandler, postFormRequest("/settings/newsletters/blocked/unblock", url.Values{"sender": {"a@b.example"}}), "unblock"},
	}
	for _, rt := range routes {
		if rr, _ := serveNewsletters(t, s, rt.h, rt.req, without); rr.Code != http.StatusNotFound {
			t.Errorf("%s without the feature: %d, want 404", rt.name, rr.Code)
		}
	}
	if len(store.done) != 0 || len(store.unblocked) != 0 || len(store.opened) != 0 || len(store.hid) != 0 {
		t.Errorf("a reader without the feature changed held mail: done %v, unblocked %v, opened %v, hid %v", store.done, store.unblocked, store.opened, store.hid)
	}
}

func TestHeldEmailAnotherReaders(t *testing.T) {
	store := heldStore()
	s := newsletterServer(t, store)
	for _, id := range []string{heldOthersID, "c0000000-0000-4000-8000-0000000000ff", "not-a-uuid"} {
		get, _ := serveNewsletters(t, s, s.heldEmailHandler, heldRequest(http.MethodGet, "/settings/newsletters/held/x", id, nil), newsletterSession)
		done, _ := serveNewsletters(t, s, s.heldDoneHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/done", id, url.Values{}), newsletterSession)
		follow, _ := serveNewsletters(t, s, s.heldFollowHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/follow", id, url.Values{}), newsletterSession)
		block, _ := serveNewsletters(t, s, s.heldBlockHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/block", id, url.Values{}), newsletterSession)
		confirm, _ := serveNewsletters(t, s, s.heldConfirmHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/confirm", id, url.Values{}), newsletterSession)
		for name, rr := range map[string]*httptest.ResponseRecorder{"GET": get, "done": done, "follow": follow, "block": block, "confirm": confirm} {
			if rr.Code != http.StatusNotFound {
				t.Errorf("%s of %s: %d, want 404", name, id, rr.Code)
			}
		}
	}
	if len(store.done) != 0 || len(store.opened) != 0 {
		t.Errorf("done %v, opened %v", store.done, store.opened)
	}
}

func TestSettingsNewslettersHeldSections(t *testing.T) {
	store := heldStore()
	store.currentFn = addressOf("sam.k7x2m9")
	s := newsletterServer(t, store)
	rr, _ := serveNewsletters(t, s, s.settingsNewslettersHandler, httptest.NewRequest(http.MethodGet, "/settings/newsletters", nil), newsletterSession)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d", rr.Code)
	}
	body := rr.Body.String()
	assertBodyContains(t, body, "Waiting for you", "Other mail", "Confirm your subscription", "Lunch next week?",
		`href="/settings/newsletters/blocked"`, `href="/settings/newsletters/held/`+heldOtherID+`"`)
	if strings.Contains(body, "Not yours") {
		t.Error("the page lists another reader's mail")
	}
	// A confirmation's row opens its page, which has Confirm, and says
	// what it's waiting for.
	assertBodyContains(t, body, `href="/settings/newsletters/held/`+heldConfirmID+`"`, "Confirm your subscription")
	if strings.Index(body, "Confirm your subscription") > strings.Index(body, "Lunch next week?") {
		t.Error("Other mail comes before Waiting for you")
	}
}

func TestSettingsNewslettersNothingHeld(t *testing.T) {
	store := &fakeNewsletterStore{currentFn: addressOf("sam.k7x2m9")}
	s := newsletterServer(t, store)
	rr, _ := serveNewsletters(t, s, s.settingsNewslettersHandler, httptest.NewRequest(http.MethodGet, "/settings/newsletters", nil), newsletterSession)
	body := rr.Body.String()
	assertBodyContains(t, body, "Waiting for you", "Other mail", `href="/settings/newsletters/blocked"`)
	if strings.Contains(body, "/settings/newsletters/held/") {
		t.Error("an empty page links to held mail")
	}
}

func TestHeldEmailPage(t *testing.T) {
	s := newsletterServer(t, heldStore())
	rr, _ := serveNewsletters(t, s, s.heldEmailHandler, heldRequest(http.MethodGet, "/settings/newsletters/held/x", heldOtherID, nil), newsletterSession)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d", rr.Code)
	}
	body := rr.Body.String()
	assertBodyContains(t, body, "Lunch next week?", "Free Tuesday?", "jordan@friends.example",
		`action="/settings/newsletters/held/`+heldOtherID+`/follow"`,
		`action="/settings/newsletters/held/`+heldOtherID+`/block"`,
		// Other mail can be dismissed without blocking its sender.
		`action="/settings/newsletters/held/`+heldOtherID+`/done"`)
	if strings.Contains(body, "<script>alert") {
		t.Error("the email's HTML isn't sanitized")
	}
	if strings.Contains(body, "No unsubscribe header") {
		t.Error("the reason shows outside debug mode")
	}

	// A sender with a feed offers Go to its feed, not Block or Follow sender.
	rr, _ = serveNewsletters(t, s, s.heldEmailHandler, heldRequest(http.MethodGet, "/settings/newsletters/held/x", heldFeedID, nil), newsletterSession)
	body = rr.Body.String()
	assertBodyContains(t, body, `href="/feeds/f0000000-0000-4000-8000-000000000001"`, `action="/settings/newsletters/held/`+heldFeedID+`/done"`)
	if strings.Contains(body, "/block\"") || strings.Contains(body, "/follow\"") {
		t.Error("a sender with a feed is offered Block or Follow sender")
	}
}

func TestHeldEmailConfirmation(t *testing.T) {
	s := newsletterServer(t, heldStore())
	rr, _ := serveNewsletters(t, s, s.heldEmailHandler, heldRequest(http.MethodGet, "/settings/newsletters/held/x", heldConfirmID, nil), newsletterSession)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d", rr.Code)
	}
	body := rr.Body.String()
	// Confirm names its host and posts to our route in a new tab, which
	// records it and goes on to the link; Dismiss and Block are offered.
	assertBodyContains(t, body,
		`<form action="/settings/newsletters/held/`+heldConfirmID+`/confirm" method="post" target="_blank" rel="noopener noreferrer">`,
		"Confirm on ledger.substack.com ↗",
		`action="/settings/newsletters/held/`+heldConfirmID+`/done"`,
		`action="/settings/newsletters/held/`+heldConfirmID+`/block"`)
	if strings.Contains(body, "ping=") || strings.Contains(body, `href="https://www.ledger.substack.com`) {
		t.Error("the page links to the confirmation's link itself")
	}
	// Confirming is how a confirmation's newsletter is followed.
	if strings.Contains(body, "/follow\"") {
		t.Error("a confirmation offers Follow sender")
	}
}

func TestHeldEmailUnverified(t *testing.T) {
	store := heldStore()
	h := store.held[heldOtherID]
	h.Unverified = true
	store.held[heldOtherID] = h
	s := newsletterServer(t, store)
	rr, _ := serveNewsletters(t, s, s.heldEmailHandler, heldRequest(http.MethodGet, "/settings/newsletters/held/x", heldOtherID, nil), newsletterSession)
	body := rr.Body.String()
	assertBodyContains(t, body, "We couldn't verify who sent this", `action="/settings/newsletters/held/`+heldOtherID+`/done"`)
	// Its From may be a real sender's: no Follow sender or Block.
	if strings.Contains(body, "/follow\"") || strings.Contains(body, "/block\"") {
		t.Error("unverified mail offers Follow sender or Block")
	}

	// Forged mail claiming a followed newsletter's sender isn't vouched for.
	f := store.held[heldFeedID]
	f.Unverified = true
	store.held[heldFeedID] = f
	rr, _ = serveNewsletters(t, s, s.heldEmailHandler, heldRequest(http.MethodGet, "/settings/newsletters/held/x", heldFeedID, nil), newsletterSession)
	body = rr.Body.String()
	if strings.Contains(body, "Go to its feed") || strings.Contains(body, "newsletter you follow") {
		t.Error("unverified mail is presented as a followed newsletter's")
	}
}

func TestHeldDismiss(t *testing.T) {
	store := heldStore()
	s := newsletterServer(t, store)
	dismiss := func(id, returnTo string) (*httptest.ResponseRecorder, string) {
		return serveNewsletters(t, s, s.heldDoneHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/done", id, url.Values{"return_to": {returnTo}}), newsletterSession)
	}

	// Other mail: back to return_to, saying so.
	rr, flash := dismiss(heldOtherID, "/settings/newsletters")
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/settings/newsletters" || flash != "Dismissed." {
		t.Errorf("dismiss: %d to %q, flash %q; want 303 to /settings/newsletters saying so", rr.Code, rr.Header().Get("Location"), flash)
	}
	// A confirmation: its flash says how to undo it, and My feeds' Dismiss
	// comes back to My feeds.
	rr, flash = dismiss(heldConfirmID, "/feeds?kind=newsletters")
	if want := "Dismissed The Morning Ledger. Sign up again if you change your mind."; flash != want || rr.Header().Get("Location") != "/feeds?kind=newsletters" {
		t.Errorf("dismiss a confirmation: to %q, flash %q; want /feeds?kind=newsletters, %q", rr.Header().Get("Location"), flash, want)
	}
	if want := []string{heldOtherID, heldConfirmID}; !slices.Equal(store.done, want) {
		t.Errorf("done = %v, want %v", store.done, want)
	}
	// Done twice (a double submit, a second tab) goes back as the first.
	if rr, _ := dismiss(heldConfirmID, "/feeds?kind=newsletters"); rr.Code != http.StatusSeeOther {
		t.Errorf("dismissed twice: %d, want 303", rr.Code)
	}
	// An unsafe return_to goes to the page.
	rr, _ = dismiss(heldOtherID, "https://evil.example/")
	if rr.Header().Get("Location") != "/settings/newsletters" {
		t.Errorf("unsafe return_to: to %q", rr.Header().Get("Location"))
	}
}

func TestHeldConfirm(t *testing.T) {
	store := heldStore()
	forwardingID := "c0000000-0000-4000-8000-000000000005"
	store.held[forwardingID] = rss.HeldEmail{ID: forwardingID, UserID: newsletterSession.User.ID, Kind: rss.HeldForwarding,
		Sender: "forwarding-noreply@google.com", FromAddress: "forwarding-noreply@google.com", ActionURL: "https://mail-settings.google.com/mail/vf-1"}
	s := newsletterServer(t, store)
	confirm := func(id string) *httptest.ResponseRecorder {
		rr, _ := serveNewsletters(t, s, s.heldConfirmHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/confirm", id, url.Values{}), newsletterSession)
		return rr
	}

	// A newsletter's confirmation: recorded as opened, not done, and on to
	// its stored link.
	rr := confirm(heldConfirmID)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "https://www.ledger.substack.com/confirm?t=1" {
		t.Errorf("confirm: %d to %q, want 303 to the confirmation's link", rr.Code, rr.Header().Get("Location"))
	}
	// The publisher isn't told the reader came from Paper Round.
	if got := rr.Header().Get("Referrer-Policy"); got != "no-referrer" {
		t.Errorf("Referrer-Policy = %q, want no-referrer", got)
	}
	if !slices.Equal(store.opened, []string{heldConfirmID}) || len(store.done) != 0 {
		t.Errorf("opened %v, done %v; want it opened only", store.opened, store.done)
	}
	// Gmail's forwarding confirmation: done, as nothing arrives to show it
	// worked.
	if rr := confirm(forwardingID); rr.Header().Get("Location") != "https://mail-settings.google.com/mail/vf-1" || !slices.Equal(store.done, []string{forwardingID}) {
		t.Errorf("confirm forwarding: to %q, done %v", rr.Header().Get("Location"), store.done)
	}
	// Pressed again from a tab left open, after it's done: still the link.
	if rr := confirm(forwardingID); rr.Header().Get("Location") != "https://mail-settings.google.com/mail/vf-1" {
		t.Errorf("confirm forwarding again: %d to %q, want the link", rr.Code, rr.Header().Get("Location"))
	}
	// Other mail has nothing to confirm, and isn't dismissed by trying.
	done := len(store.done)
	if rr := confirm(heldOtherID); rr.Code != http.StatusNotFound || len(store.done) != done {
		t.Errorf("confirm other mail: %d, done %v; want 404 and nothing done", rr.Code, store.done)
	}
}

// TestHeldEmailOpened checks that a confirmation already opened says so,
// and offers to open it again.
func TestHeldEmailOpened(t *testing.T) {
	store := heldStore()
	h := store.held[heldConfirmID]
	h.OpenedAt = time.Now()
	store.held[heldConfirmID] = h
	s := newsletterServer(t, store)
	rr, _ := serveNewsletters(t, s, s.heldEmailHandler, heldRequest(http.MethodGet, "/settings/newsletters/held/x", heldConfirmID, nil), newsletterSession)
	assertBodyContains(t, rr.Body.String(), "You opened its link", "Open it again on ledger.substack.com ↗")
}

func TestHeldFollow(t *testing.T) {
	store := heldStore()
	store.followFn = func(ctx context.Context, userID, id string) (string, error) {
		if id != heldOtherID {
			return "", rss.ErrCannotFollow
		}
		return "f0000000-0000-4000-8000-000000000009", nil
	}
	s := newsletterServer(t, store)
	rr, flash := serveNewsletters(t, s, s.heldFollowHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/follow", heldOtherID, url.Values{}), newsletterSession)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/feeds/f0000000-0000-4000-8000-000000000009" {
		t.Errorf("follow: %d to %q, want 303 to the new feed", rr.Code, rr.Header().Get("Location"))
	}
	if !strings.Contains(flash, "Following Jordan") {
		t.Errorf("flash = %q", flash)
	}
	rr, flash = serveNewsletters(t, s, s.heldFollowHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/follow", heldConfirmID, url.Values{}), newsletterSession)
	if rr.Code != http.StatusSeeOther || flash != "You can't follow this sender." {
		t.Errorf("follow refused: %d, flash %q", rr.Code, flash)
	}
}

func TestHeldBlock(t *testing.T) {
	store := heldStore()
	var blocked []string
	store.blockFn = func(ctx context.Context, userID, id string) error {
		if store.held[id].FeedID != "" {
			return rss.ErrSenderHasFeed
		}
		blocked = append(blocked, id)
		return nil
	}
	s := newsletterServer(t, store)
	// From the email's page, back to Settings › Newsletters, as the page is
	// gone with the sender's mail.
	rr, flash := serveNewsletters(t, s, s.heldBlockHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/block", heldOtherID, url.Values{"return_to": {"/settings/newsletters/held/" + heldOtherID}}), newsletterSession)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/settings/newsletters" {
		t.Errorf("block: %d to %q", rr.Code, rr.Header().Get("Location"))
	}
	if len(blocked) != 1 || !strings.Contains(flash, "Blocked Jordan") {
		t.Errorf("blocked %v, flash %q", blocked, flash)
	}
	// A sender with a feed goes to the feed.
	rr, _ = serveNewsletters(t, s, s.heldBlockHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/block", heldFeedID, url.Values{}), newsletterSession)
	if rr.Header().Get("Location") != "/feeds/f0000000-0000-4000-8000-000000000001" {
		t.Errorf("block of a sender with a feed: to %q, want its feed", rr.Header().Get("Location"))
	}
	// A feed made since the email was loaded: back to the email's page,
	// which now offers it.
	store.blockFn = func(ctx context.Context, userID, id string) error { return rss.ErrSenderHasFeed }
	rr, _ = serveNewsletters(t, s, s.heldBlockHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/block", heldOtherID, url.Values{}), newsletterSession)
	if want := "/settings/newsletters/held/" + heldOtherID; rr.Header().Get("Location") != want {
		t.Errorf("block racing a new feed: to %q, want %q", rr.Header().Get("Location"), want)
	}
	// Unverified mail or the reader's own can't be blocked.
	store.blockFn = func(ctx context.Context, userID, id string) error { return rss.ErrCannotBlock }
	rr, flash = serveNewsletters(t, s, s.heldBlockHandler, heldRequest(http.MethodPost, "/settings/newsletters/held/x/block", heldOtherID, url.Values{}), newsletterSession)
	if rr.Code != http.StatusSeeOther || flash != "You can't block this sender." {
		t.Errorf("block refused: %d, flash %q", rr.Code, flash)
	}
}

func TestBlockedSendersPage(t *testing.T) {
	store := &fakeNewsletterStore{
		blocked:    []rss.BlockedSender{{Sender: "deals@coupons.example", BlockedAt: time.Now()}},
		unfollowed: []rss.Feed{{ID: "f0000000-0000-4000-8000-000000000002", Title: "The Daily Brief", Kind: rss.FeedKindNewsletter, OwnerID: newsletterSession.User.ID, Sender: "brief@daily.example", SenderAddress: "brief@daily.example"}},
	}
	s := newsletterServer(t, store)
	rr, _ := serveNewsletters(t, s, s.blockedSendersHandler, httptest.NewRequest(http.MethodGet, "/settings/newsletters/blocked", nil), newsletterSession)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d", rr.Code)
	}
	assertBodyContains(t, rr.Body.String(), "deals@coupons.example", `action="/settings/newsletters/blocked/unblock"`,
		"The Daily Brief", `action="/feeds/f0000000-0000-4000-8000-000000000002/subscribe"`)

	// Nothing blocked or unfollowed.
	s = newsletterServer(t, &fakeNewsletterStore{})
	rr, _ = serveNewsletters(t, s, s.blockedSendersHandler, httptest.NewRequest(http.MethodGet, "/settings/newsletters/blocked", nil), newsletterSession)
	if body := rr.Body.String(); strings.Contains(body, "/unblock") || strings.Contains(body, "/subscribe") {
		t.Error("an empty page offers Unblock or Follow again")
	}

	// Unblock goes back to the page.
	rr, flash := serveNewsletters(t, s, s.unblockHandler, postFormRequest("/settings/newsletters/blocked/unblock", url.Values{"sender": {"deals@coupons.example"}}), newsletterSession)
	if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/settings/newsletters/blocked" || !strings.Contains(flash, "deals@coupons.example") {
		t.Errorf("unblock: %d to %q, flash %q", rr.Code, rr.Header().Get("Location"), flash)
	}
}
