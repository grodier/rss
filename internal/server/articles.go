package server

import (
	"cmp"
	"context"
	"errors"
	"html/template"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/grodier/rss/internal/discovery"
	"github.com/grodier/rss/internal/feedparse"
	"github.com/grodier/rss/internal/httpserve"
	"github.com/grodier/rss/internal/ratelimit"
	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/sanitize"
)

// articleHandler shows an article's content, else its summary, with a link to
// the original. Any logged-in user can open any article, except one in
// another reader's newsletter feed, which is a 404.
func (s *Server) articleHandler(w http.ResponseWriter, r *http.Request) {
	article, ok := s.visibleArticle(w, r)
	if !ok {
		return
	}

	// Opening the article page marks it read. GET handlers otherwise never
	// write, since CrossOriginProtection doesn't cover GET (see feedHandler).
	// This write is idempotent and only records that this user opened this
	// page, so a forged request gains nothing beyond a read marker.
	userID, _ := s.authenticatedUserID(r)
	if err := s.services.ReadService.MarkRead(r.Context(), userID, article.ID); err != nil {
		s.logError(r, err) // the page still renders
	}

	feed, err := s.services.FeedService.GetVisible(r.Context(), userID, article.FeedID)
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}

	site, err := s.services.SiteService.GetByID(r.Context(), feed.SiteID)
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}

	// The header and "Read on" show the user's name for the feed, if they
	// subscribe to it and have named it.
	var name string
	following := false
	sub, err := s.services.SubscriptionService.Get(r.Context(), userID, feed.ID)
	switch {
	case err == nil:
		name, following = sub.Title, true
	case !errors.Is(err, rss.ErrNoRecord):
		s.serverErrorHTML(w, r, err)
		return
	}
	if name != "" {
		feed.Title = name
	}

	// Relative URLs in the body resolve against the article's address, else
	// the feed's.
	base, err := url.Parse(article.URL)
	if err != nil || article.URL == "" {
		base, _ = url.Parse(feed.Url)
	}
	raw := article.Content
	if raw == "" {
		raw = article.Summary
	}

	// A web feed's article whose reader asked for its full text shows it in
	// place of the feed's, once it's here; one whose feed looks like it sent
	// only a summary offers to get it.
	var full rss.FullArticle
	if !feed.IsOwned() && article.URL != "" {
		full, err = s.services.ArticleService.FullArticle(r.Context(), article.ID)
		if err != nil {
			s.serverErrorHTML(w, r, err)
			return
		}
	}
	loadFull := full.State == rss.FullArticleNone && !feed.IsOwned() && article.URL != "" && summaryOnly(article, raw)
	// A page with little more than the feed's text (a short article that
	// was whole) keeps the feed's text, and the page says so.
	fullSame := full.State == rss.FullArticleLoaded && addsLittle(raw, full.Content)
	if full.State == rss.FullArticleLoaded && !fullSame {
		raw = full.Content
	}

	// The card image goes above the text unless the text already shows it.
	// Its fallback, for when it fails to load, has to pass the same test.
	var leadImage, leadImageFallback string
	if img := article.CardImageURL(); img != "" && !sanitize.ShowsImage(raw, base, img) {
		leadImage = img
		if fb := article.CardImageFallbackURL(); fb != "" && !sanitize.ShowsImage(raw, base, fb) {
			leadImageFallback = fb
		}
	}

	// The title the page shows, which the body mustn't repeat: a post (no
	// title in its feed) shows none, so its body keeps its first heading.
	var shownTitle string
	if !article.Untitled() {
		shownTitle = article.Title
	}
	// A newsletter's HTML was made for mail clients, so it gets the email
	// pass first (see sanitize.Email).
	var body sanitize.Body
	if feed.IsNewsletter() {
		body = sanitize.Email(raw, shownTitle)
	} else {
		body = sanitize.HTML(raw, base, shownTitle)
	}

	saved, err := s.services.SaveService.SavedArticleIDs(r.Context(), userID, []string{article.ID})
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	starred, err := s.services.StarService.StarredArticleIDs(r.Context(), userID, []string{article.ID})
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}

	var debug *articleDebugView
	if s.debugEnabled(r) {
		d, err := s.services.DebugService.ArticleDebug(r.Context(), userID, article.ID)
		if err != nil {
			s.serverErrorHTML(w, r, err)
			return
		}
		debug = newArticleDebugView(article, d, body.HTML, leadImage, time.Now())
		// Rendering only: the list line's link opens the panel.
		debug.Open = r.URL.Query().Get("debug") == "1"
	}

	data := struct {
		Nav               navData
		Article           rss.Article
		Feed              rss.Feed
		Site              rss.Site
		ReadOn            string
		Icons             map[string]string
		LeadImage         string
		LeadImageFallback string
		Body              template.HTML
		Contents          []outlineItem
		Saved             bool
		Starred           bool
		ReturnTo          string
		// ShareURL is what Share shares, "" for no Share: a newsletter's
		// only when a web feed has the same post (its links can be
		// personal; articleRow.ShareURL).
		ShareURL string
		// FeedOffer is a newsletter's offer to follow the web feed with the
		// same posts instead, at the end of the article; nil for none.
		FeedOffer *feedOffer
		// Reply is Reply by email's mailto: link, for a newsletter whose
		// Reply-To parses; "" for none.
		Reply string
		// Clip is a clipping's source, which the header names in place of
		// Clippings, as its row does; nil for any other article.
		Clip *clipSource
		// LoadFull offers Load full article: a web feed's article that looks
		// like its feed sent only a summary (summaryOnly), whose full text
		// hasn't been asked for.
		LoadFull bool
		// Fetching is set while a page is fetched for the first time, for a
		// clipping with nothing to show yet or for a full article asked
		// for: the page says it's getting it, and checks again
		// (page-fetching.ts, or a meta refresh).
		Fetching bool
		// FullFailed is set when the full article asked for couldn't be got
		// (yet: a page that failed to load is tried again later).
		FullFailed bool
		// FullLoaded is set when the text shown is the full article, from
		// its page rather than its feed: the page says so.
		FullLoaded bool
		// FullSame is set when the full article got from its page had
		// little more text than its feed's (addsLittle): the feed's text is
		// shown, and the page says its page was checked.
		FullSame bool
		Debug    *articleDebugView
	}{
		Nav:               s.nav(r, ""),
		Article:           article,
		Feed:              feed,
		Site:              site,
		ReadOn:            readOnLabel(article, site, name),
		LeadImage:         leadImage,
		LeadImageFallback: leadImageFallback,
		Body:              body.HTML,
		Contents:          contents(body.Outline),
		Saved:             saved[article.ID],
		Starred:           starred[article.ID],
		ReturnTo:          r.URL.RequestURI(),
		LoadFull:          loadFull,
		Fetching:          full.State == rss.FullArticleFetching,
		FullFailed:        full.State == rss.FullArticleFailed,
		FullLoaded:        full.State == rss.FullArticleLoaded && !fullSame,
		FullSame:          fullSame,
		Debug:             debug,
	}
	if feed.IsNewsletter() {
		data.Reply = replyURL(feed.ReplyTo, article.DisplayTitle())
		data.ShareURL = s.publicURLs(r, []string{article.CanonicalURL})[article.CanonicalURL]
		data.FeedOffer = s.feedOfferFor(r, feed, name, following, r.URL.RequestURI())
	} else {
		data.ShareURL = article.CanonicalURL
	}
	if feed.IsClippings() {
		data.Clip = s.clipSourceOf(r, article, feed)
		if body.HTML == "" && article.PageDescription == "" {
			// Decoration: on an error, the page says it couldn't get the
			// text, which a reload corrects.
			fetching, err := s.services.ClippingService.Fetching(r.Context(), article.ID)
			if err != nil {
				s.logError(r, err)
			}
			data.Fetching = fetching
		}
	} else if !feed.IsOwned() { // its internal site has no icon to look up
		data.Icons = s.pageIcons(r, []string{site.ID})
	}

	if err := s.renderHTML(w, http.StatusOK, "article.html", data); err != nil {
		s.serverErrorHTML(w, r, err)
	}
}

