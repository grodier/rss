package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/grodier/rss/internal/rss"
)

// Newsletters in rows, on the article and feed pages, and in My feeds
// (#832).

const testNewsletterID = "44444444-4444-4444-8444-444444444444"

// testNewsletter is a reader's newsletter feed.
func testNewsletter() rss.Feed {
	return rss.Feed{
		ID: testNewsletterID, SiteID: newsletterSiteID, Url: "newsletter:" + testNewsletterID, Title: "Field Notes",
		OwnerID: newsletterSession.User.ID, Sender: "ana@fieldnotes.example",
		SenderAddress: "ana@fieldnotes.example", ReplyTo: "reply@fieldnotes.example",
	}
}

func TestReplyURL(t *testing.T) {
	tests := []struct {
		name, replyTo, title, want string
	}{
		{"address", "reply@fieldnotes.example", "Winter birds", "mailto:reply@fieldnotes.example?subject=Re%3A%20Winter%20birds"},
		{"name and address", `"Ana Ruiz" <ana@fieldnotes.example>`, "Hi", "mailto:ana@fieldnotes.example?subject=Re%3A%20Hi"},
		{"subject encoded", "a@x.example", "Q&A: 50% off? #1 + more", "mailto:a@x.example?subject=Re%3A%20Q%26A%3A%2050%25%20off%3F%20%231%20%2B%20more"},
		{"a query in the address is escaped", "a@x.example?bcc=evil", "Hi", "mailto:a@x.example%3Fbcc=evil?subject=Re%3A%20Hi"},
		{"unparseable", "not an address", "Hi", ""},
		{"empty", "", "Hi", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := replyURL(tt.replyTo, tt.title); got != tt.want {
				t.Errorf("replyURL(%q, %q) = %q, want %q", tt.replyTo, tt.title, got, tt.want)
			}
		})
	}
}

// TestArticleRowNewsletter checks a newsletter's row on Home: the envelope
// in its name's link, and no Share, while a web feed's row with a canonical
// URL has Share.
func TestArticleRowNewsletter(t *testing.T) {
	article := rss.Article{ID: testArticleID, Title: "Winter birds", URL: "https://fieldnotes.example/p/1", CanonicalURL: "https://fieldnotes.example/p/1"}
	render := func(feed rss.Feed) string {
		s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, ArticleService: &fakeArticleStore{
			listTimelineFn: func(context.Context, string, rss.TimelineFilter, rss.ArticleCursor, int) ([]rss.ArticleWithFeed, error) {
				return []rss.ArticleWithFeed{{Article: article, Feed: feed}}, nil
			},
		}})
		return getHome(t, s, "/", true).Body.String()
	}

	body := render(testNewsletter())
	assertBodyContains(t, body,
		// The name in its own span, so it's cut before the envelope.
		`<a class="article-feed" href="/feeds/`+testNewsletterID+`"><span class="newsletter-name"><span class="newsletter-name-text">Field Notes</span> <span class="newsletter-mark">`,
		`<span class="visually-hidden">Newsletter</span>`,
	)
	if strings.Contains(body, "share-button") {
		t.Errorf("a newsletter's row has Share: %s", body)
	}

	web := render(rss.Feed{ID: testFeedID, Title: "Field Notes", SiteID: testSiteID})
	assertBodyContains(t, web, `class="share-button"`)
	if strings.Contains(web, "newsletter-mark") {
		t.Errorf("a web feed's row has the envelope: %s", web)
	}
}

// TestArticleRowAlsoInNewsletter checks that a newsletter named in a
// row's "Also in" line has its envelope too.
func TestArticleRowAlsoInNewsletter(t *testing.T) {
	article := rss.Article{ID: testArticleID, Title: "Winter birds", CanonicalURL: "https://fieldnotes.example/p/1"}
	web := rss.Feed{ID: testFeedID, Title: "Example", SiteID: testSiteID}
	s := newTestServerWith(t, Services{ReadService: &fakeReadStore{}, SaveService: &fakeSaveStore{}, ArticleService: &fakeArticleStore{
		listTimelineFn: func(context.Context, string, rss.TimelineFilter, rss.ArticleCursor, int) ([]rss.ArticleWithFeed, error) {
			return []rss.ArticleWithFeed{{Article: article, Feed: web, AlsoIn: []rss.Feed{testNewsletter()}}}, nil
		},
	}})
	body := getHome(t, s, "/", true).Body.String()
	assertBodyContains(t, body, `Also in: <a href="/feeds/`+testNewsletterID+`">Field Notes <span class="newsletter-mark">`)
}

