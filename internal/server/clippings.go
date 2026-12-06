package server

import (
	"errors"
	"net/http"
	"net/url"
	"strings"

	"github.com/grodier/rss/internal/discovery"
	"github.com/grodier/rss/internal/httpserve"
	"github.com/grodier/rss/internal/ingest"
	"github.com/grodier/rss/internal/ratelimit"
	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/textcut"
	"github.com/grodier/rss/internal/validator"
)

// clipForm is what /clip's form and its confirmation post to POST
// /clippings.
type clipForm struct {
	URL   string `form:"url"`
	Title string `form:"title"`
	Save  bool   `form:"save"` // "Add and save"
	// ReturnTo is where a new clipping sends the reader back to, in place
	// of /clip: /clippings, from its "Add a link".
	ReturnTo            string `form:"return_to"`
	validator.Validator `form:"-"`
}

// The messages /clip shows for a refused address and the rate limit.
const (
	clipInvalidMessage = "Enter a web address, like https://example.com/article."
	clipAppLinkMessage = "That's a Paper Round link. Clip the article's own address instead."
	clipLimitMessage   = "You've clipped a lot in the last few minutes. Try again in a little while."
)

// clipData is clip.html's data. With no Clip, the page is the form with an
// Address field (empty, or the address refused with its error).
type clipData struct {
	Nav   navData
	Flash string
	Form  clipForm
	Clip  *clipView
}

// clipView is the article /clip is about: what the reader already has of
// it (Match), else what Add would add.
type clipView struct {
	Address string // the address to clip, parsed
	Host    string // its host, without "www."
	Title   string // the article's title: its stand-in until it's added
	Match   rss.ClipMatch
}

// parseClipURL reads an address to clip as discovery.ParseInput does, so
// one pasted without https:// works. It returns the field's error for
// anything that isn't an http(s) address of at most rss.ClipMaxURLBytes,
// and for a link to the app itself, whose page enrichment would fetch as
// the login page and take its title from (as lookups refuse one,
// isAppLink).
func (s *Server) parseClipURL(raw string) (u *url.URL, errMsg string) {
	u, err := discovery.ParseInput(raw)
	switch {
	case err != nil || len(u.String()) > rss.ClipMaxURLBytes:
		return nil, clipInvalidMessage
	case s.isAppLink(u):
		return nil, clipAppLinkMessage
	}
	return u, ""
}

// newClipView is the view of u, titled title, before it's found or added.
func newClipView(u *url.URL, title string) *clipView {
	a := rss.Article{URL: u.String()}
	return &clipView{Address: u.String(), Host: a.URLHost(), Title: rss.ClipTitle(title, u.String())}
}

// clipHandler shows /clip: with url (and title, from the bookmarklet), the
// article and whether the reader already has it, in their Clippings or a
// feed they follow, else the buttons that add it; without url, a form for
// an address; with an invalid one, that form with its error, as a 400. It
// writes nothing: adding is a POST (clipCreateHandler).
func (s *Server) clipHandler(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	data := clipData{
		Nav:   s.nav(r, "feeds"),
		Flash: s.sessionManager.PopString(r.Context(), "flash"),
		Form:  clipForm{URL: q.Get("url"), Title: textcut.Bytes(q.Get("title"), rss.ClipMaxTitleBytes)},
	}
	if strings.TrimSpace(data.Form.URL) == "" {
		s.renderClip(w, r, http.StatusOK, data)
		return
	}
	u, msg := s.parseClipURL(data.Form.URL)
	if msg != "" {
		data.Form.AddFieldError("url", msg)
		s.renderClip(w, r, http.StatusBadRequest, data)
		return
	}

	userID, _ := s.authenticatedUserID(r)
	m, err := s.services.ClippingService.Find(r.Context(), userID, ingest.CanonicalURL(u.String()))
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	data.Clip = newClipView(u, data.Form.Title)
	data.Clip.Match = m
	if m.Found() {
		// The article as the reader has it: once enrichment has run, a
		// clipping's title is its page's.
		a, err := s.services.ArticleService.GetVisible(r.Context(), userID, m.ArticleID)
		switch {
		case err == nil:
			data.Clip.Title = a.DisplayTitle()
		case !errors.Is(err, rss.ErrNoRecord): // gone since: the stand-in will do
			s.serverErrorHTML(w, r, err)
			return
		}
	}
	s.renderClip(w, r, http.StatusOK, data)
}

