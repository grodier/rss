package psql

import (
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/grodier/rss/internal/psql/psqltest"
	"github.com/grodier/rss/internal/rss"
)

// Requires a migrated database; see psqltest.NewDB.
func TestFeedUpsertAndListBySite(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	feeds := NewFeedRepository(db)
	n := psqltest.Unique()

	newSite := func(name string) string {
		t.Helper()
		host := fmt.Sprintf("%s-%d.example.com", name, n)
		id, err := upsertSite(t.Context(), db, rss.Site{Host: host, URL: "https://" + host + "/"}, true)
		if err != nil {
			t.Fatalf("Upsert site: %v", err)
		}
		return id
	}
	siteA, siteB := newSite("a"), newSite("b")
	prefix := fmt.Sprintf("https://feeds-%d.example.com/", n)
	t.Cleanup(func() {
		if _, err := db.Exec(`DELETE FROM feeds WHERE url LIKE $1`, prefix+"%"); err != nil {
			t.Errorf("cleanup feeds: %v", err)
		}
		if _, err := db.Exec(`DELETE FROM sites WHERE id IN ($1, $2)`, siteA, siteB); err != nil {
			t.Errorf("cleanup sites: %v", err)
		}
	})

	get := func(t *testing.T, id string) rss.Feed {
		t.Helper()
		f, err := feeds.GetByID(t.Context(), id)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		return f
	}

	t.Run("same URL updates title and keeps ID", func(t *testing.T) {
		f := rss.Feed{Url: prefix + "one", SiteUrl: "https://x/", Title: "Old", SiteID: siteA}
		id, err := upsertFeed(t.Context(), db, f)
		if err != nil || id == "" {
			t.Fatalf("Upsert: id %q, err %v", id, err)
		}
		f.Title = "New"
		id2, err := upsertFeed(t.Context(), db, f)
		if err != nil {
			t.Fatalf("Upsert again: %v", err)
		}
		if id2 != id {
			t.Errorf("got id %q; want %q", id2, id)
		}
		if got := get(t, id).Title; got != "New" {
			t.Errorf("got title %q; want New", got)
		}
	})

	t.Run("empty title keeps the old one", func(t *testing.T) {
		f := rss.Feed{Url: prefix + "two", Title: "Keep", Description: "Desc", SiteID: siteA}
		id, err := upsertFeed(t.Context(), db, f)
		if err != nil {
			t.Fatalf("Upsert: %v", err)
		}
		f.Title, f.Description = "", ""
		if _, err := upsertFeed(t.Context(), db, f); err != nil {
			t.Fatalf("Upsert again: %v", err)
		}
		if got := get(t, id); got.Title != "Keep" || got.Description != "Desc" {
			t.Errorf("got title %q, description %q; want Keep, Desc", got.Title, got.Description)
		}
	})

	t.Run("existing site is kept", func(t *testing.T) {
		attached := rss.Feed{Url: prefix + "attached", SiteID: siteA}
		id, err := upsertFeed(t.Context(), db, attached)
		if err != nil {
			t.Fatalf("Upsert: %v", err)
		}
		attached.SiteID = siteB
		if _, err := upsertFeed(t.Context(), db, attached); err != nil {
			t.Fatalf("Upsert again: %v", err)
		}
		if got := get(t, id).SiteID; got != siteA {
			t.Errorf("got site %q; want %q", got, siteA)
		}
	})

	t.Run("ListBySite returns only that site's feeds in title order", func(t *testing.T) {
		siteC := newSite("c")
		t.Cleanup(func() {
			db.Exec(`DELETE FROM feeds WHERE site_id = $1`, siteC)
			db.Exec(`DELETE FROM sites WHERE id = $1`, siteC)
		})
		for _, f := range []rss.Feed{
			{Url: prefix + "c2", Title: "Zed", SiteID: siteC},
			{Url: prefix + "c1", Title: "Alpha", SiteID: siteC},
			{Url: prefix + "other", Title: "Aaa", SiteID: siteA},
		} {
			if _, err := upsertFeed(t.Context(), db, f); err != nil {
				t.Fatalf("Upsert: %v", err)
			}
		}
		got, err := feeds.ListBySite(t.Context(), siteC)
		if err != nil {
			t.Fatalf("ListBySite: %v", err)
		}
		if len(got) != 2 || got[0].Title != "Alpha" || got[1].Title != "Zed" {
			t.Errorf("got %+v; want Alpha, Zed", got)
		}
	})
}

