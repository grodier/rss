package psql

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/textcut"
	"github.com/lib/pq"
)

// feedColumnNames are the columns scanFeed reads, in order.
var feedColumnNames = []string{
	"id", "site_id", "url", "site_url", "title", "description", "last_fetched_at",
	"last_attempt_at", "last_error", "fetch_problem", "consecutive_failures", "next_fetch_at", "etag", "last_modified", "gone_at",
	"refresh_requested_at", "posts_per_week", "kind", "owner_id",
	"sender", "sender_address", "reply_to", "unsubscribe_url", "unsubscribe_one_click", "forwarded", "last_email_note",
	"same_as_feed_id", "feed_offer_dismissed_at", "created_at",
}

var (
	// feedColumns is feedColumnNames as a select list.
	feedColumns = strings.Join(feedColumnNames, ", ")
	// qualifiedFeedColumns prefixes each column with the feeds alias f, for
	// queries that join tables with clashing column names.
	qualifiedFeedColumns = "f." + strings.Join(feedColumnNames, ", f.")
)

// subscriptionTitle is the reader's name for the feed, else its title;
// for queries that join subscriptions as sub.
const subscriptionTitle = `COALESCE(NULLIF(sub.title, ''), f.title)`

// qualifiedFeedColumnsTitled is qualifiedFeedColumns with f.title replaced
// by title, an SQL expression: for queries that show a reader's name for
// the feed in its place.
func qualifiedFeedColumnsTitled(title string) string {
	cols := make([]string, len(feedColumnNames))
	for i, name := range feedColumnNames {
		if name == "title" {
			cols[i] = title
		} else {
			cols[i] = "f." + name
		}
	}
	return strings.Join(cols, ", ")
}

// postsPerWeek is feed $1's articles published in the last 30 days, per
// week, over the time its articles cover: from its oldest article to now,
// at least 7 and at most 30 days, so a feed we've just found isn't counted
// as quiet. A feed with no articles gets 0 (LEAST ignores the NULL oldest
// date). Both parts are served by articles_feed_sort_idx.
const postsPerWeek = `(SELECT count(*) * 7.0 / GREATEST(7, LEAST(30,
		EXTRACT(EPOCH FROM now() - (SELECT min(COALESCE(published_at, created_at)) FROM articles WHERE feed_id = $1)) / 86400))
	FROM articles
	WHERE feed_id = $1 AND COALESCE(published_at, created_at) > now() - interval '30 days')`

// scanFeed scans a row selected with feedColumns.
func scanFeed(row interface{ Scan(...any) error }) (rss.Feed, error) {
	var feed rss.Feed
	var lastFetched, lastAttempt, goneAt, refreshRequested sql.NullTime
	var ownerID, sameAs sql.NullString
	var offerDismissed sql.NullTime
	err := row.Scan(&feed.ID, &feed.SiteID, &feed.Url, &feed.SiteUrl, &feed.Title, &feed.Description, &lastFetched,
		&lastAttempt, &feed.LastError, &feed.FetchProblem, &feed.ConsecutiveFailures, &feed.NextFetch,
		&feed.ETag, &feed.LastModified, &goneAt, &refreshRequested, &feed.PostsPerWeek, &feed.Kind, &ownerID,
		&feed.Sender, &feed.SenderAddress, &feed.ReplyTo, &feed.UnsubscribeURL, &feed.UnsubscribeOneClick, &feed.Forwarded, &feed.LastEmailNote,
		&sameAs, &offerDismissed, &feed.CreatedAt)
	if err != nil {
		return rss.Feed{}, err
	}
	feed.OwnerID = ownerID.String
	feed.SameAsFeedID = sameAs.String
	feed.FeedOfferDismissedAt = offerDismissed.Time
	feed.LastFetched = lastFetched.Time
	feed.LastAttempt = lastAttempt.Time
	feed.GoneAt = goneAt.Time
	feed.RefreshRequestedAt = refreshRequested.Time
	return feed, nil
}

type FeedRepository struct {
	DB *sql.DB
}

func NewFeedRepository(db *sql.DB) *FeedRepository {
	return &FeedRepository{DB: db}
}

