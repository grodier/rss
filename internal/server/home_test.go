package server

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/net/html"

	"github.com/grodier/rss/internal/rss"
)

const timelineUUID = "123e4567-e89b-12d3-a456-4266141740%02d"

func timelineItems(n int) []rss.ArticleWithFeed {
	items := make([]rss.ArticleWithFeed, n)
	for i := range items {
		at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Add(-time.Duration(i) * time.Minute)
		items[i] = rss.ArticleWithFeed{
			Article: rss.Article{
				ID:         fmt.Sprintf(timelineUUID, i),
				Title:      fmt.Sprintf("Article %d", i),
				TimelineAt: at,
			},
			Feed:     rss.Feed{ID: "feed-1", Title: "Feed One"},
			Position: at,
		}
	}
	return items
}

func getHome(t *testing.T, s *Server, target string, loggedIn bool) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	if loggedIn {
		req = req.WithContext(context.WithValue(req.Context(), authenticatedUserIDContextKey, "user-1"))
	}
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(http.HandlerFunc(s.homeHandler)).ServeHTTP(rr, req)
	return rr
}

func TestHomeHandlerTimeline(t *testing.T) {
	var gotUser string
	var gotBefore rss.ArticleCursor
	var gotLimit int
	calls := 0
	var result []rss.ArticleWithFeed
	var storeErr error
	s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, ArticleService: &fakeArticleStore{
		listTimelineFn: func(ctx context.Context, userID string, filter rss.TimelineFilter, before rss.ArticleCursor, limit int) ([]rss.ArticleWithFeed, error) {
			calls++
			gotUser, gotBefore, gotLimit = userID, before, limit
			return result, storeErr
		},
	}})

	t.Run("rows in order with feed links", func(t *testing.T) {
		result, storeErr = timelineItems(3), nil
		rr := getHome(t, s, "/", true)
		body := rr.Body.String()
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d", rr.Code)
		}
		if gotUser != "user-1" || gotLimit != 31 || !gotBefore.IsZero() {
			t.Errorf("store called with (%q, %+v, %d)", gotUser, gotBefore, gotLimit)
		}
		i0, i1, i2 := strings.Index(body, "Article 0"), strings.Index(body, "Article 1"), strings.Index(body, "Article 2")
		if i0 < 0 || i0 > i1 || i1 > i2 {
			t.Errorf("articles out of order: %d %d %d", i0, i1, i2)
		}
		if !strings.Contains(body, `href="/feeds/feed-1"`) || !strings.Contains(body, "Feed One") {
			t.Errorf("missing feed link: %s", body)
		}
		if !strings.Contains(body, `<script type="module" src="`+entryJS("reading")+`"></script>`) {
			t.Errorf("missing the reading entry's script tag: %s", body)
		}
		if strings.Contains(body, "Older articles") || strings.Contains(body, "Back to newest") {
			t.Errorf("unexpected pager: %s", body)
		}
	})

	// Only the card opens the article, so nothing else pressable is inside
	// it: the source link and the actions are in the foot under it.
	t.Run("a row's card holds only the article's link", func(t *testing.T) {
		result, storeErr = timelineItems(2), nil
		result[0].Article.Authors = []string{"Ada"}
		result[0].Article.URL = "https://example.com/a"
		doc, err := html.Parse(strings.NewReader(getHome(t, s, "/", true).Body.String()))
		if err != nil {
			t.Fatal(err)
		}
		cards := findAll(doc, func(n *html.Node) bool { return hasClass(n, "article-card") })
		if len(cards) != 2 {
			t.Fatalf("%d article cards, want 2", len(cards))
		}
		for _, card := range cards {
			pressable := findAll(card, func(n *html.Node) bool { return n.Data == "a" || n.Data == "button" })
			if len(pressable) != 1 || pressable[0].Parent == nil || !hasClass(pressable[0].Parent, "article-title") {
				t.Errorf("a card has %d links and buttons, want only its title's link", len(pressable))
			}
		}
		for _, class := range []string{"article-source", "article-actions"} {
			for _, n := range findAll(doc, func(n *html.Node) bool { return hasClass(n, class) }) {
				if !hasClassAncestor(n, "article-foot") {
					t.Errorf("a .%s is outside its row's foot", class)
				}
			}
		}
		if got := len(findAll(doc, func(n *html.Node) bool { return hasClass(n, "article-source") })); got != 1 {
			t.Errorf("%d source links, want 1", got)
		}
	})

	t.Run("nav shows the user's monogram", func(t *testing.T) {
		result, storeErr = timelineItems(1), nil
		sess := rss.Session{ID: "session-1", User: rss.User{ID: "user-1", Name: "zoë"}}
		rr := httptest.NewRecorder()
		s.sessionManager.LoadAndSave(http.HandlerFunc(s.homeHandler)).ServeHTTP(rr, requestWithSession(sess))
		want := `aria-hidden="true">Z</span><span>Settings</span>`
		if body := rr.Body.String(); !strings.Contains(body, want) {
			t.Errorf("missing %s in: %s", want, body)
		}
	})

	t.Run("authors in the row's kicker", func(t *testing.T) {
		result, storeErr = timelineItems(4), nil
		result[0].Article.Authors = []string{"Ada"}
		result[1].Article.Authors = []string{"Ada", "Grace", "Linus"}
		result[2].Article.Authors = []string{"Feed One"} // the feed's own name
		body := getHome(t, s, "/", true).Body.String()
		// Undated, so the authors are alone after the feed's name.
		assertBodyContains(t, body,
			`<span class="article-when"><span class="article-author">Ada</span></span>`,
			`<span class="article-when"><span class="article-author" title="Ada, Grace and Linus">Ada and 2 others</span></span>`,
		)
		metas := regexp.MustCompile(`(?s)<p class="article-meta">.*?</p>`).FindAllString(body, -1)
		if len(metas) != 4 {
			t.Fatalf("%d kickers, want 4", len(metas))
		}
		for i, want := range []bool{true, true, false, false} {
			if got := strings.Contains(metas[i], "article-author"); got != want {
				t.Errorf("row %d's kicker has authors = %v, want %v: %s", i, got, want, metas[i])
			}
		}
		for _, foot := range regexp.MustCompile(`(?s)<div class="article-foot">.*?</div>`).FindAllString(body, -1) {
			if strings.Contains(foot, "article-author") {
				t.Errorf("authors in the foot: %s", foot)
			}
		}
	})

	t.Run("also in links each other feed", func(t *testing.T) {
		result, storeErr = timelineItems(2), nil
		result[0].AlsoIn = []rss.Feed{{ID: "feed-2", Title: "Feed Two"}, {ID: "feed-3", Url: "https://example.com/three.xml"}}
		body := getHome(t, s, "/", true).Body.String()
		want := `<p class="article-also-in">Also in: <a href="/feeds/feed-2">Feed Two</a>, <a href="/feeds/feed-3">https://example.com/three.xml</a></p>`
		if !strings.Contains(body, want) {
			t.Errorf("missing %s in: %s", want, body)
		}
		if got := strings.Count(body, "Also in:"); got != 1 {
			t.Errorf(`"Also in:" appears %d times, want 1 (only the row with AlsoIn)`, got)
		}
	})

	t.Run("page values fill gaps", func(t *testing.T) {
		result, storeErr = timelineItems(2), nil
		result[0].Article.Title = ""
		result[0].Article.PageTitle = "Page title"
		result[0].Article.PageImageURL = "https://example.com/page.jpg"
		result[0].Article.PageDescription = "Page description"
		result[1].Article.ImageURL = "https://example.com/feed.jpg"
		result[1].Article.Excerpt = "Feed excerpt"
		result[1].Article.PageTitle = "Other title"
		result[1].Article.PageImageURL = "https://example.com/other.jpg"
		result[1].Article.PageDescription = "Other description"
		body := getHome(t, s, "/", true).Body.String()
		for _, want := range []string{
			`src="https://example.com/page.jpg"`,
			// No title in the feed: a post, whose text is the page's description.
			`<p class="article-post"><a href="/articles/` + result[0].Article.ID + `">Page description</a></p>`,
			`src="https://example.com/feed.jpg"`,
			">Article 1</a>",
			`<p class="article-excerpt">Feed excerpt</p>`,
		} {
			if !strings.Contains(body, want) {
				t.Errorf("missing %s in: %s", want, body)
			}
		}
		// The page's image is only the fallback for the feed's.
		if !strings.Contains(body, `data-fallback-src="https://example.com/other.jpg"`) {
			t.Errorf("page image isn't the feed image's fallback: %s", body)
		}
		for _, bad := range []string{` src="https://example.com/other.jpg"`, "Other title", "Other description"} {
			if strings.Contains(body, bad) {
				t.Errorf("page value %q shown over the feed's: %s", bad, body)
			}
		}
	})

	t.Run("no also in renders nothing", func(t *testing.T) {
		result, storeErr = timelineItems(2), nil
		body := getHome(t, s, "/", true).Body.String()
		if strings.Contains(body, "Also in") || strings.Contains(body, "article-also-in") {
			t.Errorf("unexpected Also in: %s", body)
		}
	})

	t.Run("31 results gives 30 rows and an older link", func(t *testing.T) {
		result, storeErr = timelineItems(31), nil
		body := getHome(t, s, "/", true).Body.String()
		if got := strings.Count(body, `class="article-row"`); got != 30 {
			t.Errorf("rows = %d, want 30", got)
		}
		want := "/timelines/all?before=" + url.QueryEscape(encodeCursor(rss.ArticleCursor{At: result[29].Article.TimelineAt, ID: result[29].Article.ID}))
		if !strings.Contains(body, `rel="next"`) || !strings.Contains(body, "Older articles") {
			t.Fatalf("no older link: %s", body)
		}
		// html/template's URL escaping may differ from QueryEscape; compare decoded.
		start := strings.Index(body, `href="/timelines/all?before=`)
		if start < 0 {
			t.Fatalf("no before link: %s", body)
		}
		href := body[start+len(`href="`):]
		href = href[:strings.Index(href, `"`)]
		gotQ, err := url.ParseRequestURI(href)
		wantQ, _ := url.ParseRequestURI(want)
		if err != nil || gotQ.Query().Get("before") != wantQ.Query().Get("before") {
			t.Errorf("href = %q, want cursor of 30th row %q", href, want)
		}
	})

	t.Run("the older link's cursor is the last row's position", func(t *testing.T) {
		result, storeErr = timelineItems(31), nil
		// The reader's own position, above the shared one.
		result[29].Position = result[29].Article.TimelineAt.Add(3 * time.Hour)
		body := getHome(t, s, "/", true).Body.String()
		want := encodeCursor(rss.ArticleCursor{At: result[29].Position, ID: result[29].Article.ID})
		start := strings.Index(body, `rel="next" href="`)
		if start < 0 {
			t.Fatalf("no older link: %s", body)
		}
		href := body[start+len(`rel="next" href="`):]
		href = strings.ReplaceAll(href[:strings.Index(href, `"`)], "&amp;", "&")
		got, err := url.ParseRequestURI(href)
		if err != nil || got.Query().Get("before") != want {
			t.Errorf("href = %q, want cursor %q", href, want)
		}
		if err == nil && len(got.Query()) != 1 {
			t.Errorf("href = %q, want only before", href)
		}
	})

	t.Run("30 results gives no link", func(t *testing.T) {
		result, storeErr = timelineItems(30), nil
		body := getHome(t, s, "/", true).Body.String()
		if strings.Contains(body, "Older articles") {
			t.Errorf("unexpected older link")
		}
	})

	t.Run("before is decoded and shows back to newest", func(t *testing.T) {
		result, storeErr = timelineItems(2), nil
		want := rss.ArticleCursor{At: time.Date(2026, 1, 1, 0, 0, 0, 5, time.UTC), ID: "123e4567-e89b-12d3-a456-426614174000"}
		rr := getHome(t, s, "/timelines/all?before="+url.QueryEscape(encodeCursor(want)), true)
		if !gotBefore.At.Equal(want.At) || gotBefore.ID != want.ID {
			t.Errorf("store before = %+v, want %+v", gotBefore, want)
		}
		if !strings.Contains(rr.Body.String(), "Back to newest") {
			t.Errorf("missing Back to newest")
		}
	})

	t.Run("malformed before is 400", func(t *testing.T) {
		before := calls
		rr := getHome(t, s, "/?before=junk", true)
		if rr.Code != http.StatusBadRequest {
			t.Errorf("status = %d, want 400", rr.Code)
		}
		if calls != before {
			t.Errorf("store was called")
		}
	})

	t.Run("empty with a cursor", func(t *testing.T) {
		result, storeErr = nil, nil
		cur := encodeCursor(rss.ArticleCursor{At: time.Now(), ID: "123e4567-e89b-12d3-a456-426614174000"})
		body := getHome(t, s, "/timelines/all?before="+url.QueryEscape(cur), true).Body.String()
		if !strings.Contains(body, "No older articles.") || strings.Contains(body, "Nothing on Home yet") {
			t.Errorf("wrong empty message: %s", body)
		}
	})

	t.Run("store error is 500", func(t *testing.T) {
		result, storeErr = nil, errors.New("boom")
		if rr := getHome(t, s, "/", true); rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rr.Code)
		}
	})

	t.Run("read rows are marked", func(t *testing.T) {
		result, storeErr = timelineItems(2), nil
		var gotUser string
		var gotIDs []string
		s.services.ReadService = readStoreReporting(&gotUser, &gotIDs, result[0].Article.ID)
		t.Cleanup(func() { s.services.ReadService = &fakeReadStore{} })

		rr := getHome(t, s, "/", true)

		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d", rr.Code)
		}
		if gotUser != "user-1" || !slices.Equal(gotIDs, []string{result[0].Article.ID, result[1].Article.ID}) {
			t.Errorf("ReadArticleIDs(%q, %v)", gotUser, gotIDs)
		}
		assertReadMarkers(t, rr.Body.String(), result[0].Article.ID, result[1].Article.ID)
	})

	t.Run("read store error is 500", func(t *testing.T) {
		result, storeErr = timelineItems(2), nil
		s.services.ReadService = &fakeReadStore{readArticleIDsFn: func(context.Context, string, []string) (map[string]bool, error) {
			return nil, errors.New("boom")
		}}
		t.Cleanup(func() { s.services.ReadService = &fakeReadStore{} })

		if rr := getHome(t, s, "/", true); rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rr.Code)
		}
	})

	t.Run("saved rows show a pressed Save button", func(t *testing.T) {
		result, storeErr = timelineItems(2), nil
		var gotUser string
		var gotIDs []string
		s.services.SaveService = saveStoreReporting(&gotUser, &gotIDs, result[0].Article.ID)
		t.Cleanup(func() { s.services.SaveService = &fakeSaveStore{} })

		cur := encodeCursor(rss.ArticleCursor{At: time.Now(), ID: "123e4567-e89b-12d3-a456-426614174000"})
		target := "/timelines/all?before=" + url.QueryEscape(cur)
		rr := getHome(t, s, target, true)

		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d", rr.Code)
		}
		if gotUser != "user-1" || !slices.Equal(gotIDs, []string{result[0].Article.ID, result[1].Article.ID}) {
			t.Errorf("SavedArticleIDs(%q, %v)", gotUser, gotIDs)
		}
		assertSaveButtons(t, rr.Body.String(), target, result[0].Article.ID, result[1].Article.ID)
	})

	t.Run("starred rows show a pressed Star button", func(t *testing.T) {
		result, storeErr = timelineItems(2), nil
		var gotUser string
		var gotIDs []string
		s.services.StarService = starStoreReporting(&gotUser, &gotIDs, result[1].Article.ID)
		t.Cleanup(func() { s.services.StarService = &fakeStarStore{} })

		rr := getHome(t, s, "/", true)

		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d", rr.Code)
		}
		if gotUser != "user-1" || !slices.Equal(gotIDs, []string{result[0].Article.ID, result[1].Article.ID}) {
			t.Errorf("StarredArticleIDs(%q, %v)", gotUser, gotIDs)
		}
		assertStarButtons(t, rr.Body.String(), "/", result[1].Article.ID, result[0].Article.ID)
	})

	t.Run("star store error is 500", func(t *testing.T) {
		result, storeErr = timelineItems(2), nil
		s.services.StarService = &fakeStarStore{starredArticleIDsFn: func(context.Context, string, []string) (map[string]bool, error) {
			return nil, errors.New("boom")
		}}
		t.Cleanup(func() { s.services.StarService = &fakeStarStore{} })

		if rr := getHome(t, s, "/", true); rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rr.Code)
		}
	})

	t.Run("save store error is 500", func(t *testing.T) {
		result, storeErr = timelineItems(2), nil
		s.services.SaveService = &fakeSaveStore{savedArticleIDsFn: func(context.Context, string, []string) (map[string]bool, error) {
			return nil, errors.New("boom")
		}}
		t.Cleanup(func() { s.services.SaveService = &fakeSaveStore{} })

		if rr := getHome(t, s, "/", true); rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rr.Code)
		}
	})

	t.Run("logged out gets the public home and skips the store", func(t *testing.T) {
		before := calls
		rr := getHome(t, s, "/", false)
		if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "Timeline") {
			t.Errorf("status %d body %s", rr.Code, rr.Body.String())
		}
		if calls != before {
			t.Errorf("store was called")
		}
	})
}

