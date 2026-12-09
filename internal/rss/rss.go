// Package rss holds the application's domain types and errors.
package rss

import (
	"fmt"
	"net/url"
	"strings"
	"time"
)

type Feed struct {
	ID          string
	SiteID      string
	Url         string
	SiteUrl     string
	Title       string
	Description string
	Categories  []string // what it says it's about (see feedparse.Meta.Categories); shown only to admins; nil if none
	LastFetched time.Time

	LastAttempt         time.Time    // zero if never attempted
	LastError           string       // internal detail; never shown to users
	FetchProblem        FetchProblem // what readers are told of LastError; "" after a success
	ConsecutiveFailures int
	NextFetch           time.Time

	ETag         string // of the last 2xx response; "" if none
	LastModified string // of the last 2xx response; "" if none

	GoneAt             time.Time // zero unless the feed answered 410
	RefreshRequestedAt time.Time // zero unless a refresh was requested and its outcome isn't recorded yet

	PostsPerWeek float64 // articles published in the last 30 days, per week

	// Kind is how the feed's articles arrive.
	Kind FeedKind
	// OwnerID is the reader whose feed this is, the only one who can see it
	// (see IsOwned); "" for a feed fetched from the web.
	OwnerID string
	// A newsletter feed's fields (all empty on a web feed; see psql's
	// SaveNewsletter). Sender is set when the feed is made; the rest follow
	// its latest email that isn't a hand-forward.
	Sender              string // the key that decides which feed an email joins (newsletter.Sender)
	SenderAddress       string // that email's From address
	ReplyTo             string // its Reply-To, else From
	UnsubscribeURL      string // its https List-Unsubscribe, only when it was sent to the reader's address
	UnsubscribeOneClick bool   // whether it allowed RFC 8058 one-click unsubscribe
	Forwarded           bool   // its latest email came forwarded from the reader's own inbox: never unsubscribe it from here
	LastEmailNote       string // how its latest email was authenticated and sorted, for debug mode
	// SameAsFeedID is the web feed whose posts a newsletter's emails turned
	// out to be (psql's matchSameAsFeed), "" until one matched; its articles
	// offer to follow that feed instead.
	SameAsFeedID string
	// FeedOfferDismissedAt is when the reader chose Keep the emails, zero
	// until then: the offer is gone for good.
	FeedOfferDismissedAt time.Time

	CreatedAt time.Time
}

// FetchProblem is why a feed's last fetch failed, in the few kinds a
// reader is told about (LastError has the detail); "" after a success.
type FetchProblem string

const (
	FetchUnreachable FetchProblem = "unreachable" // the request failed: no such host, refused, a TLS error, a blocked address
	FetchTimeout     FetchProblem = "timeout"     // the site took too long to answer
	FetchNotFound    FetchProblem = "not_found"   // the address answered 404
	FetchForbidden   FetchProblem = "forbidden"   // the address answered 401 or 403
	FetchError       FetchProblem = "error"       // any other non-2xx status, or a redirect loop
	FetchNotFeed     FetchProblem = "not_feed"    // the address answered, but not with a feed we can read
)

// FeedKind is how a feed's articles arrive.
type FeedKind string

const (
	FeedKindWeb        FeedKind = "web"        // fetched from its URL
	FeedKindNewsletter FeedKind = "newsletter" // a reader's, made from the mail they receive
	FeedKindClippings  FeedKind = "clippings"  // a reader's, of the articles they clip
)

// IsOwned reports whether the feed belongs to one reader (OwnerID): only
// they can see it, it's never fetched as a feed, and no list across
// readers shows it.
func (f Feed) IsOwned() bool { return f.OwnerID != "" }

// IsNewsletter reports whether the feed is a reader's newsletter feed.
func (f Feed) IsNewsletter() bool { return f.Kind == FeedKindNewsletter }

// IsClippings reports whether the feed is a reader's Clippings feed.
func (f Feed) IsClippings() bool { return f.Kind == FeedKindClippings }

// OffersFeed reports whether a newsletter feed offers to follow the web feed
// it's the same as instead: it matched one, and the reader hasn't chosen to
// keep the emails.
func (f Feed) OffersFeed() bool {
	return f.IsNewsletter() && f.SameAsFeedID != "" && f.FeedOfferDismissedAt.IsZero()
}

// FeedFacts is what a site's page shows about one of its feeds beyond the
// feed itself.
type FeedFacts struct {
	Section  Section   // its section in Discover's catalog; zero if it isn't there
	LatestAt time.Time // when its newest article was published (or saved, if undated); zero if it has none
}