// upsertFeed inserts a feed or updates its metadata by URL and returns its ID.
// Its categories are replaced, also with none.
// An existing site_id is kept (a feed belongs to the first site it was
// discovered from), unless it is a shared host's own site and f's site has
// a path on that host ("medium.com" -> "medium.com/@alice"): the feed then
// moves to f's site. next_fetch_at is set to f.NextFetch, or now() for a new
// feed when f.NextFetch is zero. It clears gone_at: the caller just parsed a
// feed at that URL, so it's back.
func upsertFeed(ctx context.Context, q querier, f rss.Feed) (string, error) {
	// The caller just fetched the feed, so a conflict takes its next_fetch_at
	// and clears gone_at. A feed keeps the first site it was discovered from,
	// except that it moves from a shared host's own site to a site with a
	// path on that host (medium.com -> medium.com/@alice), never between two
	// sites with a path or two hosts.
	stmt := `INSERT INTO feeds (url, site_url, title, description, site_id, next_fetch_at, categories)
		VALUES ($1, $2, $3, $4, $5, COALESCE($6, now()), $7)
		ON CONFLICT (url) DO UPDATE SET
			site_id = CASE WHEN (SELECT host FROM sites WHERE id = feeds.site_id)
					= split_part((SELECT host FROM sites WHERE id = EXCLUDED.site_id), '/', 1)
				AND (SELECT host FROM sites WHERE id = EXCLUDED.site_id) LIKE '%/%'
				THEN EXCLUDED.site_id ELSE feeds.site_id END,
			site_url = EXCLUDED.site_url,
			title = COALESCE(NULLIF(EXCLUDED.title, ''), feeds.title),
			description = COALESCE(NULLIF(EXCLUDED.description, ''), feeds.description),
			categories = EXCLUDED.categories,
			next_fetch_at = EXCLUDED.next_fetch_at,
			gone_at = NULL
		RETURNING id`

	nextFetch := sql.NullTime{Time: f.NextFetch, Valid: !f.NextFetch.IsZero()}
	var id string
	if err := q.QueryRowContext(ctx, stmt, f.Url, f.SiteUrl, f.Title, f.Description, f.SiteID, nextFetch, categories(f.Categories)).Scan(&id); err != nil {
		return "", err
	}

	return id, nil
}

// SaveFetch records a successful fetch of feed f.ID in one transaction:
// updates the feed's title, description and site URL (keeping the current
// value when the new one is empty), replaces its categories (also with
// none, since the feed dropped them), overwrites etag and last_modified with
// f.ETag and f.LastModified, saves articles and records the successful
// attempt (see saveArticles), then sets next_fetch_at to catchUp if the
// result is Behind, else to f.NextFetch, either no sooner than
// rss.UnfollowedRefreshInterval from now if the feed has no subscribers (see
// scheduledNext). It returns rss.ErrNoRecord if the
// feed doesn't exist, and an error if f.NextFetch or catchUp is zero.
func (r *FeedRepository) SaveFetch(ctx context.Context, f rss.Feed, articles []rss.Article, catchUp time.Time) (rss.FetchResult, error) {
	// A zero time would make the feed due immediately, silently.
	if f.NextFetch.IsZero() || catchUp.IsZero() {
		return rss.FetchResult{}, errors.New("psql: SaveFetch: NextFetch or catchUp not set")
	}

	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return rss.FetchResult{}, err
	}
	// The error after a successful Commit is expected and ignored.
	defer tx.Rollback()

	stmt := `UPDATE feeds SET
			title = COALESCE(NULLIF($2, ''), title),
			description = COALESCE(NULLIF($3, ''), description),
			site_url = COALESCE(NULLIF($4, ''), site_url),
			etag = $5,
			last_modified = $6,
			categories = $7,
			refresh_requested_at = NULL
		WHERE id = $1`

	if err := execOne(ctx, tx, stmt, f.ID, f.Title, f.Description, f.SiteUrl, f.ETag, f.LastModified, categories(f.Categories)); err != nil {
		return rss.FetchResult{}, err
	}

	res, err := saveArticles(ctx, tx, f.ID, articles)
	if err != nil {
		return rss.FetchResult{}, err
	}

	next := f.NextFetch
	if res.Behind {
		next = catchUp
	}
	if _, err := tx.ExecContext(ctx, `UPDATE feeds SET next_fetch_at = `+scheduledNext("$2")+` WHERE id = $1`, f.ID, next); err != nil {
		return rss.FetchResult{}, err
	}

	if err := tx.Commit(); err != nil {
		return rss.FetchResult{}, err
	}

	return res, nil
}

// categories is a feed's categories as a query argument: an empty array, not
// NULL, when there are none.
func categories(c []string) any {
	if c == nil {
		c = []string{}
	}
	return pq.Array(c)
}

