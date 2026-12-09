package server

import (
	"context"
	"fmt"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/alexedwards/scs/v2"
	"github.com/go-playground/form/v4"
	"github.com/grodier/rss/internal/accounts"
	"github.com/grodier/rss/internal/discovery"
	"github.com/grodier/rss/internal/fetch"
	"github.com/grodier/rss/internal/httpserve"
	"github.com/grodier/rss/internal/ingest"
	"github.com/grodier/rss/internal/mail"
	"github.com/grodier/rss/internal/metrics"
	"github.com/grodier/rss/internal/psql"
	"github.com/grodier/rss/internal/ratelimit"
	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/ui"
)

type Config struct {
	Port int
	Env  string
	// Version identifies the build (the commit SHA in the container image);
	// /healthcheck reports it.
	Version string
	// ProxyHops is how many reverse proxies in front of the app append to
	// X-Forwarded-For. 0 ignores the header.
	ProxyHops int
	// BaseURL is the app's public URL, without a trailing slash. Links in
	// emails and shared timelines' links are built from it, never from a
	// request's Host header.
	BaseURL string
	// SupportEmail is where people can get help; pages show it.
	SupportEmail string
	// DebugEmails are the accounts that may turn on debug mode, lowercased.
	// Empty turns debug mode off.
	DebugEmails []string
	// NewsletterDomain is the domain of readers' newsletter addresses, like
	// in.paperround.app. Empty turns newsletters off for everyone.
	NewsletterDomain string
	// InboundSecret keys the HMAC that signs POST /inbound/email's requests.
	// Empty turns the endpoint off, like an empty NewsletterDomain.
	InboundSecret string
}

// FeedStore is the feed persistence the server depends on.
type FeedStore interface {
	// GetVisible returns feed id as reader userID sees it: rss.ErrNoRecord
	// for another reader's newsletter feed, as for no feed. Every route that
	// takes a feed ID uses it.
	GetVisible(ctx context.Context, userID, id string) (rss.Feed, error)
	ListBySite(ctx context.Context, siteID string) ([]rss.Feed, error)
	// SiteFeedFacts returns, by feed ID, each of the site's feeds' catalog
	// section, if any, and newest article.
	SiteFeedFacts(ctx context.Context, siteID string) (map[string]rss.FeedFacts, error)
	RequestRefresh(ctx context.Context, id string) error
}

// SiteStore is the site persistence the server depends on.
type SiteStore interface {
	GetByID(ctx context.Context, id string) (rss.Site, error)
	// GetIcon returns the site's stored icon, or rss.ErrNoRecord.
	GetIcon(ctx context.Context, siteID string) (rss.SiteIcon, error)
	// IconHashes returns the icon hash of each of siteIDs that has an icon.
	IconHashes(ctx context.Context, siteIDs []string) (map[string]string, error)
	// GetNewsletter returns the site's newsletter, found from its home
	// page's sign-up form, or rss.ErrNoRecord.
	GetNewsletter(ctx context.Context, siteID string) (rss.SiteNewsletter, error)
	// MatchForSignup matches the sites named on the waitlist, one result
	// per candidate in order; see psql.SiteRepository.MatchForSignup.
	MatchForSignup(ctx context.Context, candidates []string) ([]rss.SignupMatch, error)
	// GetByHosts returns the sites whose hosts are among hosts, by host,
	// leaving out the internal sites.
	GetByHosts(ctx context.Context, hosts []string) (map[string]rss.Site, error)
}

// UserStore is the user persistence the server depends on.
type UserStore interface {
	// CreateFromInvite makes an account with the invite whose token hashes
	// to tokenHash, and redeems it, returning its ID and its waitlist
	// entry's sites answer; see psql.UserRepository.CreateFromInvite.
	CreateFromInvite(ctx context.Context, tokenHash []byte, name, email, password string) (id, waitlistSites string, err error)
	Authenticate(ctx context.Context, email, password string) (string, error)
	GetByEmail(ctx context.Context, email string) (rss.User, error)
	UpdateName(ctx context.Context, id, name string) error
	UpdateReading(ctx context.Context, id, theme, layout string) error
	ChangePassword(ctx context.Context, userID, keepSessionID, current, next string) error
	ConfirmEmail(ctx context.Context, hash []byte) (string, error)
	ResetPassword(ctx context.Context, hash []byte, newPassword string) (rss.User, error)
	Delete(ctx context.Context, userID, password string) (rss.User, error)
	CheckPassword(ctx context.Context, userID, password string) error
	ChangeEmail(ctx context.Context, hash []byte) (old rss.User, newEmail string, err error)
}

