package psql

import (
	"slices"
	"testing"

	"github.com/grodier/rss/internal/psql/psqltest"
	"github.com/grodier/rss/internal/rss"
)

// TestRowQueriesFillOwnerID checks that every query that builds article
// rows, and My feeds' list, fills a newsletter feed's OwnerID, which the
// rows read to show the envelope and leave out Share (#832).
func TestRowQueriesFillOwnerID(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	owner := newTestUser(t, db)
	feed := newOwnedFeed(t, db, owner, newsletterIssue("rows-1"))
	id := articleID(t, db, feed.ID, "rows-1")
	if err := NewSaveRepository(db).Save(t.Context(), owner, id); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := NewStarRepository(db).Star(t.Context(), owner, id); err != nil {
		t.Fatalf("Star: %v", err)
	}

	check := func(name string, f rss.Feed, found bool) {
		t.Helper()
		if !found {
			t.Errorf("%s: the newsletter's article isn't listed", name)
		} else if f.OwnerID != owner {
			t.Errorf("%s: Feed.OwnerID = %q, want %q", name, f.OwnerID, owner)
		}
	}

	timeline, err := NewArticleRepository(db).ListTimeline(t.Context(), owner, rss.TimelineFilter{}, rss.ArticleCursor{}, 100)
	if err != nil {
		t.Fatalf("ListTimeline: %v", err)
	}
	var tf rss.Feed
	var found bool
	for _, item := range timeline {
		if item.Article.ID == id {
			tf, found = item.Feed, true
		}
	}
	check("ListTimeline", tf, found)

	saved, err := NewSaveRepository(db).ListSaved(t.Context(), owner, "", rss.ArticleCursor{}, 100)
	if err != nil {
		t.Fatalf("ListSaved: %v", err)
	}
	found = false
	for _, item := range saved {
		if item.Article.ID == id {
			tf, found = item.Feed, true
		}
	}
	check("ListSaved", tf, found)

	starred, err := NewStarRepository(db).ListStarred(t.Context(), owner, rss.TimelineFilter{}, rss.ArticleCursor{}, 100)
	if err != nil {
		t.Fatalf("ListStarred: %v", err)
	}
	found = false
	for _, item := range starred {
		if item.Article.ID == id {
			tf, found = item.Feed, true
		}
	}
	check("ListStarred", tf, found)

	subs, err := NewSubscriptionRepository(db).ListByUser(t.Context(), owner)
	if err != nil {
		t.Fatalf("ListByUser: %v", err)
	}
	found = false
	for _, sub := range subs {
		if sub.Feed.ID == feed.ID {
			tf, found = sub.Feed, true
		}
	}
	check("ListByUser", tf, found)
}

// TestListByUserOrdersNewslettersByName checks that My feeds' order puts a
// newsletter where its own name falls among the reader's sites, not under
// its internal site's title (#832).
func TestListByUserOrdersNewslettersByName(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	owner := newTestUser(t, db)
	// Web sites have no title, so they sort by host, "feeds-test-…".
	web := newTestFeedOn(t, db, newTestSite(t, db))
	if err := NewSubscriptionRepository(db).Subscribe(t.Context(), owner, web.ID); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	before := newOwnedFeed(t, db, owner)
	after := newOwnedFeed(t, db, owner)
	for id, title := range map[string]string{before.ID: "Alpha Letters", after.ID: "Zulu Letters"} {
		if _, err := db.Exec(`UPDATE feeds SET title = $2 WHERE id = $1`, id, title); err != nil {
			t.Fatal(err)
		}
	}

	subs, err := NewSubscriptionRepository(db).ListByUser(t.Context(), owner)
	if err != nil {
		t.Fatalf("ListByUser: %v", err)
	}
	var got []string
	for _, sub := range subs {
		got = append(got, sub.Feed.ID)
	}
	if want := []string{before.ID, web.ID, after.ID}; !slices.Equal(got, want) {
		t.Errorf("ListByUser = %v, want Alpha Letters, the web feed, Zulu Letters (%v)", got, want)
	}
}
