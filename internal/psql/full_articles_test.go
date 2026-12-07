package psql

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/grodier/rss/internal/psql/psqltest"
	"github.com/grodier/rss/internal/rss"
)

// fullArticleJob is an article's enrich_jobs row as LoadFullArticle leaves it.
type fullArticleJob struct {
	fullArticle bool
	priority    int
	next        time.Time
}

// getFullArticleJob returns articleID's job, and false if it has none.
func getFullArticleJob(t *testing.T, db *sql.DB, articleID string) (fullArticleJob, bool) {
	t.Helper()
	var j fullArticleJob
	err := db.QueryRow(`SELECT full_article, priority, next_attempt_at FROM enrich_jobs WHERE article_id = $1`, articleID).
		Scan(&j.fullArticle, &j.priority, &j.next)
	if errors.Is(err, sql.ErrNoRows) {
		return fullArticleJob{}, false
	}
	if err != nil {
		t.Fatalf("select enrich_jobs: %v", err)
	}
	return j, true
}

// assertFullArticle checks what FullArticle returns for articleID.
func assertFullArticle(t *testing.T, repo *ArticleRepository, articleID string, want rss.FullArticle) {
	t.Helper()
	got, err := repo.FullArticle(t.Context(), articleID)
	if err != nil {
		t.Fatalf("FullArticle: %v", err)
	}
	if got != want {
		t.Errorf("FullArticle = %+v; want %+v", got, want)
	}
}

// newFullArticleCandidate saves an article complete from its feed in feed,
// so it gets no enrichment job, and returns its ID.
func newFullArticleCandidate(t *testing.T, db *sql.DB, feed rss.Feed, externalID, url string) string {
	t.Helper()
	a := rss.Article{ExternalID: externalID, URL: url, Title: "T", Summary: "<p>A summary.</p>", Excerpt: "A summary.", ImageURL: "https://example.com/i.jpg"}
	if _, err := saveArticles(t.Context(), db, feed.ID, []rss.Article{a}); err != nil {
		t.Fatalf("saveArticles: %v", err)
	}
	var id string
	if err := db.QueryRow(`SELECT id FROM articles WHERE feed_id = $1 AND external_id = $2`, feed.ID, externalID).Scan(&id); err != nil {
		t.Fatalf("select article: %v", err)
	}
	return id
}