// clipCreateHandler adds the posted address to the reader's Clippings
// (and to Saved, for "Add and save"), then sends them back to /clip for
// it, which says it's in their Clippings, or to the local return_to with
// the same flash (/clippings' "Add a link"). A link they already have isn't
// added again: /clip for it, without a flash, says where it is, wherever
// it was posted from. Each
// reader may clip clipLimiter's allowance, since each clip costs a page
// fetch.
func (s *Server) clipCreateHandler(w http.ResponseWriter, r *http.Request) {
	var form clipForm
	if err := s.decodePostForm(w, r, &form); err != nil {
		s.formErrorResponse(w, r, err)
		return
	}
	form.Title = textcut.Bytes(form.Title, rss.ClipMaxTitleBytes)
	data := clipData{Nav: s.nav(r, "feeds"), Form: form}
	u, msg := s.parseClipURL(form.URL)
	if msg != "" {
		data.Form.AddFieldError("url", msg)
		s.renderClip(w, r, http.StatusUnprocessableEntity, data)
		return
	}

	userID, _ := s.authenticatedUserID(r)
	if ok, retryAfter := s.clipLimiter.AllowWithRetry(userID); !ok {
		ratelimit.SetRetryAfter(w, retryAfter)
		data.Form.AddNonFieldError(clipLimitMessage)
		data.Clip = newClipView(u, form.Title)
		s.renderClip(w, r, http.StatusTooManyRequests, data)
		return
	}

	back := "/clip?" + url.Values{"url": {u.String()}}.Encode()
	articleID, _, err := s.services.ClippingService.Add(r.Context(), userID, u, form.Title)
	switch {
	case errors.Is(err, rss.ErrDuplicateClipping):
		http.Redirect(w, r, back, http.StatusSeeOther)
		return
	case err != nil:
		s.serverErrorHTML(w, r, err)
		return
	}
	flash := "Added to Clippings."
	if form.Save {
		if err := s.services.SaveService.Save(r.Context(), userID, articleID); err != nil {
			s.serverErrorHTML(w, r, err)
			return
		}
		flash = "Added to Clippings and saved."
	}
	s.sessionManager.Put(r.Context(), "flash", flash)
	http.Redirect(w, r, httpserve.SafeReturnPath(form.ReturnTo, back), http.StatusSeeOther)
}

// clippingsHandler shows /clippings: "Add a link", then the reader's
// clippings, newest clipped first, a page at a time, each named by its
// site. Before their first clip they have no Clippings feed
// (ClippingStore.Feed), and the page's empty state says what it's for.
// It's the Clippings feed's one page: /feeds/{id} redirects here.
func (s *Server) clippingsHandler(w http.ResponseWriter, r *http.Request) {
	before, err := decodeCursor(r.URL.Query().Get("before"))
	if err != nil {
		s.errorHTML(w, r, http.StatusBadRequest, "Bad request", "That link to older clippings isn't valid.")
		return
	}
	userID, _ := s.authenticatedUserID(r)
	feed, err := s.services.ClippingService.Feed(r.Context(), userID)
	if err != nil && !errors.Is(err, rss.ErrNoRecord) {
		s.serverErrorHTML(w, r, err)
		return
	}

	var rows []articleRow
	next := ""
	if feed.ID != "" {
		// A Clippings feed's order is the order clipped: its articles have
		// no published date (ClippingRepository.Add).
		var articles []rss.Article
		if articles, next, err = s.feedArticles(r.Context(), feed.ID, before); err != nil {
			s.serverErrorHTML(w, r, err)
			return
		}
		rows = make([]articleRow, len(articles))
		for i, a := range articles {
			rows[i] = articleRow{Article: a, Feed: feed, OnClippings: true, ReturnTo: r.URL.RequestURI()}
		}
		if err := s.fillRead(r.Context(), userID, rows); err != nil {
			s.serverErrorHTML(w, r, err)
			return
		}
		if err := s.fillSaved(r.Context(), userID, rows); err != nil {
			s.serverErrorHTML(w, r, err)
			return
		}
		if err := s.fillStarred(r.Context(), userID, rows); err != nil {
			s.serverErrorHTML(w, r, err)
			return
		}
		s.fillSources(r, rows)
		s.fillDebug(r, rows)
		if before.IsZero() {
			markFirstImageEager(rows)
		}
	}

	data := struct {
		Nav    navData
		Flash  string
		Feed   rss.Feed // zero before the first clip
		Rows   []articleRow
		Before bool
		Next   string
	}{
		Nav:    s.nav(r, "feeds"),
		Flash:  s.sessionManager.PopString(r.Context(), "flash"),
		Feed:   feed,
		Rows:   rows,
		Before: !before.IsZero(),
		Next:   next,
	}
	if err := s.renderHTML(w, http.StatusOK, "clippings.html", data); err != nil {
		s.serverErrorHTML(w, r, err)
	}
}

func (s *Server) renderClip(w http.ResponseWriter, r *http.Request, status int, data clipData) {
	if err := s.renderHTML(w, status, "clip.html", data); err != nil {
		s.serverErrorHTML(w, r, err)
	}
}

