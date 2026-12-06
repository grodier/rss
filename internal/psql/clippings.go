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
// one private feed per reader.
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
// article page doesn't promise text that may never come.
func (r *ClippingRepository) Fetching(ctx context.Context, articleID string) (bool, error) {
	var fetching bool
	err := r.DB.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM enrich_jobs WHERE article_id = $1 AND last_error = '')`, articleID).Scan(&fetching)
	return fetching, err
}

// Marks reports whether userID's save and star are on articleID itself,
// which removing it deletes with it (Remove). A save or star made on a copy
// of it in another feed is that copy's, and stays.
func (r *ClippingRepository) Marks(ctx context.Context, userID, articleID string) (saved, starred bool, err error) {
	err = r.DB.QueryRowContext(ctx, `SELECT
			EXISTS (SELECT 1 FROM saves WHERE user_id = $1 AND article_id = $2),
			EXISTS (SELECT 1 FROM stars WHERE user_id = $1 AND article_id = $2)`,
		userID, articleID).Scan(&saved, &starred)
	return saved, starred, err
}

// Remove deletes userID's clipping articleID; rss.ErrNoRecord when it
// isn't one of their clippings. With keepMarked, a clipping they saved or
// starred (Marks) is kept instead, and is rss.ErrClippingMarked: checking
// in the delete itself, rather than with Marks first, means a save made
// meanwhile in another tab isn't lost without the confirmation saying so.
// Its save, star, timeline entry and enrichment job go with it: their
// foreign keys cascade.
//
// Its read goes too, but a read counts for every copy of the article
// (markedArticleIDs), so when a feed has a copy the read moves to it
// first, keeping its time: a copy the reader follows stays read. Only a
// copy in a feed that isn't owned takes it, never another reader's
// clipping, which could go too.
func (r *ClippingRepository) Remove(ctx context.Context, userID, articleID string, keepMarked bool) error {
	var found, marked, removed bool
	err := r.DB.QueryRowContext(ctx, `WITH target AS (
		    SELECT a.id, a.canonical_url,
		        EXISTS (SELECT 1 FROM saves WHERE user_id = $2 AND article_id = a.id)
		        OR EXISTS (SELECT 1 FROM stars WHERE user_id = $2 AND article_id = a.id) AS marked
		    FROM articles a
		    JOIN feeds f ON f.id = a.feed_id
		    WHERE a.id = $1 AND f.owner_id = $2 AND f.kind = 'clippings'
		), gone AS (
		    SELECT id, canonical_url FROM target WHERE NOT ($3::boolean AND marked)
		), kept AS (
		    INSERT INTO reads (user_id, article_id, read_at)
		    SELECT r.user_id, c.id, r.read_at
		    FROM gone g
		    JOIN reads r ON r.article_id = g.id AND r.user_id = $2
		    CROSS JOIN LATERAL (
		        SELECT b.id
		        FROM articles b
		        JOIN feeds bf ON bf.id = b.feed_id
		        WHERE b.canonical_url = g.canonical_url AND b.canonical_url <> ''
		          AND bf.owner_id IS NULL
		        ORDER BY b.id
		        LIMIT 1
		    ) c
		    ON CONFLICT DO NOTHING
		), deleted AS (
		    DELETE FROM articles a USING gone g WHERE a.id = g.id RETURNING a.id
		)
		SELECT EXISTS (SELECT 1 FROM target),
		    COALESCE((SELECT marked FROM target), false),
		    EXISTS (SELECT 1 FROM deleted)`, articleID, userID, keepMarked).Scan(&found, &marked, &removed)
	switch {
	case err != nil:
		return err
	case removed:
		return nil
	case found && keepMarked && marked:
		return rss.ErrClippingMarked
	}
	// Not theirs, or deleted meanwhile by another request.
	return rss.ErrNoRecord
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
