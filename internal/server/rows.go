package server

import (
	"cmp"
	"context"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/grodier/rss/internal/discovery"
	"github.com/grodier/rss/internal/rss"
)

// articleRow is one article in a list of articles.
type articleRow struct {
	Article  rss.Article
	Feed     rss.Feed         // links the row to its feed; zero on the feed's own page
	AlsoIn   []rss.Feed       // other subscribed feeds with a copy; timeline only
	Read     bool             // this user has opened the article
	Saved    bool             // this user has saved the article (or a copy)
	Starred  bool             // this user has starred the article (or a copy)
	Icon     string           // the URL of Feed's site icon, or "" for its letter
	ReturnTo string           // where the row's Save and Star buttons send the user back to
	Debug    *articleRowDebug // the row's debug line; nil unless debug mode is on
	Divider  bool             // the "You were here" line goes above this row
	Position time.Time        // the row's position in the reader's timeline (see rss.ArticleWithFeed); zero elsewhere
	Eager    bool             // load the card image at once: the first row with an image on a list's first page
	Follow   *followButton    // Follow in the foot, for a feed the reader doesn't follow; a section's Recent posts only
	NoAvatar bool             // name Feed without its avatar; a site's page, whose head has the site's
	// Newsletter marks a row of a newsletter feed's own page, whose Feed is
	// zero; elsewhere Feed says so (see IsNewsletter).
	Newsletter bool
	// Clip is a clipping's source, named in place of its feed, Clippings
	// (fillSources); nil for any other article.
	Clip *clipSource
	// OnClippings marks a row of /clippings, which leaves out the clip
	// mark: every row there is a clipping.
	OnClippings bool
	// PublicURL is a newsletter article's canonical URL when a web feed
	// has the same post (fillPublicURLs), which Share may share; "" for
	// none.
	PublicURL string
}

// clipSource is where a clipping is from: the site its address keys to
// (discovery.SiteKey) when Paper Round knows it, else its host.
type clipSource struct {
	Site rss.Site // the known site; zero for an unknown host
	Host string   // the article's host (rss.Article.URLHost)
	Icon string   // the URL of Site's icon, or "" for its letter
}

// Name is how the row names the source: the site's name, else the host.
func (c clipSource) Name() string {
	if c.Site.ID != "" {
		return siteName(c.Site)
	}
	return c.Host
}

// AvatarID is what tints the source's avatar: the site's ID, as for its
// feeds, else the host.
func (c clipSource) AvatarID() string {
	return cmp.Or(c.Site.ID, c.Host)
}

// newClipSource is the source of the clipping a, from sites, the known
// sites by host (SiteStore.GetByHosts).
func newClipSource(a rss.Article, sites map[string]rss.Site) *clipSource {
	src := &clipSource{Host: a.URLHost()}
	if key := clipSiteKey(a); key != "" {
		src.Site = sites[key]
	}
	return src
}

// clipSiteKey is the site key of the clipping a's address, "" when it
// doesn't parse.
func clipSiteKey(a rss.Article) string {
	u, err := url.Parse(a.URL)
	if err != nil || u.Host == "" {
		return ""
	}
	return discovery.SiteKey(u)
}

// When is the time the row's kicker shows: the article's published date,
// else, for a clipping, when it was clipped, which is also where it sits
// in the timeline; zero for any other undated article.
func (r articleRow) When() time.Time {
	if r.Article.PublishedAt.IsZero() && r.Clip != nil {
		return r.Article.CreatedAt
	}
	return r.Article.PublishedAt
}

// SourceName is the name the row's kicker gives its source: a clipping's
// site, else its feed's title.
func (r articleRow) SourceName() string {
	if r.Clip != nil {
		return r.Clip.Name()
	}
	return cmp.Or(r.Feed.Title, r.Feed.Url)
}

// IsNewsletter reports whether the row's article is in a reader's
// newsletter feed.
func (r articleRow) IsNewsletter() bool {
	return r.Newsletter || r.Feed.IsNewsletter()
}

// ShareURL is the link the row's Share button shares (the share-button
// partial): the article's canonical URL, or "" for no Share. A newsletter's
// article, whose links can be personal, shares only a post a web feed has
// too (PublicURL).
func (r articleRow) ShareURL() string {
	if r.IsNewsletter() {
		return r.PublicURL
	}
	return r.Article.CanonicalURL
}

// fillPublicURLs sets PublicURL on each newsletter row whose post a web
// feed has too, looked up together.
func (s *Server) fillPublicURLs(r *http.Request, rows []articleRow) {
	var urls []string
	for _, row := range rows {
		if row.IsNewsletter() && row.Article.CanonicalURL != "" {
			urls = append(urls, row.Article.CanonicalURL)
		}
	}
	public := s.publicURLs(r, urls)
	for i := range rows {
		if rows[i].IsNewsletter() {
			rows[i].PublicURL = public[rows[i].Article.CanonicalURL]
		}
	}
}

// publicURLs returns, of newsletter articles' canonicalURLs, each one a
// web feed's article has too, keyed by itself, for Share. Share is
// decoration: on a store error it logs, and there's none.
func (s *Server) publicURLs(r *http.Request, canonicalURLs []string) map[string]string {
	urls := map[string]string{}
	canonicalURLs = slices.DeleteFunc(slices.Clone(canonicalURLs), func(u string) bool { return u == "" })
	if len(canonicalURLs) == 0 {
		return urls
	}
	public, err := s.services.ArticleService.PublicCopies(r.Context(), canonicalURLs)
	if err != nil {
		s.logError(r, err)
		return urls
	}
	for u, ok := range public {
		if ok {
			urls[u] = u
		}
	}
	return urls
}