// RecordFailure records a failed fetch of feed id: sets last_attempt_at,
// last_error (msg truncated to maxErrorLen bytes) and fetch_problem,
// increments consecutive_failures and sets next_fetch_at to next (see
// scheduledNext). rss.ErrNoRecord if the feed doesn't exist.
func (r *FeedRepository) RecordFailure(ctx context.Context, id, msg string, problem rss.FetchProblem, next time.Time) error {
	stmt := `UPDATE feeds SET last_attempt_at = now(), last_error = $2, fetch_problem = $3,
			consecutive_failures = consecutive_failures + 1, next_fetch_at = ` + scheduledNext("$4") + `,
			refresh_requested_at = NULL
		WHERE id = $1`

	return execOne(ctx, r.DB, stmt, id, textcut.Bytes(msg, maxErrorLen), problem, next)
}

// RecordNotModified records a 304 for feed id: a successful attempt with no
// changes (last_fetched_at, last_attempt_at, clears last_error,
// fetch_problem and consecutive_failures) and next_fetch_at = next (see scheduledNext). It recomputes posts_per_week
// so the 30-day window keeps sliding for feeds that stopped changing.
// rss.ErrNoRecord if missing.
func (r *FeedRepository) RecordNotModified(ctx context.Context, id string, next time.Time) error {
	stmt := `UPDATE feeds SET last_fetched_at = now(), last_attempt_at = now(),
			last_error = '', fetch_problem = '', consecutive_failures = 0, next_fetch_at = ` + scheduledNext("$2") + `,
			refresh_requested_at = NULL, posts_per_week = ` + postsPerWeek + `
		WHERE id = $1`

	return execOne(ctx, r.DB, stmt, id, next)
}

// MarkGone records that feed id answered 410 Gone: sets gone_at and
// last_attempt_at to now() and last_error to "status 410", and clears
// fetch_problem. Gone feeds are
// never claimed by ClaimDue. rss.ErrNoRecord if the feed doesn't exist.
func (r *FeedRepository) MarkGone(ctx context.Context, id string) error {
	stmt := `UPDATE feeds SET gone_at = now(), last_attempt_at = now(), last_error = 'status 410',
			fetch_problem = '', refresh_requested_at = NULL
		WHERE id = $1`

	return execOne(ctx, r.DB, stmt, id)
}

// scheduledNext returns the SQL for the next_fetch_at to store, in an UPDATE
// of feeds, for a feed whose fetch outcome scheduled param: param if the feed
// has a subscriber, else no sooner than rss.UnfollowedRefreshInterval from
// now. Feeds nobody follows are only fetched for Discover's catalog or a
// refresh request, and about once a day is fresh enough for both.
func scheduledNext(param string) string {
	return `CASE WHEN EXISTS (SELECT 1 FROM subscriptions s WHERE s.feed_id = feeds.id) THEN ` + param +
		` ELSE GREATEST(` + param + `, now() + interval '` + strconv.Itoa(int(rss.UnfollowedRefreshInterval.Seconds())) + ` seconds') END`
}

// feedDue is true for a feed ClaimDue may claim: due, not gone, not
// owned (they're never fetched), and subscribed, requested or in
// Discover's catalog (discover_feeds). The admin's Overview counts the
// refresh queue with it (AdminOverviewRepository.Queues).
const feedDue = `next_fetch_at <= now() AND gone_at IS NULL AND owner_id IS NULL
	AND (refresh_requested_at IS NOT NULL
	     OR EXISTS (SELECT 1 FROM subscriptions s WHERE s.feed_id = feeds.id)
	     OR EXISTS (SELECT 1 FROM discover_feeds d WHERE d.feed_id = feeds.id))`

// ClaimDue claims a due feed (next_fetch_at <= now()) that has a subscriber,
// a pending refresh request (see RequestRefresh) or a place in Discover's
// catalog, by moving its
// next_fetch_at to now() + lease, and returns it. Requested feeds come first,
// since someone is waiting on the page; then the feed that has been due
// longest. If the claimer never records an outcome, the feed is due again when
// the lease runs out (a request is only cleared when an outcome is recorded).
// Gone feeds (see MarkGone) are skipped. rss.ErrNoRecord when no feed is due.
func (r *FeedRepository) ClaimDue(ctx context.Context, lease time.Duration) (rss.Feed, error) {
	stmt := `UPDATE feeds SET next_fetch_at = now() + make_interval(secs => $1)
		WHERE id = (
			SELECT id FROM feeds
			WHERE ` + feedDue + `
			ORDER BY refresh_requested_at IS NULL, next_fetch_at
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		RETURNING ` + feedColumns

	feed, err := scanFeed(r.DB.QueryRowContext(ctx, stmt, lease.Seconds()))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return rss.Feed{}, rss.ErrNoRecord
		}
		return rss.Feed{}, err
	}
	return feed, nil
}