// TokenStore stores the one-time tokens sent in email links (user_tokens
// rows).
type TokenStore interface {
	Create(ctx context.Context, t rss.Token) error
	Get(ctx context.Context, hash []byte, purpose string) (rss.Token, error)
}

// WaitlistStore stores the people waiting for an invite (waitlist rows);
// satisfied by *psql.WaitlistRepository.
type WaitlistStore interface {
	// Join adds e, unconfirmed, with the link token tokenHash, or refreshes
	// an unconfirmed entry with its address. rss.ErrDuplicateEmail if the
	// address is already confirmed.
	Join(ctx context.Context, e rss.WaitlistEntry, tokenHash []byte) (rss.WaitlistEntry, error)
	// GetByToken, Confirm and Leave return rss.ErrNoRecord for an unknown
	// token.
	GetByToken(ctx context.Context, tokenHash []byte) (rss.WaitlistEntry, error)
	Confirm(ctx context.Context, tokenHash []byte) error
	Leave(ctx context.Context, tokenHash []byte) error
}

// InviteStore reads signup invites (invites rows); satisfied by
// *psql.InviteRepository.
type InviteStore interface {
	// GetByToken returns the invite whose token hashes to tokenHash, whatever
	// its status, or rss.ErrNoRecord.
	GetByToken(ctx context.Context, tokenHash []byte) (rss.Invite, error)
}

// SessionStore stores logged-in devices (user_sessions rows).
type SessionStore interface {
	Create(ctx context.Context, userID string, idleBefore time.Time) (string, error)
	Get(ctx context.Context, id string) (rss.Session, error)
	Touch(ctx context.Context, id string) error
	Delete(ctx context.Context, id string) error
	DeleteOthers(ctx context.Context, userID, keepID string) (int64, error)
}

// SearchStore searches sites and feeds already in the database.
type SearchStore interface {
	Search(ctx context.Context, q, siteKey, host string, limit int) ([]rss.SiteWithFeeds, []rss.SiteGroup, error)
}

// DiscoverStore reads Discover's catalog as a reader sees it; satisfied by
// *psql.DiscoverRepository.
type DiscoverStore interface {
	// Sections returns Discover's sections in order, each with up to
	// perSection of its catalog feeds userID doesn't follow; see
	// psql.DiscoverRepository.Sections.
	Sections(ctx context.Context, userID string, perSection int) ([]rss.DiscoverSection, error)
	// ListSections returns Discover's sections, without their feeds, in
	// their default order.
	ListSections(ctx context.Context) ([]rss.Section, error)
	// Section returns the section with slug, or rss.ErrNoRecord.
	Section(ctx context.Context, slug string) (rss.Section, error)
	// SectionFeeds returns every catalog feed in the section, the most
	// recently posting first, with whether userID follows it.
	SectionFeeds(ctx context.Context, userID, sectionID string) ([]rss.DiscoverFeed, error)
	// SectionPosts returns a page of the section's catalog feeds' articles,
	// newest first, after before, like a feed page.
	SectionPosts(ctx context.Context, userID, sectionID string, before rss.ArticleCursor, limit int) ([]rss.SectionPost, error)
}

// LookupStore queues and reads site lookups.
type LookupStore interface {
	Request(ctx context.Context, siteKey, url string, homePage bool, doneTTL, failedTTL time.Duration) (rss.Lookup, error)
	GetByID(ctx context.Context, id string) (rss.Lookup, error)
	GetBySiteKey(ctx context.Context, siteKey string) (rss.Lookup, error)
}

// FeedRefresher fetches a feed and saves its articles; satisfied by
// *ingest.Refresher.
type FeedRefresher interface {
	Refresh(ctx context.Context, feed rss.Feed) (rss.FetchResult, error)
}