// TestHomeEmpty checks Home's states when it's empty or short: following
// nothing, following feeds never fetched yet, and the end of All feeds,
// which only Home shows.
func TestHomeEmpty(t *testing.T) {
	const aiID = "11111111-1111-4111-8111-111111111111"
	const (
		nothing   = "Nothing on Home yet."
		discover  = `<a class="btn btn-primary" href="/discover">Find sites in Discover</a>`
		importBtn = `<a class="btn" href="/settings/import">Import from another reader</a>`
		fetching  = `data-home-fetching="/timelines/all"`
		refresh   = `<noscript><meta http-equiv="refresh" content="5" /></noscript>`
		endLine   = `class="timeline-end"`
	)
	older := "/timelines/all?before=" + encodeCursor(rss.ArticleCursor{At: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), ID: fmt.Sprintf(timelineUUID, 0)})
	unfetched := func(sites int, names ...string) rss.Following {
		return rss.Following{Sites: sites, Unfetched: names[:min(2, len(names))], UnfetchedTotal: len(names)}
	}
	boom := errors.New("boom")

	tests := []struct {
		name       string
		target     string
		cookie     string // the tab cookie, "" for none
		rows       int
		following  rss.Following
		storeErr   error
		wantStatus int // 0 for 200
		want       []string
		wantNot    []string
		wantAsked  bool // whether the page asks the store
		wantEmpty  bool // whether it's Home's empty state, the empty-state partial
	}{
		{
			name: "following nothing", target: "/",
			want:      []string{nothing, "Follow sites and their new articles show up here.", discover, importBtn},
			wantNot:   []string{fetching, refresh, endLine},
			wantAsked: true,
			wantEmpty: true,
		},
		{
			name: "following only feeds that were fetched and had nothing", target: "/", following: rss.Following{Sites: 2},
			want:      []string{nothing, discover, importBtn},
			wantNot:   []string{fetching, refresh, endLine},
			wantAsked: true,
		},
		{
			name: "one feed never fetched", target: "/", following: unfetched(1, "Alpha"),
			want:      []string{fetching, refresh, "Getting the latest from Alpha…", "Their newest articles will show up here in a moment."},
			wantNot:   []string{nothing, discover, endLine},
			wantAsked: true,
		},
		{
			name: "two", target: "/", following: unfetched(2, "Alpha", "Beta"),
			want:      []string{"Getting the latest from Alpha and Beta…"},
			wantAsked: true,
		},
		{
			name: "five", target: "/", following: unfetched(4, "Alpha", "Beta", "Gamma", "Delta", "Epsilon"),
			want:      []string{"Getting the latest from Alpha, Beta and 3 more…"},
			wantAsked: true,
		},
		{
			name: "a store error on an empty Home", target: "/", storeErr: boom,
			wantStatus: http.StatusInternalServerError, wantAsked: true,
		},
		{
			name: "a short Home", target: "/", rows: 3, following: unfetched(7, "Alpha"),
			want:      []string{endLine + `>That's everything from your 7 sites. <a href="/discover">Find more in Discover</a></p>`},
			wantNot:   []string{nothing, fetching, refresh},
			wantAsked: true,
		},
		{
			name: "one site", target: "/", rows: 1, following: rss.Following{Sites: 1},
			want:      []string{"That's everything from your 1 site."},
			wantAsked: true,
		},
		{
			name: "the last of older pages", target: older, rows: 2, following: rss.Following{Sites: 4},
			want:      []string{"That's everything from your 4 sites."},
			wantAsked: true,
		},
		{
			name: "a store error on a short Home", target: "/", rows: 3, storeErr: boom,
			want:      []string{"Article 2"},
			wantNot:   []string{endLine},
			wantAsked: true,
		},
		{
			name: "a next page", target: "/", rows: 31,
			want:    []string{`rel="next"`},
			wantNot: []string{endLine},
		},
		{
			name: "no older articles", target: older,
			want:    []string{"No older articles."},
			wantNot: []string{nothing, fetching, endLine},
		},
		{
			name: "another tab, empty", target: "/", cookie: aiID,
			want:    []string{"Nothing in this timeline yet."},
			wantNot: []string{nothing, fetching, refresh, endLine},
		},
		{
			name: "another tab, short", target: "/", cookie: aiID, rows: 3,
			wantNot: []string{endLine},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked := false
			s := newTestServerWith(t, Services{
				ReadService: &fakeReadStore{},
				ArticleService: &fakeArticleStore{listTimelineFn: func(context.Context, string, rss.TimelineFilter, rss.ArticleCursor, int) ([]rss.ArticleWithFeed, error) {
					return timelineItems(tt.rows), nil
				}},
				SubscriptionService: &fakeSubscriptionStore{followingFn: func(ctx context.Context, userID string, limit int) (rss.Following, error) {
					asked = true
					if userID != "user-1" || limit != 2 {
						t.Errorf("Following(%q, %d), want (user-1, 2)", userID, limit)
					}
					return tt.following, tt.storeErr
				}},
				TimelineService: &fakeTimelineStore{
					listFn: func(context.Context, string) ([]rss.Timeline, error) {
						return []rss.Timeline{{}, {ID: aiID, Name: "AI"}}, nil
					},
					getFn: func(context.Context, string, string) (rss.Timeline, error) {
						return rss.Timeline{ID: aiID, Name: "AI", Filter: rss.TimelineFilter{IncludeWords: []string{"AI"}}}, nil
					},
				},
			})
			req := httptest.NewRequest(http.MethodGet, tt.target, nil)
			req = req.WithContext(context.WithValue(req.Context(), authenticatedUserIDContextKey, "user-1"))
			if tt.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "tab", Value: tt.cookie})
			}
			rr := httptest.NewRecorder()
			s.router().ServeHTTP(rr, req)
			if want := cmp.Or(tt.wantStatus, http.StatusOK); rr.Code != want {
				t.Fatalf("status = %d, want %d", rr.Code, want)
			}
			body := rr.Body.String()
			assertBodyContains(t, body, tt.want...)
			if tt.wantEmpty {
				assertEmptyState(t, body, nothing, "Follow sites and their new articles show up here.", "/discover", "/settings/import")
			}
			for _, no := range tt.wantNot {
				if strings.Contains(body, no) {
					t.Errorf("body contains %q", no)
				}
			}
			if asked != tt.wantAsked {
				t.Errorf("asked the store = %v, want %v", asked, tt.wantAsked)
			}
		})
	}
}

