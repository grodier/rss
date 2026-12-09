package psql

import (
	"context"
	"database/sql"
	"errors"

	"github.com/grodier/rss/internal/rss"
)

// SaveNewsletter carries out d, what newsletter.Decide decided about an
// email for userID, in one transaction. A decision that is already an
// Outcome stores nothing and is returned as it is. Otherwise it first
// deletes the reader's expired held mail (deleteExpiredHeld) and presses of
// Sign up (deleteExpiredSignups), then the first that applies:
//
//  1. The reader blocked d.Sender, and it isn't a hand-forward: nothing, as
//     rss.OutcomeBlocked.
//  2. d.HoldNow: held as d.Hold says, as rss.OutcomeFailedAuth when it's
//     unverified, else rss.OutcomeHeld.
//  3. The reader has a feed for d.Sender: an article of it, as
//     rss.OutcomeNewsletter, or nothing, as rss.OutcomeMuted, when they've
//     unfollowed it. A manual forward ends here or below, never held.
//  4. A confirmation when none of the reader's newsletter feeds has a
//     sender address with its rss.ConfirmKey: held as a confirmation, as
//     rss.OutcomeHeld. A platform's confirmation and its newsletter usually
//     have different senders, so it's by organizational domain, except on
//     shared sending domains, where it's by address.
//  5. d.StartsFeed: a new feed the reader follows, with this email as its
//     first article, as rss.OutcomeNewsletter.
//  6. Otherwise held as other mail, as rss.OutcomeHeld.
//
// An article from a sender (not a manual forward) marks the reader's held
// confirmations with its rss.ConfirmKey done: the newsletter they
// confirmed has arrived. When d.UpdatesFeed, the feed's fields take
// d.Fields and its note d.Note with how it was sorted. The article is placed
// as news at its PublishedAt, the time received (placeAsNews), never as
// backlog. A view-online link an earlier issue of the feed already has is
// dropped from it, so issues never collapse into each other as copies.
// Then the feed is checked for being a web feed's posts (matchSameAsFeed).
//
// It returns rss.ErrNoRecord when d needs storing and the reader no longer
// exists, and an error for a decision to store without a Sender, which
// would key the feed as web feeds are keyed.
func (r *InboundRepository) SaveNewsletter(ctx context.Context, userID string, d rss.NewsletterDecision) (rss.Outcome, error) {
	if d.Outcome != "" {
		return d.Outcome, nil
	}
	if d.Sender == "" {
		return "", errors.New("psql: a newsletter decision to store has no sender")
	}
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	// The error after a successful Commit is expected and ignored.
	defer tx.Rollback()

	// FOR KEY SHARE keeps the account from being deleted until this
	// commits, without holding up changes to it.
	var exists bool
	err = tx.QueryRowContext(ctx, `SELECT true FROM users WHERE id = $1 FOR KEY SHARE`, userID).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return "", rss.ErrNoRecord
	}
	if err != nil {
		return "", err
	}
	if err := deleteExpiredHeld(ctx, tx, userID); err != nil {
		return "", err
	}
	if err := deleteExpiredSignups(ctx, tx, userID); err != nil {
		return "", err
	}

	outcome, err := sortNewsletter(ctx, tx, userID, d)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return outcome, nil
}

