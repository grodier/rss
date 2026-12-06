package psql

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"testing"
	"time"

	"github.com/grodier/rss/internal/psql/psqltest"
	"github.com/grodier/rss/internal/rss"
)

// clipURL returns a unique article address to clip.
func clipURL(t *testing.T) *url.URL {
	t.Helper()
	u, err := url.Parse(fmt.Sprintf("https://example.com/clipped-%d", psqltest.Unique()))
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// clippingsFeedRow is a reader's Clippings feed as stored.
type clippingsFeedRow struct {
	id, url, kind, ownerID, host string
}

// clippingsFeeds returns userID's Clippings feeds and whether they follow
// each.
func clippingsFeeds(t *testing.T, db *sql.DB, userID string) (feeds []clippingsFeedRow, followed int) {
	t.Helper()
	rows, err := db.Query(`SELECT f.id, f.url, f.kind, f.owner_id, s.host,
			EXISTS (SELECT 1 FROM subscriptions WHERE user_id = $1 AND feed_id = f.id)
		FROM feeds f JOIN sites s ON s.id = f.site_id
		WHERE f.owner_id = $1 AND f.kind = 'clippings'`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var f clippingsFeedRow
		var follows bool
		if err := rows.Scan(&f.id, &f.url, &f.kind, &f.ownerID, &f.host, &follows); err != nil {
			t.Fatal(err)
		}
		feeds = append(feeds, f)
		if follows {
			followed++
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return feeds, followed
}

func TestClippingRepositoryAdd(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewClippingRepository(db)

	t.Run("the first clip makes the feed, the second reuses it", func(t *testing.T) {
		user := newTestUser(t, db)
		first, m, err := repo.Add(t.Context(), user, clipURL(t), "First")
		if err != nil {
			t.Fatalf("Add: %v", err)
		}
		if m.ArticleID != first || !m.InClippings {
			t.Errorf("match = %+v, want the new clipping in Clippings", m)
		}
		feeds, followed := clippingsFeeds(t, db, user)
		if len(feeds) != 1 || followed != 1 {
			t.Fatalf("Clippings feeds = %+v (%d followed), want one, followed", feeds, followed)
		}
		f := feeds[0]
		if f.kind != "clippings" || f.ownerID != user || f.host != rss.ClippingsSiteHost || f.url != "clippings:"+user {
			t.Errorf("feed = %+v, want the reader's Clippings on the internal site", f)
		}

		second, _, err := repo.Add(t.Context(), user, clipURL(t), "Second")
		if err != nil {
			t.Fatalf("Add: %v", err)
		}
		if second == first {
			t.Error("the second clip returned the first's article")
		}
		if again, followed := clippingsFeeds(t, db, user); len(again) != 1 || again[0].id != f.id || followed != 1 {
			t.Errorf("after a second clip: %+v (%d followed), want the same feed", again, followed)
		}
		var n int
		if err := db.QueryRow(`SELECT count(*) FROM articles WHERE feed_id = $1`, f.id).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != 2 {
			t.Errorf("Clippings has %d articles, want 2", n)
		}
	})

	t.Run("the article", func(t *testing.T) {
		user := newTestUser(t, db)
		u := clipURL(t)
		id, _, err := repo.Add(t.Context(), user, u, "  A title  ")
		if err != nil {
			t.Fatalf("Add: %v", err)
		}
		var (
			title, link, canonical, external string
			published                        sql.NullTime
			placedFor                        float64
			priority                         int
		)
		if err := db.QueryRow(`SELECT a.title, a.url, a.canonical_url, a.external_id, a.published_at,
				abs(extract(epoch FROM a.timeline_at - now())), j.priority
			FROM articles a JOIN enrich_jobs j ON j.article_id = a.id WHERE a.id = $1`, id).
			Scan(&title, &link, &canonical, &external, &published, &placedFor, &priority); err != nil {
			t.Fatalf("select article and job: %v", err)
		}
		if title != "A title" || link != u.String() || canonical != u.String() || external != u.String() {
			t.Errorf("article = %q %q %q %q, want the title and address", title, link, canonical, external)
		}
		if published.Valid {
			t.Errorf("published_at = %v, want NULL", published.Time)
		}
		if placedFor > 1 {
			t.Errorf("timeline_at is %.1fs from now, want within a second", placedFor)
		}
		if priority != enrichPriorityClipping {
			t.Errorf("job priority = %d, want enrichPriorityClipping", priority)
		}
	})

	t.Run("no title is the address without its scheme", func(t *testing.T) {
		user := newTestUser(t, db)
		u := clipURL(t)
		id, _, err := repo.Add(t.Context(), user, u, " ")
		if err != nil {
			t.Fatalf("Add: %v", err)
		}
		var title string
		if err := db.QueryRow(`SELECT title FROM articles WHERE id = $1`, id).Scan(&title); err != nil {
			t.Fatal(err)
		}
		if want := u.Host + u.Path; title != want {
			t.Errorf("title = %q, want %q", title, want)
		}
	})

	t.Run("already in Clippings", func(t *testing.T) {
		user := newTestUser(t, db)
		u := clipURL(t)
		first, _, err := repo.Add(t.Context(), user, u, "")
		if err != nil {
			t.Fatalf("Add: %v", err)
		}
		// The same link with a fragment and a tracking parameter.
		again, _ := url.Parse(u.String() + "?utm_source=x#top")
		id, m, err := repo.Add(t.Context(), user, again, "")
		if !errors.Is(err, rss.ErrDuplicateClipping) || id != "" {
			t.Fatalf("Add again = %q, %v; want ErrDuplicateClipping", id, err)
		}
		if m.ArticleID != first || !m.InClippings {
			t.Errorf("match = %+v, want the clipping", m)
		}
	})

	t.Run("already in a followed feed", func(t *testing.T) {
		user := newTestUser(t, db)
		feed := newSubscribedFeed(t, db, user)
		u := clipURL(t)
		if _, err := saveArticles(t.Context(), db, feed.ID, []rss.Article{{ExternalID: "1", URL: u.String(), CanonicalURL: u.String(), Title: "In the feed"}}); err != nil {
			t.Fatalf("saveArticles: %v", err)
		}
		if err := NewSubscriptionRepository(db).Rename(t.Context(), user, feed.ID, "My name for it"); err != nil {
			t.Fatalf("Rename: %v", err)
		}
		_, m, err := repo.Add(t.Context(), user, u, "")
		if !errors.Is(err, rss.ErrDuplicateClipping) {
			t.Fatalf("Add: err = %v, want ErrDuplicateClipping", err)
		}
		if m.ArticleID != articleID(t, db, feed.ID, "1") || m.InClippings || m.FeedTitle != "My name for it" {
			t.Errorf("match = %+v, want the feed's article with the reader's name for it", m)
		}
	})

	t.Run("in a feed they don't follow", func(t *testing.T) {
		user := newTestUser(t, db)
		feed := newTestFeed(t, db)
		u := clipURL(t)
		if _, err := saveArticles(t.Context(), db, feed.ID, []rss.Article{{ExternalID: "1", URL: u.String(), CanonicalURL: u.String(), Title: "In the feed"}}); err != nil {
			t.Fatalf("saveArticles: %v", err)
		}
		id, _, err := repo.Add(t.Context(), user, u, "")
		if err != nil {
			t.Fatalf("Add: %v", err)
		}
		var copies int
		if err := db.QueryRow(`SELECT count(*) FROM articles WHERE id IN ($1, $2) AND has_copies`, id, articleID(t, db, feed.ID, "1")).Scan(&copies); err != nil {
			t.Fatal(err)
		}
		if copies != 2 {
			t.Errorf("%d of the two copies have has_copies, want both", copies)
		}
	})

	t.Run("a reader who no longer exists", func(t *testing.T) {
		missing := "00000000-0000-4000-8000-000000000000"
		if _, _, err := repo.Add(t.Context(), missing, clipURL(t), ""); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("Add: err = %v, want ErrNoRecord", err)
		}
	})
}

func TestClippingRepositoryFind(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewClippingRepository(db)

	t.Run("nothing", func(t *testing.T) {
		m, err := repo.Find(t.Context(), newTestUser(t, db), clipURL(t).String())
		if err != nil || m.Found() {
			t.Errorf("Find = %+v, %v; want nothing", m, err)
		}
	})

	t.Run("in Clippings", func(t *testing.T) {
		user := newTestUser(t, db)
		u := clipURL(t)
		id, _, err := repo.Add(t.Context(), user, u, "")
		if err != nil {
			t.Fatalf("Add: %v", err)
		}
		m, err := repo.Find(t.Context(), user, u.String())
		if err != nil || m.ArticleID != id || !m.InClippings || m.FeedTitle != "Clippings" {
			t.Errorf("Find = %+v, %v; want the clipping", m, err)
		}
	})

	t.Run("in a followed feed", func(t *testing.T) {
		user := newTestUser(t, db)
		feed := newSubscribedFeed(t, db, user)
		u := clipURL(t)
		if _, err := saveArticles(t.Context(), db, feed.ID, []rss.Article{{ExternalID: "1", URL: u.String(), CanonicalURL: u.String(), Title: "In the feed"}}); err != nil {
			t.Fatalf("saveArticles: %v", err)
		}
		if err := NewSubscriptionRepository(db).Rename(t.Context(), user, feed.ID, "Renamed"); err != nil {
			t.Fatalf("Rename: %v", err)
		}
		m, err := repo.Find(t.Context(), user, u.String())
		if err != nil || m.ArticleID != articleID(t, db, feed.ID, "1") || m.InClippings || m.FeedTitle != "Renamed" {
			t.Errorf("Find = %+v, %v; want the feed's article, with the reader's name", m, err)
		}
	})

	t.Run("another reader's clipping", func(t *testing.T) {
		u := clipURL(t)
		if _, _, err := repo.Add(t.Context(), newTestUser(t, db), u, ""); err != nil {
			t.Fatalf("Add: %v", err)
		}
		m, err := repo.Find(t.Context(), newTestUser(t, db), u.String())
		if err != nil || m.Found() {
			t.Errorf("Find = %+v, %v; want nothing", m, err)
		}
	})
}

func TestFeedsOwnedKindCheck(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	user := newTestUser(t, db)
	insert := func(kind string, owner any) error {
		_, err := db.Exec(`INSERT INTO feeds (site_id, url, title, kind, owner_id)
			SELECT id, $1, 'T', $2, $3 FROM sites WHERE host = $4`,
			fmt.Sprintf("test:%d", psqltest.Unique()), kind, owner, rss.ClippingsSiteHost)
		return err
	}
	if err := insert("web", user); err == nil {
		t.Error("a web feed with an owner was inserted")
	}
	if err := insert("clippings", nil); err == nil {
		t.Error("a Clippings feed without an owner was inserted")
	}
	if _, _, err := NewClippingRepository(db).Add(t.Context(), user, clipURL(t), ""); err != nil {
		t.Fatalf("Add: %v", err)
	}
	if err := insert("clippings", user); err == nil {
		t.Error("a second Clippings feed for one reader was inserted")
	}
}

func TestClippingRepositoryFeed(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewClippingRepository(db)

	user := newTestUser(t, db)
	if _, err := repo.Feed(t.Context(), user); !errors.Is(err, rss.ErrNoRecord) {
		t.Fatalf("Feed before the first clip: err = %v, want ErrNoRecord", err)
	}
	if _, _, err := repo.Add(t.Context(), user, clipURL(t), "First"); err != nil {
		t.Fatalf("Add: %v", err)
	}
	feed, err := repo.Feed(t.Context(), user)
	if err != nil {
		t.Fatalf("Feed: %v", err)
	}
	if !feed.IsClippings() || feed.OwnerID != user || feed.Url != "clippings:"+user {
		t.Errorf("Feed = %+v, want the reader's Clippings", feed)
	}

	// Another reader's Clippings is never theirs.
	other := newTestUser(t, db)
	if _, err := repo.Feed(t.Context(), other); !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("another reader's Feed: err = %v, want ErrNoRecord", err)
	}
}

func TestClippingRepositoryFetching(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewClippingRepository(db)

	user := newTestUser(t, db)
	id, _, err := repo.Add(t.Context(), user, clipURL(t), "A clip")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	check := func(t *testing.T, want bool) {
		t.Helper()
		got, err := repo.Fetching(t.Context(), id)
		if err != nil {
			t.Fatalf("Fetching: %v", err)
		}
		if got != want {
			t.Errorf("Fetching = %t, want %t", got, want)
		}
	}

	t.Run("a new clipping's page is being fetched", func(t *testing.T) { check(t, true) })
	t.Run("not once an attempt failed", func(t *testing.T) {
		if _, err := db.Exec(`UPDATE enrich_jobs SET last_error = 'timeout' WHERE article_id = $1`, id); err != nil {
			t.Fatal(err)
		}
		check(t, false)
	})
	t.Run("not once its job is done", func(t *testing.T) {
		if _, err := db.Exec(`DELETE FROM enrich_jobs WHERE article_id = $1`, id); err != nil {
			t.Fatal(err)
		}
		check(t, false)
	})
}

// clip adds u, or a new address when u is nil, to userID's Clippings and
// returns the clipping's ID.
func clip(t *testing.T, repo *ClippingRepository, userID string, u *url.URL) string {
	t.Helper()
	if u == nil {
		u = clipURL(t)
	}
	id, _, err := repo.Add(t.Context(), userID, u, "")
	if err != nil {
		t.Fatalf("Add: %v", err)
	}
	return id
}

// feedCopy adds the article at u to a new feed userID follows, as a copy
// of their clipping of it, and returns its ID.
func feedCopy(t *testing.T, db *sql.DB, userID string, u *url.URL) string {
	t.Helper()
	feed := newSubscribedFeed(t, db, userID)
	if _, err := saveArticles(t.Context(), db, feed.ID, []rss.Article{{ExternalID: "1", URL: u.String(), CanonicalURL: u.String(), Title: "In the feed"}}); err != nil {
		t.Fatalf("saveArticles: %v", err)
	}
	return articleID(t, db, feed.ID, "1")
}

// rowsFor counts articleID's rows in articles and in each table that
// references it, leaving out the tables where it has none.
func rowsFor(t *testing.T, db *sql.DB, articleID string) map[string]int {
	t.Helper()
	counts := map[string]int{}
	for table, col := range map[string]string{
		"articles": "id", "reads": "article_id", "saves": "article_id", "stars": "article_id",
		"timeline_entries": "article_id", "enrich_jobs": "article_id",
	} {
		if n := countRows(t, db, `SELECT count(*) FROM `+table+` WHERE `+col+` = $1`, articleID); n > 0 {
			counts[table] = n
		}
	}
	return counts
}

// waitForBlocked waits until a session is waiting on a lock that the
// session with backend PID pid holds.
func waitForBlocked(t *testing.T, db *sql.DB, pid int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if countRows(t, db, `SELECT count(*) FROM pg_stat_activity WHERE $1 = ANY (pg_blocking_pids(pid))`, pid) > 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("nothing waited on backend %d's locks", pid)
}

func TestClippingRepositoryRemove(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewClippingRepository(db)
	saves, stars, reads := NewSaveRepository(db), NewStarRepository(db), NewReadRepository(db)

	t.Run("removes the clipping and what's on it", func(t *testing.T) {
		user := newTestUser(t, db)
		id := clip(t, repo, user, nil)
		for _, mark := range []func(context.Context, string, string) error{reads.MarkRead, saves.Save, stars.Star} {
			if err := mark(t.Context(), user, id); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := db.Exec(`INSERT INTO timeline_entries (user_id, article_id, feed_id, timeline_at) SELECT $1, id, feed_id, now() FROM articles WHERE id = $2`, user, id); err != nil {
			t.Fatal(err)
		}
		if before := rowsFor(t, db, id); len(before) != 6 {
			t.Fatalf("before: rows = %v, want one in each table", before)
		}

		if err := repo.Remove(t.Context(), user, id, true, true); err != nil {
			t.Fatalf("Remove: %v", err)
		}
		if got := rowsFor(t, db, id); len(got) != 0 {
			t.Errorf("after: rows = %v, want none", got)
		}
		if err := repo.Remove(t.Context(), user, id, true, true); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("Remove again: err = %v, want ErrNoRecord", err)
		}
		// The Clippings feed stays, for the next clip.
		if _, err := repo.Feed(t.Context(), user); err != nil {
			t.Errorf("Feed after removing: %v", err)
		}
	})

	for _, tt := range []struct {
		name string
		mark func(ctx context.Context, userID, articleID string) error
	}{
		{"saved", saves.Save},
		{"starred", stars.Star},
	} {
		t.Run("a "+tt.name+" clipping is kept unless agreed", func(t *testing.T) {
			user := newTestUser(t, db)
			id := clip(t, repo, user, nil)
			if err := tt.mark(t.Context(), user, id); err != nil {
				t.Fatal(err)
			}
			if err := repo.Remove(t.Context(), user, id, false, false); !errors.Is(err, rss.ErrClippingMarked) {
				t.Errorf("Remove: err = %v, want ErrClippingMarked", err)
			}
			if got := rowsFor(t, db, id); got["articles"] != 1 {
				t.Errorf("rows = %v, want the clipping kept", got)
			}
		})
	}

	t.Run("an unmarked one goes, whoever else marked it", func(t *testing.T) {
		user := newTestUser(t, db)
		id := clip(t, repo, user, nil)
		// Another reader's save of it is theirs.
		if _, err := db.Exec(`INSERT INTO saves (user_id, article_id) VALUES ($1, $2)`, newTestUser(t, db), id); err != nil {
			t.Fatal(err)
		}
		if err := repo.Remove(t.Context(), user, id, false, false); err != nil {
			t.Fatalf("Remove: %v", err)
		}
		if got := rowsFor(t, db, id); len(got) != 0 {
			t.Errorf("rows = %v, want none", got)
		}
	})

	t.Run("agreeing to its save keeps one starred too", func(t *testing.T) {
		user := newTestUser(t, db)
		id := clip(t, repo, user, nil)
		for _, mark := range []func(context.Context, string, string) error{saves.Save, stars.Star} {
			if err := mark(t.Context(), user, id); err != nil {
				t.Fatal(err)
			}
		}
		if err := repo.Remove(t.Context(), user, id, true, false); !errors.Is(err, rss.ErrClippingMarked) {
			t.Errorf("Remove: err = %v, want ErrClippingMarked", err)
		}
		if err := repo.Remove(t.Context(), user, id, true, true); err != nil {
			t.Errorf("Remove, agreeing to both: %v", err)
		}
	})

	t.Run("a save being added as it's removed keeps it", func(t *testing.T) {
		user := newTestUser(t, db)
		id := clip(t, repo, user, nil)
		// Another tab's save, not yet committed: it holds the article's
		// row, so Remove waits for it, then finds it.
		tx, err := db.BeginTx(t.Context(), nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		var pid int
		if err := tx.QueryRow(`INSERT INTO saves (user_id, article_id) VALUES ($1, $2) RETURNING pg_backend_pid()`, user, id).Scan(&pid); err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 1)
		go func() { done <- repo.Remove(context.Background(), user, id, false, false) }()
		waitForBlocked(t, db, pid)
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if err := <-done; !errors.Is(err, rss.ErrClippingMarked) {
			t.Errorf("Remove: err = %v, want ErrClippingMarked", err)
		}
		if got := rowsFor(t, db, id); got["articles"] != 1 || got["saves"] != 1 {
			t.Errorf("rows = %v, want the clipping and its save kept", got)
		}
	})

	t.Run("its read moves to a followed copy first", func(t *testing.T) {
		user := newTestUser(t, db)
		u := clipURL(t)
		id := clip(t, repo, user, u)
		if err := reads.MarkRead(t.Context(), user, id); err != nil {
			t.Fatalf("MarkRead: %v", err)
		}
		// Two copies in feeds, one the reader follows; whichever's ID is
		// first, the followed one takes the read.
		followed := feedCopy(t, db, user, u)
		other := newTestFeed(t, db)
		if _, err := saveArticles(t.Context(), db, other.ID, []rss.Article{{ExternalID: "1", URL: u.String(), CanonicalURL: u.String(), Title: "Unfollowed"}}); err != nil {
			t.Fatalf("saveArticles: %v", err)
		}
		// The unfollowed copy gets the lowest ID there can be, so an order
		// by ID alone would pick it.
		unfollowed := fmt.Sprintf("00000000-0000-4000-8000-%012x", psqltest.Unique()&0xffffffffffff)
		if _, err := db.Exec(`UPDATE articles SET id = $1 WHERE id = $2`, unfollowed, articleID(t, db, other.ID, "1")); err != nil {
			t.Fatal(err)
		}
		if err := repo.Remove(t.Context(), user, id, true, true); err != nil {
			t.Fatalf("Remove: %v", err)
		}
		if n := countRows(t, db, `SELECT count(*) FROM reads WHERE user_id = $1 AND article_id = $2`, user, followed); n != 1 {
			t.Errorf("the followed copy's reads = %d, want 1", n)
		}
		if n := countRows(t, db, `SELECT count(*) FROM reads WHERE user_id = $1 AND article_id = $2`, user, unfollowed); n != 0 {
			t.Errorf("the unfollowed copy's reads = %d, want 0", n)
		}
	})

	t.Run("its read moves to a copy in a feed", func(t *testing.T) {
		user := newTestUser(t, db)
		u := clipURL(t)
		id := clip(t, repo, user, u)
		// Another reader's clipping of it is a copy that mustn't take the
		// read: it's theirs, and could be removed too.
		theirs := clip(t, repo, newTestUser(t, db), u)
		if err := reads.MarkRead(t.Context(), user, id); err != nil {
			t.Fatalf("MarkRead: %v", err)
		}
		var readAt time.Time
		if err := db.QueryRow(`SELECT read_at FROM reads WHERE user_id = $1 AND article_id = $2`, user, id).Scan(&readAt); err != nil {
			t.Fatal(err)
		}
		// The reader follows a feed with the article after reading the
		// clipping: the feed's copy is read through it.
		copyID := feedCopy(t, db, user, u)

		if err := repo.Remove(t.Context(), user, id, true, true); err != nil {
			t.Fatalf("Remove: %v", err)
		}
		var movedAt time.Time
		if err := db.QueryRow(`SELECT read_at FROM reads WHERE user_id = $1 AND article_id = $2`, user, copyID).Scan(&movedAt); err != nil {
			t.Fatalf("the copy's read: %v", err)
		}
		if !movedAt.Equal(readAt) {
			t.Errorf("the copy's read_at = %v, want the clipping's, %v", movedAt, readAt)
		}
		if got := rowsFor(t, db, theirs); got["reads"] != 0 {
			t.Errorf("another reader's clipping's rows = %v, want no read", got)
		}
	})

	for _, agreed := range []bool{false, true} {
		t.Run(fmt.Sprintf("another reader's clipping is untouched, agreed=%t", agreed), func(t *testing.T) {
			id := clip(t, repo, newTestUser(t, db), nil)
			if err := repo.Remove(t.Context(), newTestUser(t, db), id, agreed, agreed); !errors.Is(err, rss.ErrNoRecord) {
				t.Errorf("Remove: err = %v, want ErrNoRecord", err)
			}
			if got := rowsFor(t, db, id); got["articles"] != 1 {
				t.Errorf("rows = %v, want the clipping kept", got)
			}
		})
	}

	t.Run("a web feed's article is untouched", func(t *testing.T) {
		user := newTestUser(t, db)
		id := feedCopy(t, db, user, clipURL(t))
		if err := repo.Remove(t.Context(), user, id, true, true); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("Remove: err = %v, want ErrNoRecord", err)
		}
		if got := rowsFor(t, db, id); got["articles"] != 1 {
			t.Errorf("rows = %v, want the article kept", got)
		}
	})
}

