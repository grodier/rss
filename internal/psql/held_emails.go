package psql

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/grodier/rss/internal/rss"
)

// Mail held for the reader instead of their timeline (#833; "Newsletters"
// in docs/decisions.md): held_emails rows, which SaveNewsletter makes and
// Settings › Newsletters lists, and newsletter_blocks.

// heldMaxListed caps how many held emails the page lists: other mail is
// kept 30 days and inbound mail is capped per reader, so a reader seldom
// has this many.
const heldMaxListed = 200

// heldKept is the condition on held_emails h for mail received within how
// long its kind is kept: rss.HeldOtherFor for other mail,
// rss.HeldConfirmationFor otherwise, and, once Confirm was pressed, within
// rss.HeldOpenedFor of that.
var heldKept = `h.received_at > now() - make_interval(secs => CASE h.kind WHEN 'other' THEN ` +
	strconv.Itoa(int(rss.HeldOtherFor.Seconds())) + ` ELSE ` + strconv.Itoa(int(rss.HeldConfirmationFor.Seconds())) + ` END)` +
	` AND (h.opened_at IS NULL OR h.opened_at > now() - make_interval(secs => ` + strconv.Itoa(int(rss.HeldOpenedFor.Seconds())) + `))`

// heldLive is the condition on held_emails h for $1's mail still waiting:
// not done, and kept (heldKept).
var heldLive = `h.user_id = $1 AND h.done_at IS NULL AND ` + heldKept