// summaryLen is the fewest characters of text a feed's article has when its
// feed sends the whole article: WordPress's excerpts are 55 words, about
// 350 characters, and an article rarely fits in one paragraph.
const summaryLen = 500

// summaryOnly reports whether an article looks like its feed sent only a
// summary of it, raw being its HTML from the feed (its content, else its
// summary): none, or under summaryLen characters of text. A post (no title
// in its feed, as on social sites) is short because it's whole, and an
// episode's (audio or video) text is its show notes, so neither does.
func summaryOnly(a rss.Article, raw string) bool {
	return !a.Untitled() && a.MediaType == "" && utf8.RuneCountInString(feedparse.HTMLToText(raw)) < summaryLen
}

// addsLittle reports whether full, a full article's HTML from its page,
// is its feed's text, raw, with little more: it starts as the feed's does
// (sameStart characters, spaces collapsed), and has from 9/10 to 6/5 as
// much text. A feed can't say whether its short text is a summary or the
// whole of a short article, so Load full article is offered for both; for
// the second, the page's article is the same text, or the same with a line
// of its page's furniture. A page with less, or other text (a notice, a
// caption), isn't the same, nor is a feed with no text to compare.
func addsLittle(raw, full string) bool {
	feed, page := collapsedText(raw), collapsedText(full)
	feedLen, pageLen := utf8.RuneCountInString(feed), utf8.RuneCountInString(page)
	start := []rune(feed)[:min(feedLen, sameStart)]
	return feedLen > 0 && strings.Contains(page, string(start)) && pageLen*10 >= feedLen*9 && pageLen*5 < feedLen*6
}