// TestFeedHandlerNewsletterRows checks that rows on a newsletter's own
// page, where rows carry no feed, have no Share either.
func TestFeedHandlerNewsletterRows(t *testing.T) {
	s := newsletterFeedServer(t, testNewsletter(), []rss.Article{{ID: testArticleID, Title: "Winter birds", CanonicalURL: "https://fieldnotes.example/p/1"}})
	body := serveFeed(t, s, testNewsletterID).Body.String()
	assertBodyContains(t, body, "Winter birds")
	if strings.Contains(body, "share-button") {
		t.Errorf("a newsletter's page has Share on its rows: %s", body)
	}
}

func newsletterArticleServer(t *testing.T, feed rss.Feed, article rss.Article) *Server {
	t.Helper()
	s := articleServer(t, article, nil, nil, nil)
	s.services.FeedService = &fakeFeedStore{getVisibleFn: func(context.Context, string, string) (rss.Feed, error) { return feed, nil }}
	s.services.SiteService = &fakeSiteStore{getByIDFn: func(_ context.Context, id string) (rss.Site, error) {
		return rss.Site{ID: id, Host: rss.NewsletterSiteHost, Title: "Newsletters"}, nil
	}}
	return s
}

func TestArticleHandlerNewsletterPage(t *testing.T) {
	article := rss.Article{Title: "Winter birds & more", Content: "<p>Hello.</p>", URL: "https://fieldnotes.example/p/1", CanonicalURL: "https://fieldnotes.example/p/1"}

	t.Run("reply, web version, no share or site", func(t *testing.T) {
		body := serveArticle(t, newsletterArticleServer(t, testNewsletter(), article), testArticleID).Body.String()
		assertBodyContains(t, body,
			`href="mailto:reply@fieldnotes.example?subject=Re%3A%20Winter%20birds%20%26%20more"`,
			`<a class="btn" href="https://fieldnotes.example/p/1" target="_blank" rel="noopener noreferrer">Open web version ↗</a>`,
			`Field Notes <span class="newsletter-mark">`,
		)
		for _, not := range []string{"share-button", "Read on <", "/sites/", "Newsletters"} {
			if strings.Contains(body, not) {
				t.Errorf("a newsletter's page contains %q: %s", not, body)
			}
		}
	})

	t.Run("a Reply-To with a query can't add fields", func(t *testing.T) {
		feed := testNewsletter()
		feed.ReplyTo = "a@x.example?bcc=evil"
		body := serveArticle(t, newsletterArticleServer(t, feed, article), testArticleID).Body.String()
		assertBodyContains(t, body, `href="mailto:a@x.example%3Fbcc=evil?subject=`)
		if strings.Contains(body, "?bcc=") {
			t.Errorf("the reply link has a bcc field: %s", body)
		}
	})

	t.Run("an unparseable Reply-To gives no link", func(t *testing.T) {
		feed := testNewsletter()
		feed.ReplyTo = "not an address"
		body := serveArticle(t, newsletterArticleServer(t, feed, article), testArticleID).Body.String()
		if strings.Contains(body, "mailto:") || strings.Contains(body, "Reply by email") {
			t.Errorf("an unparseable Reply-To gives a reply link: %s", body)
		}
	})

	t.Run("no view-online link, no web version", func(t *testing.T) {
		body := serveArticle(t, newsletterArticleServer(t, testNewsletter(), rss.Article{Title: "Issue 2", Content: "<p>Hi.</p>"}), testArticleID).Body.String()
		if strings.Contains(body, "Open web version") {
			t.Errorf("a newsletter without a link has Open web version: %s", body)
		}
	})

	t.Run("a web feed's article has no reply", func(t *testing.T) {
		body := serveArticle(t, articleServer(t, article, nil, nil, nil), testArticleID).Body.String()
		if strings.Contains(body, "mailto:") || strings.Contains(body, "newsletter-mark") {
			t.Errorf("a web feed's article page has a reply link or the envelope: %s", body)
		}
		assertBodyContains(t, body, `class="share-button"`, "Read on")
	})
}

func newsletterFeedServer(t *testing.T, feed rss.Feed, articles []rss.Article) *Server {
	t.Helper()
	s := feedServerWithArticles(t, nil, &fakeArticleStore{listByFeedFn: func(context.Context, string, rss.ArticleCursor, int) ([]rss.Article, error) {
		return articles, nil
	}})
	s.services.FeedService = &fakeFeedStore{getVisibleFn: func(context.Context, string, string) (rss.Feed, error) { return feed, nil }}
	s.services.SubscriptionService = &fakeSubscriptionStore{getFn: func(context.Context, string, string) (rss.Subscription, error) {
		return rss.Subscription{Feed: feed}, nil
	}}
	s.services.SiteService = &fakeSiteStore{getByIDFn: func(_ context.Context, id string) (rss.Site, error) {
		return rss.Site{ID: id, Host: rss.NewsletterSiteHost, Title: "Newsletters"}, nil
	}}
	return s
}