func TestHomeHandlerSiteIcons(t *testing.T) {
	items := timelineItems(2)
	for i := range items {
		items[i].Feed.SiteID = testSiteID
	}
	s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, SiteService: &fakeSiteStore{},
		ArticleService: &fakeArticleStore{
			listTimelineFn: func(context.Context, string, rss.TimelineFilter, rss.ArticleCursor, int) ([]rss.ArticleWithFeed, error) {
				return items, nil
			},
		}})
	testSiteIcons(t, s, testSiteID, "F", func(t *testing.T) string {
		rr := getHome(t, s, "/", true)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d", rr.Code)
		}
		return rr.Body.String()
	})
}

func TestTimelineFirstImageEager(t *testing.T) {
	items := timelineItems(3)
	s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{},
		ArticleService: &fakeArticleStore{
			listTimelineFn: func(context.Context, string, rss.TimelineFilter, rss.ArticleCursor, int) ([]rss.ArticleWithFeed, error) {
				return items, nil
			},
		}})
	render := func(t *testing.T, query string) string {
		t.Helper()
		rr := getHome(t, s, "/timelines/all"+query, true)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d", rr.Code)
		}
		return rr.Body.String()
	}

	t.Run("no images", func(t *testing.T) {
		if got := cardImageLoading(t, render(t, "")); len(got) != 0 {
			t.Errorf("card images = %q, want none", got)
		}
	})

	items[1].Article.ImageURL = "https://example.com/1.jpg"
	items[2].Article.PageImageURL = "https://example.com/2.jpg"
	before := "?before=" + url.QueryEscape(encodeCursor(rss.ArticleCursor{At: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC), ID: items[0].Article.ID}))
	testFirstImageEager(t, before, render)
}

