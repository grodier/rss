package psql

import (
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