// Byline returns the row's authors for its kicker (rss.Article.ShortByline),
// or "" when the article's only author is the feed's name the kicker
// already shows.
func (r articleRow) Byline() string {
	authors := r.Article.Authors
	if r.Feed.ID != "" && len(authors) == 1 && strings.EqualFold(strings.TrimSpace(authors[0]), strings.TrimSpace(r.SourceName())) {
		return ""
	}
	return r.Article.ShortByline()
}

// markFirstImageEager sets Eager on the first row with a card image. Call it
// only for a list's first page: rows on later pages (before) are appended by
// infinite scroll, below the fold by definition. On a phone that first image
// is usually the page's largest element; the rest stay lazy, since they're
// publishers' full-size images most readers never scroll to, and the
// browser's lazy loading already fetches them as they near the viewport.
func markFirstImageEager(rows []articleRow) {
	for i := range rows {
		if rows[i].Article.CardImageURL() != "" {
			rows[i].Eager = true
			return
		}
	}
}

// clipSourceOf is the source of the clipping article of feed, a page's one
// article, as fillSources finds a row's.
func (s *Server) clipSourceOf(r *http.Request, article rss.Article, feed rss.Feed) *clipSource {
	row := []articleRow{{Article: article, Feed: feed}}
	s.fillSources(r, row)
	return row[0].Clip
}

// fillSources fills in what each row's kicker shows of its source: Icon,
// when its feed's site has one, and Clip on each clipping (a row of a
// Clippings feed), with its site's icon. One lookup of the page's
// clippings' sites, by key, then one of all the icons. Sources are
// decoration: on a store error it logs, and the clippings name their
// hosts, the rows their letters.
func (s *Server) fillSources(r *http.Request, rows []articleRow) {
	s.fillClipSources(r, rows)
	var siteIDs []string
	for _, row := range rows {
		switch {
		case row.Clip != nil:
			if row.Clip.Site.ID != "" {
				siteIDs = append(siteIDs, row.Clip.Site.ID)
			}
		// An owned feed's internal site has no icon.
		case row.Feed.ID != "" && !row.Feed.IsOwned():
			siteIDs = append(siteIDs, row.Feed.SiteID)
		}
	}
	if len(siteIDs) == 0 {
		return
	}
	icons := s.pageIcons(r, siteIDs)
	for i := range rows {
		switch row := &rows[i]; {
		case row.Clip != nil:
			if row.Clip.Site.ID != "" {
				row.Clip.Icon = icons[row.Clip.Site.ID]
			}
		case !row.Feed.IsOwned():
			row.Icon = icons[row.Feed.SiteID]
		}
	}
}

// fillClipSources sets Clip on each clipping's row, from the sites their
// addresses key to, looked up together.
func (s *Server) fillClipSources(r *http.Request, rows []articleRow) {
	var keys []string
	for _, row := range rows {
		if row.Feed.IsClippings() {
			if key := clipSiteKey(row.Article); key != "" {
				keys = append(keys, key)
			}
		}
	}
	sites := map[string]rss.Site{}
	if len(keys) > 0 {
		var err error
		if sites, err = s.services.SiteService.GetByHosts(r.Context(), keys); err != nil {
			s.logError(r, err)
		}
	}
	for i := range rows {
		if rows[i].Feed.IsClippings() {
			rows[i].Clip = newClipSource(rows[i].Article, sites)
		}
	}
}

// fillRead sets Read on each row userID has read.
func (s *Server) fillRead(ctx context.Context, userID string, rows []articleRow) error {
	return fillMark(ctx, userID, rows, s.services.ReadService.ReadArticleIDs, func(row *articleRow, on bool) { row.Read = on })
}

// fillSaved sets Saved on each row userID has saved.
func (s *Server) fillSaved(ctx context.Context, userID string, rows []articleRow) error {
	return fillMark(ctx, userID, rows, s.services.SaveService.SavedArticleIDs, func(row *articleRow, on bool) { row.Saved = on })
}

// fillStarred sets Starred on each row userID has starred.
func (s *Server) fillStarred(ctx context.Context, userID string, rows []articleRow) error {
	return fillMark(ctx, userID, rows, s.services.StarService.StarredArticleIDs, func(row *articleRow, on bool) { row.Starred = on })
}

// fillMark sets a mark on each row whose article marked reports, with set.
func fillMark(ctx context.Context, userID string, rows []articleRow,
	marked func(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error),
	set func(row *articleRow, on bool)) error {
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.Article.ID
	}
	on, err := marked(ctx, userID, ids)
	if err != nil {
		return err
	}
	for i := range rows {
		set(&rows[i], on[rows[i].Article.ID])
	}
	return nil
}

// followButton is Follow for a feed (partials/discover_feed.html's
// follow-form), in one of two kinds, by the page it's on:
//   - On a page that manages the feed, its own and its site's (Manage),
//     Following is a pressed button that unfollows, by way of a
//     confirmation when the subscription has a name or tags
//     (feedUnsubscribeHandler).
//   - In a list for finding feeds (Discover's rows, a section's Feeds and
//     Recent posts, search results), a followed feed shows "✓ Following"
//     linking to its page, where it's managed, and Follow turns into that
//     label once pressed.
type followButton struct {
	FeedID   string
	Label    string // rss.DiscoverFeed.Label
	ReturnTo string
	// Following is whether the reader follows the feed.
	Following bool
	// Manage makes Following a pressed button that unfollows, rather than
	// a label.
	Manage bool
	// Reload posts it as a plain form, without save-star.ts's toggle in
	// place, for a page whose other controls depend on following (the
	// feed's page, whose Edit is only for a followed feed).
	Reload bool
}
