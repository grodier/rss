package psql

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/grodier/rss/internal/rss"
	"github.com/lib/pq"
)

type SubscriptionRepository struct {
	DB *sql.DB
}

func NewSubscriptionRepository(db *sql.DB) *SubscriptionRepository {
	return &SubscriptionRepository{DB: db}
}

// Subscribe subscribes userID to feedID. Subscribing twice is not an error.
// rss.ErrNoRecord if the feed (or user) doesn't exist.
//
// A new subscription makes the feed's posts from the last rss.NewsWindow new
// to the reader: if they have a timeline mark, each article positioned within
// rss.NewsWindow of now gets their own position, a timeline_entries row, its
// timeline_at raised above what they've seen (see raisePositions). Older
// posts stay at their shared positions. An OPML import subscribes through
// this too.
//
// A copy of an article already in the reader's timeline doesn't move it:
// copies collapse into the earliest (see ListTimeline), so a new feed's copy
// at an earlier position, such as a blog's post from two days ago that the
// reader just saw at the top through an aggregator, would take the entry down
// to its own date. Such a copy gets the reader's own position just below the
// entry they have (see keepCopiesInPlace), so the entry stays where it was.
func (r *SubscriptionRepository) Subscribe(ctx context.Context, userID, feedID string) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	// The error after a successful Commit is expected and ignored.
	defer tx.Rollback()

	if err := subscribe(ctx, tx, userID, feedID); err != nil {
		return err
	}
	return tx.Commit()
}