// clippingRemovedFlash is the flash after removing a clipping.
const clippingRemovedFlash = "Removed from Clippings."

// clippingRemoveForm is what the article page's "Remove from Clippings"
// and the confirmation's Remove post.
type clippingRemoveForm struct {
	// Confirm is set by the confirmation, which already says what's lost.
	Confirm bool `form:"confirm"`
}

// visibleClipping is visibleArticle for the reader's own clippings: any
// other article is a 404, as is another reader's clipping, which
// visibleArticle already refuses. If ok is false it has already written
// the response.
func (s *Server) visibleClipping(w http.ResponseWriter, r *http.Request) (article rss.Article, feed rss.Feed, ok bool) {
	article, ok = s.visibleArticle(w, r)
	if !ok {
		return rss.Article{}, rss.Feed{}, false
	}
	userID, _ := s.authenticatedUserID(r)
	feed, err := s.services.FeedService.GetVisible(r.Context(), userID, article.FeedID)
	switch {
	case errors.Is(err, rss.ErrNoRecord) || (err == nil && !feed.IsClippings()):
		s.notFoundResponse(w, r)
		return rss.Article{}, rss.Feed{}, false
	case err != nil:
		s.serverErrorHTML(w, r, err)
		return rss.Article{}, rss.Feed{}, false
	}
	return article, feed, true
}

// clippingRemoveHandler deletes one of the reader's clippings, and with it
// their read, save and star of it, then sends them to /clippings with a
// flash. A clipping that's saved or starred goes to the confirmation
// (clippingRemoveConfirmHandler) first, unless the form is that
// confirmation's (confirm=true), as Unfollow does: the delete itself
// keeps one that is (RemoveUnmarked), so a save made meanwhile isn't lost
// unannounced.
func (s *Server) clippingRemoveHandler(w http.ResponseWriter, r *http.Request) {
	article, _, ok := s.visibleClipping(w, r)
	if !ok {
		return
	}
	var form clippingRemoveForm
	if err := s.decodePostForm(w, r, &form); err != nil {
		s.formErrorResponse(w, r, err)
		return
	}

	userID, _ := s.authenticatedUserID(r)
	remove := s.services.ClippingService.Remove
	if !form.Confirm {
		remove = s.services.ClippingService.RemoveUnmarked
	}
	err := remove(r.Context(), userID, article.ID)
	if errors.Is(err, rss.ErrNoRecord) && !form.Confirm {
		// Kept because it's saved or starred, else removed since, in
		// another tab.
		saved, starred, merr := s.services.ClippingService.Marks(r.Context(), userID, article.ID)
		switch {
		case merr != nil:
			err = merr
		case saved || starred:
			http.Redirect(w, r, "/articles/"+article.ID+"/remove", http.StatusSeeOther)
			return
		}
	}
	if err != nil {
		if errors.Is(err, rss.ErrNoRecord) { // removed since, in another tab
			s.notFoundResponse(w, r)
		} else {
			s.serverErrorHTML(w, r, err)
		}
		return
	}
	s.sessionManager.Put(r.Context(), "flash", clippingRemovedFlash)
	http.Redirect(w, r, "/clippings", http.StatusSeeOther)
}

// clippingRemoveConfirmHandler is the confirmation before removing a
// clipping that's saved or starred: the clipping, what else goes with it,
// then Remove, which posts to clippingRemoveHandler with confirm=true, and
// Cancel, back to the article. It writes nothing.
func (s *Server) clippingRemoveConfirmHandler(w http.ResponseWriter, r *http.Request) {
	article, feed, ok := s.visibleClipping(w, r)
	if !ok {
		return
	}
	userID, _ := s.authenticatedUserID(r)
	saved, starred, err := s.services.ClippingService.Marks(r.Context(), userID, article.ID)
	if err != nil {
		s.serverErrorHTML(w, r, err)
		return
	}
	row := []articleRow{{Article: article, Feed: feed}}
	s.fillSources(r, row)

	data := struct {
		Nav     navData
		Article rss.Article
		Clip    *clipSource
		Loses   string // removeLoses
	}{
		Nav:     s.nav(r, "feeds"),
		Article: article,
		Clip:    row[0].Clip,
		Loses:   removeLoses(saved, starred),
	}
	if err := s.renderHTML(w, http.StatusOK, "clipping_remove.html", data); err != nil {
		s.serverErrorHTML(w, r, err)
	}
}

// removeLoses is the confirmation's line for what else removing a
// clipping takes away, or "" for nothing (unsaved and unstarred since, in
// another tab).
func removeLoses(saved, starred bool) string {
	const after = " Removing it removes it from there too."
	switch {
	case saved && starred:
		return "It's also saved and starred." + after
	case saved:
		return "It's also in Saved." + after
	case starred:
		return "It's also starred." + after
	}
	return ""
}