// ArticleStore reads saved articles, and records feed images that fail to
// load.
type ArticleStore interface {
	// GetVisible returns article id as reader userID sees it: rss.ErrNoRecord
	// for an article in another reader's newsletter feed, as for no article.
	// Every route that takes an article ID uses it.
	GetVisible(ctx context.Context, userID, id string) (rss.Article, error)
	// ListByFeed returns a page of a feed's articles. Summary and Content
	// are left empty.
	ListByFeed(ctx context.Context, feedID string, before rss.ArticleCursor, limit int) ([]rss.Article, error)
	// ListByFeeds is ListByFeed over several feeds' articles together.
	ListByFeeds(ctx context.Context, feedIDs []string, before rss.ArticleCursor, limit int) ([]rss.Article, error)
	// ListTimeline returns a page of the user's subscriptions' articles that
	// filter shows (the zero filter for Home), in the user's position order
	// (see rss.ArticleWithFeed.Position). Summary and Content are left empty.
	ListTimeline(ctx context.Context, userID string, filter rss.TimelineFilter, before rss.ArticleCursor, limit int) ([]rss.ArticleWithFeed, error)
	// ListShared returns the newest limit articles with a URL of the owner's
	// timeline with filter, with each feed's own title, for its shared feed.
	// Summary and Content are left empty.
	ListShared(ctx context.Context, ownerID string, filter rss.TimelineFilter, limit int) ([]rss.SharedArticle, error)
	// ReportImageFailed records that a reader's browser couldn't load the
	// article's feed image, and queues its web page for enrichment.
	// rss.ErrNoRecord if there's no such article.
	ReportImageFailed(ctx context.Context, id string) error
	// PublicCopies returns which of canonicalURLs a web feed's article has:
	// a newsletter's article with one can be shared by that URL.
	PublicCopies(ctx context.Context, canonicalURLs []string) (map[string]bool, error)
	// LoadFullArticle queues the fetch of a web feed's article's page for
	// its full text, unless it was got or given up on before.
	// rss.ErrNoRecord if there's no such article.
	LoadFullArticle(ctx context.Context, id string) error
	// FullArticle returns what the article has of its full text.
	FullArticle(ctx context.Context, id string) (rss.FullArticle, error)
}

// SubscriptionStore is the subscription persistence the server depends on.
type SubscriptionStore interface {
	Subscribe(ctx context.Context, userID, feedID string) error
	Unsubscribe(ctx context.Context, userID, feedID string) error
	SubscribedFeedIDs(ctx context.Context, userID string, feedIDs []string) (map[string]bool, error)
	ListByUser(ctx context.Context, userID string) ([]rss.Subscription, error)
	// Search returns up to limit of userID's subscriptions whose name, feed
	// title, site title or host contains q, ignoring case, the best matches
	// first.
	Search(ctx context.Context, userID, q string, limit int) ([]rss.Subscription, error)
	// Count returns how many feeds userID follows.
	Count(ctx context.Context, userID string) (int, error)
	// Following returns how many sites userID follows and the followed
	// feeds never fetched yet, up to limit of their names; see
	// psql.SubscriptionRepository.Following.
	Following(ctx context.Context, userID string, limit int) (rss.Following, error)
	// Get returns userID's subscription to feedID, with its feed and site.
	// rss.ErrNoRecord if userID doesn't subscribe to feedID.
	Get(ctx context.Context, userID, feedID string) (rss.Subscription, error)
	// Rename sets userID's name for feedID; "" uses the feed's own title.
	// rss.ErrNoRecord if userID doesn't subscribe to feedID.
	Rename(ctx context.Context, userID, feedID, title string) error
	// FollowInstead follows the web feed userID's newsletter feed
	// newsletterID is the same as, and unfollows the newsletter, in one
	// transaction, returning the web feed. rss.ErrNoRecord when it isn't
	// their newsletter or matched no web feed.
	FollowInstead(ctx context.Context, userID, newsletterID string) (rss.Feed, error)
	// KeepEmails dismisses the newsletter feed feedID's offer to follow its
	// web feed instead, for good. rss.ErrNoRecord when it isn't userID's
	// newsletter.
	KeepEmails(ctx context.Context, userID, feedID string) error
}

// ReadStore records and reports which articles a user has read.
type ReadStore interface {
	MarkRead(ctx context.Context, userID, articleID string) error
	ReadArticleIDs(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error)
	// TimelineLine returns what timelineID's "You were here" line is
	// decided from ("" for Home); zero if the user has never reported a
	// look.
	TimelineLine(ctx context.Context, userID, timelineID string) (rss.TimelineMark, error)
	// MarkSeen records that the user has had the timeline position upTo on
	// screen on timelineID ("" for Home).
	MarkSeen(ctx context.Context, userID, timelineID string, upTo time.Time) error
}

// SaveStore records and lists which articles a user has saved.
type SaveStore interface {
	Save(ctx context.Context, userID, articleID string) error
	Unsave(ctx context.Context, userID, articleID string) error
	SavedArticleIDs(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error)
	// ListSaved returns a page of the user's saved articles matching q
	// (every one if q is ""), newest saved first. Summary and Content are
	// left empty.
	ListSaved(ctx context.Context, userID, q string, before rss.ArticleCursor, limit int) ([]rss.SavedArticle, error)
	// HasSaves reports whether the user has saved anything.
	HasSaves(ctx context.Context, userID string) (bool, error)
}

// StarStore records and lists which articles a user has starred.
type StarStore interface {
	Star(ctx context.Context, userID, articleID string) error
	Unstar(ctx context.Context, userID, articleID string) error
	StarredArticleIDs(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error)
	// ListStarred returns a page of the user's starred articles that filter
	// passes, newest starred first. Summary and Content are left empty.
	ListStarred(ctx context.Context, userID string, filter rss.TimelineFilter, before rss.ArticleCursor, limit int) ([]rss.StarredArticle, error)
}