// Claims jobs, so it isn't parallel: see TestEnrichRepositoryClaimNext.
// Requires a migrated database; see psqltest.NewDB.
func TestLoadFullArticle(t *testing.T) {
	db := psqltest.NewDB(t)
	articles := NewArticleRepository(db)
	enrich := NewEnrichRepository(db)
	ctx := t.Context()
	userID := newTestUser(t, db)
	// Before every other test's jobs, so this test claims its own.
	longAgo := time.Date(1990, 1, 1, 0, 0, 0, 0, time.UTC)

	load := func(t *testing.T, id string) {
		t.Helper()
		if err := articles.LoadFullArticle(ctx, id); err != nil {
			t.Fatalf("LoadFullArticle: %v", err)
		}
	}
	claim := func(t *testing.T, id string) rss.EnrichJob {
		t.Helper()
		setEnrichJob(t, db, id, enrichPriorityWaiting, longAgo)
		job, err := enrich.ClaimNext(ctx, time.Minute)
		if err != nil {
			t.Fatalf("ClaimNext: %v", err)
		}
		if job.ArticleID != id {
			t.Fatalf("claimed %s; want %s", job.ArticleID, id)
		}
		return job
	}

	t.Run("loaded", func(t *testing.T) {
		// A feed nobody follows: a reader asked, so its job is claimed.
		feed := newTestFeed(t, db)
		id := newFullArticleCandidate(t, db, feed, "loaded", "https://example.com/loaded")
		assertFullArticle(t, articles, id, rss.FullArticle{})

		load(t, id)
		j, ok := getFullArticleJob(t, db, id)
		if !ok || !j.fullArticle || j.priority != enrichPriorityWaiting {
			t.Fatalf("job = %+v, %v; want a full article job at enrichPriorityWaiting", j, ok)
		}
		assertFullArticle(t, articles, id, rss.FullArticle{State: rss.FullArticleFetching})

		// Its feed staying unwanted doesn't drop it.
		if err := dropUnwantedEnrichJobs(ctx, db, []string{feed.ID}); err != nil {
			t.Fatalf("dropUnwantedEnrichJobs: %v", err)
		}
		if job := claim(t, id); !job.FullArticle || job.Clipping {
			t.Errorf("claim = %+v; want a full article job", job)
		}
		page := rss.ArticlePage{Title: "Page", Content: "<p>All of it.</p>", FullArticle: true}
		if err := enrich.SavePage(ctx, id, page); err != nil {
			t.Fatalf("SavePage: %v", err)
		}
		assertFullArticle(t, articles, id, rss.FullArticle{State: rss.FullArticleLoaded, Content: page.Content})
		if _, ok := getFullArticleJob(t, db, id); ok {
			t.Error("job still exists after SavePage")
		}
		got, err := articles.GetByID(ctx, id)
		if err != nil {
			t.Fatalf("GetByID: %v", err)
		}
		if got.Content != "" || got.Summary != "<p>A summary.</p>" || got.PageTitle != "Page" {
			t.Errorf("article = content %q, summary %q, page title %q; want the feed's, and the page's title", got.Content, got.Summary, got.PageTitle)
		}

		// Once loaded, it isn't fetched again.
		load(t, id)
		if _, ok := getFullArticleJob(t, db, id); ok {
			t.Error("a loaded article queued again")
		}
	})

	t.Run("no article on the page", func(t *testing.T) {
		id := newFullArticleCandidate(t, db, newSubscribedFeed(t, db, userID), "none", "https://example.com/none")
		load(t, id)
		claim(t, id)
		if err := enrich.SavePage(ctx, id, rss.ArticlePage{Title: "Paywall", FullArticle: true}); err != nil {
			t.Fatalf("SavePage: %v", err)
		}
		assertFullArticle(t, articles, id, rss.FullArticle{State: rss.FullArticleFailed})
		load(t, id)
		if _, ok := getFullArticleJob(t, db, id); ok {
			t.Error("a page with no article queued again")
		}
	})

	t.Run("given up", func(t *testing.T) {
		id := newFullArticleCandidate(t, db, newSubscribedFeed(t, db, userID), "gave-up", "https://example.com/gave-up")
		load(t, id)
		claim(t, id)
		if err := enrich.GiveUp(ctx, id, "status 404"); err != nil {
			t.Fatalf("GiveUp: %v", err)
		}
		assertFullArticle(t, articles, id, rss.FullArticle{State: rss.FullArticleFailed})
		load(t, id)
		if _, ok := getFullArticleJob(t, db, id); ok {
			t.Error("an article given up on queued again")
		}
	})

	// An article that already has a job keeps when it's next tried; one
	// waiting to retry has failed so far.
	t.Run("an existing job", func(t *testing.T) {
		a := newEnrichJob(t, db, newSubscribedFeed(t, db, userID), "existing", enrichPriorityNew, longAgo)
		next := time.Now().Add(time.Hour).Truncate(time.Microsecond)
		if err := enrich.Retry(ctx, a.ID, "status 503", next); err != nil {
			t.Fatalf("Retry: %v", err)
		}
		load(t, a.ID)
		j, _ := getFullArticleJob(t, db, a.ID)
		if !j.fullArticle || j.priority != enrichPriorityWaiting || !j.next.Equal(next) {
			t.Errorf("job = %+v; want a full article job at enrichPriorityWaiting, next %v", j, next)
		}
		assertFullArticle(t, articles, a.ID, rss.FullArticle{State: rss.FullArticleFailed})
	})

	// A job made a full article job while an attempt that didn't extract
	// was running is due again, rather than ended without the text.
	t.Run("asked for while enriched", func(t *testing.T) {
		a := newEnrichJob(t, db, newSubscribedFeed(t, db, userID), "racing", enrichPriorityNew, longAgo)
		job := claim(t, a.ID)
		if job.FullArticle {
			t.Fatal("claimed as a full article job before it was asked for")
		}
		load(t, a.ID)
		if err := enrich.SavePage(ctx, a.ID, rss.ArticlePage{Title: "Page"}); err != nil {
			t.Fatalf("SavePage: %v", err)
		}
		j, ok := getFullArticleJob(t, db, a.ID)
		if !ok || j.next.After(time.Now().Add(time.Minute)) {
			t.Errorf("job = %+v, %v; want it due again", j, ok)
		}
		assertFullArticle(t, articles, a.ID, rss.FullArticle{State: rss.FullArticleFetching})
		if job := claim(t, a.ID); !job.FullArticle {
			t.Errorf("reclaim = %+v; want a full article job", job)
		}
		if err := enrich.SavePage(ctx, a.ID, rss.ArticlePage{Title: "Page", Content: "<p>Text.</p>", FullArticle: true}); err != nil {
			t.Fatalf("SavePage: %v", err)
		}
		assertFullArticle(t, articles, a.ID, rss.FullArticle{State: rss.FullArticleLoaded, Content: "<p>Text.</p>"})
	})

	// A newsletter's links are personal, a clipping's text is already
	// extracted, and an article without a URL has no page.
	t.Run("never queued", func(t *testing.T) {
		newsletter := newOwnedFeed(t, db, userID)
		ids := []string{
			newFullArticleCandidate(t, db, newsletter, "letter", "https://example.com/letter"),
			newFullArticleCandidate(t, db, newSubscribedFeed(t, db, userID), "no-url", ""),
		}
		clipID, _, err := NewClippingRepository(db).Add(ctx, userID, clipURL(t), "Stand-in")
		if err != nil {
			t.Fatalf("Add: %v", err)
		}
		if _, err := db.Exec(`DELETE FROM enrich_jobs WHERE article_id = $1`, clipID); err != nil {
			t.Fatalf("delete clipping's job: %v", err)
		}
		for _, id := range append(ids, clipID) {
			load(t, id)
			if _, ok := getFullArticleJob(t, db, id); ok {
				t.Errorf("article %s queued", id)
			}
		}
	})

	t.Run("no such article", func(t *testing.T) {
		if err := articles.LoadFullArticle(ctx, "00000000-0000-0000-0000-000000000000"); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("LoadFullArticle error = %v; want rss.ErrNoRecord", err)
		}
	})
}
