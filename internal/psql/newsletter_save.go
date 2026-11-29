package psql

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"github.com/grodier/rss/internal/newsletter"
	"github.com/grodier/rss/internal/rss"
)

// SaveNewsletter decides what e, an email received at receivedAt for
// userID's newsletter address address, becomes, and saves it, in one
// transaction (#886; "Newsletters" in docs/decisions.md). After
// newsletter.Authenticate and newsletter.Classify, the first that applies:
//
//  1. Mail claiming to come from the app, or whose sender failed
//     authentication: dropped, as OutcomeFailedAuth.
//  2. Gmail's forwarding confirmation: dropped, as OutcomeHeld, until #833
//     holds it for the reader.
//  3. The reader has a feed for its sender (newsletter.Sender; for a manual
//     forward, the forwarded block's sender): an article of it, as
//     OutcomeNewsletter, or dropped as OutcomeMuted when they've unfollowed
//     it.
//  4. A newsletter, a manual forward, or a confirmation carrying
//     List-Unsubscribe or List-Id (accepted while only testers have
//     access): a new feed the reader follows, with this email as its first
//     article.
//  5. Anything else: dropped, as OutcomeHeld, until #833 holds it.
//
// Mail without a From, or whose sender key is the reader's own address,
// never makes or joins a feed (OutcomeHeld). A view-online link an earlier
// issue of the feed already has is dropped from the article, so issues never
// collapse into each other as copies.
//
// A feed's sender address, Reply-To, unsubscribe fields, forwarded flag and
// note follow its latest email, except a manual forward's, whose From is the
// reader. The unsubscribe fields are set only from an email sent to address
// (newsletter.ToReader): one auto-forwarded from the reader's own inbox
// marks the feed forwarded instead, since its List-Unsubscribe is their
// inbox's. The article is placed as news at receivedAt (placeAsNews).
//
// It returns rss.ErrNoRecord when the reader no longer exists.
func (r *InboundRepository) SaveNewsletter(ctx context.Context, userID, address string, receivedAt time.Time, e rss.Email) (rss.Outcome, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	// The error after a successful Commit is expected and ignored.
	defer tx.Rollback()

	// The reader's account address, which Classify and Sender need to
	// recognize a manual forward. FOR KEY SHARE keeps the account from being
	// deleted until this commits, without holding up changes to it.
	var readerEmail string
	err = tx.QueryRowContext(ctx, `SELECT email FROM users WHERE id = $1 FOR KEY SHARE`, userID).Scan(&readerEmail)
	if errors.Is(err, sql.ErrNoRows) {
		return "", rss.ErrNoRecord
	}
	if err != nil {
		return "", err
	}

	verdict := newsletter.Authenticate(e)
	kind := newsletter.Classify(e, verdict, readerEmail)
	switch kind {
	case newsletter.FromApp, newsletter.Failed:
		return rss.OutcomeFailedAuth, nil
	case newsletter.GmailForwarding:
		return rss.OutcomeHeld, nil
	}

	sender := newsletter.Sender(e, verdict, readerEmail)
	// Mail without a From, or keyed by the reader's own address (mail they
	// send themselves), never makes or joins a feed.
	if e.From == "" || sender == "" || strings.EqualFold(sender, readerEmail) {
		return rss.OutcomeHeld, nil
	}
	toReader := newsletter.ToReader(e, address)
	manual := kind == newsletter.ManualForward

	sorted := "existing feed"
	feedID, followed, err := ownedFeed(ctx, tx, userID, sender)
	switch {
	case err == nil && !followed:
		return rss.OutcomeMuted, nil
	case err == nil:
	case !errors.Is(err, sql.ErrNoRows):
		return "", err
	case !startsFeed(kind, e):
		return rss.OutcomeHeld, nil
	default:
		sorted = "new feed"
		if feedID, err = createOwnedFeed(ctx, tx, userID, sender, newsletter.FeedTitle(e, kind)); err != nil {
			return "", err
		}
	}

	if !manual {
		note := newsletter.Note(e, verdict, kind, toReader, sorted)
		if err := updateNewsletterFeed(ctx, tx, feedID, e, toReader, note); err != nil {
			return "", err
		}
	}
	article := newsletter.Article(e, receivedAt)
	if article.CanonicalURL != "" {
		// A view-online link an earlier issue of this feed already has isn't
		// this issue's own page (a "latest issue" or app link): kept, it
		// would make the issues copies of each other, and the later ones
		// would collapse behind the first.
		var repeated bool
		if err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM articles
				WHERE feed_id = $1 AND canonical_url = $2 AND external_id <> $3)`,
			feedID, article.CanonicalURL, article.ExternalID).Scan(&repeated); err != nil {
			return "", err
		}
		if repeated {
			article.URL, article.CanonicalURL = "", ""
		}
	}
	if _, err := savePlacedArticles(ctx, tx, feedID, []rss.Article{article}, placeAsNews); err != nil {
		return "", err
	}
	if err := tx.Commit(); err != nil {
		return "", err
	}
	return rss.OutcomeNewsletter, nil
}

// startsFeed reports whether an email of kind starts a new newsletter feed
// when the reader has none for its sender: a newsletter, a manual forward,
// or, until #833 holds confirmations, one carrying List-Unsubscribe or
// List-Id.
func startsFeed(kind newsletter.Kind, e rss.Email) bool {
	switch kind {
	case newsletter.Newsletter, newsletter.ManualForward:
		return true
	case newsletter.Confirmation:
		return e.ListUnsubscribe != "" || e.ListID != ""
	}
	return false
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
		INSERT INTO feeds (id, site_id, url, title, owner_id, sender)
		SELECT n.id, s.id, 'newsletter:' || n.id, $1, $2, $3 FROM n, sites s WHERE s.host = $4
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

// updateNewsletterFeed sets a newsletter feed's fields from e, its latest
// email: its sender address and Reply-To (else From), and its note; when e
// was sent to the reader's address (toReader), its unsubscribe fields, and
// it's no longer forwarded; else it's forwarded, without unsubscribe fields.
func updateNewsletterFeed(ctx context.Context, q querier, feedID string, e rss.Email, toReader bool, note string) error {
	replyTo := e.ReplyTo
	if replyTo == "" {
		replyTo = e.From
	}
	var unsubscribe string
	var oneClick bool
	if toReader {
		unsubscribe, oneClick = newsletter.UnsubscribeURL(e), newsletter.OneClickUnsubscribe(e)
	}
	_, err := q.ExecContext(ctx, `UPDATE feeds SET sender_address = $2, reply_to = $3, unsubscribe_url = $4,
			unsubscribe_one_click = $5, forwarded = $6, last_email_note = $7
		WHERE id = $1`, feedID, e.From, replyTo, unsubscribe, oneClick, !toReader, note)
	return err
}