func TestHomeHandlerTabs(t *testing.T) {
	var gotFilter *rss.TimelineFilter
	articles := &fakeArticleStore{listTimelineFn: func(ctx context.Context, userID string, filter rss.TimelineFilter, before rss.ArticleCursor, limit int) ([]rss.ArticleWithFeed, error) {
		gotFilter = &filter
		return timelineItems(1), nil
	}}
	timelines := &fakeTimelineStore{}
	s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, ArticleService: articles, TimelineService: timelines})

	// timeline-tabs.ts scrolls the list in .timeline-tabs to its [aria-current=page]
	// link, and slides the underline (.tab-indicator) in that link.
	// The tab row ends in an Edit pill (not a tab) to /timelines, at Home's
	// row from Home.
	const editTimelines = `<a class="btn btn-sm" href="/timelines#timeline-all">Edit<span class="visually-hidden"> timelines</span></a>`

	t.Run("no timelines: Home and Edit", func(t *testing.T) {
		body := getHome(t, s, "/", true).Body.String()
		assertBodyContains(t, body,
			`<header class="page-head tabs-head">
        <h1 class="visually-hidden">All feeds</h1>`,
			`<nav class="timeline-tabs" aria-label="Timelines">`,
			`<li><a href="/timelines/all" aria-current="page">All feeds<span class="tab-indicator" aria-hidden="true"></span></a></li>`,
			`</ul>
  `+editTimelines,
		)
		if strings.Contains(body, "New timeline") {
			t.Errorf("tab row offers New timeline: %s", body)
		}
		if gotFilter == nil || gotFilter.OnlyIncluded || gotFilter.IncludeTagIDs != nil || gotFilter.IncludeFeedIDs != nil ||
			gotFilter.ExcludeTagIDs != nil || gotFilter.ExcludeFeedIDs != nil {
			t.Errorf("ListTimeline filter = %+v, want the zero filter", gotFilter)
		}
	})

	t.Run("the tabs follow List's order, Home wherever it is", func(t *testing.T) {
		timelines.listFn = func(ctx context.Context, userID string) ([]rss.Timeline, error) {
			if userID != "user-1" {
				return nil, errors.New("wrong user")
			}
			return []rss.Timeline{{ID: "t-1", Name: "AI"}, {}, {ID: "t-2", Name: "News & views"}}, nil
		}
		t.Cleanup(func() { timelines.listFn = nil })
		body := getHome(t, s, "/timelines/all", true).Body.String()
		assertBodyContains(t, body,
			`<li><a href="/timelines/t-1">AI</a></li>`,
			`<li><a href="/timelines/all" aria-current="page">All feeds<span class="tab-indicator" aria-hidden="true"></span></a></li>`,
			`<li><a href="/timelines/t-2">News &amp; views</a></li>`,
			editTimelines,
		)
		ai, home, news := strings.Index(body, ">AI<"), strings.Index(body, ">All feeds<span class=\"tab-indicator\""), strings.Index(body, ">News &amp; views<")
		if !(ai < home && home < news) {
			t.Errorf("tabs out of order: %s", body)
		}
		if strings.Contains(body, `<li><a href="/timelines">`) {
			t.Errorf("tab row has a Timelines tab: %s", body)
		}
	})

	t.Run("tab store error is 500", func(t *testing.T) {
		timelines.listFn = func(context.Context, string) ([]rss.Timeline, error) { return nil, errors.New("boom") }
		t.Cleanup(func() { timelines.listFn = nil })
		if rr := getHome(t, s, "/", true); rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rr.Code)
		}
	})
}