// sameStart is how much of a feed's text addsLittle looks for at the start
// of its page's: enough to tell an article from other text, short enough
// to come before a summary's "Continue reading".
const sameStart = 60

// collapsedText is html's text with its spaces collapsed.
func collapsedText(html string) string {
	return strings.Join(strings.Fields(feedparse.HTMLToText(html)), " ")
}

// articleLoadFullHandler asks for the article's full text, extracted from
// its web page in the background, then sends the reader back to the
// article page, which says it's getting it until it's there (Load full
// article). Only a web feed's article with a URL can be loaded, once:
// asking again, or for one already loaded or given up on, changes nothing.
// Each request that queues a fetch counts against pageFetchLimiter, as a
// clipping does.
func (s *Server) articleLoadFullHandler(w http.ResponseWriter, r *http.Request) {
	article, ok := s.visibleArticle(w, r)
	if !ok {
		return
	}
	back := "/articles/" + article.ID

	userID, _ := s.authenticatedUserID(r)
	feed, err := s.services.FeedService.GetVisible(r.Context(), userID, article.FeedID)
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	if feed.IsOwned() || article.URL == "" {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}
	full, err := s.services.ArticleService.FullArticle(r.Context(), article.ID)
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	if full.State != rss.FullArticleNone {
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	}

	if ok, retryAfter := s.pageFetchLimiter.AllowWithRetry(userID); !ok {
		ratelimit.SetRetryAfter(w, retryAfter)
		s.errorHTML(w, r, http.StatusTooManyRequests, "Too many requests", pageFetchLimitMessage)
		return
	}
	if err := s.services.ArticleService.LoadFullArticle(r.Context(), article.ID); err != nil {
		if errors.Is(err, rss.ErrNoRecord) {
			s.notFoundResponse(w, r)
		} else {
			s.serverErrorHTML(w, r, err)
		}
		return
	}
	http.Redirect(w, r, back, http.StatusSeeOther)
}

// outlineMin is how many section headings an article needs for its page to
// show a contents list: with fewer, it's a short piece and a list is noise.
const outlineMin = 3

// outlineItem is one entry in an article's contents list: a section heading
// and the <h3>s under it.
type outlineItem struct {
	sanitize.Heading
	Children []sanitize.Heading
}

// contents returns the article page's contents list for the headings of
// its body (sanitize.Body's Outline): nil with fewer than outlineMin, else
// each <h3> under the <h2> before it, and an <h3> before any <h2> at the top
// level.
func contents(headings []sanitize.Heading) []outlineItem {
	if len(headings) < outlineMin {
		return nil
	}
	var items []outlineItem
	for _, h := range headings {
		if h.Level == 3 && len(items) > 0 && items[len(items)-1].Level == 2 {
			last := &items[len(items)-1]
			last.Children = append(last.Children, h)
			continue
		}
		items = append(items, outlineItem{Heading: h})
	}
	return items
}

// readOnLabel returns the name the article page's "Read on" button shows: the
// article's host (without "www.") when its URL is on another site than site;
// else, for a site on a shared host ("medium.com/@alice"), its platform
// ("Medium"), since the page's header already names the feed; else name (the
// user's name for the article's feed, "" if none), else the site's title,
// else its key. Hosts on a subdomain of each other count as the same site,
// and a site on a shared host is on its host.
func readOnLabel(article rss.Article, site rss.Site, name string) string {
	host := strings.ToLower(article.URLHost())
	siteHost := discovery.KeyHost(site.Host)
	if host == "" || host == siteHost ||
		strings.HasSuffix(host, "."+siteHost) || strings.HasSuffix(siteHost, "."+host) {
		return cmp.Or(discovery.Platform(site.Host), name, site.Title, site.Host)
	}
	return host
}

