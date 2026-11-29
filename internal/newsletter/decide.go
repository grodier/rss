package newsletter

import (
	"strings"
	"time"

	"github.com/grodier/rss/internal/rss"
)

// Decide decides what e, an email received at receivedAt for the reader
// whose account address is readerEmail at their newsletter address address,
// becomes, as far as it can without looking anything up (#886; "Newsletters"
// in docs/decisions.md). The store (psql's SaveNewsletter) carries it out:
// it finds the reader's feed for the decision's Sender, or starts one.
//
// The first that applies:
//
//  1. Mail claiming to come from the app, or whose sender failed
//     authentication: rss.OutcomeFailedAuth.
//  2. Gmail's forwarding confirmation: rss.OutcomeHeld, until #833 holds it
//     for the reader (it carries a link to open, ConfirmLink).
//  3. Mail without a From, or from the reader's own account address that
//     isn't a manual forward (mail they send themselves, or someone posing
//     as them): rss.OutcomeHeld. It never makes or joins a feed.
//  4. Anything else is for the store: an article of the reader's feed for
//     its Sender (a manual forward's is the forwarded block's sender), which
//     it may start when it's a newsletter, a manual forward, or a
//     confirmation carrying List-Unsubscribe or List-Id (accepted while only
//     testers have access); else the store holds it.
//
// Its fields follow the email unless it's a manual forward, whose From is
// the reader. The unsubscribe fields come only from an email sent to
// address (ToReader); one auto-forwarded from the reader's own inbox is
// marked forwarded instead, since its List-Unsubscribe is their inbox's.
func Decide(e rss.Email, readerEmail, address string, receivedAt time.Time) rss.NewsletterDecision {
	v := Authenticate(e)
	k := Classify(e, v, readerEmail)
	toReader := ToReader(e, address)
	d := rss.NewsletterDecision{Kind: string(k), Note: note(e, v, k, toReader)}
	// Set whatever the outcome, for #833's blocks and held mail.
	if e.From != "" {
		d.Sender = Sender(e, v, readerEmail)
	}
	switch k {
	case FromApp, Failed:
		d.Outcome = rss.OutcomeFailedAuth
		return d
	case GmailForwarding:
		d.Outcome = rss.OutcomeHeld
		return d
	}

	// Sender is never empty once From isn't; the check keeps a feed keyed ''
	// (web feeds' value) impossible however Sender changes.
	if e.From == "" || d.Sender == "" || (k != ManualForward && strings.EqualFold(e.From, readerEmail)) {
		d.Outcome = rss.OutcomeHeld
		return d
	}
	d.StartsFeed = k == Newsletter || k == ManualForward ||
		(k == Confirmation && (e.ListUnsubscribe != "" || e.ListID != ""))
	d.FeedTitle = feedTitle(e, k)
	d.UpdatesFeed = k != ManualForward
	if d.UpdatesFeed {
		d.Fields = rss.NewsletterFields{SenderAddress: e.From, ReplyTo: e.ReplyTo, Forwarded: !toReader}
		if d.Fields.ReplyTo == "" {
			d.Fields.ReplyTo = e.From
		}
		if toReader {
			d.Fields.UnsubscribeURL, d.Fields.UnsubscribeOneClick = unsubscribeURL(e), oneClickUnsubscribe(e)
		}
	}
	d.Article = article(e, receivedAt)
	return d
}