func TestHomeHandlerStartTab(t *testing.T) {
	const aiID, newsID, goneID = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "33333333-3333-4333-8333-333333333333"
	var gotFilter rss.TimelineFilter
	articles := &fakeArticleStore{listTimelineFn: func(ctx context.Context, userID string, filter rss.TimelineFilter, before rss.ArticleCursor, limit int) ([]rss.ArticleWithFeed, error) {
		gotFilter = filter
		return timelineItems(31), nil
	}}
	aiFilter := rss.TimelineFilter{IncludeWords: []string{"AI"}}
	newsFilter := rss.TimelineFilter{IncludeWords: []string{"news"}}
	store := func(tabs ...rss.Timeline) *fakeTimelineStore {
		return &fakeTimelineStore{
			listFn: func(context.Context, string) ([]rss.Timeline, error) { return tabs, nil },
			getFn: func(ctx context.Context, userID, id string) (rss.Timeline, error) {
				switch id {
				case aiID:
					return rss.Timeline{ID: aiID, Name: "AI", Filter: aiFilter}, nil
				case newsID:
					return rss.Timeline{ID: newsID, Name: "News", Filter: newsFilter}, nil
				}
				return rss.Timeline{}, rss.ErrNoRecord
			},
		}
	}
	home, ai, news, gone := rss.Timeline{}, rss.Timeline{ID: aiID, Name: "AI"}, rss.Timeline{ID: newsID, Name: "News"}, rss.Timeline{ID: goneID, Name: "Gone"}

	tests := []struct {
		name        string
		tabs        []rss.Timeline
		cookie      string // "" for none
		wantCurrent string // the aria-current tab's href
		wantFilter  rss.TimelineFilter
		wantPager   string
	}{
		{"no cookie, Home first", []rss.Timeline{home, ai}, "", "/timelines/all", rss.TimelineFilter{}, "/timelines/all?before="},
		{"no cookie, a timeline first", []rss.Timeline{ai, home}, "", "/timelines/" + aiID, aiFilter, "/timelines/" + aiID + "?before="},
		{"cookie names a timeline", []rss.Timeline{home, ai, news}, newsID, "/timelines/" + newsID, newsFilter, "/timelines/" + newsID + "?before="},
		{"cookie names Home", []rss.Timeline{ai, home}, "all", "/timelines/all", rss.TimelineFilter{}, "/timelines/all?before="},
		{"cookie names a timeline that isn't a tab", []rss.Timeline{ai, home}, goneID, "/timelines/" + aiID, aiFilter, "/timelines/" + aiID + "?before="},
		{"cookie is garbage", []rss.Timeline{news, home}, "junk", "/timelines/" + newsID, newsFilter, "/timelines/" + newsID + "?before="},
		{"the first tab was deleted since List", []rss.Timeline{gone, home}, "", "/timelines/all", rss.TimelineFilter{}, "/timelines/all?before="},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			gotFilter = rss.TimelineFilter{OnlyIncluded: true} // so a zero filter is seen to be passed
			s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, ArticleService: articles, TimelineService: store(tt.tabs...)})
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req = req.WithContext(context.WithValue(req.Context(), authenticatedUserIDContextKey, "user-1"))
			if tt.cookie != "" {
				req.AddCookie(&http.Cookie{Name: "tab", Value: tt.cookie})
			}
			rr := httptest.NewRecorder()
			s.sessionManager.LoadAndSave(http.HandlerFunc(s.homeHandler)).ServeHTTP(rr, req)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d", rr.Code)
			}
			body := rr.Body.String()
			assertBodyContains(t, body, `<a href="`+tt.wantCurrent+`" aria-current="page">`, `rel="next" href="`+tt.wantPager)
			if !slices.Equal(gotFilter.IncludeWords, tt.wantFilter.IncludeWords) || gotFilter.OnlyIncluded != tt.wantFilter.OnlyIncluded {
				t.Errorf("ListTimeline filter = %+v, want %+v", gotFilter, tt.wantFilter)
			}
		})
	}

	t.Run("logged out: the landing page, and no tab cookie", func(t *testing.T) {
		s := newTestServerWith(t, Services{TimelineService: store(home)})
		rr := getHome(t, s, "/", false)
		if rr.Code != http.StatusOK || strings.Contains(rr.Body.String(), "timeline-tabs") {
			t.Errorf("status = %d, body: %s", rr.Code, rr.Body.String())
		}
		for _, c := range rr.Result().Cookies() {
			if c.Name == "tab" {
				t.Errorf("set the tab cookie: %+v", c)
			}
		}
	})

	t.Run("session just ended: the login page, then back", func(t *testing.T) {
		s := newTestServerWith(t, Services{TimelineService: store(home)})
		var returnTo, flash string
		h := s.sessionManager.LoadAndSave(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.sessionManager.Put(r.Context(), "sessionEnded", true)
			s.homeHandler(w, r)
			returnTo = s.sessionManager.GetString(r.Context(), "returnTo")
			flash = s.sessionManager.GetString(r.Context(), "flash")
		}))
		rr := httptest.NewRecorder()
		h.ServeHTTP(rr, httptest.NewRequest(http.MethodGet, "/", nil))
		if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/login" {
			t.Errorf("status = %d, Location = %q, want 303 to /login", rr.Code, rr.Header().Get("Location"))
		}
		if returnTo != "/" || flash != "You were logged out. Log in again to continue." {
			t.Errorf("returnTo = %q, flash = %q", returnTo, flash)
		}
	})
}

