package psql

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"errors"
	"time"

	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/textcut"
)

// InboundRepository stores the emails POST /inbound/email receives
// (inbound_emails rows) for the newsletter runner.
type InboundRepository struct {
	DB *sql.DB
}

func NewInboundRepository(db *sql.DB) *InboundRepository {
	return &InboundRepository{DB: db}
}

// ResolveAddress returns the address with localPart (ignoring case), and its
// reader, if it's a current address or one retired within
// rss.NewsletterRetiredFor. It returns rss.ErrNoRecord for an unknown or
// expired address, and rss.ErrNoAccess when the reader hasn't got
// rss.FeatureNewsletters.
func (r *InboundRepository) ResolveAddress(ctx context.Context, localPart string) (addressID, userID string, err error) {
	var access bool
	err = r.DB.QueryRowContext(ctx, `SELECT a.id, a.user_id,
			EXISTS (SELECT 1 FROM user_features f WHERE f.user_id = a.user_id AND f.feature = $3)
		FROM newsletter_addresses a
		WHERE a.local_part = $1
		  AND (a.retired_at IS NULL OR a.retired_at > now() - make_interval(secs => $2))`,
		localPart, rss.NewsletterRetiredFor.Seconds(), string(rss.FeatureNewsletters)).Scan(&addressID, &userID, &access)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", "", rss.ErrNoRecord
	case err != nil:
		return "", "", err
	case !access:
		return "", "", rss.ErrNoAccess
	}
	return addressID, userID, nil
}

// Store saves raw, received for addressID, reader userID's address, for the
// newsletter runner. It refuses with rss.ErrInboundFull when it would take
// the reader's waiting emails over rss.InboundPendingMaxBytes, and with
// rss.ErrDuplicateInbound when the same email is already waiting for the
// address (a replay). rss.ErrNoRecord if there's no such user.
//
// The user's row is locked first, so two emails at once can't both fit
// under the cap.
func (r *InboundRepository) Store(ctx context.Context, addressID, userID string, raw []byte) error {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := lockUser(ctx, tx, userID); err != nil {
		return err
	}

	var pending int64
	err = tx.QueryRowContext(ctx, `SELECT coalesce(sum(octet_length(e.raw)), 0)
		FROM inbound_emails e JOIN newsletter_addresses a ON a.id = e.address_id
		WHERE a.user_id = $1`, userID).Scan(&pending)
	if err != nil {
		return err
	}
	if pending+int64(len(raw)) > rss.InboundPendingMaxBytes {
		return rss.ErrInboundFull
	}

	digest := sha256.Sum256(raw)
	_, err = tx.ExecContext(ctx, `INSERT INTO inbound_emails (address_id, raw, digest) VALUES ($1, $2, $3)`,
		addressID, raw, digest[:])
	if err != nil {
		if isUniqueViolation(err) {
			return rss.ErrDuplicateInbound
		}
		return err
	}
	return tx.Commit()
}

// inboundDue is true for a received email ClaimInbound may claim: its
// next_attempt_at, which doubles as the claim's lease, has passed. The
// admin's inbound queue (#842) counts with it.
const inboundDue = `next_attempt_at <= now()`

// ClaimInbound takes the received email due soonest, counts the attempt and
// leases it: no other worker claims it until lease has passed. It returns
// the email with its reader's ID and account address and the local part of
// the address it came to. rss.ErrNoRecord when nothing is due.
func (r *InboundRepository) ClaimInbound(ctx context.Context, lease time.Duration) (rss.InboundEmail, error) {
	stmt := `WITH c AS (
			UPDATE inbound_emails SET next_attempt_at = now() + make_interval(secs => $1), attempts = attempts + 1
			WHERE id = (
				SELECT id FROM inbound_emails
				WHERE ` + inboundDue + `
				ORDER BY next_attempt_at
				LIMIT 1
				FOR UPDATE SKIP LOCKED
			)
			RETURNING id, address_id, raw, received_at, attempts
		)
		SELECT c.id, u.id, u.email, a.local_part, c.raw, c.received_at, c.attempts
		FROM c
		JOIN newsletter_addresses a ON a.id = c.address_id
		JOIN users u ON u.id = a.user_id`

	var in rss.InboundEmail
	err := r.DB.QueryRowContext(ctx, stmt, lease.Seconds()).Scan(
		&in.ID, &in.UserID, &in.AccountEmail, &in.LocalPart, &in.Raw, &in.ReceivedAt, &in.Attempts)
	if errors.Is(err, sql.ErrNoRows) {
		return rss.InboundEmail{}, rss.ErrNoRecord
	}
	return in, err
}

// FailInbound records a failed attempt at received email id, with an
// internal error message truncated to maxErrorLen bytes, and leaves it until
// retryAt. Then it deletes every failed email (one with a last_error)
// received more than keepFor ago, this one included, and returns how many
// it deleted: there's no sweeper, so a failure is what clears old failures.
func (r *InboundRepository) FailInbound(ctx context.Context, id, msg string, retryAt time.Time, keepFor time.Duration) (int64, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	// The error after a successful Commit is expected and ignored.
	defer tx.Rollback()

	if msg == "" {
		msg = "failed"
	}
	if err := execOne(ctx, tx, `UPDATE inbound_emails SET next_attempt_at = $2, last_error = $3 WHERE id = $1`,
		id, retryAt, textcut.Bytes(msg, maxErrorLen)); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, `DELETE FROM inbound_emails
		WHERE last_error <> '' AND received_at < now() - make_interval(secs => $1)`, keepFor.Seconds())
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

// DeleteInbound deletes received email id once it's processed.
// rss.ErrNoRecord if it's gone already.
func (r *InboundRepository) DeleteInbound(ctx context.Context, id string) error {
	return execOne(ctx, r.DB, `DELETE FROM inbound_emails WHERE id = $1`, id)
}