// TagStore stores a user's tags and which of their subscriptions have them.
type TagStore interface {
	// Create makes a tag called name (already normalized).
	// rss.ErrDuplicateTag if the user has one by that name (ignoring case);
	// rss.ErrTooManyTags if they have psql.MaxTags already.
	Create(ctx context.Context, userID, name string) (rss.Tag, error)
	// List returns the user's tags ordered by name, with their Feeds counts.
	List(ctx context.Context, userID string) ([]rss.Tag, error)
	// Get returns the user's tag id, or rss.ErrNoRecord.
	Get(ctx context.Context, userID, id string) (rss.Tag, error)
	// Rename renames the user's tag id. rss.ErrNoRecord as Get;
	// rss.ErrDuplicateTag if another of the user's tags has the name.
	Rename(ctx context.Context, userID, id, name string) error
	// Delete deletes the user's tag id. rss.ErrNoRecord as Get.
	Delete(ctx context.Context, userID, id string) error
	// FeedIDs returns the feeds of the user's subscriptions that have tag id.
	FeedIDs(ctx context.Context, userID, id string) (map[string]bool, error)
	// SetFeeds makes feedIDs exactly the user's subscriptions that have tag
	// id. rss.ErrNoRecord if the tag isn't the user's or the user doesn't
	// subscribe to one of feedIDs.
	SetFeeds(ctx context.Context, userID, id string, feedIDs []string) error
	// SetForSubscription replaces the tags on the user's subscription to
	// feedID with tagIDs plus the tags named newNames (normalized), creating
	// those the user doesn't have. rss.ErrNoRecord if the user doesn't
	// subscribe to feedID or a tag ID isn't theirs; rss.ErrTooManyTags if
	// creating the new ones would pass psql.MaxTags.
	SetForSubscription(ctx context.Context, userID, feedID string, tagIDs, newNames []string) error
}

// TimelineStore stores a user's custom timelines (the tabs after Home).
type TimelineStore interface {
	// Create stores a custom timeline after the user's others and returns its
	// ID. rss.ErrTooManyTimelines if they have psql.MaxTimelines already;
	// rss.ErrNoRecord if a tag or feed isn't the user's.
	Create(ctx context.Context, userID string, t rss.Timeline) (string, error)
	// Get returns the user's custom timeline id with its filter, or
	// rss.ErrNoRecord.
	Get(ctx context.Context, userID, id string) (rss.Timeline, error)
	// List returns the user's tabs in order, without their filters: Home
	// (the rss.Timeline with no ID) wherever the user put it, and their
	// custom timelines.
	List(ctx context.Context, userID string) ([]rss.Timeline, error)
	// ListWithFilters is List with each timeline's filter.
	ListWithFilters(ctx context.Context, userID string) ([]rss.Timeline, error)
	// ListByFeed returns the user's custom timelines that name feedID as a
	// source, shown or left out, in tab order.
	ListByFeed(ctx context.Context, userID, feedID string) ([]rss.FeedTimeline, error)
	// Update replaces the name, description and filter of the user's custom
	// timeline t.ID. rss.ErrNoRecord as Create, or if there's no such
	// timeline.
	Update(ctx context.Context, userID string, t rss.Timeline) error
	// Delete deletes the user's custom timeline id, or rss.ErrNoRecord.
	Delete(ctx context.Context, userID, id string) error
	// Move swaps the user's tab id (a custom timeline, or "" for Home) with
	// the one before it in tab order if up, else the one after it; at either
	// end it does nothing. rss.ErrNoRecord as Get, unless id is "".
	Move(ctx context.Context, userID, id string, up bool) error
	// Reorder sets the user's tab order to ids (custom timeline IDs, "" for
	// Home, each exactly once), or returns rss.ErrOrderChanged if they
	// aren't exactly the user's tabs.
	Reorder(ctx context.Context, userID string, ids []string) error
	// Share gives the user's custom timeline id the share token newToken if
	// it has none, and returns its token. rss.ErrNoRecord as Get.
	Share(ctx context.Context, userID, id, newToken string) (string, error)
	// NewShareLink replaces the token of the user's shared timeline id.
	// rss.ErrNoRecord if it isn't shared, or as Get.
	NewShareLink(ctx context.Context, userID, id, newToken string) error
	// Unshare clears the token of the user's custom timeline id; not shared
	// is not an error. rss.ErrNoRecord as Get.
	Unshare(ctx context.Context, userID, id string) error
	// GetShared returns the shared timeline with token, with its filter, and
	// its owner's ID, or rss.ErrNoRecord.
	GetShared(ctx context.Context, token string) (t rss.Timeline, ownerID string, err error)
}

