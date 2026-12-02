package psql

import (
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/grodier/rss/internal/psql/psqltest"
	"github.com/grodier/rss/internal/rss"
)

// The tests in this file touch only their own readers' and sites' rows,
// so they're parallel.

// newSignupSite inserts a site with a newsletter signed up to at
// signupURL, deleted on cleanup.
func newSignupSite(t *testing.T, db *sql.DB, signupURL string) string {
	t.Helper()
	siteID := newTestSite(t, db)
	if _, err := db.Exec(`INSERT INTO site_newsletters (site_id, platform, signup_url) VALUES ($1, 'ghost', $2)`, siteID, signupURL); err != nil {
		t.Fatal(err)
	}
	return siteID
}

// recentSignups returns userID's recent sign-ups, failing the test on an
// error.
func recentSignups(t *testing.T, repo *NewsletterRepository, userID string) []rss.NewsletterSignup {
	t.Helper()
	s, err := repo.RecentSignups(t.Context(), userID)
	if err != nil {
		t.Fatalf("RecentSignups: %v", err)
	}
	return s
}

func TestNewsletterSignups(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewNewsletterRepository(db)
	userID := newTestUser(t, db)
	other := newTestUser(t, db)
	siteID := newSignupSite(t, db, "https://ledger.example/subscribe")
	agedSignup := func(d time.Duration) {
		t.Helper()
		if _, err := db.Exec(`UPDATE newsletter_signups SET signed_up_at = now() - make_interval(secs => $3)
			WHERE user_id = $1 AND site_id = $2`, userID, siteID, d.Seconds()); err != nil {
			t.Fatal(err)
		}
	}

	// Pressed twice: one row, at the latest press.
	if err := repo.RecordSignup(t.Context(), userID, siteID); err != nil {
		t.Fatalf("RecordSignup: %v", err)
	}
	agedSignup(time.Hour)
	if err := repo.RecordSignup(t.Context(), userID, siteID); err != nil {
		t.Fatalf("RecordSignup again: %v", err)
	}
	var rows int
	if err := db.QueryRow(`SELECT count(*) FROM newsletter_signups WHERE user_id = $1`, userID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	s := recentSignups(t, repo, userID)
	if rows != 1 || len(s) != 1 || s[0].SiteID != siteID || s[0].SignupURL != "https://ledger.example/subscribe" {
		t.Fatalf("%d rows, recent %+v; want one for the site with its sign-up page", rows, s)
	}
	if age := dbNow(t, db).Sub(s[0].SignedUpAt); age > time.Minute {
		t.Errorf("signed up %v ago, want the second press", age)
	}

	// Another reader's isn't theirs.
	if s := recentSignups(t, repo, other); len(s) != 0 {
		t.Errorf("another reader's recent sign-ups = %+v, want none", s)
	}

	// Past rss.NewsletterSignupFor it's left out, and the reader's next
	// email deletes it.
	agedSignup(rss.NewsletterSignupFor + time.Minute)
	if s := recentSignups(t, repo, userID); len(s) != 0 {
		t.Errorf("recent sign-ups = %+v, want the old one left out", s)
	}
	save(t, db, userID, time.Now(), decision(weekly, "after-signup"))
	if err := db.QueryRow(`SELECT count(*) FROM newsletter_signups WHERE user_id = $1`, userID).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 0 {
		t.Errorf("%d sign-up rows after the next email, want the old one deleted", rows)
	}
}

// TestSignupFeed checks the newsletter a sign-up brings: one from the
// sign-up page's domain, or, on a shared sending domain, one with a
// confirmation for the sign-up page's host, kept a day once done.
func TestSignupFeed(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewNewsletterRepository(db)

	t.Run("from the sign-up page's domain", func(t *testing.T) {
		t.Parallel()
		userID := newTestUser(t, db)
		siteID := newSignupSite(t, db, "https://www.ledger.example/subscribe")
		if err := repo.RecordSignup(t.Context(), userID, siteID); err != nil {
			t.Fatal(err)
		}
		signup := recentSignups(t, repo, userID)[0]
		if _, err := repo.SignupFeed(t.Context(), userID, signup); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("SignupFeed before any newsletter: %v, want rss.ErrNoRecord", err)
		}

		// A newsletter from another domain doesn't count.
		save(t, db, userID, time.Now(), decision(weekly, "elsewhere"))
		if _, err := repo.SignupFeed(t.Context(), userID, signup); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("SignupFeed with another newsletter: %v, want rss.ErrNoRecord", err)
		}

		d := decision("ledger.example", "ledger-1")
		d.Fields.SenderAddress, d.Hold.FromAddress, d.Hold.ConfirmKey = "news@mail.ledger.example", "news@mail.ledger.example", "ledger.example"
		save(t, db, userID, time.Now(), d)
		feedID, err := repo.SignupFeed(t.Context(), userID, signup)
		if err != nil || feedID != readerFeeds(t, db, userID)["ledger.example"].ID {
			t.Fatalf("SignupFeed = %q, %v; want the ledger's feed", feedID, err)
		}

		// Unfollowed, it isn't the reader's newsletter any more.
		if _, err := db.Exec(`DELETE FROM subscriptions WHERE user_id = $1 AND feed_id = $2`, userID, feedID); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.SignupFeed(t.Context(), userID, signup); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("SignupFeed of an unfollowed feed: %v, want rss.ErrNoRecord", err)
		}
	})

	t.Run("made before the sign-up", func(t *testing.T) {
		t.Parallel()
		userID := newTestUser(t, db)
		siteID := newSignupSite(t, db, "https://notes.example/subscribe")
		d := decision("notes.example", "notes-1")
		d.Fields.SenderAddress = "hello@notes.example"
		save(t, db, userID, time.Now(), d)
		if err := repo.RecordSignup(t.Context(), userID, siteID); err != nil {
			t.Fatal(err)
		}
		if _, err := repo.SignupFeed(t.Context(), userID, recentSignups(t, repo, userID)[0]); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("SignupFeed of a feed the reader had: %v, want rss.ErrNoRecord", err)
		}
	})

	t.Run("on a shared sending domain, by its confirmation", func(t *testing.T) {
		t.Parallel()
		userID := newTestUser(t, db)
		siteID := newSignupSite(t, db, "https://ledger.substack.com/subscribe")
		if err := repo.RecordSignup(t.Context(), userID, siteID); err != nil {
			t.Fatal(err)
		}
		signup := recentSignups(t, repo, userID)[0]

		// Another publication on the platform doesn't count.
		otherPub := decision("other@substack.com", "other-1")
		otherPub.Fields.SenderAddress, otherPub.Hold.ConfirmKey = "other@substack.com", "other@substack.com"
		save(t, db, userID, time.Now(), otherPub)

		c := held(rss.HeldConfirmation, "ledger@substack.com", "ledger@substack.com", "ledger-confirm")
		c.Hold.ActionURL = "https://ledger.substack.com/confirm?t=1"
		save(t, db, userID, time.Now(), c)
		if _, err := repo.SignupFeed(t.Context(), userID, signup); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("SignupFeed before its newsletter: %v, want rss.ErrNoRecord", err)
		}

		// Its newsletter arrives, which marks the confirmation done.
		d := decision("ledger@substack.com", "ledger-1")
		d.Fields.SenderAddress, d.Hold.FromAddress, d.Hold.ConfirmKey = "ledger@substack.com", "ledger@substack.com", "ledger@substack.com"
		save(t, db, userID, time.Now(), d)
		want := readerFeeds(t, db, userID)["ledger@substack.com"].ID
		if feedID, err := repo.SignupFeed(t.Context(), userID, signup); err != nil || feedID != want {
			t.Fatalf("SignupFeed = %q, %v; want the ledger's feed", feedID, err)
		}
		if w, _ := repo.WaitingConfirmations(t.Context(), userID); len(w) != 0 {
			t.Errorf("waiting = %+v, want the confirmation done", w)
		}

		// The reader's next email keeps the done confirmation, so the
		// feed still matches.
		save(t, db, userID, time.Now(), decision(weekly, "next"))
		if feedID, err := repo.SignupFeed(t.Context(), userID, signup); err != nil || feedID != want {
			t.Errorf("SignupFeed after the next email = %q, %v; want the ledger's feed", feedID, err)
		}
	})
}
