package psql

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/grodier/rss/internal/psql/psqltest"
	"github.com/grodier/rss/internal/rss"
)

// TestInboundQueue claims from the whole inbound_emails table, so it isn't
// parallel. Its due rows are a century overdue, so they're claimed before
// any other test's.
func TestInboundQueue(t *testing.T) {
	db := psqltest.NewDB(t)
	users := NewUserRepository(db)
	repo := NewInboundRepository(db)
	ctx := t.Context()

	email := fmt.Sprintf("test-inbound-queue-%d@example.com", psqltest.Unique())
	t.Cleanup(func() {
		if _, err := db.Exec(`DELETE FROM users WHERE email = $1`, email); err != nil {
			t.Errorf("cleanup user: %v", err)
		}
	})
	userID, _, err := users.Create(ctx, "Queue Reader", email, "correct-horse-battery", nil)
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	localPart := fmt.Sprintf("queue.t%d", psqltest.Unique())
	var addressID string
	if err := db.QueryRow(`INSERT INTO newsletter_addresses (user_id, local_part) VALUES ($1, $2) RETURNING id`,
		userID, localPart).Scan(&addressID); err != nil {
		t.Fatalf("new address: %v", err)
	}

	// insert adds an email due at nextAttempt, received receivedAgo ago,
	// with lastError, and returns its ID.
	n := 0
	insert := func(t *testing.T, nextAttempt, receivedAgo, lastError string) string {
		t.Helper()
		n++
		var id string
		err := db.QueryRow(`INSERT INTO inbound_emails (address_id, raw, digest, next_attempt_at, received_at, last_error)
			VALUES ($1, $2, $3, now() + $4::interval, now() - $5::interval, $6) RETURNING id`,
			addressID, []byte(fmt.Sprintf("Subject: %d\r\n\r\nbody", n)), []byte{byte(n)}, nextAttempt, receivedAgo, lastError).Scan(&id)
		if err != nil {
			t.Fatalf("insert: %v", err)
		}
		return id
	}
	exists := func(t *testing.T, id string) bool {
		t.Helper()
		var ok bool
		if err := db.QueryRow(`SELECT EXISTS (SELECT 1 FROM inbound_emails WHERE id = $1)`, id).Scan(&ok); err != nil {
			t.Fatal(err)
		}
		return ok
	}

	oldDue := insert(t, "-100 years -1 second", "8 days", "")
	due := insert(t, "-100 years", "1 hour", "")
	notDue := insert(t, "1 hour", "1 hour", "")
	oldFailed := insert(t, "1 hour", "8 days", "earlier failure")
	oldWaiting := insert(t, "1 hour", "8 days", "")

	t.Run("claims only due rows, once each", func(t *testing.T) {
		before := time.Now()
		first, err := repo.ClaimInbound(ctx, 2*time.Minute)
		if err != nil {
			t.Fatalf("ClaimInbound: %v", err)
		}
		if first.ID != oldDue || first.UserID != userID || first.AccountEmail != email || first.LocalPart != localPart ||
			first.Attempts != 1 || !strings.HasPrefix(string(first.Raw), "Subject: 1") {
			t.Errorf("first claim = %+v, want %s for %s (%s, %s), attempt 1", first, oldDue, userID, email, localPart)
		}
		if age := before.Sub(first.ReceivedAt); age < 8*24*time.Hour-time.Minute || age > 8*24*time.Hour+time.Minute {
			t.Errorf("ReceivedAt %v ago, want 8 days", age)
		}
		var lease time.Time
		if err := db.QueryRow(`SELECT next_attempt_at FROM inbound_emails WHERE id = $1`, oldDue).Scan(&lease); err != nil {
			t.Fatal(err)
		}
		if d := lease.Sub(before); d < 2*time.Minute-5*time.Second || d > 2*time.Minute+5*time.Second {
			t.Errorf("leased for %s, want 2m", d)
		}

		second, err := repo.ClaimInbound(ctx, 2*time.Minute)
		if err != nil || second.ID != due {
			t.Errorf("second claim = %q, %v; want %q (not the leased row)", second.ID, err, due)
		}
		// Nothing of this test's is due now; another test's row may be.
		third, err := repo.ClaimInbound(ctx, 2*time.Minute)
		if err != nil && !errors.Is(err, rss.ErrNoRecord) {
			t.Fatalf("third claim: %v", err)
		}
		for _, id := range []string{oldDue, due, notDue, oldFailed, oldWaiting} {
			if third.ID == id {
				t.Errorf("third claim took %q, which isn't due", id)
			}
		}
	})

	t.Run("failing backs off and deletes old failures", func(t *testing.T) {
		retryAt := time.Now().Add(4 * time.Minute).Truncate(time.Microsecond)
		deleted, err := repo.FailInbound(ctx, due, "save: database error 22P02", retryAt, 7*24*time.Hour)
		if err != nil {
			t.Fatalf("FailInbound: %v", err)
		}
		if deleted < 1 {
			t.Errorf("deleted %d, want at least the old failure", deleted)
		}
		var next time.Time
		var lastError string
		var attempts int
		if err := db.QueryRow(`SELECT next_attempt_at, last_error, attempts FROM inbound_emails WHERE id = $1`, due).
			Scan(&next, &lastError, &attempts); err != nil {
			t.Fatal(err)
		}
		if !next.Equal(retryAt) || lastError != "save: database error 22P02" || attempts != 1 {
			t.Errorf("row = %v, %q, %d attempts; want %v, the error, 1", next, lastError, attempts, retryAt)
		}
		if exists(t, oldFailed) {
			t.Error("a failure received 8 days ago wasn't deleted")
		}
		if !exists(t, oldWaiting) {
			t.Error("an old email that never failed was deleted")
		}

		// The failing row itself, received 8 days ago, goes too.
		if _, err := repo.FailInbound(ctx, oldDue, "parse: the message's headers can't be read", retryAt, 7*24*time.Hour); err != nil {
			t.Fatalf("FailInbound: %v", err)
		}
		if exists(t, oldDue) {
			t.Error("a row failed 8 days after it arrived wasn't deleted")
		}

		if _, err := repo.FailInbound(ctx, oldDue, "x", retryAt, 7*24*time.Hour); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("failing a deleted row: err = %v, want ErrNoRecord", err)
		}
	})

	t.Run("a processed row is deleted", func(t *testing.T) {
		if err := repo.DeleteInbound(ctx, due); err != nil {
			t.Fatalf("DeleteInbound: %v", err)
		}
		if exists(t, due) {
			t.Error("the row is still there")
		}
		if err := repo.DeleteInbound(ctx, due); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("deleting it again: err = %v, want ErrNoRecord", err)
		}
	})
}