// subscribe is Subscribe in the caller's transaction.
func subscribe(ctx context.Context, tx *sql.Tx, userID, feedID string) error {
	stmt := `INSERT INTO subscriptions (user_id, feed_id) VALUES ($1, $2)
		ON CONFLICT DO NOTHING`

	res, err := tx.ExecContext(ctx, stmt, userID, feedID)
	if err != nil {
		if isForeignKeyViolation(err) {
			return rss.ErrNoRecord
		}
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return nil // already subscribed: their positions are set
	}

	// The feed becomes wanted when this is its first follower and it isn't
	// in Discover's catalog: queue its enrichment backlog. Two first
	// followers at once may both queue, which queueEnrichBacklog allows.
	var becameWanted bool
	err = tx.QueryRowContext(ctx, `SELECT
			NOT EXISTS (SELECT 1 FROM subscriptions WHERE feed_id = $1 AND user_id <> $2)
			AND NOT EXISTS (SELECT 1 FROM discover_feeds WHERE feed_id = $1)`, feedID, userID).Scan(&becameWanted)
	if err != nil {
		return err
	}
	if becameWanted {
		if err := queueEnrichBacklog(ctx, tx, feedID); err != nil {
			return err
		}
	}

	kept, err := keepCopiesInPlace(ctx, tx, userID, feedID)
	if err != nil {
		return err
	}

	var seenUpTo, now time.Time
	err = tx.QueryRowContext(ctx, `SELECT seen_up_to, now() FROM timeline_marks WHERE user_id = $1`, userID).Scan(&seenUpTo, &now)
	if errors.Is(err, sql.ErrNoRows) {
		return nil // no mark: shared positions
	}
	if err != nil {
		return err
	}

	recentStmt := `SELECT id, timeline_at
		FROM articles
		WHERE feed_id = $1 AND timeline_at > now() - make_interval(secs => $2)
		ORDER BY timeline_at DESC, id DESC`

	rows, err := tx.QueryContext(ctx, recentStmt, feedID, int(rss.NewsWindow.Seconds()))
	if err != nil {
		return err
	}
	defer rows.Close()

	var ids []string
	var positions []time.Time
	for rows.Next() {
		var id string
		var at time.Time
		if err := rows.Scan(&id, &at); err != nil {
			return err
		}
		if kept[id] {
			continue // where its copy was
		}
		ids = append(ids, id)
		positions = append(positions, at)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()

	var entries timelineEntries
	entries.add(userID, ids, raisePositions(positions, seenUpTo, now))
	return entries.insert(ctx, tx, feedID)
}

// keepCopiesInPlace gives userID their own position for each of feedID's
// articles that is a copy of an article already in their timeline, earlier by
// position than the entry they have (the earliest of the copies in their
// other feeds, at their own positions where they have them): 1 µs below that
// entry, which is never below the copy's timeline_at. So when they follow
// feedID, the copy takes the entry's place instead of taking it down to the
// copy's date. It returns the articles given a position. A copy that already
// has the reader's position (from an earlier subscription) keeps it.
//
// Only entries at or above the reader's oldest own position are kept in
// place: that's the part of the timeline their positions cover (what's new
// since about their previous visit, see MarkSeen), and a row below it would
// be trimmed at their next visit anyway. A reader without own positions (no
// mark) gets none.
func keepCopiesInPlace(ctx context.Context, tx *sql.Tx, userID, feedID string) (map[string]bool, error) {
	stmt := `INSERT INTO timeline_entries (user_id, article_id, feed_id, timeline_at)
		SELECT $1, a.id, a.feed_id, c.timeline_at - interval '1 microsecond'
		FROM articles a
		CROSS JOIN LATERAL (
			SELECT min(COALESCE(eb.timeline_at, b.timeline_at)) AS timeline_at
			FROM articles b
			JOIN subscriptions sub ON sub.user_id = $1 AND sub.feed_id = b.feed_id
			LEFT JOIN timeline_entries eb ON eb.user_id = $1 AND eb.article_id = b.id
			WHERE b.canonical_url = a.canonical_url AND b.canonical_url <> '' AND b.feed_id <> a.feed_id
		) c
		WHERE a.feed_id = $2 AND a.has_copies AND a.canonical_url <> ''
			AND a.timeline_at < c.timeline_at
			AND c.timeline_at >= (SELECT min(timeline_at) FROM timeline_entries WHERE user_id = $1)
		ON CONFLICT DO NOTHING
		RETURNING article_id`

	rows, err := tx.QueryContext(ctx, stmt, userID, feedID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	kept := map[string]bool{}
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		kept[id] = true
	}
	return kept, rows.Err()
}

// Unsubscribe removes userID's subscription to feedID. Not an error if there
// is none.
//
// The reader's own positions for the feed's articles (timeline_entries rows)
// stay: timelines only show rows of feeds the reader follows, so they're
// unseen until the reader subscribes again, when they keep the articles where
// they were rather than raising the feed's recent posts above what the
// reader has seen a second time. Visits trim them like any other row.
func (r *SubscriptionRepository) Unsubscribe(ctx context.Context, userID, feedID string) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if err := unsubscribe(ctx, tx, userID, feedID); err != nil {
		return err
	}
	return tx.Commit()
}

// unsubscribe is Unsubscribe in the caller's transaction.
func unsubscribe(ctx context.Context, tx *sql.Tx, userID, feedID string) error {
	stmt := `DELETE FROM subscriptions WHERE user_id = $1 AND feed_id = $2`
	if _, err := tx.ExecContext(ctx, stmt, userID, feedID); err != nil {
		return err
	}
	// Its last follower leaving makes a feed outside the catalog unwanted:
	// drop its pending enrichment jobs.
	return dropUnwantedEnrichJobs(ctx, tx, []string{feedID})
}