// ImportStore stores OPML imports and reads their results.
type ImportStore interface {
	Create(ctx context.Context, userID, filename string, feeds []rss.ImportFeed) (string, error)
	Get(ctx context.Context, id string) (rss.Import, []rss.ImportFeed, error)
	// ListByUser returns the user's newest limit imports, newest first.
	ListByUser(ctx context.Context, userID string, limit int) ([]rss.ImportSummary, error)
}

// DebugStore reads what debug panels show beyond the usual rows; satisfied
// by *psql.DebugRepository. Read-only.
type DebugStore interface {
	SiteDebug(ctx context.Context, siteID string) (rss.SiteDebug, error)
	// FeedDebug returns the debug counts of each of feedIDs.
	FeedDebug(ctx context.Context, feedIDs []string) (map[string]rss.FeedDebug, error)
	// ArticleDebug returns the article's enrich job, copies, and userID's
	// read and save times.
	ArticleDebug(ctx context.Context, userID, articleID string) (rss.ArticleDebug, error)
	// ArticlesByExternalID returns the feed's stored articles with these
	// external IDs, by external ID.
	ArticlesByExternalID(ctx context.Context, feedID string, externalIDs []string) (map[string]rss.Article, error)
}

// URLFetcher fetches user-influenced URLs, and posts a newsletter's
// one-click unsubscribe; satisfied by *fetch.Client.
type URLFetcher interface {
	Get(ctx context.Context, rawURL string, header http.Header) (*fetch.Response, error)
	PostForm(ctx context.Context, rawURL string, form url.Values) (*fetch.Response, error)
}

// SiteDiscoverer finds a site's feeds; satisfied by *discovery.Discoverer.
type SiteDiscoverer interface {
	Discover(ctx context.Context, u *url.URL) (discovery.Result, error)
}

// EmailQueue queues emails for the mail runner to send; satisfied by
// *mail.Queue.
type EmailQueue interface {
	Enqueue(ctx context.Context, m mail.Message) error
}

// RequestRecorder counts requests for the request metrics; satisfied by
// *metrics.Requests.
type RequestRecorder interface {
	Observe(route, method string, status int, d time.Duration, bytes int)
}

// ErrorRecorder keeps the server's recent 500s and panics for the admin;
// satisfied by *metrics.ErrorLog. Record must not block.
type ErrorRecorder interface {
	Record(e rss.ServerError)
}

// NewsletterStore stores readers' newsletter addresses; satisfied by
// *psql.NewsletterRepository.
type NewsletterStore interface {
	// CurrentAddress returns the user's current address, or
	// rss.ErrNoRecord.
	CurrentAddress(ctx context.Context, userID string) (rss.NewsletterAddress, error)
	// NewAddress makes localPart the user's current address, retiring the
	// one they had. rss.ErrAddressTooRecent within a day of the current
	// one; rss.ErrDuplicateAddress if another address has localPart.
	NewAddress(ctx context.Context, userID, localPart string) (rss.NewsletterAddress, error)

	// HeldEmails returns the mail waiting for the user, newest first.
	HeldEmails(ctx context.Context, userID string) ([]rss.HeldEmail, error)
	// HeldEmail returns the user's waiting held email id; rss.ErrNoRecord
	// when it's done, expired, another reader's, or there's none.
	HeldEmail(ctx context.Context, userID, id string) (rss.HeldEmail, error)
	// WaitingConfirmations returns the user's waiting newsletter
	// confirmations, newest first.
	WaitingConfirmations(ctx context.Context, userID string) ([]rss.HeldEmail, error)
	// HeldDone marks the user's held email done (dismissed, or Gmail's
	// forwarding confirmation opened), returning its kind, sender and link;
	// rss.ErrNoRecord as for HeldEmail, except that done twice is fine.
	HeldDone(ctx context.Context, userID, id string) (rss.HeldEmail, error)
	// HeldOpened records that the user pressed Confirm on the held email,
	// which keeps waiting; rss.ErrNoRecord as for HeldEmail.
	HeldOpened(ctx context.Context, userID, id string) error
	// HideConfirmationNotice hides the user's waiting confirmations not
	// yet opened and received by upTo from Home's notice.
	HideConfirmationNotice(ctx context.Context, userID string, upTo time.Time) error
	// FollowHeld makes and follows the held email's sender's feed, with the
	// email as its first article, returning the feed's ID.
	// rss.ErrCannotFollow when it can't be followed.
	FollowHeld(ctx context.Context, userID, id string) (string, error)
	// BlockHeld blocks the held email's sender and deletes their held mail.
	// rss.ErrSenderHasFeed when the user has a feed for the sender;
	// rss.ErrCannotBlock for unverified mail or the user's own address.
	BlockHeld(ctx context.Context, userID, id string) error
	// Unblock removes sender from the user's blocks.
	Unblock(ctx context.Context, userID, sender string) error
	// BlockedSenders returns the user's blocked senders.
	BlockedSenders(ctx context.Context, userID string) ([]rss.BlockedSender, error)
	// UnfollowedNewsletters returns the user's newsletter feeds they don't
	// follow.
	UnfollowedNewsletters(ctx context.Context, userID string) ([]rss.Feed, error)

	// RecordSignup records that the user pressed Sign up on the site's
	// newsletter row.
	RecordSignup(ctx context.Context, userID, siteID string) error
	// RecentSignups returns the user's presses of Sign up within
	// rss.NewsletterSignupFor on sites that still have a newsletter,
	// newest first.
	RecentSignups(ctx context.Context, userID string) ([]rss.NewsletterSignup, error)
	// SignupFeed returns the newsletter feed the user's sign-up brought, or
	// rss.ErrNoRecord when none has arrived.
	SignupFeed(ctx context.Context, userID string, s rss.NewsletterSignup) (string, error)
}