// sortNewsletter is SaveNewsletter's rules, in its transaction.
func sortNewsletter(ctx context.Context, tx *sql.Tx, userID string, d rss.NewsletterDecision) (rss.Outcome, error) {
	// A hand-forward is the reader's own choice, so it gets through a block
	// of the sender it names. (Kinds are newsletter.Kind's, which this
	// package doesn't import.)
	if d.Kind != "manual_forward" {
		var blocked bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM newsletter_blocks WHERE user_id = $1 AND sender = $2)`,
			userID, d.Sender).Scan(&blocked); err != nil {
			return "", err
		}
		if blocked {
			return rss.OutcomeBlocked, nil
		}
	}
	if d.HoldNow {
		return holdEmail(ctx, tx, userID, d, d.Hold)
	}

	sorted := "existing feed"
	feedID, followed, err := ownedFeed(ctx, tx, userID, d.Sender)
	switch {
	case err == nil && !followed:
		return rss.OutcomeMuted, nil
	case err == nil:
	case !errors.Is(err, sql.ErrNoRows):
		return "", err
	default:
		hold := d.Hold
		if hold.Kind == rss.HeldConfirmation {
			follows, err := followsConfirmKey(ctx, tx, userID, hold.ConfirmKey)
			if err != nil {
				return "", err
			}
			if !follows {
				return holdEmail(ctx, tx, userID, d, hold)
			}
			hold.Kind, hold.ActionURL = rss.HeldOther, ""
			hold.Reason += "; a newsletter feed has its domain"
		}
		if !d.StartsFeed {
			return holdEmail(ctx, tx, userID, d, hold)
		}
		sorted = "new feed"
		if feedID, err = createOwnedFeed(ctx, tx, userID, d.Sender, d.FeedTitle); err != nil {
			return "", err
		}
	}

	if d.UpdatesFeed {
		if err := updateNewsletterFeed(ctx, tx, feedID, d.Fields, d.Note+" sorted="+sorted); err != nil {
			return "", err
		}
		if err := confirmationsDone(ctx, tx, userID, d.Hold.ConfirmKey); err != nil {
			return "", err
		}
	}
	article := d.Article
	if err := dropRepeatedLink(ctx, tx, feedID, &article); err != nil {
		return "", err
	}
	if _, err := savePlacedArticles(ctx, tx, feedID, []rss.Article{article}, placeAsNews); err != nil {
		return "", err
	}
	if err := matchSameAsFeed(ctx, tx, feedID); err != nil {
		return "", err
	}
	return rss.OutcomeNewsletter, nil
}

const (
	// sameAsLatest and sameAsNeeded: a newsletter is a web feed's posts
	// when sameAsNeeded of its latest sameAsLatest articles have copies in
	// that feed (matchSameAsFeed).
	sameAsLatest = 3
	sameAsNeeded = 2
	// sameAsGiveUp is how many of a newsletter's first articles are
	// checked: one that hasn't matched by then isn't checked again.
	sameAsGiveUp = 10
)

// matchSameAsFeed sets newsletter feed feedID's same_as_feed_id when its
// emails turn out to be one web feed's posts: sameAsNeeded of its latest
// sameAsLatest articles share a canonical URL with articles of that feed,
// and of no other. Feeds of the web only (owner_id IS NULL), so one reader's
// mail is never matched with another's. It does nothing once the feed has
// matched, or once it has more than sameAsGiveUp articles. Run after each
// article SaveNewsletter adds; the lookup is by articles_canonical_url_idx.
//
// Two feeds both matching (a site's main feed and one of its sections, say)
// match neither: the offer names one feed, and we don't guess which.
func matchSameAsFeed(ctx context.Context, q querier, feedID string) error {
	_, err := q.ExecContext(ctx, `WITH nl AS (
			SELECT id FROM feeds
			WHERE id = $1 AND same_as_feed_id IS NULL
				AND (SELECT count(*) FROM (SELECT 1 FROM articles WHERE feed_id = $1 LIMIT $4 + 1) n) <= $4
		), latest AS (
			SELECT a.canonical_url FROM articles a JOIN nl ON a.feed_id = nl.id
			ORDER BY COALESCE(a.published_at, a.created_at) DESC, a.id DESC
			LIMIT $2
		), matched AS (
			SELECT w.feed_id
			FROM latest l
			JOIN articles w ON w.canonical_url = l.canonical_url AND w.canonical_url <> ''
			JOIN feeds f ON f.id = w.feed_id AND f.owner_id IS NULL
			GROUP BY w.feed_id
			HAVING count(DISTINCT l.canonical_url) >= $3
		)
		UPDATE feeds SET same_as_feed_id = (SELECT feed_id FROM matched)
		WHERE id = (SELECT id FROM nl) AND (SELECT count(*) FROM matched) = 1`,
		feedID, sameAsLatest, sameAsNeeded, sameAsGiveUp)
	return err
}

// dropRepeatedLink drops a's view-online link when an earlier issue of
// feedID already has it: it isn't this issue's own page (a "latest issue"
// or app link), and kept it would make the issues copies of each other, so
// the later ones would collapse behind the first.
func dropRepeatedLink(ctx context.Context, q querier, feedID string, a *rss.Article) error {
	if a.CanonicalURL == "" {
		return nil
	}
	var repeated bool
	if err := q.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM articles
			WHERE feed_id = $1 AND canonical_url = $2 AND external_id <> $3)`,
		feedID, a.CanonicalURL, a.ExternalID).Scan(&repeated); err != nil {
		return err
	}
	if repeated {
		a.URL, a.CanonicalURL = "", ""
	}
	return nil
}

// ownedFeed returns userID's newsletter feed for sender, locked for this
// transaction, and whether they follow it; sql.ErrNoRows when there's none.
func ownedFeed(ctx context.Context, q querier, userID, sender string) (feedID string, followed bool, err error) {
	err = q.QueryRowContext(ctx, `SELECT f.id,
			EXISTS (SELECT 1 FROM subscriptions s WHERE s.user_id = f.owner_id AND s.feed_id = f.id)
		FROM feeds f
		WHERE f.owner_id = $1 AND f.sender = $2
		FOR UPDATE OF f`, userID, sender).Scan(&feedID, &followed)
	return feedID, followed, err
}

// createOwnedFeed makes userID's newsletter feed for sender, titled title,
// on the newsletters' internal site, and follows it. Two workers making the
// same feed at once make one: the second's insert waits for the first's
// transaction, then does nothing, and both use the one row.
func createOwnedFeed(ctx context.Context, q querier, userID, sender, title string) (string, error) {
	// The ID is made first, so the URL, newsletter:<id>, is set in the
	// insert.
	_, err := q.ExecContext(ctx, `WITH n AS (SELECT gen_random_uuid() AS id)
		INSERT INTO feeds (id, site_id, url, title, kind, owner_id, sender)
		SELECT n.id, s.id, 'newsletter:' || n.id, $1, 'newsletter', $2, $3 FROM n, sites s WHERE s.host = $4
		ON CONFLICT (owner_id, sender) WHERE owner_id IS NOT NULL DO NOTHING`,
		title, userID, sender, rss.NewsletterSiteHost)
	if err != nil {
		return "", err
	}
	feedID, _, err := ownedFeed(ctx, q, userID, sender)
	if err != nil {
		return "", err
	}
	// A brand-new newsletter feed has no articles to place for the reader
	// and is never enriched, so Subscribe's bookkeeping isn't needed.
	if _, err := q.ExecContext(ctx, `INSERT INTO subscriptions (user_id, feed_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, feedID); err != nil {
		return "", err
	}
	return feedID, nil
}

// updateNewsletterFeed sets a newsletter feed's fields and its note.
func updateNewsletterFeed(ctx context.Context, q querier, feedID string, f rss.NewsletterFields, note string) error {
	_, err := q.ExecContext(ctx, `UPDATE feeds SET sender_address = $2, reply_to = $3, unsubscribe_url = $4,
			unsubscribe_one_click = $5, forwarded = $6, last_email_note = $7
		WHERE id = $1`, feedID, f.SenderAddress, f.ReplyTo, f.UnsubscribeURL, f.UnsubscribeOneClick, f.Forwarded, note)
	return err
}