// FollowInstead follows the web feed userID's newsletter feed newsletterID
// is the same as (its same_as_feed_id), and unfollows the newsletter, which
// mutes it, in one transaction, returning the web feed. The newsletter's
// one-click unsubscribe, if any, is the caller's to send, outside this
// transaction. rss.ErrNoRecord when newsletterID isn't one of userID's
// newsletter feeds or matched no web feed.
func (r *SubscriptionRepository) FollowInstead(ctx context.Context, userID, newsletterID string) (rss.Feed, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return rss.Feed{}, err
	}
	// The error after a successful Commit is expected and ignored.
	defer tx.Rollback()

	// The newsletter's row is locked, so a match cleared meanwhile (its web
	// feed deleted) is seen.
	var webID string
	err = tx.QueryRowContext(ctx, `SELECT same_as_feed_id FROM feeds
		WHERE id = $1 AND owner_id = $2 AND kind = 'newsletter' AND same_as_feed_id IS NOT NULL
		FOR UPDATE`, newsletterID, userID).Scan(&webID)
	if errors.Is(err, sql.ErrNoRows) {
		return rss.Feed{}, rss.ErrNoRecord
	}
	if err != nil {
		return rss.Feed{}, err
	}
	web, err := scanFeed(tx.QueryRowContext(ctx, `SELECT `+feedColumns+` FROM feeds WHERE id = $1 AND owner_id IS NULL`, webID))
	if errors.Is(err, sql.ErrNoRows) {
		return rss.Feed{}, rss.ErrNoRecord
	}
	if err != nil {
		return rss.Feed{}, err
	}
	if err := subscribe(ctx, tx, userID, webID); err != nil {
		return rss.Feed{}, err
	}
	if err := unsubscribe(ctx, tx, userID, newsletterID); err != nil {
		return rss.Feed{}, err
	}
	if err := tx.Commit(); err != nil {
		return rss.Feed{}, err
	}
	return web, nil
}

// KeepEmails records that userID chose to keep their newsletter feed
// feedID's emails rather than follow the web feed it's the same as, so it
// offers that no more. Choosing again keeps the first time.
// rss.ErrNoRecord when feedID isn't one of userID's newsletter feeds.
func (r *SubscriptionRepository) KeepEmails(ctx context.Context, userID, feedID string) error {
	res, err := r.DB.ExecContext(ctx, `UPDATE feeds SET feed_offer_dismissed_at = COALESCE(feed_offer_dismissed_at, now())
		WHERE id = $1 AND owner_id = $2 AND kind = 'newsletter'`, feedID, userID)
	if err != nil {
		return err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return rss.ErrNoRecord
	}
	return nil
}

// Count returns how many feeds userID follows.
func (r *SubscriptionRepository) Count(ctx context.Context, userID string) (int, error) {
	var n int
	err := r.DB.QueryRowContext(ctx, `SELECT count(*) FROM subscriptions WHERE user_id = $1`, userID).Scan(&n)
	return n, err
}

// Following returns what Home says about what userID follows: the number
// of distinct sites, and the feeds no fetch was ever attempted for (a feed
// saved by a lookup or import was fetched with its articles), up to limit
// of their names (the user's, else the feed's, site's or host) in
// ListByUser's order, and how many there are. One statement over the
// user's subscriptions (their primary key) and their feeds and sites.
func (r *SubscriptionRepository) Following(ctx context.Context, userID string, limit int) (rss.Following, error) {
	stmt := `SELECT count(DISTINCT f.site_id),
			count(*) FILTER (WHERE f.last_attempt_at IS NULL),
			(array_agg(COALESCE(NULLIF(sub.title, ''), NULLIF(f.title, ''), NULLIF(s.title, ''), s.host)
				ORDER BY ` + subscriptionSourceOrder + `, s.host,
					lower(COALESCE(NULLIF(sub.title, ''), f.title)), f.url)
				FILTER (WHERE f.last_attempt_at IS NULL))[1:$2]
		FROM subscriptions sub
		JOIN feeds f ON f.id = sub.feed_id
		JOIN sites s ON s.id = f.site_id
		WHERE sub.user_id = $1`

	var fo rss.Following
	var names []string
	if err := r.DB.QueryRowContext(ctx, stmt, userID, limit).Scan(&fo.Sites, &fo.UnfetchedTotal, pq.Array(&names)); err != nil {
		return rss.Following{}, err
	}
	fo.Unfetched = names
	return fo, nil
}