// RequestRefresh asks background refresh to fetch feed id soon, if it's due
// (next_fetch_at <= now()), not gone, not owned (never fetched) and
// not already requested. Otherwise, or if the feed doesn't exist, it does
// nothing and returns nil.
func (r *FeedRepository) RequestRefresh(ctx context.Context, id string) error {
	stmt := `UPDATE feeds SET refresh_requested_at = now()
		WHERE id = $1 AND refresh_requested_at IS NULL
		  AND gone_at IS NULL AND owner_id IS NULL AND next_fetch_at <= now()`

	_, err := r.DB.ExecContext(ctx, stmt, id)
	return err
}

// SiteFeedFacts returns what a site's page shows about each of siteID's
// feeds beyond the feed itself, by feed ID: its section in Discover's
// catalog, if it's there, and when it last posted. Owned feeds are
// left out, as ListBySite does.
//
// One statement for the site's feeds (feeds_site_id_idx), each with a probe
// of articles_feed_sort_idx for its newest article.
func (r *FeedRepository) SiteFeedFacts(ctx context.Context, siteID string) (map[string]rss.FeedFacts, error) {
	stmt := `SELECT f.id, sec.id, sec.slug, sec.name, newest.at
		FROM feeds f
		LEFT JOIN discover_feeds d ON d.feed_id = f.id
		LEFT JOIN discover_sections sec ON sec.id = d.section_id
		LEFT JOIN LATERAL (` + newestArticle + `) newest ON true
		WHERE f.site_id = $1 AND f.owner_id IS NULL`

	rows, err := r.DB.QueryContext(ctx, stmt, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	facts := map[string]rss.FeedFacts{}
	for rows.Next() {
		var (
			feedID               string
			secID, slug, secName sql.NullString
			latest               sql.NullTime
		)
		if err := rows.Scan(&feedID, &secID, &slug, &secName, &latest); err != nil {
			return nil, err
		}
		ff := rss.FeedFacts{LatestAt: nullTime(latest)}
		if secID.Valid {
			ff.Section = rss.Section{ID: secID.String, Slug: slug.String, Name: secName.String}
		}
		facts[feedID] = ff
	}
	return facts, rows.Err()
}

// ListBySite returns a site's feeds ordered by title, then URL, never an
// owned feed (an owner_id), which no other reader may see.
func (r *FeedRepository) ListBySite(ctx context.Context, siteID string) ([]rss.Feed, error) {
	stmt := `SELECT ` + feedColumns + `
		FROM feeds
		WHERE site_id = $1 AND owner_id IS NULL
		ORDER BY title, url`

	rows, err := r.DB.QueryContext(ctx, stmt, siteID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var feeds []rss.Feed
	for rows.Next() {
		feed, err := scanFeed(rows)
		if err != nil {
			return nil, err
		}
		feeds = append(feeds, feed)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	return feeds, nil
}

func (r *FeedRepository) GetByID(ctx context.Context, id string) (rss.Feed, error) {
	stmt := `SELECT ` + feedColumns + `
		FROM feeds
		WHERE id = $1`

	feed, err := scanFeed(r.DB.QueryRowContext(ctx, stmt, id))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return rss.Feed{}, rss.ErrNoRecord
		} else {
			return rss.Feed{}, err
		}
	}

	return feed, nil
}

// feedVisible is true for the feed aliased f when reader $2 may see it: it
// isn't owned, or it's theirs.
const feedVisible = `(f.owner_id IS NULL OR f.owner_id = $2)`

// GetVisible returns feed id as reader userID sees it: rss.ErrNoRecord if
// there's no such feed or it's another reader's owned feed. Every
// reader route that takes a feed ID uses it, never GetByID.
func (r *FeedRepository) GetVisible(ctx context.Context, userID, id string) (rss.Feed, error) {
	stmt := `SELECT ` + qualifiedFeedColumns + `
		FROM feeds f
		WHERE f.id = $1 AND ` + feedVisible

	feed, err := scanFeed(r.DB.QueryRowContext(ctx, stmt, id, userID))
	if errors.Is(err, sql.ErrNoRows) {
		return rss.Feed{}, rss.ErrNoRecord
	}
	return feed, err
}

// GetByURL returns the feed whose url is exactly url (a CanonicalFeedURL),
// or rss.ErrNoRecord.
func (r *FeedRepository) GetByURL(ctx context.Context, url string) (rss.Feed, error) {
	stmt := `SELECT ` + feedColumns + `
		FROM feeds
		WHERE url = $1`

	feed, err := scanFeed(r.DB.QueryRowContext(ctx, stmt, url))
	if errors.Is(err, sql.ErrNoRows) {
		return rss.Feed{}, rss.ErrNoRecord
	}
	return feed, err
}