// InboundStore stores the emails POST /inbound/email receives; satisfied by
// *psql.InboundRepository.
type InboundStore interface {
	// ResolveAddress returns the address with localPart, current or retired
	// within rss.NewsletterRetiredFor, and its reader. rss.ErrNoRecord for
	// an unknown or expired address; rss.ErrNoAccess for a reader without
	// rss.FeatureNewsletters.
	ResolveAddress(ctx context.Context, localPart string) (addressID, userID string, err error)
	// Store saves raw for the address. rss.ErrInboundFull over the reader's
	// rss.InboundPendingMaxBytes; rss.ErrDuplicateInbound for a replay of
	// an email still waiting.
	Store(ctx context.Context, addressID, userID string, raw []byte) error
}

// ClippingStore adds articles to readers' Clippings; satisfied by
// *psql.ClippingRepository.
type ClippingStore interface {
	// Find returns what userID already has of the article at
	// canonicalURL: a clipping, else an article of a feed they follow.
	Find(ctx context.Context, userID, canonicalURL string) (rss.ClipMatch, error)
	// Add clips u for userID, titled title, making their Clippings feed
	// on their first clip. rss.ErrDuplicateClipping, with the match, when
	// they already have it.
	Add(ctx context.Context, userID string, u *url.URL, title string) (articleID string, m rss.ClipMatch, err error)
	// Feed returns userID's Clippings feed, or rss.ErrNoRecord before
	// their first clip.
	Feed(ctx context.Context, userID string) (rss.Feed, error)
	// Fetching reports whether the clipping articleID's page is still
	// being fetched for the first time.
	Fetching(ctx context.Context, articleID string) (bool, error)
	// Marks reports whether userID's save and star are on the clipping
	// articleID itself, which removing it deletes.
	Marks(ctx context.Context, userID, articleID string) (saved, starred bool, err error)
	// Remove deletes userID's clipping articleID; rss.ErrNoRecord when it
	// isn't one of their clippings. saved and starred are what the reader
	// agreed to lose with it: one with a save or star beyond those is
	// kept, as rss.ErrClippingMarked.
	Remove(ctx context.Context, userID, articleID string, saved, starred bool) error
}

// JobObserver counts jobs for the admin; satisfied by *metrics.Jobs. The
// server counts POST /inbound/email's requests as runner inbound's jobs.
type JobObserver interface {
	Observe(runner, outcome string, d time.Duration)
}

// RUMStore stores the real-user beacons; satisfied by *psql.RUMRepository.
type RUMStore interface {
	Record(ctx context.Context, v rss.RUMView) error
}