func TestTimelineTabCookie(t *testing.T) {
	const aiID = "11111111-1111-4111-8111-111111111111"
	timelines := &fakeTimelineStore{
		listFn: func(context.Context, string) ([]rss.Timeline, error) {
			return []rss.Timeline{{}, {ID: aiID, Name: "AI"}}, nil
		},
		getFn: func(ctx context.Context, userID, id string) (rss.Timeline, error) {
			if id == aiID {
				return rss.Timeline{ID: aiID, Name: "AI"}, nil
			}
			return rss.Timeline{}, rss.ErrNoRecord
		},
	}
	s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, ArticleService: &fakeArticleStore{}, TimelineService: timelines})
	cur := url.QueryEscape(encodeCursor(rss.ArticleCursor{At: time.Now(), ID: "123e4567-e89b-12d3-a456-426614174000"}))
	serve := func(handler http.HandlerFunc, target, id string) *httptest.ResponseRecorder {
		rr, _ := serveTimeline(t, s, handler, target, id, nil)
		return rr
	}

	tests := []struct {
		name string
		rr   *httptest.ResponseRecorder
		want string
	}{
		{"Home at /", getHome(t, s, "/", true), "all"},
		{"Home at /timelines/all", serve(s.allTimelineHandler, "/timelines/all", ""), "all"},
		{"a custom timeline", serve(s.timelineHandler, "/timelines/"+aiID, aiID), aiID},
		{"an older page", serve(s.timelineHandler, "/timelines/"+aiID+"?before="+cur, aiID), aiID},
		// Infinite scroll's fetch of the next page isn't a move to a tab.
		{"an older page fetched by a script", fetchTimeline(t, s, s.timelineHandler, "/timelines/"+aiID+"?before="+cur, aiID), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.rr.Code != http.StatusOK {
				t.Fatalf("status = %d", tt.rr.Code)
			}
			var got *http.Cookie
			for _, c := range tt.rr.Result().Cookies() {
				if c.Name == "tab" {
					got = c
				}
			}
			if tt.want == "" {
				if got != nil {
					t.Errorf("cookie = %+v, want none", got)
				}
				return
			}
			if got == nil {
				t.Fatal("no tab cookie")
			}
			if got.Value != tt.want || got.MaxAge != 1800 || !got.HttpOnly || got.SameSite != http.SameSiteLaxMode || got.Path != "/" {
				t.Errorf("cookie = %+v, want value %q, Max-Age 1800, HttpOnly, SameSite=Lax, Path=/", got, tt.want)
			}
		})
	}
}

// fetchTimeline is serveTimeline for a GET sent by a script's fetch
// (Sec-Fetch-Mode: cors), as infinite scroll sends.
func fetchTimeline(t *testing.T, s *Server, handler http.HandlerFunc, target, id string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, target, nil)
	req.Header.Set("Sec-Fetch-Mode", "cors")
	ctx := context.WithValue(req.Context(), authenticatedUserIDContextKey, "user-1")
	rctx := chi.NewRouteContext()
	rctx.URLParams.Add("id", id)
	req = req.WithContext(context.WithValue(ctx, chi.RouteCtxKey, rctx))
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(handler).ServeHTTP(rr, req)
	return rr
}

// dividerItems returns timeline items at the given positions, titled
// "Article {hour}:{minute}".
func dividerItems(at ...time.Time) []rss.ArticleWithFeed {
	items := make([]rss.ArticleWithFeed, len(at))
	for i, t := range at {
		items[i] = rss.ArticleWithFeed{
			Article:  rss.Article{ID: fmt.Sprintf(timelineUUID, i), Title: "Article " + t.Format("15:04"), TimelineAt: t},
			Feed:     rss.Feed{ID: "feed-1", Title: "Feed One"},
			Position: t,
		}
	}
	return items
}

