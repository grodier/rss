package newsletter

import (
	"strings"
	"testing"
	"time"

	"github.com/grodier/rss/internal/rss"
)

// decide decides the fixture name for the test reader, received now.
func decide(t *testing.T, name string) rss.NewsletterDecision {
	t.Helper()
	return Decide(load(t, name), testReader, testNewsletter, time.Now())
}

func TestDecideOutcomes(t *testing.T) {
	tests := []struct {
		fixture    string
		outcome    rss.Outcome
		holdNow    bool
		kind       rss.HeldKind // how the store holds it when it isn't an article
		unverified bool
		link       bool // carries a link to confirm with
	}{
		{fixture: "from-app.eml", outcome: rss.OutcomeFailedAuth},
		// Failed authentication is held, before anything else.
		{fixture: "fail.eml", holdNow: true, kind: rss.HeldOther, unverified: true},
		{fixture: "forged-manual-forward.eml", holdNow: true, kind: rss.HeldOther, unverified: true},
		{fixture: "forged-confirmation.eml", holdNow: true, kind: rss.HeldOther, unverified: true},
		{fixture: "gmail-forwarding.eml", holdNow: true, kind: rss.HeldForwarding, link: true},
		// For the store: it finds or starts the feed, or holds it.
		{fixture: "pass.eml", kind: rss.HeldOther},
		{fixture: "manual-forward.eml", kind: rss.HeldOther},
		{fixture: "confirmation.eml", kind: rss.HeldConfirmation, link: true},
		{fixture: "substack-confirmation.eml", kind: rss.HeldConfirmation, link: true},
		{fixture: "mailchimp-confirmation.eml", kind: rss.HeldConfirmation, link: true},
		{fixture: "other.eml", kind: rss.HeldOther},
	}
	for _, tt := range tests {
		t.Run(tt.fixture, func(t *testing.T) {
			d := decide(t, tt.fixture)
			if d.Outcome != tt.outcome || d.HoldNow != tt.holdNow {
				t.Fatalf("Outcome %q, HoldNow %v; want %q, %v", d.Outcome, d.HoldNow, tt.outcome, tt.holdNow)
			}
			if tt.outcome != "" {
				return
			}
			h := d.Hold
			if h.Kind != tt.kind || h.Unverified != tt.unverified || (h.ActionURL != "") != tt.link {
				t.Errorf("Hold = %+v; want kind %q, unverified %v, a link %v", h, tt.kind, tt.unverified, tt.link)
			}
			if h.FromAddress == "" || h.ConfirmKey == "" || !strings.Contains(h.Reason, "verdict=") {
				t.Errorf("Hold = %+v; want its From, organizational domain and a reason with the verdict", h)
			}
			if d.Article.ExternalID == "" {
				t.Errorf("Article = %+v; want it set, for held mail too", d.Article)
			}
		})
	}
}

func TestDecideHoldReason(t *testing.T) {
	if got := decide(t, "other.eml").Hold.Reason; !strings.HasPrefix(got, "No unsubscribe header; verdict=") {
		t.Errorf("other mail's reason = %q", got)
	}
	if got := decide(t, "confirmation.eml").Hold.Reason; !strings.HasPrefix(got, "Subject looks like a confirmation; verdict=") {
		t.Errorf("a confirmation's reason = %q", got)
	}
	if got := decide(t, "fail.eml").Hold.Reason; !strings.HasPrefix(got, "Its sender failed authentication; verdict=fail") {
		t.Errorf("failed mail's reason = %q", got)
	}
	e := load(t, "confirmation.eml")
	if got := Decide(e, testReader, testNewsletter, time.Now()).Hold.Reason; strings.Contains(got, e.Subject) {
		t.Errorf("reason %q carries the subject", got)
	}
}

func TestDecideStartsFeed(t *testing.T) {
	tests := []struct {
		name string
		e    rss.Email
		want bool
	}{
		{"a newsletter", load(t, "pass.eml"), true},
		{"a manual forward", load(t, "manual-forward.eml"), true},
		// A confirmation carrying list headers may start a feed, when the
		// store doesn't hold it as a confirmation.
		{"a confirmation with List-Unsubscribe", load(t, "confirmation.eml"), true},
		{"other mail", load(t, "other.eml"), false},
	}
	withListID := load(t, "confirmation.eml")
	withListID.ListUnsubscribe, withListID.ListID = "", "list.example.com"
	tests = append(tests, struct {
		name string
		e    rss.Email
		want bool
	}{"a confirmation with only List-Id", withListID, true})
	bare := load(t, "confirmation.eml")
	bare.ListUnsubscribe = ""
	tests = append(tests, struct {
		name string
		e    rss.Email
		want bool
	}{"a confirmation without list headers", bare, false})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := Decide(tt.e, testReader, testNewsletter, time.Now())
			if d.Outcome != "" || d.StartsFeed != tt.want {
				t.Errorf("Outcome %q, StartsFeed %v; want for the store, StartsFeed %v", d.Outcome, d.StartsFeed, tt.want)
			}
		})
	}
}

