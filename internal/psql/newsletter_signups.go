package psql

import (
	"context"
	"strconv"

	"github.com/grodier/rss/internal/rss"
)

// A reader's presses of Sign up on sites' newsletter rows (#902;
// "Newsletters" in docs/decisions.md): newsletter_signups rows, which make
// a confirmation that follows expected and let the site's row say where
// the sign-up stands, for rss.NewsletterSignupFor.

// signupFor is rss.NewsletterSignupFor in seconds, for make_interval.
var signupFor = strconv.Itoa(int(rss.NewsletterSignupFor.Seconds()))

// RecordSignup records that userID pressed Sign up on siteID's newsletter
// row now, keeping one row per site.
func (r *NewsletterRepository) RecordSignup(ctx context.Context, userID, siteID string) error {
	_, err := r.DB.ExecContext(ctx, `INSERT INTO newsletter_signups (user_id, site_id) VALUES ($1, $2)
		ON CONFLICT (user_id, site_id) DO UPDATE SET signed_up_at = now()`, userID, siteID)
	return err
}

// RecentSignups returns userID's presses of Sign up within
// rss.NewsletterSignupFor on sites that still have a newsletter, with
// their sign-up pages, newest first.
func (r *NewsletterRepository) RecentSignups(ctx context.Context, userID string) ([]rss.NewsletterSignup, error) {
	rows, err := r.DB.QueryContext(ctx, `SELECT s.site_id, n.signup_url, s.signed_up_at
		FROM newsletter_signups s
		JOIN site_newsletters n ON n.site_id = s.site_id
		WHERE s.user_id = $1 AND s.signed_up_at > now() - make_interval(secs => `+signupFor+`)
		ORDER BY s.signed_up_at DESC, s.site_id`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var signups []rss.NewsletterSignup
	for rows.Next() {
		var s rss.NewsletterSignup
		if err := rows.Scan(&s.SiteID, &s.SignupURL, &s.SignedUpAt); err != nil {
			return nil, err
		}
		signups = append(signups, s)
	}
	return signups, rows.Err()
}

// deleteExpiredSignups deletes userID's presses of Sign up older than
// rss.NewsletterSignupFor. There's no sweeper: SaveNewsletter calls it for
// the reader of each email it processes, and RecentSignups leaves such
// rows out.
func deleteExpiredSignups(ctx context.Context, q querier, userID string) error {
	_, err := q.ExecContext(ctx, `DELETE FROM newsletter_signups
		WHERE user_id = $1 AND signed_up_at <= now() - make_interval(secs => `+signupFor+`)`, userID)
	return err
}

// SignupFeed returns the newsletter feed that userID's sign-up s brought:
// one they own and follow, made since they pressed Sign up, whose sender
// address is on the sign-up page's organizational domain
// (rss.SenderMatchesSignup), or has the rss.ConfirmKey of a confirmation
// for it (rss.ConfirmationMatchesSignup), waiting or done (done ones are
// kept rss.NewsletterSignupFor for this). The earliest made, if several;
// rss.ErrNoRecord when there's none.
func (r *NewsletterRepository) SignupFeed(ctx context.Context, userID string, s rss.NewsletterSignup) (string, error) {
	type candidate struct{ id, addr string }
	rows, err := r.DB.QueryContext(ctx, `SELECT f.id, f.sender_address FROM feeds f
		JOIN subscriptions sub ON sub.feed_id = f.id AND sub.user_id = $1
		WHERE f.owner_id = $1 AND f.sender_address <> '' AND f.created_at >= $2
		ORDER BY f.created_at, f.id`, userID, s.SignedUpAt)
	if err != nil {
		return "", err
	}
	var feeds []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.addr); err != nil {
			rows.Close()
			return "", err
		}
		feeds = append(feeds, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return "", err
	}
	if len(feeds) == 0 {
		return "", rss.ErrNoRecord
	}

	keys, err := signupConfirmKeys(ctx, r.DB, userID, s.Host())
	if err != nil {
		return "", err
	}
	for _, f := range feeds {
		if rss.SenderMatchesSignup(f.addr, s.Host()) || keys[rss.ConfirmKey(f.addr)] {
			return f.id, nil
		}
	}
	return "", rss.ErrNoRecord
}

// signupConfirmKeys returns the rss.ConfirmKey of each of userID's held
// confirmations, waiting or done, that matches the sign-up page on
// signupHost.
func signupConfirmKeys(ctx context.Context, q querier, userID, signupHost string) (map[string]bool, error) {
	rows, err := q.QueryContext(ctx, `SELECT from_address, action_url FROM held_emails
		WHERE user_id = $1 AND kind = 'confirmation'`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	keys := map[string]bool{}
	for rows.Next() {
		var h rss.HeldEmail
		if err := rows.Scan(&h.FromAddress, &h.ActionURL); err != nil {
			return nil, err
		}
		if rss.ConfirmationMatchesSignup(h, signupHost) {
			keys[rss.ConfirmKey(h.FromAddress)] = true
		}
	}
	return keys, rows.Err()
}