func TestDiscoveryRepositorySave(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewDiscoveryRepository(db)
	n := psqltest.Unique()

	host := fmt.Sprintf("disc-%d.example.com", n)
	site := rss.Site{Host: host, URL: "https://" + host + "/", Title: "Disc"}
	firstFetch := time.Date(2030, 1, 2, 3, 4, 5, 0, time.UTC)
	feedList := []rss.FeedWithArticles{
		{
			Feed: rss.Feed{Url: "https://" + host + "/a.xml", Title: "A", NextFetch: firstFetch},
			Articles: []rss.Article{
				{ExternalID: "1", URL: "https://" + host + "/1", Title: "One"},
				{ExternalID: "2", URL: "https://" + host + "/2", Title: "Two"},
			},
		},
		{Feed: rss.Feed{Url: "https://" + host + "/b.xml", Title: "B", NextFetch: firstFetch}},
	}
	t.Cleanup(func() {
		if _, err := db.Exec(`DELETE FROM feeds WHERE url LIKE $1`, "https://"+host+"/%"); err != nil {
			t.Errorf("cleanup feeds: %v", err)
		}
		if _, err := db.Exec(`DELETE FROM sites WHERE host = $1`, host); err != nil {
			t.Errorf("cleanup site: %v", err)
		}
	})

	id, err := repo.Save(t.Context(), site, true, nil, feedList)
	if err != nil || id == "" {
		t.Fatalf("Save: id %q, err %v", id, err)
	}
	checkNextFetch := func(t *testing.T, want time.Time) {
		t.Helper()
		got, err := NewFeedRepository(db).ListBySite(t.Context(), id)
		if err != nil {
			t.Fatalf("ListBySite: %v", err)
		}
		for _, f := range got {
			if !f.NextFetch.Equal(want) {
				t.Errorf("feed %q: got NextFetch %v, want %v", f.Title, f.NextFetch, want)
			}
		}
	}
	checkNextFetch(t, firstFetch)

	// Saving again updates the existing feeds' next fetch.
	secondFetch := firstFetch.Add(time.Hour)
	for i := range feedList {
		feedList[i].Feed.NextFetch = secondFetch
	}
	id2, err := repo.Save(t.Context(), site, true, nil, feedList)
	if err != nil {
		t.Fatalf("Save again: %v", err)
	}
	if id2 != id {
		t.Errorf("got site id %q; want %q", id2, id)
	}
	checkNextFetch(t, secondFetch)

	var count int
	if err := db.QueryRow(`SELECT count(*) FROM feeds WHERE site_id = $1`, id).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Errorf("got %d feeds; want 2", count)
	}

	t.Run("saves articles and marks feeds fetched", func(t *testing.T) {
		got, err := NewFeedRepository(db).ListBySite(t.Context(), id)
		if err != nil || len(got) != 2 {
			t.Fatalf("ListBySite: %+v, err %v", got, err)
		}
		articleCounts := map[string]int{"A": 2, "B": 0}
		for _, f := range got {
			if f.LastFetched.IsZero() {
				t.Errorf("feed %q has zero LastFetched", f.Title)
			}
			// The articles are undated, so they date from when they were saved
			// and cover the minimum span of 7 days: each counts as one post a week.
			if want := float64(articleCounts[f.Title]); math.Abs(f.PostsPerWeek-want) > 1e-4 {
				t.Errorf("feed %q: got PostsPerWeek %v; want %v", f.Title, f.PostsPerWeek, want)
			}
			arts, err := NewArticleRepository(db).ListByFeed(t.Context(), f.ID, rss.ArticleCursor{}, 10)
			if err != nil {
				t.Fatalf("ListByFeed: %v", err)
			}
			if len(arts) != articleCounts[f.Title] {
				t.Errorf("feed %q has %d articles; want %d", f.Title, len(arts), articleCounts[f.Title])
			}
		}
	})

	t.Run("zero feeds is allowed", func(t *testing.T) {
		h := fmt.Sprintf("empty-%d.example.com", n)
		t.Cleanup(func() { db.Exec(`DELETE FROM sites WHERE host = $1`, h) })
		if id, err := repo.Save(t.Context(), rss.Site{Host: h, URL: "https://" + h + "/"}, true, nil, nil); err != nil || id == "" {
			t.Errorf("Save: id %q, err %v", id, err)
		}
	})

	t.Run("only a site's home page replaces its details", func(t *testing.T) {
		h := fmt.Sprintf("fromfeed-%d.example.com", n)
		t.Cleanup(func() {
			db.Exec(`DELETE FROM feeds WHERE url LIKE $1`, "https://"+h+"/%")
			db.Exec(`DELETE FROM sites WHERE host = $1`, h)
		})
		get := func(t *testing.T) rss.Site {
			t.Helper()
			got, err := siteByHost(t, db, h)
			if err != nil {
				t.Fatalf("siteByHost: %v", err)
			}
			return got
		}
		save := func(t *testing.T, site rss.Site, fromHome bool) {
			t.Helper()
			feed := []rss.FeedWithArticles{{Feed: rss.Feed{Url: "https://" + h + "/podcast.xml", Title: "Podcast"}}}
			if _, err := repo.Save(t.Context(), site, fromHome, nil, feed); err != nil {
				t.Fatalf("Save: %v", err)
			}
		}

		// A new site takes a feed's details.
		save(t, rss.Site{Host: h, URL: "http://" + h + "/", Title: "The Podcast"}, false)
		if got := get(t); got.Title != "The Podcast" || got.URL != "http://"+h+"/" {
			t.Errorf("new site = %q at %q; want The Podcast at http", got.Title, got.URL)
		}

		// Its home page's lookup replaces them.
		save(t, rss.Site{Host: h, URL: "https://" + h + "/", Title: "Example"}, true)
		// Another page's or a feed's details then fill in only the description
		// it lacks.
		save(t, rss.Site{Host: h, URL: "http://" + h + "/", Title: "Alice – Example", Description: "Episodes"}, false)
		got := get(t)
		if got.Title != "Example" || got.URL != "https://"+h+"/" || got.Description != "Episodes" {
			t.Errorf("site = %+v; want Example at https, described Episodes", got)
		}
	})
}