// Article is an item of a feed. Summary and Content are raw HTML as
// published and must be sanitized before being rendered as HTML.
type Article struct {
	ID           string
	FeedID       string
	ExternalID   string
	URL          string
	CanonicalURL string   // see ingest.CanonicalURL; "" if the article has no usable URL
	ImageURL     string   // feed-declared image; "" if none
	MediaType    string   // see feedparse.Item.MediaType
	Authors      []string // see feedparse.Item.Authors
	Title        string
	Summary      string
	Content      string
	Excerpt      string // plain text, at most ingest.ExcerptLen runes plus "…"
	// Set by enrichment (internal/enrich) from the article's web page, when
	// the feed left out its image, title or excerpt; never the feed's values.
	PageImageURL    string // og:image of the article's web page; "" if none or not fetched
	PageTitle       string // og:title, else <title>, of the article's web page
	PageDescription string // the page's description, shortened like Excerpt
	// ImageFailedAt is when a reader's browser first reported that ImageURL
	// failed to load (see ReportsImageFailure); zero if none has.
	ImageFailedAt time.Time
	PublishedAt   time.Time // zero if unknown
	// PublishedDateOnly reports that the feed's date had no time of day:
	// PublishedAt is midnight UTC and only its date is meaningful.
	PublishedDateOnly bool
	TimelineAt        time.Time // position in timelines; see psql.timelineAt
	Backlog           bool      // placed as backlog (see psql.isBacklog), so readers never get their own position for it
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// UnfollowedRefreshInterval is the shortest a feed with no subscribers
// waits between fetches, whatever its posting rate, so feeds kept fresh for
// Discover cost about one fetch a day each (see psql.FeedRepository.ClaimDue).
const UnfollowedRefreshInterval = 24 * time.Hour

// FeedSortAt is the article's position on its feed page: PublishedAt, else CreatedAt.
func (a Article) FeedSortAt() time.Time {
	if !a.PublishedAt.IsZero() {
		return a.PublishedAt
	}
	return a.CreatedAt
}

// URLHost returns the host of the article's URL without a leading "www.",
// or "" if it has no parseable http(s) URL.
func (a Article) URLHost() string {
	u, err := url.Parse(a.URL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

// displayTitleLen is the most runes of an excerpt DisplayTitle uses.
const displayTitleLen = 80

// DisplayTitle returns Title; else the title of the article's web page; else
// the start of DisplayExcerpt (at most 80 runes, cut at a word boundary, with
// "…" if cut); else "(untitled)". A change here updates
// server.articleProvenance too.
func (a Article) DisplayTitle() string {
	if a.Title != "" {
		return a.Title
	}
	if a.PageTitle != "" {
		return a.PageTitle
	}
	if e := a.DisplayExcerpt(); e != "" {
		return Shorten(e, displayTitleLen)
	}
	return "(untitled)"
}

// Untitled reports that the article's feed gave it no title, whatever
// enrichment found: a social post's page title is its author and text, not
// a title. Rows and the article page show such an article as a post.
func (a Article) Untitled() bool {
	return a.Title == ""
}

// ListTitle returns the article's name in a list of links: DisplayTitle,
// except that a post (Untitled, with text) is named by the start of its
// text, cut as DisplayTitle cuts it, rather than by its page title, which is
// its author and text.
func (a Article) ListTitle() string {
	if e := a.DisplayExcerpt(); a.Untitled() && e != "" {
		return Shorten(e, displayTitleLen)
	}
	return a.DisplayTitle()
}

// DisplayExcerpt returns Excerpt, else PageDescription. A change here updates
// server.articleProvenance too.
func (a Article) DisplayExcerpt() string {
	if a.Excerpt != "" {
		return a.Excerpt
	}
	return a.PageDescription
}

// Byline returns the article's authors as one phrase ("A", "A and B",
// "A, B and C"); "" if it has none.
func (a Article) Byline() string {
	switch n := len(a.Authors); n {
	case 0:
		return ""
	case 1:
		return a.Authors[0]
	default:
		return strings.Join(a.Authors[:n-1], ", ") + " and " + a.Authors[n-1]
	}
}

// ShortByline returns Byline for up to two authors, else the first author
// and how many others ("A and 2 others"), for rows where space is short.
func (a Article) ShortByline() string {
	if n := len(a.Authors); n > 2 {
		return fmt.Sprintf("%s and %d others", a.Authors[0], n-1)
	}
	return a.Byline()
}

// CardImageURL returns the feed's image for the article, else the image of
// its web page, with https for http since the CSP's img-src allows only
// https: images (sanitize.HTML does the same for images in article HTML);
// "" if neither. A change here updates server.articleProvenance too.
func (a Article) CardImageURL() string {
	if a.ImageURL != "" {
		return httpsImage(a.ImageURL)
	}
	return httpsImage(a.PageImageURL)
}

// CardImageFallbackURL returns the image to try when CardImageURL fails to
// load in the browser: the web page's image, over https, when the feed's
// image is the one shown and the page's is a different one; else "".
func (a Article) CardImageFallbackURL() string {
	if a.ImageURL == "" || a.PageImageURL == "" {
		return ""
	}
	if fb := httpsImage(a.PageImageURL); fb != a.CardImageURL() {
		return fb
	}
	return ""
}

// ReportsImageFailure reports whether the browser should tell the server
// when the card image fails to load: the image shown is the feed's, and no
// failure of it has been reported yet. The server then has the article's
// web page fetched for an image to stand in (psql's ReportImageFailed),
// since an article with a feed image is otherwise never enriched.
func (a Article) ReportsImageFailure() bool {
	return a.ImageURL != "" && a.ImageFailedAt.IsZero()
}

// httpsImage returns img with https for an http scheme, else unchanged.
func httpsImage(img string) string {
	u, err := url.Parse(img)
	if err != nil || u.Scheme != "http" {
		return img
	}
	u.Scheme = "https"
	return u.String()
}

// Shorten returns s unchanged if it has at most n runes. Otherwise it cuts
// s at the last space at or before n runes (or at n if there is none),
// trims trailing space and appends "…".
func Shorten(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	cut := n
	for i := n; i > 0; i-- {
		if r[i] == ' ' {
			cut = i
			break
		}
	}
	return strings.TrimSpace(string(r[:cut])) + "…"
}

// ArticlePage is what enrichment read from an article's web page.
type ArticlePage struct {
	ImageURL    string
	Title       string
	Description string
	Content     string // the page's article, extracted (raw HTML) for a clipping or a full article job; "" otherwise, or for a page with no article
	Excerpt     string // a clipping's excerpt, from the description else Content; "" for a feed's article
	// FullArticle reports that the page's article was extracted for a full
	// article job (EnrichJob.FullArticle), into Content.
	FullArticle bool
}

// EnrichJob is an article whose web page is to be fetched.
type EnrichJob struct {
	ArticleID string
	URL       string
	Attempts  int  // including this one
	Clipping  bool // the article is a clipping, whose page's article is extracted too
	// FullArticle is set when a reader asked for the article's full text
	// (Load full article): its page's article is extracted too.
	FullArticle bool
}

// FullArticle is what a feed's article has of its text extracted from its
// web page, which a reader asks for with Load full article.
type FullArticle struct {
	State   FullArticleState
	Content string // raw HTML, when State is FullArticleLoaded
}

// FullArticleState is where an article's full text is.
type FullArticleState int

const (
	FullArticleNone     FullArticleState = iota // never asked for
	FullArticleFetching                         // its page is being fetched for the first time
	FullArticleFailed                           // the page couldn't be fetched, or had no article; a retry may still come
	FullArticleLoaded                           // Content is the page's article
)

// FeedWithArticles is a feed and articles to save for it.
type FeedWithArticles struct {
	Feed     Feed
	Articles []Article
}

// FetchResult counts the articles a fetch saved.
type FetchResult struct {
	New         int  // articles inserted
	Updated     int  // existing articles whose url, image, title, summary, content or missing date changed
	NotModified bool // the server answered 304
	Behind      bool // a later save (not one placed as a first save) of two or more articles, all new: the feed may have published more than its file holds
}

// Site is a website that feeds are discovered from. Host is its site key:
// the lowercase host without a leading "www.", followed on a host shared by
// many sites by the path that names the site ("medium.com/@alice"; see
// discovery.SiteKey). URL is its root (discovery.SiteRoot).
type Site struct {
	ID          string
	Host        string
	URL         string
	Title       string
	Description string
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// SiteNewsletter is a newsletter a site offers, found from a sign-up form
// on its home page by a lookup (a site_newsletters row).
type SiteNewsletter struct {
	SiteID    string
	Platform  string // discovery's Newsletter… platforms
	SignupURL string // absolute https
	FoundAt   time.Time
}

// SiteIcon is a site's icon as stored (a site_icons row).
type SiteIcon struct {
	SiteID       string
	SourceURL    string
	ContentType  string // image/png, image/jpeg, image/gif or image/x-icon
	Width        int
	Height       int
	Data         []byte
	Hash         string // hex SHA-256 of Data
	ETag         string
	LastModified string
	FetchedAt    time.Time
}

// SiteWithFeeds is a site and its feeds.
type SiteWithFeeds struct {
	Site  Site
	Feeds []Feed
}

// SiteGroup is the sites on one shared host that matched a search only
// through their key, handle, platform or feeds, counted rather than
// listed.
type SiteGroup struct {
	Host  string // discovery.KeyHost of their keys: "bsky.app"
	Count int
}
