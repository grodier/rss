package newsletter

import (
	"strings"
	"time"

	"github.com/grodier/rss/internal/rss"
)

// Decide decides what e, an email received at receivedAt for the reader
// whose account address is readerEmail at their newsletter address address,
// becomes, as far as it can without looking anything up (#886, #833;
// "Newsletters" in docs/decisions.md). The store (psql's SaveNewsletter)
// carries it out: it checks the reader's blocks first, then finds the
// reader's feed for the decision's Sender, starts one, or holds the email
// as Hold says.
//
// The first that applies:
//
//  1. Mail claiming to come from the app, or without a From:
//     rss.OutcomeFailedAuth, dropped.
//  2. Mail whose sender failed authentication: held as other mail, marked
//     unverified (HoldNow).
//  3. Gmail's forwarding confirmation: held as forwarding, with its link
//     (HoldNow).
//  4. Mail from the reader's own account address that isn't a manual
//     forward (mail they send themselves, or someone posing as them): held
//     as other mail (HoldNow). It never makes or joins a feed.
//  5. Anything else is for the store: an article of the reader's feed for
//     its Sender (a manual forward's is the forwarded block's sender), which
//     it may start when it's a newsletter or a manual forward; else it's
//     held, as a confirmation (with its link) or other mail. A confirmation
//     never starts a feed, list headers or not: it waits for the reader,
//     and its newsletter starts the feed once it's confirmed.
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
	if k == FromApp || e.From == "" {
		d.Outcome = rss.OutcomeFailedAuth
		return d
	}
	d.Sender = Sender(e, v, readerEmail)
	d.Article = article(e, receivedAt)
	d.Hold = rss.NewsletterHold{
		Kind:        rss.HeldOther,
		FromName:    e.FromName,
		FromAddress: e.From,
		ConfirmKey:  rss.ConfirmKey(e.From),
		ActionURL:   ConfirmLink(e, k),
		Reason:      holdReason(k) + "; verdict=" + string(v),
	}
	switch {
	case k == Failed:
		d.HoldNow, d.Hold.Unverified = true, true
		return d
	case k == GmailForwarding:
		d.HoldNow, d.Hold.Kind = true, rss.HeldForwarding
		return d
	case k == Confirmation:
		d.Hold.Kind = rss.HeldConfirmation
	}
	// Sender is never empty once From isn't; the check keeps a feed keyed ''
	// (web feeds' value) impossible however Sender changes.
	if d.Sender == "" || (k != ManualForward && strings.EqualFold(e.From, readerEmail)) {
		d.HoldNow, d.Hold.Kind, d.Hold.ActionURL = true, rss.HeldOther, ""
		d.Hold.Reason = "From the reader's own address; verdict=" + string(v)
		return d
	}
	d.StartsFeed = k == Newsletter || k == ManualForward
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
	return d
}

// holdReason says why an email of kind k is held, for debug mode: never its
// subject or body. Newsletters and hand-forwards are never held (they're
// articles), so anything else is other mail, which has no list headers
// (Classify).
func holdReason(k Kind) string {
	switch k {
	case Failed:
		return "Its sender failed authentication"
	case GmailForwarding:
		return "Gmail's forwarding confirmation"
	case Confirmation:
		return "Subject looks like a confirmation"
	}
	return "No unsubscribe header"
}