// dividerAbove returns the titles of the rows the "You were here" line is
// right above in body, in order.
func dividerAbove(t *testing.T, body string) []string {
	t.Helper()
	doc, err := html.Parse(strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	var above []string
	for _, d := range findAll(doc, func(n *html.Node) bool { return hasClass(n, "timeline-divider") }) {
		next := d.NextSibling
		for next != nil && next.Type != html.ElementNode {
			next = next.NextSibling
		}
		if next == nil || !hasClass(next, "article-row") {
			t.Errorf("the divider isn't followed by a row")
			continue
		}
		titles := findAll(next, func(n *html.Node) bool { return hasClass(n, "article-title") })
		if len(titles) == 0 {
			t.Fatalf("row without .article-title")
		}
		var text strings.Builder
		for c := range titles[0].Descendants() {
			if c.Type == html.TextNode {
				text.WriteString(c.Data)
			}
		}
		above = append(above, strings.TrimSpace(text.String()))
	}
	return above
}

func TestTimelineDivider(t *testing.T) {
	at := func(hour, min int) time.Time { return time.Date(2026, 1, 1, hour, min, 0, 0, time.UTC) }
	var items []rss.ArticleWithFeed
	var mark rss.TimelineMark
	var markErr error
	markCalls := 0
	var gotTimelineID string
	reads := &fakeReadStore{timelineLineFn: func(ctx context.Context, userID, timelineID string) (rss.TimelineMark, error) {
		markCalls++
		gotTimelineID = timelineID
		return mark, markErr
	}}
	articles := &fakeArticleStore{listTimelineFn: func(context.Context, string, rss.TimelineFilter, rss.ArticleCursor, int) ([]rss.ArticleWithFeed, error) {
		return items, nil
	}}
	s := newTestServerWith(t, Services{ReadService: reads, SaveService: &fakeSaveStore{}, ArticleService: articles})
	cursor := func(c time.Time) string {
		return "/timelines/all?before=" + encodeCursor(rss.ArticleCursor{At: c, ID: fmt.Sprintf(timelineUUID, 9)})
	}
	// lineAt is a mark from a visit that ended an hour ago, so the line is
	// at line (see rss.TimelineMark.Divider).
	lineAt := func(line time.Time) rss.TimelineMark {
		return rss.TimelineMark{SeenUpTo: line, SeenAt: time.Now().Add(-time.Hour)}
	}
	// raised is an item whose own position is above its shared one.
	raised := func(item rss.ArticleWithFeed, position time.Time) rss.ArticleWithFeed {
		item.Position = position
		return item
	}

	tests := []struct {
		name   string
		mark   rss.TimelineMark
		target string
		items  []rss.ArticleWithFeed
		want   []string
	}{
		{"above the first row at the line", lineAt(at(8, 0)), "/", dividerItems(at(10, 0), at(9, 0), at(8, 0), at(7, 0)), []string{"Article 08:00"}},
		{"above the first row below the line", lineAt(at(8, 30)), "/", dividerItems(at(10, 0), at(9, 0), at(8, 0)), []string{"Article 08:00"}},
		{"by the reader's position, not timeline_at", lineAt(at(8, 0)), "/",
			[]rss.ArticleWithFeed{raised(dividerItems(at(6, 0))[0], at(10, 0)), dividerItems(at(10, 0), at(7, 30))[1]}, []string{"Article 07:30"}},
		{"none when the page starts at the line", lineAt(at(8, 0)), "/", dividerItems(at(8, 0), at(7, 0)), nil},
		{"none when everything is above it", lineAt(at(8, 0)), "/", dividerItems(at(10, 0), at(9, 0)), nil},
		{"at the top of a page whose cursor is above it", lineAt(at(8, 0)), cursor(at(9, 0)), dividerItems(at(7, 30), at(7, 0)), []string{"Article 07:30"}},
		{"none on a page whose cursor is at it", lineAt(at(8, 0)), cursor(at(8, 0)), dividerItems(at(7, 30), at(7, 0)), nil},
		{"none on a page whose cursor is below it", lineAt(at(8, 0)), cursor(at(7, 45)), dividerItems(at(7, 30), at(7, 0)), nil},
		{"none without a mark", rss.TimelineMark{}, "/", dividerItems(at(10, 0), at(9, 0), at(8, 0)), nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			items, mark = tt.items, tt.mark
			rr := getHome(t, s, tt.target, true)
			if rr.Code != http.StatusOK {
				t.Fatalf("status = %d, want 200", rr.Code)
			}
			if got := dividerAbove(t, rr.Body.String()); !slices.Equal(got, tt.want) {
				t.Errorf("divider above %q, want %q", got, tt.want)
			}
			if gotTimelineID != "" {
				t.Errorf("TimelineLine read for timeline %q, want Home's (\"\")", gotTimelineID)
			}
		})
	}

	t.Run("each timeline from its own line", func(t *testing.T) {
		// Home was last seen at 09:00, the custom timeline at 07:00.
		lines := map[string]rss.TimelineMark{"": lineAt(at(9, 0)), testTimelineID: lineAt(at(7, 0))}
		reads := &fakeReadStore{timelineLineFn: func(ctx context.Context, userID, timelineID string) (rss.TimelineMark, error) {
			return lines[timelineID], nil
		}}
		s := newTestServerWith(t, Services{ReadService: reads, SaveService: &fakeSaveStore{}, ArticleService: articles,
			TimelineService: userTimeline(rss.Timeline{Name: "Custom"})})
		items = dividerItems(at(10, 0), at(9, 0), at(8, 0), at(7, 0), at(6, 0))

		rr := getHome(t, s, "/timelines/all", true)
		if got, want := dividerAbove(t, rr.Body.String()), []string{"Article 09:00"}; !slices.Equal(got, want) {
			t.Errorf("Home: divider above %q, want %q", got, want)
		}
		rr, _ = serveTimeline(t, s, s.timelineHandler, "/timelines/"+testTimelineID, testTimelineID, nil)
		if got, want := dividerAbove(t, rr.Body.String()), []string{"Article 07:00"}; !slices.Equal(got, want) {
			t.Errorf("custom timeline: divider above %q, want %q", got, want)
		}
	})

	t.Run("none on a timeline never seen", func(t *testing.T) {
		// The user has looked (SeenAt is set), but never at this timeline.
		reads := &fakeReadStore{timelineLineFn: func(ctx context.Context, userID, timelineID string) (rss.TimelineMark, error) {
			if timelineID == "" {
				return lineAt(at(9, 0)), nil
			}
			return rss.TimelineMark{SeenAt: time.Now().Add(-time.Hour)}, nil
		}}
		s := newTestServerWith(t, Services{ReadService: reads, SaveService: &fakeSaveStore{}, ArticleService: articles,
			TimelineService: userTimeline(rss.Timeline{Name: "Custom"})})
		items = dividerItems(at(10, 0), at(9, 0), at(8, 0))
		rr, _ := serveTimeline(t, s, s.timelineHandler, "/timelines/"+testTimelineID, testTimelineID, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		if got := dividerAbove(t, rr.Body.String()); got != nil {
			t.Errorf("divider above %q, want none", got)
		}
	})

	t.Run("a mark store error gives no line", func(t *testing.T) {
		items, mark, markErr = dividerItems(at(10, 0), at(9, 0), at(8, 0)), lineAt(at(9, 30)), errors.New("db down")
		t.Cleanup(func() { markErr = nil })
		rr := getHome(t, s, "/", true)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		if got := dividerAbove(t, rr.Body.String()); got != nil {
			t.Errorf("divider above %q, want none", got)
		}
	})

	t.Run("starred-only timeline", func(t *testing.T) {
		markCalls = 0
		stars := &fakeStarStore{listStarredFn: func(context.Context, string, rss.TimelineFilter, rss.ArticleCursor, int) ([]rss.StarredArticle, error) {
			return starredItems(3), nil
		}}
		s := newTestServerWith(t, Services{ReadService: reads, SaveService: &fakeSaveStore{}, StarService: stars,
			TimelineService: userTimeline(rss.Timeline{Name: "Stars", Filter: rss.TimelineFilter{StarredOnly: true}})})
		mark = rss.TimelineMark{SeenUpTo: at(10, 0), SeenAt: time.Now().Add(-10 * time.Minute), DividerAt: at(9, 0)}
		rr, _ := serveTimeline(t, s, s.timelineHandler, "/timelines/"+testTimelineID, testTimelineID, nil)
		if rr.Code != http.StatusOK {
			t.Fatalf("status = %d, want 200", rr.Code)
		}
		if got := dividerAbove(t, rr.Body.String()); got != nil {
			t.Errorf("divider above %q, want none", got)
		}
		if markCalls != 0 {
			t.Errorf("TimelineLine called %d times, want 0", markCalls)
		}
	})
}

func TestTimelineSeenUpTo(t *testing.T) {
	first := time.Date(2026, 1, 1, 10, 0, 0, 123456789, time.FixedZone("EST", -5*3600))
	var items []rss.ArticleWithFeed
	articles := &fakeArticleStore{listTimelineFn: func(context.Context, string, rss.TimelineFilter, rss.ArticleCursor, int) ([]rss.ArticleWithFeed, error) {
		return items, nil
	}}
	s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, ArticleService: articles})
	seenAttr := func(t *testing.T, body, name string) (string, bool) {
		t.Helper()
		doc, err := html.Parse(strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		lists := findAll(doc, func(n *html.Node) bool { return hasClass(n, "article-list") && hasAttr(n, name) })
		if len(lists) == 0 {
			return "", false
		}
		return attr(lists[0], name), true
	}
	seenUpTo := func(t *testing.T, body string) (string, bool) {
		t.Helper()
		return seenAttr(t, body, "data-seen-up-to")
	}

	t.Run("Home's first page", func(t *testing.T) {
		items = dividerItems(first, first.Add(-time.Hour))
		body := getHome(t, s, "/", true).Body.String()
		got, ok := seenUpTo(t, body)
		if want := "2026-01-01T15:00:00.123456789Z"; !ok || got != want {
			t.Errorf("data-seen-up-to = %q (present: %v), want %q", got, ok, want)
		}
		if got, ok := seenAttr(t, body, "data-timeline"); !ok || got != homeTabID {
			t.Errorf("data-timeline = %q (present: %v), want %q", got, ok, homeTabID)
		}
	})

	t.Run("a custom timeline's first page", func(t *testing.T) {
		items = dividerItems(first, first.Add(-time.Hour))
		s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, ArticleService: articles,
			TimelineService: userTimeline(rss.Timeline{Name: "Custom"})})
		rr, _ := serveTimeline(t, s, s.timelineHandler, "/timelines/"+testTimelineID, testTimelineID, nil)
		if got, ok := seenAttr(t, rr.Body.String(), "data-timeline"); !ok || got != testTimelineID {
			t.Errorf("data-timeline = %q (present: %v), want %q", got, ok, testTimelineID)
		}
	})

	t.Run("the first row's own position", func(t *testing.T) {
		// The reader's position, above the article's shared one.
		items = dividerItems(first.Add(-3*time.Hour), first.Add(-time.Hour))
		items[0].Position = first
		got, ok := seenUpTo(t, getHome(t, s, "/", true).Body.String())
		if want := "2026-01-01T15:00:00.123456789Z"; !ok || got != want {
			t.Errorf("data-seen-up-to = %q (present: %v), want %q", got, ok, want)
		}
	})

	t.Run("a later page", func(t *testing.T) {
		items = dividerItems(first, first.Add(-time.Hour))
		target := "/timelines/all?before=" + encodeCursor(rss.ArticleCursor{At: first.Add(time.Hour), ID: fmt.Sprintf(timelineUUID, 9)})
		if got, ok := seenUpTo(t, getHome(t, s, target, true).Body.String()); ok {
			t.Errorf("data-seen-up-to = %q, want none", got)
		}
	})

	t.Run("an empty timeline", func(t *testing.T) {
		items = nil
		body := getHome(t, s, "/", true).Body.String()
		if strings.Contains(body, "data-seen-up-to") {
			t.Errorf("body has data-seen-up-to: %s", body)
		}
	})

	t.Run("a starred-only timeline", func(t *testing.T) {
		stars := &fakeStarStore{listStarredFn: func(context.Context, string, rss.TimelineFilter, rss.ArticleCursor, int) ([]rss.StarredArticle, error) {
			return starredItems(2), nil
		}}
		s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, StarService: stars,
			TimelineService: userTimeline(rss.Timeline{Name: "Stars", Filter: rss.TimelineFilter{StarredOnly: true}})})
		rr, _ := serveTimeline(t, s, s.timelineHandler, "/timelines/"+testTimelineID, testTimelineID, nil)
		if got, ok := seenUpTo(t, rr.Body.String()); ok {
			t.Errorf("data-seen-up-to = %q, want none", got)
		}
	})
}