// SubscribedFeedIDs reports which of feedIDs userID is subscribed to.
// An empty feedIDs returns an empty map without querying.
func (r *SubscriptionRepository) SubscribedFeedIDs(ctx context.Context, userID string, feedIDs []string) (map[string]bool, error) {
	subscribed := map[string]bool{}
	if len(feedIDs) == 0 {
		return subscribed, nil
	}

	stmt := `SELECT feed_id FROM subscriptions WHERE user_id = $1 AND feed_id = ANY($2)`

	rows, err := r.DB.QueryContext(ctx, stmt, userID, pq.Array(feedIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		subscribed[id] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return subscribed, nil
}

// subscriptionColumns are the columns scanSubscription reads, after the feed's.
const subscriptionColumns = `sub.title, s.id, s.host, s.url, s.title, s.description, s.created_at, s.updated_at`

// Get returns userID's subscription to feedID, with its feed and site.
// LatestArticleAt is left zero. rss.ErrNoRecord if userID doesn't
// subscribe to feedID.
func (r *SubscriptionRepository) Get(ctx context.Context, userID, feedID string) (rss.Subscription, error) {
	stmt := `SELECT ` + qualifiedFeedColumns + `, ` + subscriptionColumns + `, NULL::timestamptz
		FROM subscriptions sub
		JOIN feeds f ON f.id = sub.feed_id
		JOIN sites s ON s.id = f.site_id
		WHERE sub.user_id = $1 AND sub.feed_id = $2`

	sub, err := scanSubscription(r.DB.QueryRowContext(ctx, stmt, userID, feedID))
	if errors.Is(err, sql.ErrNoRows) {
		return rss.Subscription{}, rss.ErrNoRecord
	}
	if err != nil {
		return rss.Subscription{}, err
	}

	tags, err := r.tagsByFeed(ctx, userID, sql.NullString{String: feedID, Valid: true})
	if err != nil {
		return rss.Subscription{}, err
	}
	sub.Tags = tags[feedID]
	return sub, nil
}

// Rename sets userID's name for feedID; "" uses the feed's own title.
// rss.ErrNoRecord if userID doesn't subscribe to feedID.
func (r *SubscriptionRepository) Rename(ctx context.Context, userID, feedID, title string) error {
	stmt := `UPDATE subscriptions SET title = $3 WHERE user_id = $1 AND feed_id = $2`
	return execOne(ctx, r.DB, stmt, userID, feedID, title)
}

// ListByUser returns userID's subscriptions ordered by site (title, else
// host), an owned feed by its own name (subscriptionSourceOrder), then feed
// name (the user's, else the feed's title) and URL.
func (r *SubscriptionRepository) ListByUser(ctx context.Context, userID string) ([]rss.Subscription, error) {
	stmt := `SELECT ` + qualifiedFeedColumns + `, ` + subscriptionColumns + `, latest.at
		` + subscriptionsFrom + `
		WHERE sub.user_id = $1
		ORDER BY ` + subscriptionSourceOrder + `, s.host,
			lower(COALESCE(NULLIF(sub.title, ''), f.title)), f.url`

	return r.list(ctx, userID, stmt, userID)
}

// subscriptionSourceOrder orders subscriptions by their source as the reader
// knows it: a web feed by its site's name, and an owned feed by its own,
// since its internal site isn't one they know.
const subscriptionSourceOrder = `lower(CASE WHEN f.owner_id IS NULL THEN COALESCE(NULLIF(s.title, ''), s.host)
			ELSE COALESCE(NULLIF(sub.title, ''), f.title) END)`

// subscriptionsFrom is the FROM clause of ListByUser and Search: the
// subscriptions with their feeds, sites and latest article's time.
const subscriptionsFrom = `FROM subscriptions sub
		JOIN feeds f ON f.id = sub.feed_id
		JOIN sites s ON s.id = f.site_id
		LEFT JOIN LATERAL (
			SELECT COALESCE(a.published_at, a.created_at) AS at
			FROM articles a
			WHERE a.feed_id = f.id
			ORDER BY COALESCE(a.published_at, a.created_at) DESC
			LIMIT 1
		) latest ON true`

// Search returns up to limit of userID's subscriptions whose name (the
// user's, else the feed's title), feed title, site title or site host
// contains q, ignoring case, the best matches of the name first
// (matchOrder), then by name, with their tags and latest article's time
// like ListByUser's. An empty q returns none.
func (r *SubscriptionRepository) Search(ctx context.Context, userID, q string, limit int) ([]rss.Subscription, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, nil
	}
	// A scan of the reader's subscriptions, filtered with ILIKE: they're a
	// few hundred at most.
	stmt := `SELECT ` + qualifiedFeedColumns + `, ` + subscriptionColumns + `, latest.at
		` + subscriptionsFrom + `
		WHERE sub.user_id = $1
		  AND (sub.title ILIKE $2 ESCAPE '\' OR f.title ILIKE $2 ESCAPE '\'
		       OR s.title ILIKE $2 ESCAPE '\' OR s.host ILIKE $2 ESCAPE '\')
		ORDER BY ` + matchOrder(`COALESCE(NULLIF(sub.title, ''), f.title)`, 4) + `,
			lower(COALESCE(NULLIF(sub.title, ''), f.title)), f.url
		LIMIT $3`

	return r.list(ctx, userID, stmt, userID, likePattern(q), limit, q, prefixPattern(q), wordPattern(q))
}

// list runs stmt, which selects userID's subscriptions as scanSubscription
// reads them, with args, and adds their tags.
func (r *SubscriptionRepository) list(ctx context.Context, userID, stmt string, args ...any) ([]rss.Subscription, error) {
	rows, err := r.DB.QueryContext(ctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var subs []rss.Subscription
	for rows.Next() {
		sub, err := scanSubscription(rows)
		if err != nil {
			return nil, err
		}
		subs = append(subs, sub)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(subs) == 0 {
		return nil, nil
	}

	tags, err := r.tagsByFeed(ctx, userID, sql.NullString{})
	if err != nil {
		return nil, err
	}
	for i := range subs {
		subs[i].Tags = tags[subs[i].Feed.ID]
	}

	return subs, nil
}

// tagsByFeed returns the tags of userID's subscriptions, by feed, each
// feed's ordered by name ignoring case. A NULL feedID means every
// subscription; otherwise only that feed's.
func (r *SubscriptionRepository) tagsByFeed(ctx context.Context, userID string, feedID sql.NullString) (map[string][]rss.Tag, error) {
	// name is citext, so ordering by it ignores case.
	stmt := `SELECT st.feed_id, t.id, t.name
		FROM subscription_tags st
		JOIN tags t ON t.id = st.tag_id
		WHERE st.user_id = $1 AND ($2::uuid IS NULL OR st.feed_id = $2::uuid)
		ORDER BY t.name`

	rows, err := r.DB.QueryContext(ctx, stmt, userID, feedID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	tags := map[string][]rss.Tag{}
	for rows.Next() {
		var feedID string
		var tag rss.Tag
		if err := rows.Scan(&feedID, &tag.ID, &tag.Name); err != nil {
			return nil, err
		}
		tags[feedID] = append(tags[feedID], tag)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return tags, nil
}

// scanSubscription scans a row selected with qualifiedFeedColumns,
// subscriptionColumns and the latest article's time.
func scanSubscription(row interface{ Scan(...any) error }) (rss.Subscription, error) {
	var sub rss.Subscription
	var latest sql.NullTime
	// scanFeed only takes a Scan func, so wrap the extra columns around it.
	feed, err := scanFeed(scanFunc(func(dest ...any) error {
		dest = append(dest, &sub.Title, &sub.Site.ID, &sub.Site.Host, &sub.Site.URL, &sub.Site.Title,
			&sub.Site.Description, &sub.Site.CreatedAt, &sub.Site.UpdatedAt, &latest)
		return row.Scan(dest...)
	}))
	if err != nil {
		return rss.Subscription{}, err
	}
	sub.Feed = feed
	sub.LatestArticleAt = latest.Time
	return sub, nil
}

// scanFunc adapts a function to the Scan interface scanFeed takes.
type scanFunc func(dest ...any) error

func (f scanFunc) Scan(dest ...any) error { return f(dest...) }