func TestClippingRepositoryMarks(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewClippingRepository(db)
	check := func(t *testing.T, user, id string, wantSaved, wantStarred bool) {
		t.Helper()
		saved, starred, err := repo.Marks(t.Context(), user, id)
		if err != nil {
			t.Fatalf("Marks: %v", err)
		}
		if saved != wantSaved || starred != wantStarred {
			t.Errorf("Marks = saved %t, starred %t; want %t, %t", saved, starred, wantSaved, wantStarred)
		}
	}

	t.Run("its own save and star", func(t *testing.T) {
		user := newTestUser(t, db)
		id := clip(t, repo, user, nil)
		check(t, user, id, false, false)
		if err := NewSaveRepository(db).Save(t.Context(), user, id); err != nil {
			t.Fatalf("Save: %v", err)
		}
		check(t, user, id, true, false)
		if err := NewStarRepository(db).Star(t.Context(), user, id); err != nil {
			t.Fatalf("Star: %v", err)
		}
		check(t, user, id, true, true)
		// Another reader's marks are theirs.
		check(t, newTestUser(t, db), id, false, false)
	})

	t.Run("a save of a copy in another feed isn't the clipping's", func(t *testing.T) {
		user := newTestUser(t, db)
		u := clipURL(t)
		id := clip(t, repo, user, u)
		// The reader follows a feed with the article after clipping it,
		// and saves it there.
		if err := NewSaveRepository(db).Save(t.Context(), user, feedCopy(t, db, user, u)); err != nil {
			t.Fatalf("Save: %v", err)
		}
		check(t, user, id, false, false)
		if err := repo.Remove(t.Context(), user, id, false, false); err != nil {
			t.Fatalf("Remove: %v", err)
		}
		saved, err := NewSaveRepository(db).HasSaves(t.Context(), user)
		if err != nil || !saved {
			t.Errorf("HasSaves = %t, %v; want the copy's save kept", saved, err)
		}
	})
}