func postTimelineSeen(t *testing.T, s *Server, form url.Values) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/timeline/seen", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req = req.WithContext(context.WithValue(req.Context(), authenticatedUserIDContextKey, "user-1"))
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(http.HandlerFunc(s.timelineSeenHandler)).ServeHTTP(rr, req)
	return rr
}

func TestTimelineSeenHandler(t *testing.T) {
	for _, tt := range []struct {
		name, timeline, wantTimelineID string
	}{
		{"Home", homeTabID, ""},
		{"a custom timeline", testTimelineID, testTimelineID},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var gotUser, gotTimelineID string
			var gotUpTo time.Time
			calls := 0
			s := newTestServerWith(t, Services{ReadService: &fakeReadStore{markSeenFn: func(ctx context.Context, userID, timelineID string, upTo time.Time) error {
				calls++
				gotUser, gotTimelineID, gotUpTo = userID, timelineID, upTo
				return nil
			}}})

			rr := postTimelineSeen(t, s, url.Values{"timeline": {tt.timeline}, "up_to": {"2026-01-01T15:00:00.123456789Z"}})

			if rr.Code != http.StatusNoContent {
				t.Fatalf("status = %d, want %d", rr.Code, http.StatusNoContent)
			}
			wantUpTo := time.Date(2026, 1, 1, 15, 0, 0, 123456789, time.UTC)
			if calls != 1 || gotUser != "user-1" || gotTimelineID != tt.wantTimelineID || !gotUpTo.Equal(wantUpTo) {
				t.Errorf("MarkSeen called %d times with (%q, %q, %v), want once with (user-1, %q, %v)", calls, gotUser, gotTimelineID, gotUpTo, tt.wantTimelineID, wantUpTo)
			}
		})
	}

	const valid = "2026-01-01T15:00:00Z"
	for _, tt := range []struct {
		name string
		form url.Values
	}{
		{"missing up_to", url.Values{"timeline": {homeTabID}}},
		{"invalid up_to", url.Values{"timeline": {homeTabID}, "up_to": {"yesterday"}}},
		{"missing timeline", url.Values{"up_to": {valid}}},
		{"invalid timeline", url.Values{"timeline": {"home"}, "up_to": {valid}}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			s := newTestServerWith(t, Services{ReadService: &fakeReadStore{markSeenFn: func(context.Context, string, string, time.Time) error {
				calls++
				return nil
			}}})
			rr := postTimelineSeen(t, s, tt.form)
			if rr.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want %d", rr.Code, http.StatusBadRequest)
			}
			if calls != 0 {
				t.Errorf("MarkSeen called %d times, want 0", calls)
			}
		})
	}

	t.Run("store error", func(t *testing.T) {
		s := newTestServerWith(t, Services{ReadService: &fakeReadStore{markSeenFn: func(context.Context, string, string, time.Time) error {
			return errors.New("db down")
		}}})
		rr := postTimelineSeen(t, s, url.Values{"timeline": {homeTabID}, "up_to": {valid}})
		if rr.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want %d", rr.Code, http.StatusInternalServerError)
		}
	})
}