var (
	_ ArticleStore      = (*psql.ArticleRepository)(nil)
	_ FeedRefresher     = (*ingest.Refresher)(nil)
	_ FeedStore         = (*psql.FeedRepository)(nil)
	_ UserStore         = (*psql.UserRepository)(nil)
	_ SessionStore      = (*psql.UserSessionRepository)(nil)
	_ TokenStore        = (*psql.TokenRepository)(nil)
	_ WaitlistStore     = (*psql.WaitlistRepository)(nil)
	_ InviteStore       = (*psql.InviteRepository)(nil)
	_ SearchStore       = (*psql.SearchRepository)(nil)
	_ SiteStore         = (*psql.SiteRepository)(nil)
	_ LookupStore       = (*psql.LookupRepository)(nil)
	_ SubscriptionStore = (*psql.SubscriptionRepository)(nil)
	_ ReadStore         = (*psql.ReadRepository)(nil)
	_ SaveStore         = (*psql.SaveRepository)(nil)
	_ StarStore         = (*psql.StarRepository)(nil)
	_ TagStore          = (*psql.TagRepository)(nil)
	_ TimelineStore     = (*psql.TimelineRepository)(nil)
	_ ImportStore       = (*psql.ImportRepository)(nil)
	_ DebugStore        = (*psql.DebugRepository)(nil)
	_ EmailQueue        = (*mail.Queue)(nil)
	_ URLFetcher        = (*fetch.Client)(nil)
	_ SiteDiscoverer    = (*discovery.Discoverer)(nil)
	_ RequestRecorder   = (*metrics.Requests)(nil)
	_ ErrorRecorder     = (*metrics.ErrorLog)(nil)
	_ RUMStore          = (*psql.RUMRepository)(nil)
	_ NewsletterStore   = (*psql.NewsletterRepository)(nil)
	_ InboundStore      = (*psql.InboundRepository)(nil)
	_ ClippingStore     = (*psql.ClippingRepository)(nil)
	_ JobObserver       = (*metrics.Jobs)(nil)
)

// DatabasePinger checks that the database answers; *sql.DB is one.
type DatabasePinger interface {
	PingContext(ctx context.Context) error
}

type Services struct {
	FeedService         FeedStore
	UserService         UserStore
	SessionService      SessionStore
	TokenService        TokenStore
	WaitlistService     WaitlistStore
	InviteService       InviteStore
	SearchService       SearchStore
	DiscoverService     DiscoverStore
	SiteService         SiteStore
	LookupService       LookupStore
	Refresher           FeedRefresher
	ArticleService      ArticleStore
	SubscriptionService SubscriptionStore
	ReadService         ReadStore
	SaveService         SaveStore
	StarService         StarStore
	TagService          TagStore
	TimelineService     TimelineStore
	ImportService       ImportStore
	DebugService        DebugStore
	EmailQueue          EmailQueue
	Fetcher             URLFetcher
	Discoverer          SiteDiscoverer
	Database            DatabasePinger
	Metrics             RequestRecorder
	ErrorLog            ErrorRecorder
	RUMService          RUMStore
	NewsletterService   NewsletterStore
	InboundService      InboundStore
	ClippingService     ClippingStore
	// JobMetrics may be nil: nothing is counted.
	JobMetrics JobObserver
}

type Server struct {
	config      Config
	server      *http.Server
	logger      *slog.Logger
	templates   map[string]*template.Template
	emails      *mail.Templates
	formDecoder *form.Decoder
	// accountEmails makes the account emails the admin also sends.
	accountEmails accounts.Emails

	// canonicalHost is BaseURL's host, lowercase and without its port.
	// redirectToCanonicalHost sends requests for other hosts there.
	canonicalHost string

	// appSiteKey is BaseURL's discovery.SiteKey. Search and lookups refuse
	// addresses on it: links to the app never become feeds in the catalog.
	appSiteKey string

	sessionManager *scs.SessionManager
	services       Services

	// lookupWait is how long POST /lookups waits for a lookup to finish
	// before redirecting to its status page. Keep it well under WriteTimeout.
	lookupWait time.Duration

	// lookupLimiter caps distinct lookups per user (keyed by user ID).
	lookupLimiter *ratelimit.Limiter

	// importLimiter caps OPML imports per user (keyed by user ID).
	importLimiter *ratelimit.Limiter

	// refreshLimiter caps feed refreshes per user (keyed by user ID).
	refreshLimiter *ratelimit.Limiter

	// pageFetchLimiter caps clippings and full article loads per user
	// (keyed by user ID), together: each costs a page fetch.
	pageFetchLimiter *ratelimit.Limiter

	// loginLimiter caps login attempts per client IP (keyed by clientip.RateLimitKey).
	loginLimiter *ratelimit.Limiter

	// loginFailureLimiter caps failed logins per submitted email (lowercased).
	loginFailureLimiter *ratelimit.Limiter

	// signupLimiter caps signup attempts per client IP (keyed by clientip.RateLimitKey).
	signupLimiter *ratelimit.Limiter

	// waitlistLimiter caps waitlist joins per client IP (keyed by
	// clientip.RateLimitKey).
	waitlistLimiter *ratelimit.Limiter

	// passwordChangeLimiter caps password change attempts per user (keyed by
	// user ID).
	passwordChangeLimiter *ratelimit.Limiter

	// confirmResendLimiter caps confirmation emails sent with Resend per user
	// (keyed by user ID).
	confirmResendLimiter *ratelimit.Limiter

	// resetIPLimiter caps password reset requests per client IP (keyed by
	// clientip.RateLimitKey).
	resetIPLimiter *ratelimit.Limiter

	// resetEmailLimiter caps password reset requests per submitted email
	// (lowercased).
	resetEmailLimiter *ratelimit.Limiter

	// deleteAccountLimiter caps account deletion attempts per user (keyed by
	// user ID).
	deleteAccountLimiter *ratelimit.Limiter

	// emailChangeLimiter caps email change requests per user (keyed by user
	// ID).
	emailChangeLimiter *ratelimit.Limiter

	// rumLimiter caps real-user beacons per client IP (keyed by
	// clientip.RateLimitKey).
	rumLimiter *ratelimit.Limiter

	// rumTotalLimiter caps every client's real-user beacons together (one
	// key, ""), which rumLimiter can't: a client can rotate addresses.
	rumTotalLimiter *ratelimit.Limiter

	// inboundAddressLimiter caps the emails POST /inbound/email accepts per
	// newsletter address (keyed by its ID).
	inboundAddressLimiter *ratelimit.Limiter

	// inboundReaderLimiter caps the emails POST /inbound/email accepts per
	// reader, across their current and retired addresses (keyed by user
	// ID).
	inboundReaderLimiter *ratelimit.Limiter

	// clientIPs finds requests' client addresses behind Config.ProxyHops
	// proxies (clientIP). Its Logger is the one New was given: a test that
	// replaces s.logger afterwards doesn't see its warning.
	clientIPs *httpserve.ClientIP
}