func TestFeedHandlerNewsletter(t *testing.T) {
	t.Run("the sender and Unfollow, nothing about fetching", func(t *testing.T) {
		feed := testNewsletter()
		feed.ConsecutiveFailures = 2 // never set on a newsletter, but never shown either
		body := serveFeed(t, newsletterFeedServer(t, feed, nil), testNewsletterID).Body.String()
		assertBodyContains(t, body, "ana@fieldnotes.example", `class="newsletter-mark"`, "Following")
		for _, not := range []string{"/refresh", "Refresh", "fetch-error", "/sites/", "Last fetched", "Never fetched", "newsletter:", "Forwarded from your inbox"} {
			if strings.Contains(body, not) {
				t.Errorf("a newsletter's page contains %q: %s", not, body)
			}
		}
	})

	t.Run("forwarded", func(t *testing.T) {
		feed := testNewsletter()
		feed.Forwarded = true
		body := serveFeed(t, newsletterFeedServer(t, feed, nil), testNewsletterID).Body.String()
		assertBodyContains(t, body, "Forwarded from your inbox")
	})
}

// getNewsletterFeeds serves My feeds at target as a reader with newsletters
// (sess), with subs and address as their store's.
func getNewsletterFeeds(t *testing.T, sess rss.Session, subs []rss.Subscription, address string, target string) (*httptest.ResponseRecorder, string) {
	t.Helper()
	store := &fakeNewsletterStore{}
	if address != "" {
		store.currentFn = addressOf(address)
	}
	s := newTestServerConfig(t, Config{Port: 4000, Env: "development", NewsletterDomain: "in.localhost"}, Services{
		NewsletterService: store,
		SubscriptionService: &fakeSubscriptionStore{listByUserFn: func(context.Context, string) ([]rss.Subscription, error) {
			return slices.Clone(subs), nil // the handler filters it in place
		}},
	})
	rr := httptest.NewRecorder()
	s.sessionManager.LoadAndSave(http.HandlerFunc(s.feedsHandler)).ServeHTTP(rr, withSession(httptest.NewRequest(http.MethodGet, target, nil), sess))
	return rr, rr.Body.String()
}