// Only a lookup of a site's home page writes or deletes its newsletter: a
// lookup from a feed's address or an article page never saw the form.
func TestDiscoveryRepositorySaveNewsletter(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewDiscoveryRepository(db)
	sites := NewSiteRepository(db)
	h := fmt.Sprintf("newsletter-%d.example.com", psqltest.Unique())
	t.Cleanup(func() {
		db.Exec(`DELETE FROM feeds WHERE url LIKE $1`, "https://"+h+"/%")
		db.Exec(`DELETE FROM sites WHERE host = $1`, h)
	})

	site := rss.Site{Host: h, URL: "https://" + h + "/", Title: "Example"}
	feed := []rss.FeedWithArticles{{Feed: rss.Feed{Url: "https://" + h + "/feed", Title: "Posts"}}}
	save := func(t *testing.T, fromHome bool, n *rss.SiteNewsletter) string {
		t.Helper()
		id, err := repo.Save(t.Context(), site, fromHome, n, feed)
		if err != nil {
			t.Fatalf("Save: %v", err)
		}
		return id
	}
	check := func(t *testing.T, id string, want *rss.SiteNewsletter) {
		t.Helper()
		got, err := sites.GetNewsletter(t.Context(), id)
		if want == nil {
			if !errors.Is(err, rss.ErrNoRecord) {
				t.Errorf("GetNewsletter = %+v, %v; want rss.ErrNoRecord", got, err)
			}
			return
		}
		if err != nil {
			t.Fatalf("GetNewsletter: %v", err)
		}
		if got.SiteID != id || got.Platform != want.Platform || got.SignupURL != want.SignupURL || got.FoundAt.IsZero() {
			t.Errorf("GetNewsletter = %+v; want %s %s for site %s", got, want.Platform, want.SignupURL, id)
		}
	}

	substack := &rss.SiteNewsletter{Platform: "substack", SignupURL: "https://" + h + "/subscribe"}
	ghost := &rss.SiteNewsletter{Platform: "ghost", SignupURL: "https://" + h + "/#/portal/signup"}

	// A home-page lookup writes the row.
	id := save(t, true, substack)
	check(t, id, substack)

	// A lookup of a feed or another page leaves it, with or without a form.
	save(t, false, nil)
	check(t, id, substack)
	save(t, false, ghost)
	check(t, id, substack)

	// A later home-page lookup replaces it with the form it finds.
	save(t, true, ghost)
	check(t, id, ghost)

	// One that no longer finds a form deletes it.
	save(t, true, nil)
	check(t, id, nil)
}