func NewServer(logger *slog.Logger, cfg Config, services Services, sessionManager *scs.SessionManager) (*Server, error) {
	templates, err := parseTemplates()
	if err != nil {
		return nil, err
	}
	emails, err := mail.ParseTemplates(ui.Emails, mail.App{URL: cfg.BaseURL, SupportEmail: cfg.SupportEmail})
	if err != nil {
		return nil, err
	}
	baseURL, err := url.Parse(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("parsing base URL: %w", err)
	}
	if cfg.Env == "production" && baseURL.Host == "" {
		return nil, fmt.Errorf("base URL %q has no host", cfg.BaseURL)
	}

	s := &Server{
		logger:                logger,
		config:                cfg,
		canonicalHost:         strings.ToLower(baseURL.Hostname()),
		appSiteKey:            discovery.SiteKey(baseURL),
		templates:             templates,
		emails:                emails,
		accountEmails:         accounts.Emails{Templates: emails, AppURL: cfg.BaseURL},
		formDecoder:           form.NewDecoder(),
		services:              services,
		sessionManager:        sessionManager,
		lookupWait:            3 * time.Second,
		lookupLimiter:         ratelimit.New(10, 10*time.Minute),
		importLimiter:         ratelimit.New(5, time.Hour),
		refreshLimiter:        ratelimit.New(10, 10*time.Minute),
		pageFetchLimiter:      ratelimit.New(30, 10*time.Minute),
		loginLimiter:          ratelimit.New(20, 10*time.Minute),
		loginFailureLimiter:   ratelimit.New(10, 15*time.Minute),
		signupLimiter:         ratelimit.New(10, time.Hour),
		waitlistLimiter:       ratelimit.New(10, time.Hour),
		passwordChangeLimiter: ratelimit.New(10, 10*time.Minute),
		confirmResendLimiter:  ratelimit.New(3, time.Hour),
		resetIPLimiter:        ratelimit.New(10, time.Hour),
		resetEmailLimiter:     ratelimit.New(3, time.Hour),
		deleteAccountLimiter:  ratelimit.New(10, 10*time.Minute),
		emailChangeLimiter:    ratelimit.New(5, time.Hour),
		rumLimiter:            ratelimit.New(120, 10*time.Minute),
		rumTotalLimiter:       ratelimit.New(600, time.Minute),
		inboundAddressLimiter: ratelimit.New(100, time.Hour),
		inboundReaderLimiter:  ratelimit.New(300, time.Hour),
		clientIPs:             &httpserve.ClientIP{ProxyHops: cfg.ProxyHops, Logger: logger},
		server: &http.Server{
			Addr:         fmt.Sprintf(":%d", cfg.Port),
			ErrorLog:     slog.NewLogLogger(logger.Handler(), slog.LevelError),
			IdleTimeout:  time.Minute,
			ReadTimeout:  5 * time.Second,
			WriteTimeout: 10 * time.Second,
		},
	}
	s.server.Handler = s.router()
	return s, nil
}

// Serve runs the HTTP server until ctx is canceled, then shuts it down
// gracefully (see httpserve.Serve).
func (s *Server) Serve(ctx context.Context) error {
	return httpserve.Serve(ctx, s.server, s.logger, "server", "port", s.config.Port, "env", s.config.Env)
}