// deleteExpiredHeld deletes userID's held mail that's done or past its
// keeping time, except a confirmation done within
// rss.NewsletterSignupFor, which SignupFeed still matches the newsletter
// it brought with. There's no sweeper: SaveNewsletter calls it for the
// reader of each email it processes, and the page leaves such rows out.
func deleteExpiredHeld(ctx context.Context, q querier, userID string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM held_emails h WHERE h.user_id = $1 AND NOT (`+heldLive+`)
		AND NOT (h.kind = 'confirmation' AND h.done_at IS NOT NULL AND h.done_at > now() - make_interval(secs => `+signupFor+`))`, userID)
	return err
}

// holdEmail holds d's email for userID as h says, received at its article's
// PublishedAt. Its content is as Parse cut it (at most 1 MiB). An email
// processed twice (its inbound row couldn't be deleted) is held once, by its
// external ID.
func holdEmail(ctx context.Context, q querier, userID string, d rss.NewsletterDecision, h rss.NewsletterHold) (rss.Outcome, error) {
	a := d.Article
	_, err := q.ExecContext(ctx, `INSERT INTO held_emails (user_id, kind, sender, from_name, from_address,
			subject, excerpt, image_url, content, external_id, url, canonical_url, action_url, reason, unverified, received_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16)
		ON CONFLICT (user_id, external_id) DO NOTHING`,
		userID, h.Kind, d.Sender, h.FromName, h.FromAddress, a.Title, a.Excerpt, a.ImageURL,
		a.Content, a.ExternalID, a.URL, a.CanonicalURL, h.ActionURL, h.Reason, h.Unverified, a.PublishedAt)
	if err != nil {
		return "", err
	}
	if h.Unverified {
		return rss.OutcomeFailedAuth, nil
	}
	return rss.OutcomeHeld, nil
}

// followsConfirmKey reports whether one of userID's newsletter feeds has a
// sender address whose rss.ConfirmKey is key.
func followsConfirmKey(ctx context.Context, q querier, userID, key string) (bool, error) {
	if key == "" {
		return false, nil
	}
	rows, err := q.QueryContext(ctx, `SELECT DISTINCT sender_address FROM feeds WHERE owner_id = $1 AND sender_address <> ''`, userID)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var addr string
		if err := rows.Scan(&addr); err != nil {
			return false, err
		}
		if rss.ConfirmKey(addr) == key {
			return true, nil
		}
	}
	return false, rows.Err()
}

// confirmationsDone marks userID's waiting confirmations whose sender's
// rss.ConfirmKey is key done: a newsletter they go with has arrived.
func confirmationsDone(ctx context.Context, q querier, userID, key string) error {
	if key == "" {
		return nil
	}
	rows, err := q.QueryContext(ctx, `SELECT h.id, h.from_address FROM held_emails h
		WHERE h.kind = 'confirmation' AND `+heldLive, userID)
	if err != nil {
		return err
	}
	var ids []string
	for rows.Next() {
		var id, from string
		if err := rows.Scan(&id, &from); err != nil {
			rows.Close()
			return err
		}
		if rss.ConfirmKey(from) == key {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	if len(ids) == 0 {
		return nil
	}
	_, err = q.ExecContext(ctx, `UPDATE held_emails SET done_at = now() WHERE user_id = $1 AND id = ANY($2)`, userID, ids)
	return err
}

// heldColumns are held_emails h's columns as scanHeld reads them, with the
// reader's feed for its sender (f) and whether it's from the reader (u).
const heldColumns = `h.id, h.user_id, h.kind, h.sender, h.from_name, h.from_address, h.subject, h.excerpt,
	h.image_url, h.content, h.external_id, h.url, h.canonical_url, h.action_url, h.reason, h.unverified, h.received_at,
	h.opened_at, h.notice_hidden_at, coalesce(f.id::text, ''), lower(h.from_address) = lower(u.email)`

// heldListColumns is heldColumns without the email's body, which lists
// don't show: a held email's content is up to 1 MiB.
var heldListColumns = strings.Replace(heldColumns, "h.content,", "'',", 1)

// heldFrom joins what heldColumns reads.
const heldFrom = `held_emails h
	JOIN users u ON u.id = h.user_id
	LEFT JOIN feeds f ON f.owner_id = h.user_id AND f.sender = h.sender`

// scanHeldRows reads every row of rows with scanHeld, and closes rows.
func scanHeldRows(rows *sql.Rows) ([]rss.HeldEmail, error) {
	defer rows.Close()
	var held []rss.HeldEmail
	for rows.Next() {
		h, err := scanHeld(rows)
		if err != nil {
			return nil, err
		}
		held = append(held, h)
	}
	return held, rows.Err()
}

func scanHeld(row interface{ Scan(...any) error }) (rss.HeldEmail, error) {
	var h rss.HeldEmail
	var opened, hidden sql.NullTime
	err := row.Scan(&h.ID, &h.UserID, &h.Kind, &h.Sender, &h.FromName, &h.FromAddress, &h.Subject, &h.Excerpt,
		&h.ImageURL, &h.Content, &h.ExternalID, &h.URL, &h.CanonicalURL, &h.ActionURL, &h.Reason, &h.Unverified, &h.ReceivedAt,
		&opened, &hidden, &h.FeedID, &h.FromReader)
	h.OpenedAt, h.NoticeHiddenAt = opened.Time, hidden.Time
	return h, err
}

// HeldEmails returns the mail waiting for userID, without its bodies: not
// done and not expired, at most heldMaxListed, confirmations first so a flood of other
// mail can't push them out, each kind newest first.
func (r *NewsletterRepository) HeldEmails(ctx context.Context, userID string) ([]rss.HeldEmail, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT `+heldListColumns+` FROM `+heldFrom+`
		WHERE `+heldLive+`
		ORDER BY h.kind = 'other', h.received_at DESC, h.id DESC
		LIMIT `+strconv.Itoa(heldMaxListed), userID)
	if err != nil {
		return nil, err
	}
	return scanHeldRows(rows)
}