func TestDecideNewsletter(t *testing.T) {
	received := time.Now()
	d := Decide(load(t, "view-online.eml"), testReader, "reader.k7x2m9@in.example.com", received)
	if d.Sender != "weekly.news.example.com" || d.FeedTitle != "Example Weekly" || !d.UpdatesFeed {
		t.Errorf("Sender %q, FeedTitle %q, UpdatesFeed %v", d.Sender, d.FeedTitle, d.UpdatesFeed)
	}
	want := rss.NewsletterFields{
		SenderAddress:       "hello@news.example.com",
		ReplyTo:             "editor@news.example.com",
		UnsubscribeURL:      "https://news.example.com/u/abc123",
		UnsubscribeOneClick: true,
	}
	if d.Fields != want {
		t.Errorf("Fields = %+v, want %+v", d.Fields, want)
	}
	if d.Article.ExternalID != "<issue-42@news.example.com>" || !d.Article.PublishedAt.Equal(received) {
		t.Errorf("Article = %+v", d.Article)
	}
	if strings.Contains(d.Note, "long read") || strings.Contains(d.Note, "Issue 42") || !strings.Contains(d.Note, "kind=newsletter") {
		t.Errorf("Note %q: want how it was judged, without the subject or body", d.Note)
	}
	if d.Kind != string(Newsletter) {
		t.Errorf("Kind = %q", d.Kind)
	}

	// Without Reply-To, From.
	e := load(t, "view-online.eml")
	e.ReplyTo = ""
	if got := Decide(e, testReader, testNewsletter, received).Fields.ReplyTo; got != "hello@news.example.com" {
		t.Errorf("ReplyTo without one = %q, want From", got)
	}
}

func TestDecideForwardedFromTheInbox(t *testing.T) {
	// Auto-forwarded: its To is the reader's own inbox, so its
	// List-Unsubscribe is the inbox's.
	d := decide(t, "forwarded.eml")
	if d.Outcome != "" || !d.Fields.Forwarded || d.Fields.UnsubscribeURL != "" || d.Fields.UnsubscribeOneClick {
		t.Errorf("auto-forwarded: %+v; want forwarded, without the unsubscribe link", d.Fields)
	}
	if d := decide(t, "pass.eml"); d.Fields.Forwarded || d.Fields.UnsubscribeURL == "" {
		t.Errorf("sent to the address: %+v; want not forwarded, with the unsubscribe link", d.Fields)
	}
}

func TestDecideManualForward(t *testing.T) {
	d := decide(t, "manual-forward.eml")
	if d.Sender != "news@news.example.org" || d.FeedTitle != "news.example.org" {
		t.Errorf("Sender %q, FeedTitle %q; want the forwarded sender and its domain", d.Sender, d.FeedTitle)
	}
	// Its From is the reader: it never sets the feed's fields.
	if d.UpdatesFeed || d.Fields != (rss.NewsletterFields{}) {
		t.Errorf("UpdatesFeed %v, Fields %+v; want neither", d.UpdatesFeed, d.Fields)
	}
}

// Kind and Sender are set for failed mail, for blocks (checked by sender
// before authentication) and held mail.
func TestDecideKeepsKindAndSender(t *testing.T) {
	d := decide(t, "fail.eml")
	if !d.HoldNow || d.Kind != string(Failed) || d.Sender != "news@example.com" {
		t.Errorf("a failed email: HoldNow %v, Kind %q, Sender %q; want held, failed and its sender", d.HoldNow, d.Kind, d.Sender)
	}
}

func TestDecideRefusedSenders(t *testing.T) {
	// Without a From, DMARC can't pass; with no policy and DKIM from some
	// domain it's PassVia, which would be keyed " via <domain>". It's
	// dropped: there's no sender to show or block.
	noFrom := load(t, "pass-via.eml")
	noFrom.From, noFrom.FromName = "", ""
	noFrom.AuthenticationResults = []string{"mx.cloudflare.net; dkim=pass header.d=attacker.example header.s=s1; dmarc=none; arc=none"}
	if d := Decide(noFrom, testReader, testNewsletter, time.Now()); d.Outcome != rss.OutcomeFailedAuth || d.Sender != "" {
		t.Errorf("no From: Outcome %q (Sender %q), want failed_auth", d.Outcome, d.Sender)
	}

	// Mail the reader sends themselves, with list headers, would be keyed by
	// their own address.
	own := load(t, "pass.eml")
	own.From, own.ListID = testReader, ""
	own.AuthenticationResults = []string{"mx.cloudflare.net; dkim=pass header.d=inbox.example; dmarc=pass header.from=inbox.example"}
	// A forward from the reader's address that only passes as PassVia
	// (#886's review): it's not a forward, and it's the reader's own mail.
	forged := load(t, "manual-forward.eml")
	forged.ListUnsubscribe = "<https://attacker.example/u>"
	forged.AuthenticationResults = []string{"mx.cloudflare.net; dkim=pass header.d=attacker.example header.s=s1; dmarc=none header.from=inbox.example; arc=none"}
	// A confirmation from the reader's own address is their own mail too.
	ownConfirm := load(t, "confirmation.eml")
	ownConfirm.From = testReader
	ownConfirm.AuthenticationResults = own.AuthenticationResults

	// The reader's own post to a mailing list they subscribed their
	// newsletter address to: keyed by the list, but From is the reader.
	ownOnList := load(t, "pass.eml")
	ownOnList.From, ownOnList.ListID = testReader, "list.inbox.example"
	ownOnList.AuthenticationResults = own.AuthenticationResults

	for name, e := range map[string]rss.Email{"the reader's own mail": own, "a forward without DMARC": forged, "the reader's own confirmation": ownConfirm, "the reader's post to a list": ownOnList} {
		d := Decide(e, testReader, testNewsletter, time.Now())
		if d.Outcome != "" || !d.HoldNow || d.Hold.Kind != rss.HeldOther || d.StartsFeed {
			t.Errorf("%s: Outcome %q, HoldNow %v, Hold.Kind %q, StartsFeed %v; want held now as other mail", name, d.Outcome, d.HoldNow, d.Hold.Kind, d.StartsFeed)
		}
	}
}