// articleReadHandler records that the user clicked through to the original
// article from a row: the row's source link pings it (<a ping>, or a beacon
// sent by read-pings.ts). The request body is ignored. CrossOriginProtection rejects
// cross-site POSTs; pings and beacons from our own pages are same-origin.
func (s *Server) articleReadHandler(w http.ResponseWriter, r *http.Request) {
	article, ok := s.visibleArticle(w, r)
	if !ok {
		return
	}

	userID, _ := s.authenticatedUserID(r)
	if err := s.services.ReadService.MarkRead(r.Context(), userID, article.ID); err != nil {
		if errors.Is(err, rss.ErrNoRecord) {
			s.notFoundResponse(w, r)
		} else {
			s.serverErrorHTML(w, r, err)
		}
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// articleImageFailedHandler records that the article's feed image failed to
// load in the reader's browser: image-fallback.ts sends a beacon from an
// image with data-image-failed (rss.Article.ReportsImageFailure). The first
// report queues the article's web page for enrichment, so its image can
// stand in on later views. The request body is ignored; CrossOriginProtection
// rejects cross-site POSTs, as for articleReadHandler.
func (s *Server) articleImageFailedHandler(w http.ResponseWriter, r *http.Request) {
	article, ok := s.visibleArticle(w, r)
	if !ok {
		return
	}

	if err := s.services.ArticleService.ReportImageFailed(r.Context(), article.ID); err != nil {
		if errors.Is(err, rss.ErrNoRecord) {
			s.notFoundResponse(w, r)
		} else {
			s.serverErrorHTML(w, r, err)
		}
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// articleSaveHandler saves an article for the user, and every copy of it
// with it. Saving is quiet: no flash, and it doesn't mark the article read.
func (s *Server) articleSaveHandler(w http.ResponseWriter, r *http.Request) {
	s.toggleAction(w, r, s.services.SaveService.Save)
}

// articleUnsaveHandler removes the user's save of an article and of every
// copy of it. Unsaving an article that isn't saved is a no-op.
func (s *Server) articleUnsaveHandler(w http.ResponseWriter, r *http.Request) {
	s.toggleAction(w, r, s.services.SaveService.Unsave)
}

// articleStarHandler stars an article for the user, and every copy of it
// with it. Like saving, starring is quiet and doesn't mark the article read.
func (s *Server) articleStarHandler(w http.ResponseWriter, r *http.Request) {
	s.toggleAction(w, r, s.services.StarService.Star)
}

// articleUnstarHandler removes the user's star of an article and of every
// copy of it. Unstarring an article that isn't starred is a no-op.
func (s *Server) articleUnstarHandler(w http.ResponseWriter, r *http.Request) {
	s.toggleAction(w, r, s.services.StarService.Unstar)
}

// toggleAction runs what the save, unsave, star and unstar handlers share:
// it calls do with the user and the article named in the URL, then sends the
// user back to the row they posted from (return_to, anchored on
// #article-{id}). save-star.ts posts the same form with fetch and gets a 204
// instead, so it can tell success from a redirect to the login page.
func (s *Server) toggleAction(w http.ResponseWriter, r *http.Request, do func(ctx context.Context, userID, articleID string) error) {
	article, ok := s.visibleArticle(w, r)
	if !ok {
		return
	}
	id := article.ID

	var form returnForm
	if err := s.decodePostForm(w, r, &form); err != nil {
		s.formErrorResponse(w, r, err)
		return
	}

	userID, _ := s.authenticatedUserID(r)
	if err := do(r.Context(), userID, id); err != nil {
		if errors.Is(err, rss.ErrNoRecord) {
			s.notFoundResponse(w, r)
		} else {
			s.serverErrorHTML(w, r, err)
		}
		return
	}

	// save-star.ts posts the form with fetch and only needs to know it worked;
	// a form submission goes back to the row it came from.
	if fetched(r) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Redirect(w, r, withFragment(httpserve.SafeReturnPath(form.ReturnTo, "/"), "article-"+id), http.StatusSeeOther)
}

// withFragment returns path with its fragment, if any, replaced by fragment.
func withFragment(path, fragment string) string {
	if i := strings.IndexByte(path, '#'); i >= 0 {
		path = path[:i]
	}
	return path + "#" + fragment
}