// WaitingConfirmations returns userID's waiting newsletter confirmations
// (not Gmail's forwarding confirmation, which belongs to the address's
// setup), without their bodies, newest first, at most heldMaxListed: for My feeds' "Waiting for
// you" and Home's notice (#847).
func (r *NewsletterRepository) WaitingConfirmations(ctx context.Context, userID string) ([]rss.HeldEmail, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT `+heldListColumns+` FROM `+heldFrom+`
		WHERE h.kind = 'confirmation' AND `+heldLive+`
		ORDER BY h.received_at DESC, h.id DESC
		LIMIT `+strconv.Itoa(heldMaxListed), userID)
	if err != nil {
		return nil, err
	}
	return scanHeldRows(rows)
}

// HeldOpened records that userID pressed Confirm on the held email id
// (opened_at), which leaves it waiting: only its newsletter arriving shows
// they finished. rss.ErrNoRecord when it's done, expired, another
// reader's, or there's none.
func (r *NewsletterRepository) HeldOpened(ctx context.Context, userID, id string) error {
	return execOne(ctx, r.DB, `UPDATE held_emails h SET opened_at = now()
		WHERE h.id = $2 AND `+heldLive, userID, id)
}

// HideConfirmationNotice hides userID's waiting confirmations not yet
// opened and received by upTo, the newest the notice showed, from Home's
// notice; one that arrives later shows it again.
func (r *NewsletterRepository) HideConfirmationNotice(ctx context.Context, userID string, upTo time.Time) error {
	_, err := r.DB.ExecContext(ctx, `UPDATE held_emails h SET notice_hidden_at = now()
		WHERE h.kind = 'confirmation' AND h.opened_at IS NULL AND h.notice_hidden_at IS NULL
			AND h.received_at <= $2 AND `+heldLive, userID, upTo)
	return err
}

// HeldEmail returns userID's waiting held email id; rss.ErrNoRecord when
// it's done, expired, another reader's, or there's none.
func (r *NewsletterRepository) HeldEmail(ctx context.Context, userID, id string) (rss.HeldEmail, error) {
	h, err := scanHeld(r.DB.QueryRowContext(ctx, `SELECT `+heldColumns+` FROM `+heldFrom+`
		WHERE h.id = $2 AND `+heldLive, userID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return rss.HeldEmail{}, rss.ErrNoRecord
	}
	return h, err
}

// HeldDone marks userID's held email id done: dismissed, or Gmail's
// forwarding confirmation opened. It returns the email's kind, sender and
// link, for the flash or the redirect. Done twice is fine, so a double
// submit isn't a 404; rss.ErrNoRecord when it's expired, another reader's,
// or there's none.
func (r *NewsletterRepository) HeldDone(ctx context.Context, userID, id string) (rss.HeldEmail, error) {
	h := rss.HeldEmail{ID: id, UserID: userID}
	err := r.DB.QueryRowContext(ctx, `UPDATE held_emails h SET done_at = coalesce(h.done_at, now())
		WHERE h.id = $2 AND h.user_id = $1 AND `+heldKept+`
		RETURNING h.kind, h.from_name, h.from_address, h.action_url`, userID, id).Scan(&h.Kind, &h.FromName, &h.FromAddress, &h.ActionURL)
	if errors.Is(err, sql.ErrNoRows) {
		return rss.HeldEmail{}, rss.ErrNoRecord
	}
	return h, err
}

// FollowHeld is Follow sender: it makes userID's newsletter feed for the
// held email id's sender (titled with its From's name, else its domain),
// follows it, makes the email and the sender's other waiting other mail
// that passed authentication its articles and marks them done, returning
// the feed's ID. The sender's later mail, with or without list
// headers, joins the feed. A feed the reader already has for the sender is
// followed and used instead. rss.ErrCannotFollow when the email can't be
// followed (rss.HeldEmail.CanFollow, but a feed of the sender's may
// exist); rss.ErrNoRecord when it's done, expired, another reader's, or
// there's none.
func (r *NewsletterRepository) FollowHeld(ctx context.Context, userID, id string) (string, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	// The error after a successful Commit is expected and ignored.
	defer tx.Rollback()

	h, err := scanHeld(tx.QueryRowContext(ctx, `SELECT `+heldColumns+` FROM `+heldFrom+`
		WHERE h.id = $2 AND `+heldLive+` FOR UPDATE OF h`, userID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return "", rss.ErrNoRecord
	}
	if err != nil {
		return "", err
	}
	// Its page offers Go to its feed when the sender has one, but a feed
	// can be made meanwhile (the sender's newsletter arrives), and Follow
	// sender then follows it: only the sender's own rules refuse.
	followable := h
	followable.FeedID = ""
	if !followable.CanFollow() {
		return "", rss.ErrCannotFollow
	}
	feedID, followed, err := ownedFeed(ctx, tx, userID, h.Sender)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		title := h.FromName
		if title == "" {
			title = rss.OrgDomain(h.FromAddress)
		}
		if feedID, err = createOwnedFeed(ctx, tx, userID, h.Sender, title); err != nil {
			return "", err
		}
		fields := rss.NewsletterFields{SenderAddress: h.FromAddress, ReplyTo: h.FromAddress}
		if err := updateNewsletterFeed(ctx, tx, feedID, fields, "sorted=followed from held mail"); err != nil {
			return "", err
		}
	case err != nil:
		return "", err
	case !followed:
		if _, err := tx.ExecContext(ctx, `INSERT INTO subscriptions (user_id, feed_id) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, feedID); err != nil {
			return "", err
		}
	}

	rows, err := tx.QueryContext(ctx, `SELECT `+heldColumns+` FROM `+heldFrom+`
		WHERE h.sender = $2 AND h.kind = 'other' AND NOT h.unverified AND `+heldLive+`
		ORDER BY h.received_at
		FOR UPDATE OF h`, userID, h.Sender)
	if err != nil {
		return "", err
	}
	held, err := scanHeldRows(rows)
	if err != nil {
		return "", err
	}
	for _, m := range held {
		article := rss.Article{
			ExternalID:   m.ExternalID,
			URL:          m.URL,
			CanonicalURL: m.CanonicalURL,
			ImageURL:     m.ImageURL,
			Title:        m.Subject,
			Content:      m.Content,
			Excerpt:      m.Excerpt,
			PublishedAt:  m.ReceivedAt,
		}
		if err := dropRepeatedLink(ctx, tx, feedID, &article); err != nil {
			return "", err
		}
		if _, err := savePlacedArticles(ctx, tx, feedID, []rss.Article{article}, placeAsNews); err != nil {
			return "", err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE held_emails SET done_at = now() WHERE id = $1`, m.ID); err != nil {
			return "", err
		}
	}
	return feedID, tx.Commit()
}

// BlockHeld is Block: it adds the held email id's sender to userID's
// blocks, so their mail is dropped, and deletes the sender's held mail.
// rss.ErrSenderHasFeed when the reader has a feed for the sender (they
// unfollow it instead), and rss.ErrCannotBlock for mail that failed
// authentication (its From may be a real sender's) or from the reader
// themselves; rss.ErrNoRecord when the email is expired, another reader's,
// or there's none.
func (r *NewsletterRepository) BlockHeld(ctx context.Context, userID, id string) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	// The error after a successful Commit is expected and ignored.
	defer tx.Rollback()

	h, err := scanHeld(tx.QueryRowContext(ctx, `SELECT `+heldColumns+` FROM `+heldFrom+`
		WHERE h.id = $2 AND `+heldLive, userID, id))
	if errors.Is(err, sql.ErrNoRows) {
		return rss.ErrNoRecord
	}
	if err != nil {
		return err
	}
	switch {
	case h.FeedID != "":
		return rss.ErrSenderHasFeed
	case !h.CanBlock():
		return rss.ErrCannotBlock
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO newsletter_blocks (user_id, sender) VALUES ($1, $2) ON CONFLICT DO NOTHING`, userID, h.Sender); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM held_emails WHERE user_id = $1 AND sender = $2`, userID, h.Sender); err != nil {
		return err
	}
	return tx.Commit()
}

// Unblock removes sender from userID's blocks. Unblocking a sender that
// isn't blocked is fine.
func (r *NewsletterRepository) Unblock(ctx context.Context, userID, sender string) error {
	_, err := r.DB.ExecContext(ctx, `DELETE FROM newsletter_blocks WHERE user_id = $1 AND sender = $2`, userID, sender)
	return err
}

// BlockedSenders returns userID's blocked senders, most recently blocked
// first.
func (r *NewsletterRepository) BlockedSenders(ctx context.Context, userID string) ([]rss.BlockedSender, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT sender, blocked_at FROM newsletter_blocks
		WHERE user_id = $1 ORDER BY blocked_at DESC, sender`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var blocked []rss.BlockedSender
	for rows.Next() {
		var b rss.BlockedSender
		if err := rows.Scan(&b.Sender, &b.BlockedAt); err != nil {
			return nil, err
		}
		blocked = append(blocked, b)
	}
	return blocked, rows.Err()
}

// UnfollowedNewsletters returns userID's newsletter feeds they don't
// follow, whose mail is muted, by title.
func (r *NewsletterRepository) UnfollowedNewsletters(ctx context.Context, userID string) ([]rss.Feed, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT `+feedColumns+` FROM feeds
		WHERE owner_id = $1 AND kind = 'newsletter'
		AND NOT EXISTS (SELECT 1 FROM subscriptions s WHERE s.user_id = $1 AND s.feed_id = feeds.id)
		ORDER BY lower(title), id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var feeds []rss.Feed
	for rows.Next() {
		f, err := scanFeed(rows)
		if err != nil {
			return nil, err
		}
		feeds = append(feeds, f)
	}
	return feeds, rows.Err()
}
