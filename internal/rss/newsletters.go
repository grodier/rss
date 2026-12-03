package rss

import (
	"errors"
	"net/url"
	"slices"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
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
// feed belongs to, made by a migration (see IsInternalSite).
const NewsletterSiteHost = "newsletters"

// internalSiteHosts are the hosts of the internal sites, one per kind of
// owned feed, which every feed of that kind belongs to.
var internalSiteHosts = []string{NewsletterSiteHost, ClippingsSiteHost}

// IsInternalSite reports whether host is an internal site's: not a real
// host (discovery refuses single-label hosts, so the web can't produce
// one), and never listed, matched, fetched or checked.
func IsInternalSite(host string) bool {
	return slices.Contains(internalSiteHosts, host)
}

// InternalSiteHostsSQL is internalSiteHosts as an SQL list of string
// literals, for "host NOT IN (" + InternalSiteHostsSQL + ")": a constant,
// so the queries built with it are too (TestIsInternalSite checks it
// lists the same hosts).
const InternalSiteHostsSQL = "'" + NewsletterSiteHost + "', '" + ClippingsSiteHost + "'"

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
	// ErrCannotFollow is Follow sender on a held email that can't make a
	// feed (see HeldEmail.CanFollow).
	ErrCannotFollow = errors.New("rss: this email's sender can't be followed")
	// ErrCannotBlock is Block on a held email whose sender can't be blocked
	// (see HeldEmail.CanBlock), other than one with a feed.
	ErrCannotBlock = errors.New("rss: this email's sender can't be blocked")
	// ErrSenderHasFeed is Block on a sender the reader has a feed for, which
	// unfollowing stops instead.
	ErrSenderHasFeed = errors.New("rss: the sender has a feed")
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
// else the feed the email belongs to, what to save in it, and how to hold it
// when it isn't saved.
type NewsletterDecision struct {
	// Outcome is set when Decide's rules end there and nothing is stored or
	// blocked: OutcomeFailedAuth for mail claiming to be the app's or
	// without a From. Empty, the store decides.
	Outcome Outcome
	// Kind is what kind of mail it is (newsletter.Kind: "newsletter",
	// "manual_forward", "failed", …), for the store's own rules.
	Kind string
	// Sender is the key of the feed the email belongs to (newsletter.Sender),
	// set whenever the email has a From; blocks are by Sender too.
	Sender string
	// HoldNow is whether the store holds the email once it's past the
	// reader's blocks, whatever their feeds: mail that failed
	// authentication, Gmail's forwarding confirmation, and mail from the
	// reader's own address that isn't a forward.
	HoldNow bool
	// Hold is how the store holds the email when it isn't an article.
	Hold NewsletterHold
	// StartsFeed is whether the email may start a feed when the reader has
	// none for Sender: a newsletter or a manual forward, never a
	// confirmation.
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

// NewsletterHold is how the store holds an email for the reader instead of
// their timeline (a held_emails row, #833): the row's fields that aren't the
// article's.
type NewsletterHold struct {
	Kind        HeldKind
	FromName    string
	FromAddress string
	// ConfirmKey is how the store matches a confirmation with the reader's
	// newsletters (rss.ConfirmKey of From).
	ConfirmKey string
	ActionURL  string // a confirmation's link to open, "" when there's none
	// Reason is why it's held and how it was authenticated, for debug mode;
	// never its subject or body.
	Reason string
	// Unverified is mail whose sender failed authentication: it's shown as
	// unverified and can't be followed.
	Unverified bool
}

// HeldKind is what kind of mail a held email is.
type HeldKind string

const (
	HeldConfirmation HeldKind = "confirmation" // a sign-up to confirm
	HeldForwarding   HeldKind = "forwarding"   // Gmail's forwarding confirmation
	HeldOther        HeldKind = "other"        // anything that isn't a newsletter
)

// How long held mail waits for the reader: other mail HeldOtherFor, and a
// confirmation or Gmail's forwarding confirmation HeldConfirmationFor,
// unless it's done first. The page leaves expired rows out, and the
// newsletter runner deletes them when it processes the reader's next email.
const (
	HeldOtherFor        = 30 * 24 * time.Hour
	HeldConfirmationFor = 14 * 24 * time.Hour
)

// HeldOpenedFor is how long a confirmation waits once the reader pressed
// Confirm, as "Finish confirming", unless its newsletter arrives first:
// enough to come back and finish, and an end to it when the newsletter
// can't be matched to it (its sender on a shared sending domain, where
// rss.ConfirmKey is the whole address).
const HeldOpenedFor = 24 * time.Hour

// HeldEmail is an email held for the reader (a held_emails row), with what
// the page needs to know about its sender.
type HeldEmail struct {
	ID          string
	UserID      string
	Kind        HeldKind
	Sender      string // as Feed.Sender
	FromName    string
	FromAddress string
	Subject     string
	Excerpt     string
	ImageURL    string
	Content     string // the email's HTML: render it only through sanitize.Email
	// ExternalID, URL and CanonicalURL are as Article's, for the article
	// Follow sender makes.
	ExternalID   string
	URL          string
	CanonicalURL string
	ActionURL    string
	Reason       string // for debug mode
	Unverified   bool
	ReceivedAt   time.Time
	// OpenedAt is when the reader last pressed Confirm (zero before): we
	// only know they opened the link, not that they finished, so it waits
	// until its newsletter arrives (#847).
	OpenedAt time.Time
	// NoticeHiddenAt is when the reader hid it from Home's notice (zero
	// before); it still waits in My feeds and Settings › Newsletters.
	NoticeHiddenAt time.Time
	// FeedID is the reader's newsletter feed for Sender, "" when they have
	// none: then the email offers Go to its feed instead of Follow sender
	// and Block.
	FeedID string
	// FromReader is mail from the reader's own account address, which
	// never makes a feed and isn't blocked.
	FromReader bool
	// SignedUpAt is when the reader pressed Sign up on the newsletter row
	// of a site whose newsletter this confirmation matches
	// (ConfirmationMatchesSignup), within NewsletterSignupFor; zero when
	// they didn't. The server sets it, for Expected.
	SignedUpAt time.Time
}

// Expected reports whether the reader opened the sign-up page this
// confirmation follows (#902), so it says so and Confirm is primary.
func (h HeldEmail) Expected() bool { return !h.SignedUpAt.IsZero() }

// Name is who the email is from: From's display name, else its address.
func (h HeldEmail) Name() string {
	if h.FromName != "" {
		return h.FromName
	}
	return h.FromAddress
}

// ActionHost is the host of the email's ActionURL without "www.", for
// "Confirm on <host>"; "" when there's no link.
func (h HeldEmail) ActionHost() string {
	u, err := url.Parse(h.ActionURL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// Opened reports whether the reader pressed Confirm.
func (h HeldEmail) Opened() bool { return !h.OpenedAt.IsZero() }

// CanFollow reports whether Follow sender is offered: other mail whose
// sender passed authentication, has no feed yet and isn't the reader. A
// confirmation's newsletter comes only once it's confirmed, and Gmail's
// forwarding confirmation is Gmail's.
func (h HeldEmail) CanFollow() bool {
	return h.Kind == HeldOther && !h.Unverified && h.FeedID == "" && !h.FromReader
}

// CanBlock reports whether Block is offered: the sender passed
// authentication (a forger could otherwise get a real sender blocked), has
// no feed (one with a feed is stopped by unfollowing it) and isn't the
// reader.
func (h HeldEmail) CanBlock() bool {
	return !h.Unverified && h.FeedID == "" && !h.FromReader
}

// NewsletterSignupFor is how long a press of Sign up on a site's newsletter
// row counts (#902): a confirmation that matches it is expected, and the
// row says where the sign-up stands, for this long. The newsletter runner
// deletes older rows when it processes the reader's next email.
const NewsletterSignupFor = 24 * time.Hour

// NewsletterSignup is a reader's recent press of Sign up on a site's
// newsletter row (a newsletter_signups row, within NewsletterSignupFor),
// with the site's sign-up page.
type NewsletterSignup struct {
	SiteID     string
	SignupURL  string
	SignedUpAt time.Time
}

// Host is the sign-up page's host, lowercased and without "www.", ""
// when its URL has none.
func (s NewsletterSignup) Host() string { return SignupHost(s.SignupURL) }

// SignupHost is the host of a sign-up page's URL, lowercased and without
// "www.", "" when it has none.
func SignupHost(signupURL string) string {
	u, err := url.Parse(signupURL)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
}

// ConfirmationMatchesSignup reports whether the confirmation h is for the
// newsletter whose sign-up page is on signupHost (#902): its link's host
// (ActionHost) is signupHost, or its link or its sender is on signupHost's
// organizational domain, unless that domain is a shared sending domain,
// where a domain says nothing about which newsletter it's for (as for
// ConfirmKey): there, only the host matches.
func ConfirmationMatchesSignup(h HeldEmail, signupHost string) bool {
	signupHost = strings.TrimPrefix(strings.ToLower(signupHost), "www.")
	host := strings.ToLower(h.ActionHost())
	if signupHost == "" || host == "" {
		return false
	}
	if genericSignupHost(signupHost) {
		return false
	}
	if host == signupHost {
		return true
	}
	return onSignupDomain(host, signupHost) || onSignupDomain(h.FromAddress, signupHost)
}

// genericSignupHosts are hosts on shared sending domains whose sign-up
// pages serve many publications (a Kit or beehiiv embedded form), so a
// confirmation linking there says nothing about which one it's for.
var genericSignupHosts = map[string]bool{
	"app.kit.com": true, "app.convertkit.com": true, "app.beehiiv.com": true, "embeds.beehiiv.com": true,
	"app.mailerlite.com": true, "assets.mailerlite.com": true, "eepurl.com": true,
}

// genericSignupHost reports whether a sign-up page on host can't tell
// publications apart: a shared sending domain itself (substack.com, for
// a site on substack.com/@alice) or one of genericSignupHosts.
func genericSignupHost(host string) bool {
	return genericSignupHosts[host] || (sharedSendingDomains[host] && OrgDomain(host) == host)
}

// SenderMatchesSignup reports whether a newsletter from addr is on the
// organizational domain of the sign-up page on signupHost, which isn't a
// shared sending domain: one that came without a confirmation to match.
func SenderMatchesSignup(addr, signupHost string) bool {
	return onSignupDomain(addr, strings.TrimPrefix(strings.ToLower(signupHost), "www."))
}

// onSignupDomain reports whether addrOrDomain is on signupHost's
// organizational domain, which isn't a shared sending domain.
func onSignupDomain(addrOrDomain, signupHost string) bool {
	o := OrgDomain(signupHost)
	if o == "" || sharedSendingDomains[o] {
		return false
	}
	return OrgDomain(addrOrDomain) == o
}

// BlockedSender is a sender a reader blocked (a newsletter_blocks row).
type BlockedSender struct {
	Sender    string
	BlockedAt time.Time
}

// sharedSendingDomains are organizational domains many unrelated senders
// mail from: newsletter platforms and personal mail providers. On them, a
// domain says nothing about which newsletter a confirmation is for.
var sharedSendingDomains = map[string]bool{
	"substack.com": true, "beehiiv.com": true, "ghost.io": true, "buttondown.email": true, "buttondown.com": true,
	"mcsv.net": true, "mailchimp.com": true, "mailchimpapp.net": true, "list-manage.com": true,
	"convertkit.com": true, "kit.com": true, "ck.page": true, "mailerlite.com": true, "brevo.com": true,
	"sendinblue.com": true, "sendgrid.net": true, "mailgun.org": true, "amazonses.com": true,
	"gmail.com": true, "googlemail.com": true, "outlook.com": true, "hotmail.com": true, "live.com": true,
	"yahoo.com": true, "icloud.com": true, "me.com": true, "proton.me": true, "protonmail.com": true, "fastmail.com": true,
}

// ConfirmKey returns what matches a confirmation from addr with a newsletter
// (#833): its organizational domain (OrgDomain), since a platform's
// confirmation and its newsletter usually come from different addresses;
// but addr itself, lowercased, on a shared sending domain, where the domain
// would match every newsletter on the platform. "" for an address without
// a domain.
func ConfirmKey(addr string) string {
	d := OrgDomain(addr)
	if sharedSendingDomains[d] {
		return strings.ToLower(strings.TrimSpace(addr))
	}
	return d
}

// OrgDomain returns the organizational domain of an address's or a
// domain's domain, by the public suffix list: news@mail.example.co.uk and
// mail.example.co.uk are both example.co.uk. "" for an address without a
// domain.
func OrgDomain(addrOrDomain string) string {
	d := addrOrDomain
	if at := strings.LastIndex(d, "@"); at >= 0 {
		d = d[at+1:]
	}
	d = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(d)), ".")
	if d == "" {
		return ""
	}
	if o, err := publicsuffix.EffectiveTLDPlusOne(d); err == nil {
		return o
	}
	return d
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
	OutcomeHeld       Outcome = "held"        // not a newsletter: held for the reader on Settings › Newsletters
	OutcomeFailedAuth Outcome = "failed_auth" // its sender failed authentication (held as other mail), or it claimed to be the app's or had no From (dropped)
	OutcomeBlocked    Outcome = "blocked"     // from a blocked sender (#833)
	OutcomeMuted      Outcome = "muted"       // from a newsletter the reader unfollowed, or for a reader who's gone
	OutcomeFailed     Outcome = "failed"      // it couldn't be processed, and will be retried
)