// A feed moves from a shared host's own site to a site with a path on that
// host, and never between two sites with a path or two hosts.
func TestFeedUpsertMovesToSharedHostSite(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	feeds := NewFeedRepository(db)
	n := psqltest.Unique()
	host := fmt.Sprintf("shared-%d.example.com", n)

	var siteIDs []string
	newSite := func(t *testing.T, key string) string {
		t.Helper()
		id, err := upsertSite(t.Context(), db, rss.Site{Host: key, URL: "https://" + key}, true)
		if err != nil {
			t.Fatalf("Upsert site %s: %v", key, err)
		}
		siteIDs = append(siteIDs, id)
		return id
	}
	bare, alice, bob := newSite(t, host), newSite(t, host+"/@alice"), newSite(t, host+"/@bob")
	otherHost := newSite(t, fmt.Sprintf("other-%d.example/@x", n))
	prefix := fmt.Sprintf("https://feeds-shared-%d.example.com/", n)
	t.Cleanup(func() {
		if _, err := db.Exec(`DELETE FROM feeds WHERE url LIKE $1`, prefix+"%"); err != nil {
			t.Errorf("cleanup feeds: %v", err)
		}
		for _, id := range siteIDs {
			if _, err := db.Exec(`DELETE FROM sites WHERE id = $1`, id); err != nil {
				t.Errorf("cleanup sites: %v", err)
			}
		}
	})

	tests := []struct {
		name     string
		from, to string
		want     string
	}{
		{"from the host's own site to an author's", bare, bob, bob},
		{"from one author's site to another's", alice, bob, alice},
		{"from an author's site to the host's own", alice, bare, alice},
		{"to a site with a path on another host", bare, otherHost, bare},
	}
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := rss.Feed{Url: fmt.Sprintf("%s%d", prefix, i), Title: "F", SiteID: tt.from}
			id, err := upsertFeed(t.Context(), db, f)
			if err != nil {
				t.Fatalf("Upsert: %v", err)
			}
			f.SiteID = tt.to
			if _, err := upsertFeed(t.Context(), db, f); err != nil {
				t.Fatalf("Upsert again: %v", err)
			}
			got, err := feeds.GetByID(t.Context(), id)
			if err != nil {
				t.Fatal(err)
			}
			if got.SiteID != tt.want {
				t.Errorf("site_id = %s, want %s", got.SiteID, tt.want)
			}
		})
	}
}
