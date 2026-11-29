package rss

import (
	"errors"
	"time"
)

// NewsletterAddress is a reader's address for newsletters (a
// newsletter_addresses row): mail to LocalPart@<-newsletter-domain> becomes
// their newsletters. A reader has at most one current address; a retired one
// keeps receiving for NewsletterRetiredFor.
type NewsletterAddress struct {
	ID        string
	UserID    string
	LocalPart string // before the @, e.g. george.k7x2m9
	CreatedAt time.Time
	RetiredAt time.Time // zero while it's the reader's current address
}

// Email is the address at domain, the -newsletter-domain.
func (a NewsletterAddress) Email(domain string) string {
	return a.LocalPart + "@" + domain
}

// NewsletterSiteHost is the host of the one internal site every newsletter
// feed belongs to, made by a migration. It isn't a real host: discovery
// never produces it, and it's never listed, matched, fetched or checked.
const NewsletterSiteHost = "newsletters"

// NewsletterRetiredFor is how long a replaced address keeps receiving, so
// the reader can move their newsletters to the new one.
const NewsletterRetiredFor = 30 * 24 * time.Hour

// NewsletterAddressEvery is how often a reader can get a new address.
const NewsletterAddressEvery = 24 * time.Hour

var (
	// ErrDuplicateAddress is a local part another address already has.
	ErrDuplicateAddress = errors.New("rss: duplicate newsletter address")
	// ErrAddressTooRecent is a new address asked for less than
	// NewsletterAddressEvery after the current one was made.
	ErrAddressTooRecent = errors.New("rss: newsletter address too recent")
	// ErrNoAccess is mail to the address of a reader without
	// FeatureNewsletters.
	ErrNoAccess = errors.New("rss: the reader has no access to newsletters")
	// ErrDuplicateInbound is a received email that's already waiting to be
	// processed for the same address: a replay.
	ErrDuplicateInbound = errors.New("rss: duplicate inbound email")
	// ErrInboundFull is a received email that would take a reader's waiting
	// emails over InboundPendingMaxBytes.
	ErrInboundFull = errors.New("rss: too much inbound email waiting")
)

// InboundMaxBytes is the largest email POST /inbound/email accepts.
const InboundMaxBytes = 5 << 20

// InboundPendingMaxBytes caps the emails waiting to be processed for one
// reader, across their current and retired addresses.
const InboundPendingMaxBytes = 50 << 20

// Email is a received email as the newsletter runner reads it
// (newsletter.Parse): the headers it uses and the body, every value cut to
// a size and valid UTF-8. Addresses are lowercased.
type Email struct {
	FromName  string
	From      string // From's address
	To        []string
	Cc        []string
	ReplyTo   string
	Subject   string
	MessageID string
	Date      time.Time // zero when missing or unreadable

	ListID              string // List-Id's identifier, inside its angle brackets
	ListName            string // List-Id's description, before its angle brackets
	ListUnsubscribe     string
	ListUnsubscribePost string

	// AuthenticationResults are the Authentication-Results headers, topmost
	// first. Senders can add their own: newsletter.Authenticate decides
	// which one counts.
	AuthenticationResults []string
	// ARC is the email's ARC sets, by instance (lowest first).
	ARC []ARCSet

	// HTML is the body: the HTML part, or the text part wrapped in
	// paragraphs, without attachments.
	HTML string
	// ForwardedFrom is the sender's address in a forwarded block in the
	// body ("---------- Forwarded message ---------" and the like), when
	// there is one.
	ForwardedFrom string
}

// ARCSet is one instance of an email's ARC headers: who sealed it and the
// authentication results it recorded.
type ARCSet struct {
	Instance int    // i=
	Sealer   string // ARC-Seal's d=, lowercased
	Results  string // ARC-Authentication-Results, after its "i=N;"
}

// InboundEmail is a received email the newsletter runner claimed from
// inbound_emails, with what newsletter.Decide needs to judge it.
type InboundEmail struct {
	ID           string
	UserID       string    // the reader the email is for
	AccountEmail string    // the reader's account address (users.email), to recognize a hand-forward
	LocalPart    string    // the newsletter address it came to, before the @ (newsletter_addresses.local_part)
	Raw          []byte    // the message as received
	ReceivedAt   time.Time // when POST /inbound/email stored it
	Attempts     int       // including this one
}

// NewsletterDecision is what internal/newsletter decides about a received
// email before anything is looked up (newsletter.Decide), for the store to
// carry out (psql's SaveNewsletter): an Outcome when its rules end there,
// else the feed the email belongs to and what to save in it.
type NewsletterDecision struct {
	// Outcome is set when Decide's rules end there: OutcomeFailedAuth or
	// OutcomeHeld, which the store doesn't store today. Empty, the store
	// decides from the reader's feeds. #833 puts reader blocks, a database
	// check by Sender, before these and holds such mail for the reader, so
	// Kind and Sender are set whatever the Outcome.
	Outcome Outcome
	// Kind is what kind of mail it is (newsletter.Kind: "newsletter",
	// "manual_forward", "failed", …), for the store's own rules and #833's
	// held mail.
	Kind string
	// Sender is the key of the feed the email belongs to (newsletter.Sender),
	// set whenever the email has a From.
	Sender string
	// StartsFeed is whether the email may start a feed when the reader has
	// none for Sender: a newsletter, a manual forward, or a confirmation
	// carrying list headers.
	StartsFeed bool
	// FeedTitle is the title of a feed it starts.
	FeedTitle string
	// UpdatesFeed is whether the email sets the feed's fields below: false
	// for a manual forward, whose From is the reader.
	UpdatesFeed bool
	Fields      NewsletterFields
	// Note is how the email was authenticated and judged, for the feed's
	// debug note; never its subject or body.
	Note    string
	Article Article
}

// NewsletterFields are a newsletter feed's fields that follow its latest
// email that isn't a manual forward (see Feed).
type NewsletterFields struct {
	SenderAddress       string
	ReplyTo             string
	UnsubscribeURL      string
	UnsubscribeOneClick bool
	Forwarded           bool
}

// Outcome is what became of a received email, as the newsletter runner
// records it in its job metrics (runner "newsletter"; the admin reads them).
type Outcome string

const (
	OutcomeNewsletter Outcome = "newsletter"  // saved as an article of a feed the reader follows
	OutcomeHeld       Outcome = "held"        // not a newsletter: dropped until #833 holds it for the reader
	OutcomeFailedAuth Outcome = "failed_auth" // its sender failed authentication, or it claimed to be the app's
	OutcomeBlocked    Outcome = "blocked"     // from a blocked sender (#833)
	OutcomeMuted      Outcome = "muted"       // from a newsletter the reader unfollowed, or for a reader who's gone
	OutcomeFailed     Outcome = "failed"      // it couldn't be processed, and will be retried
)
