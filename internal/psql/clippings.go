package psql

import (
	"context"
	"database/sql"
	"errors"
	"net/url"

	"github.com/grodier/rss/internal/ingest"
	"github.com/grodier/rss/internal/rss"
)

// ClippingRepository adds the articles readers clip to their Clippings,
// one private feed per reader (#907; "Clippings" in docs/decisions.md).
type ClippingRepository struct {
	DB *sql.DB
}

func NewClippingRepository(db *sql.DB) *ClippingRepository {
	return &ClippingRepository{DB: db}
}

// Find returns what userID already has of the article at canonicalURL:
// a clipping, else an article of a feed they follow.
func (r *ClippingRepository) Find(ctx context.Context, userID, canonicalURL string) (rss.ClipMatch, error) {
	return findClip(ctx, r.DB, userID, canonicalURL)
}

// Feed returns userID's Clippings feed, or rss.ErrNoRecord before their
// first clip.
func (r *ClippingRepository) Feed(ctx context.Context, userID string) (rss.Feed, error) {
	feed, err := scanFeed(r.DB.QueryRowContext(ctx, `SELECT `+feedColumns+`
		FROM feeds
		WHERE owner_id = $1 AND kind = 'clippings'`, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return rss.Feed{}, rss.ErrNoRecord
	}
	return feed, err
}

// Fetching reports whether the clipping articleID's page is still to be
// fetched for the first time: its enrichment job is waiting, or running,
// and hasn't failed yet. A job that failed and waits to retry, or none at
// all (the page was saved, or enrichment gave up), isn't fetching, so the
// article page doesn't promise text that may never come (#908).
func (r *ClippingRepository) Fetching(ctx context.Context, articleID string) (bool, error) {
	var fetching bool
	err := r.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM enrich_jobs WHERE article_id = $1 AND last_error = '')`, articleID).Scan(&fetching)
	return fetching, err
}

// findClip is Find on q. Only a reader's own subscriptions are searched,
// so another reader's Clippings never match: its one follower is its
// owner.
func findClip(ctx context.Context, q querier, userID, canonicalURL string) (rss.ClipMatch, error) {
	var m rss.ClipMatch
	if canonicalURL == "" {
		return m, nil
	}
	err := q.QueryRowContext(ctx, `SELECT a.id, f.kind = 'clippings', COALESCE(NULLIF(s.title, ''), NULLIF(f.title, ''), f.url)
		FROM articles a
		JOIN subscriptions s ON s.feed_id = a.feed_id AND s.user_id = $1
		JOIN feeds f ON f.id = a.feed_id
		WHERE a.canonical_url = $2 AND a.canonical_url <> ''
		ORDER BY f.kind = 'clippings' DESC, a.timeline_at DESC, a.id
		LIMIT 1`, userID, canonicalURL).Scan(&m.ArticleID, &m.InClippings, &m.FeedTitle)
	if errors.Is(err, sql.ErrNoRows) {
		return rss.ClipMatch{}, nil
	}
	return m, err
}

// Add clips u for userID, titled title, making their Clippings feed and
// its subscription first if they have none, and queues its page's fetch.
// When they already have it (Find, in the same transaction), it adds
// nothing and returns the match with rss.ErrDuplicateClipping.
//
// The clipping is placed as news at the time it's added (placeAsNews with
// no PublishedAt), whatever the page's own date. Its title is
// rss.ClipTitle's, until enrichment replaces it with the page's (SavePage). Its
// external_id is its canonical URL, so the feed's UNIQUE (feed_id,
// external_id) backs the duplicate check. rss.ErrNoRecord when the reader
// no longer exists.
func (r *ClippingRepository) Add(ctx context.Context, userID string, u *url.URL, title string) (articleID string, m rss.ClipMatch, err error) {
	address := u.String()
	canonical := ingest.CanonicalURL(address)
	if canonical == "" {
		return "", rss.ClipMatch{}, errors.New("psql: a clipping's address isn't a web address")
	}
	title = rss.ClipTitle(title, address)

	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", rss.ClipMatch{}, err
	}
	// The error after a successful Commit is expected and ignored.
	defer tx.Rollback()

	// The feed is locked first, so two clips of one link at once are
	// checked one after the other.
	feedID, err := clippingsFeed(ctx, tx, userID)
	if err != nil {
		return "", rss.ClipMatch{}, err
	}
	m, err = findClip(ctx, tx, userID, canonical)
	if err != nil {
		return "", rss.ClipMatch{}, err
	}
	if m.Found() {
		return "", m, rss.ErrDuplicateClipping
	}

	article := rss.Article{ExternalID: canonical, URL: address, CanonicalURL: canonical, Title: title}
	if _, err := savePlacedArticles(ctx, tx, feedID, []rss.Article{article}, placeAsNews); err != nil {
		return "", rss.ClipMatch{}, err
	}
	if err := tx.QueryRowContext(ctx, `SELECT id FROM articles WHERE feed_id = $1 AND external_id = $2`,
		feedID, canonical).Scan(&articleID); err != nil {
		return "", rss.ClipMatch{}, err
	}
	// A reader is waiting for this page, so it goes before new arrivals.
	if _, err := tx.ExecContext(ctx, `INSERT INTO enrich_jobs (article_id, priority) VALUES ($1, $2)
		ON CONFLICT (article_id) DO UPDATE SET priority = EXCLUDED.priority`, articleID, enrichPriorityClipping); err != nil {
		return "", rss.ClipMatch{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", rss.ClipMatch{}, err
	}
	return articleID, rss.ClipMatch{ArticleID: articleID, InClippings: true}, nil
}

// clippingsFeed returns userID's Clippings feed, locked for this
// transaction, making it and its subscription first when they have none:
// readers who never clip have no row. Two first clips at once make one
// feed: the second's insert waits for the first's transaction, then does
// nothing, and both use the one row. rss.ErrNoRecord when the reader no
// longer exists.
func clippingsFeed(ctx context.Context, q querier, userID string) (string, error) {
	// The ID is made first, so the URL, clippings:<owner id>, is set in the
	// insert. The owner's ID, not the feed's, keeps it one per reader on
	// feeds.url's UNIQUE too.
	_, err := q.ExecContext(ctx, `INSERT INTO feeds (site_id, url, title, kind, owner_id)
		SELECT s.id, 'clippings:' || $1::text, 'Clippings', 'clippings', $1::uuid FROM sites s WHERE s.host = $2
		ON CONFLICT (owner_id) WHERE kind = 'clippings' DO NOTHING`, userID, rss.ClippingsSiteHost)
	if err != nil {
		if isForeignKeyViolation(err) {
			return "", rss.ErrNoRecord
		}
		return "", err
	}
	var feedID string
	err = q.QueryRowContext(ctx, `SELECT id FROM feeds WHERE owner_id = $1 AND kind = 'clippings' FOR UPDATE`, userID).Scan(&feedID)
	if err != nil {
		return "", err
	}
	// A brand-new Clippings feed has no articles to place or enrich, so
	// Subscribe's bookkeeping isn't needed. Its owner never unfollows it
	// (feedUnsubscribeHandler), so this only inserts on the first clip.
	if _, err := q.ExecContext(ctx, `INSERT INTO subscriptions (user_id, feed_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, feedID); err != nil {
		return "", err
	}
	return feedID, nil
}