func TestFeedsHandlerNewsletters(t *testing.T) {
	newsletterSite := rss.Site{ID: newsletterSiteID, Host: rss.NewsletterSiteHost, Title: "Newsletters"}
	web := rss.Subscription{Site: rss.Site{ID: testSiteID, Host: "example.com", Title: "Example"}, Feed: rss.Feed{ID: testFeedID, Title: "Example", SiteID: testSiteID}, LatestArticleAt: time.Now()}
	one := rss.Subscription{Site: newsletterSite, Feed: testNewsletter(), LatestArticleAt: time.Now()}
	two := one
	two.Feed.ID, two.Feed.Title, two.Feed.SenderAddress = "66666666-6666-4666-8666-666666666666", "Dispatch", "news@dispatch.example"
	subs := []rss.Subscription{web, one, two}
	newslettersTab := `href="/feeds?kind=newsletters"`

	t.Run("All lists newsletters with the envelope, never grouped", func(t *testing.T) {
		_, body := getNewsletterFeeds(t, newsletterSession, subs, "sam.k7x2m9", "/feeds")
		assertBodyContains(t, body, `Field Notes <span class="newsletter-mark">`, `Dispatch <span class="newsletter-mark">`, newslettersTab,
			// Its sender in place of a site, cut short with the whole
			// address in its title.
			`<p class="feed-site feed-sender" title="ana@fieldnotes.example">From <span class="sender-address">ana@fieldnotes.example</span></p>`,
			`From <span class="sender-address">news@dispatch.example</span>`)
		for _, not := range []string{"<h2>", "/sites/" + newsletterSiteID, "From <a", "sam.k7x2m9@"} {
			if strings.Contains(body, not) {
				t.Errorf("My feeds contains %q: %s", not, body)
			}
		}
	})

	t.Run("All places newsletters by their own names", func(t *testing.T) {
		zeta := web
		zeta.Site = rss.Site{ID: "77777777-7777-4777-8777-777777777777", Host: "zeta.example", Title: "Zeta"}
		zeta.Feed = rss.Feed{ID: "88888888-8888-4888-8888-888888888888", Title: "Zeta", SiteID: zeta.Site.ID}
		// ListByUser's order: by site, so the newsletters come under
		// their internal site's title.
		_, body := getNewsletterFeeds(t, newsletterSession, []rss.Subscription{web, one, two, zeta}, "", "/feeds")
		var at []int
		for _, name := range []string{"Dispatch <span", "Example</a>", "Field Notes <span", "Zeta</a>"} {
			i := strings.Index(body, name)
			if i < 0 {
				t.Fatalf("My feeds doesn't list %q: %s", name, body)
			}
			at = append(at, i)
		}
		if !slices.IsSorted(at) {
			t.Errorf("My feeds' order = %v, want Dispatch, Example, Field Notes, Zeta: %s", at, body)
		}
	})

	t.Run("the Newsletters kind lists only newsletters, after the address", func(t *testing.T) {
		_, body := getNewsletterFeeds(t, newsletterSession, subs, "sam.k7x2m9", "/feeds?kind=newsletters")
		assertBodyContains(t, body, "Field Notes", "Dispatch",
			`<div class="settings-action feeds-address">`,
			`value="sam.k7x2m9@in.localhost" size="23" readonly spellcheck="false" aria-describedby="newsletter-address-hint"`,
			`data-copy="newsletter-address" data-copy-what="your address"`,
			`<span class="hint" id="newsletter-address-hint">Sign up to newsletters with it, or forward them to it.</span>`,
			`<a class="btn btn-sm" href="/settings/newsletters">Manage<span class="visually-hidden"> newsletters</span></a>`)
		if strings.Contains(body, `href="/feeds/`+testFeedID+`"`) {
			t.Errorf("the Newsletters kind lists a web feed: %s", body)
		}
		if strings.Index(body, "sam.k7x2m9@") > strings.Index(body, "Field Notes <span") {
			t.Errorf("the address should come before the newsletters: %s", body)
		}
	})

	t.Run("other kinds leave newsletters out", func(t *testing.T) {
		_, body := getNewsletterFeeds(t, newsletterSession, subs, "sam.k7x2m9", "/feeds?kind=websites")
		assertBodyContains(t, body, `href="/feeds/`+testFeedID+`"`)
		if strings.Contains(body, "Field Notes") || strings.Contains(body, "sam.k7x2m9@") {
			t.Errorf("the Websites kind lists a newsletter or the address: %s", body)
		}
	})

	t.Run("the choice shows with no newsletter feeds", func(t *testing.T) {
		_, body := getNewsletterFeeds(t, newsletterSession, []rss.Subscription{web}, "sam.k7x2m9", "/feeds")
		assertBodyContains(t, body, newslettersTab, `href="/feeds?kind=websites"`)
		_, body = getNewsletterFeeds(t, newsletterSession, nil, "", "/feeds")
		assertBodyContains(t, body, newslettersTab)
	})

	t.Run("with an address and no newsletters", func(t *testing.T) {
		_, body := getNewsletterFeeds(t, newsletterSession, []rss.Subscription{web}, "sam.k7x2m9", "/feeds?kind=newsletters")
		assertBodyContains(t, body, `value="sam.k7x2m9@in.localhost"`, "Newsletters you sign up to with your address show up here.")
	})

	t.Run("without an address, Get your address comes back here", func(t *testing.T) {
		_, body := getNewsletterFeeds(t, newsletterSession, []rss.Subscription{web}, "", "/feeds?kind=newsletters")
		assertBodyContains(t, body, `action="/settings/newsletters/address"`, `name="return_to" value="/feeds?kind=newsletters"`, "Get your address")
		if strings.Contains(body, "@in.localhost") {
			t.Errorf("an address shows before there is one: %s", body)
		}
	})

	t.Run("search matches a newsletter's sender", func(t *testing.T) {
		_, body := getNewsletterFeeds(t, newsletterSession, subs, "sam.k7x2m9", "/feeds?q=dispatch.example")
		assertBodyContains(t, body, "news@dispatch.example")
	})

	t.Run("without the feature", func(t *testing.T) {
		without := newsletterSession
		without.User.Features = 0
		_, body := getNewsletterFeeds(t, without, subs, "sam.k7x2m9", "/feeds?kind=newsletters")
		if strings.Contains(body, newslettersTab) || strings.Contains(body, "sam.k7x2m9@") {
			t.Errorf("a reader without newsletters gets the choice or the address: %s", body)
		}
		// ?kind=newsletters is All: the web feed and the newsletters.
		assertBodyContains(t, body, `href="/feeds/`+testFeedID+`"`, `Field Notes <span class="newsletter-mark">`)
	})
}

func TestFeedAvatarNewsletterTone(t *testing.T) {
	a := testNewsletter()
	if got, want := feedAvatar(a, "F", "").Tone, avatarTone(a.ID); got != want {
		t.Errorf("a newsletter's tone = %d, want its feed ID's, %d", got, want)
	}
	web := rss.Feed{ID: testFeedID, SiteID: testSiteID}
	if got, want := feedAvatar(web, "E", "").Tone, avatarTone(testSiteID); got != want {
		t.Errorf("a web feed's tone = %d, want its site's, %d", got, want)
	}
	if v := feedAvatar(a, "F", "https://example.com/icon.png"); v.IconURL != "" {
		t.Errorf("a newsletter's avatar has an icon: %q", v.IconURL)
	}
}
