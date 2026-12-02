package psql

import (
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/grodier/rss/internal/psql/psqltest"
	"github.com/grodier/rss/internal/rss"
)

// The tests in this file touch only their own readers' rows, so they're
// parallel. Like newsletter_save_test.go, they give SaveNewsletter
// decisions as newsletter.Decide makes them (tested on #845's fixtures in
// internal/newsletter).

// held returns a decision held as kind: from sender at address, unable to
// start a feed.
func held(kind rss.HeldKind, sender, address, messageID string) rss.NewsletterDecision {
	d := decision(sender, messageID)
	d.StartsFeed = false
	d.Fields.SenderAddress = address
	d.Hold = rss.NewsletterHold{
		Kind:        kind,
		FromName:    "Sender " + messageID,
		FromAddress: address,
		ConfirmKey:  rss.ConfirmKey(address),
		Reason:      "No unsubscribe header; verdict=pass",
	}
	if kind == rss.HeldConfirmation {
		d.Kind = "confirmation"
		d.Hold.ActionURL = "https://" + rss.OrgDomain(address) + "/confirm?t=" + messageID
		d.Hold.Reason = "Subject looks like a confirmation; verdict=pass"
	}
	return d
}

// heldEmails returns userID's waiting held mail, failing the test on an
// error.
func heldEmails(t *testing.T, db *sql.DB, userID string) []rss.HeldEmail {
	t.Helper()
	h, err := NewNewsletterRepository(db).HeldEmails(t.Context(), userID)
	if err != nil {
		t.Fatalf("HeldEmails: %v", err)
	}
	return h
}

// articleCount returns how many articles userID's newsletter feeds have.
func articleCount(t *testing.T, db *sql.DB, userID string) int {
	t.Helper()
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM articles a JOIN feeds f ON f.id = a.feed_id WHERE f.owner_id = $1`, userID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestHeldBlockedSenderFirst(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewNewsletterRepository(db)
	userID := newTestUser(t, db)

	d := held(rss.HeldOther, "spam@spam.example", "spam@spam.example", "b1")
	save(t, db, userID, time.Now(), d)
	h := heldEmails(t, db, userID)
	if len(h) != 1 || !h[0].CanBlock() {
		t.Fatalf("held = %+v, want one email that can be blocked", h)
	}
	if err := repo.BlockHeld(t.Context(), userID, h[0].ID); err != nil {
		t.Fatalf("BlockHeld: %v", err)
	}
	if h := heldEmails(t, db, userID); len(h) != 0 {
		t.Errorf("after Block, held = %+v, want the sender's mail deleted", h)
	}

	// Blocked before anything else: a newsletter, and mail that failed
	// authentication, from the sender are dropped.
	news := decision("spam@spam.example", "b2")
	failed := held(rss.HeldOther, "spam@spam.example", "spam@spam.example", "b3")
	failed.HoldNow, failed.Hold.Unverified = true, true
	for name, d := range map[string]rss.NewsletterDecision{"a newsletter": news, "failed mail": failed} {
		if got := save(t, db, userID, time.Now(), d); got != rss.OutcomeBlocked {
			t.Errorf("%s from a blocked sender: outcome %q, want blocked", name, got)
		}
	}
	if len(readerFeeds(t, db, userID)) != 0 || len(heldEmails(t, db, userID)) != 0 {
		t.Error("a blocked sender's mail was stored")
	}
	blocked, err := repo.BlockedSenders(t.Context(), userID)
	if err != nil || len(blocked) != 1 || blocked[0].Sender != "spam@spam.example" {
		t.Fatalf("BlockedSenders = %+v, %v", blocked, err)
	}

	// A hand-forward naming the sender is the reader's own choice.
	forward := decision("spam@spam.example", "b5")
	forward.Kind, forward.UpdatesFeed = "manual_forward", false
	if got := save(t, db, userID, time.Now(), forward); got != rss.OutcomeNewsletter {
		t.Errorf("a hand-forward of a blocked sender: outcome %q, want newsletter", got)
	}
	if _, err := db.Exec(`DELETE FROM feeds WHERE owner_id = $1`, userID); err != nil {
		t.Fatal(err)
	}

	// Unblock lets it through.
	if err := repo.Unblock(t.Context(), userID, "spam@spam.example"); err != nil {
		t.Fatalf("Unblock: %v", err)
	}
	if got := save(t, db, userID, time.Now(), decision("spam@spam.example", "b4")); got != rss.OutcomeNewsletter {
		t.Errorf("after Unblock: outcome %q, want newsletter", got)
	}
}

func TestHeldFailedAuthentication(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)

	// A forged newsletter carrying List-Unsubscribe: Decide holds it now.
	d := decision(weekly, "f1")
	d.HoldNow, d.Hold.Unverified = true, true
	d.Hold.Reason = "Its sender failed authentication; verdict=fail"
	if got := save(t, db, userID, time.Now(), d); got != rss.OutcomeFailedAuth {
		t.Errorf("outcome %q, want failed_auth", got)
	}
	if len(readerFeeds(t, db, userID)) != 0 || articleCount(t, db, userID) != 0 {
		t.Error("failed mail made a feed or an article")
	}
	h := heldEmails(t, db, userID)
	if len(h) != 1 || h[0].Kind != rss.HeldOther || !h[0].Unverified || !strings.Contains(h[0].Reason, "verdict=fail") {
		t.Fatalf("held = %+v, want it as unverified other mail with the reason", h)
	}
	if h[0].CanFollow() {
		t.Error("unverified mail can be followed")
	}
	if _, err := NewNewsletterRepository(db).FollowHeld(t.Context(), userID, h[0].ID); !errors.Is(err, rss.ErrCannotFollow) {
		t.Errorf("FollowHeld on unverified mail: %v, want rss.ErrCannotFollow", err)
	}
	// Its From may be a real sender's: blocking it would block them.
	if h[0].CanBlock() {
		t.Error("unverified mail can be blocked")
	}
	if err := NewNewsletterRepository(db).BlockHeld(t.Context(), userID, h[0].ID); !errors.Is(err, rss.ErrCannotBlock) {
		t.Errorf("BlockHeld on unverified mail: %v, want rss.ErrCannotBlock", err)
	}
}

func TestHeldGmailForwarding(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)

	d := held(rss.HeldForwarding, "forwarding-noreply@google.com", "forwarding-noreply@google.com", "g1")
	d.HoldNow = true
	d.Hold.ActionURL = "https://mail-settings.google.com/mail/vf-abc"
	if got := save(t, db, userID, time.Now(), d); got != rss.OutcomeHeld {
		t.Errorf("outcome %q, want held", got)
	}
	h := heldEmails(t, db, userID)
	if len(h) != 1 || h[0].Kind != rss.HeldForwarding || h[0].ActionURL != d.Hold.ActionURL || h[0].ActionHost() != "mail-settings.google.com" {
		t.Fatalf("held = %+v, want Gmail's forwarding confirmation with its link", h)
	}
	if h[0].CanFollow() {
		t.Error("Gmail's forwarding confirmation can be followed")
	}
}

func TestHeldConfirmations(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewNewsletterRepository(db)
	userID := newTestUser(t, db)

	// Substack's confirmation comes from the publication's substack.com
	// address, Mailchimp's from the publisher's domain.
	substack := held(rss.HeldConfirmation, "morningledger@substack.com", "morningledger@substack.com", "c1")
	mailchimp := held(rss.HeldConfirmation, "hello@fieldnotes.example", "hello@fieldnotes.example", "c2")
	for _, d := range []rss.NewsletterDecision{substack, mailchimp} {
		if got := save(t, db, userID, time.Now(), d); got != rss.OutcomeHeld {
			t.Errorf("%s: outcome %q, want held", d.Sender, got)
		}
	}
	h := heldEmails(t, db, userID)
	if len(h) != 2 || len(readerFeeds(t, db, userID)) != 0 {
		t.Fatalf("held = %+v, want both confirmations and no feeds", h)
	}
	for _, e := range h {
		if e.Kind != rss.HeldConfirmation || !strings.HasPrefix(e.ActionURL, "https://") || e.CanFollow() {
			t.Errorf("held %+v, want a confirmation with its link, without Follow sender", e)
		}
	}
	// A confirmation's newsletter comes once it's confirmed: Follow sender
	// isn't for it.
	if _, err := repo.FollowHeld(t.Context(), userID, h[0].ID); !errors.Is(err, rss.ErrCannotFollow) {
		t.Errorf("FollowHeld on a confirmation: %v, want rss.ErrCannotFollow", err)
	}

	// Field Notes' newsletter arrives from another fieldnotes.example
	// address (its domain matches), and another Substack newsletter: The
	// Morning Ledger's confirmation still waits, as substack.com is shared.
	fieldNotes := decision("list.fieldnotes.example", "c3")
	fieldNotes.Fields.SenderAddress = "news@fieldnotes.example"
	fieldNotes.Hold.ConfirmKey = rss.ConfirmKey("news@fieldnotes.example")
	other := decision("dispatch@substack.com", "c4")
	other.Fields.SenderAddress = "dispatch@substack.com"
	other.Hold.ConfirmKey = rss.ConfirmKey("dispatch@substack.com")
	for _, d := range []rss.NewsletterDecision{fieldNotes, other} {
		if got := save(t, db, userID, time.Now(), d); got != rss.OutcomeNewsletter {
			t.Fatalf("%s: outcome %q", d.Sender, got)
		}
	}
	h = heldEmails(t, db, userID)
	if len(h) != 1 || h[0].FromAddress != "morningledger@substack.com" {
		t.Fatalf("held = %+v, want only The Morning Ledger's confirmation", h)
	}

	// Another Substack publication's confirmation is still held as one.
	another := held(rss.HeldConfirmation, "weekly@substack.com", "weekly@substack.com", "c5")
	if got := save(t, db, userID, time.Now(), another); got != rss.OutcomeHeld {
		t.Errorf("another Substack confirmation: outcome %q", got)
	}
	// The Morning Ledger's own newsletter marks its confirmation done.
	ledger := decision("ledger.substack.com", "c6")
	ledger.Fields.SenderAddress = "morningledger@substack.com"
	ledger.Hold.ConfirmKey = rss.ConfirmKey("morningledger@substack.com")
	save(t, db, userID, time.Now(), ledger)
	h = heldEmails(t, db, userID)
	if len(h) != 1 || h[0].FromAddress != "weekly@substack.com" || h[0].Kind != rss.HeldConfirmation {
		t.Fatalf("held = %+v, want only the other publication's confirmation", h)
	}

	// A confirmation from a domain the reader already has a newsletter from
	// isn't held as a confirmation: it's other mail, without its link, and
	// never an article.
	again := held(rss.HeldConfirmation, "other@fieldnotes.example", "other@fieldnotes.example", "c7")
	if got := save(t, db, userID, time.Now(), again); got != rss.OutcomeHeld {
		t.Errorf("a confirmation from a followed domain: outcome %q, want held", got)
	}
	var kind, reason, action string
	if err := db.QueryRow(`SELECT kind, reason, action_url FROM held_emails WHERE user_id = $1 AND sender = 'other@fieldnotes.example'`, userID).Scan(&kind, &reason, &action); err != nil {
		t.Fatal(err)
	}
	if kind != string(rss.HeldOther) || action != "" || !strings.Contains(reason, "a newsletter feed has its domain") {
		t.Errorf("held as %q (%q, link %q), want other mail without its link, saying why", kind, reason, action)
	}
}

func TestHeldReceiptIsOther(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)

	// A receipt from a newsletter the reader follows is an article of its
	// feed (#829); one from a shop with no feed is held as other mail.
	receipt := held(rss.HeldOther, "orders@shop.example", "orders@shop.example", "r1")
	if got := save(t, db, userID, time.Now(), receipt); got != rss.OutcomeHeld {
		t.Errorf("outcome %q, want held", got)
	}
	h := heldEmails(t, db, userID)
	if len(h) != 1 || h[0].Kind != rss.HeldOther || !h[0].CanFollow() || !h[0].CanBlock() || h[0].FeedID != "" {
		t.Fatalf("held = %+v, want other mail offering Follow sender and Block", h)
	}
	// Processed twice, it's held once.
	save(t, db, userID, time.Now(), receipt)
	if h := heldEmails(t, db, userID); len(h) != 1 {
		t.Errorf("held twice: %d rows", len(h))
	}
}

func TestHeldFollowSender(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewNewsletterRepository(db)
	userID := newTestUser(t, db)

	// Two emails from the sender, one with a view-online link, and one that
	// failed authentication under its name.
	earlier := held(rss.HeldOther, "friend@friends.example", "friend@friends.example", "s0")
	earlier.Article.URL, earlier.Article.CanonicalURL = "https://friends.example/p/1", "https://friends.example/p/1"
	save(t, db, userID, time.Now().Add(-time.Hour), earlier)
	forged := held(rss.HeldOther, "friend@friends.example", "friend@friends.example", "s0f")
	forged.HoldNow, forged.Hold.Unverified = true, true
	save(t, db, userID, time.Now().Add(-time.Minute), forged)
	save(t, db, userID, time.Now(), held(rss.HeldOther, "friend@friends.example", "friend@friends.example", "s1"))
	h := heldEmails(t, db, userID)
	feedID, err := repo.FollowHeld(t.Context(), userID, h[0].ID)
	if err != nil {
		t.Fatalf("FollowHeld: %v", err)
	}
	feeds := readerFeeds(t, db, userID)
	f, ok := feeds["friend@friends.example"]
	if !ok || f.ID != feedID || f.Title != "Sender s1" || f.SenderAddress != "friend@friends.example" {
		t.Fatalf("feeds = %+v, want the sender's feed titled with its name", feeds)
	}
	// Both verified emails are its articles, the link kept; the forged one
	// still waits.
	if n := articleCount(t, db, userID); n != 2 {
		t.Errorf("%d articles, want both verified emails", n)
	}
	var links int
	db.QueryRow(`SELECT count(*) FROM articles WHERE feed_id = $1 AND url = 'https://friends.example/p/1'`, feedID).Scan(&links)
	if links != 1 {
		t.Error("the view-online link was lost")
	}
	if left := heldEmails(t, db, userID); len(left) != 1 || !left[0].Unverified {
		t.Errorf("left = %+v, want only the unverified email", left)
	}
	if _, err := db.Exec(`DELETE FROM held_emails WHERE user_id = $1`, userID); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.FollowHeld(t.Context(), userID, h[0].ID); !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("FollowHeld twice: %v, want rss.ErrNoRecord", err)
	}

	// The sender's next email, without list headers, is an article.
	if got := save(t, db, userID, time.Now(), held(rss.HeldOther, "friend@friends.example", "friend@friends.example", "s2")); got != rss.OutcomeNewsletter {
		t.Errorf("the next email: outcome %q, want newsletter", got)
	}

	// Other mail from a sender with a feed offers Go to its feed, not
	// Block. (It can be held from before the feed was made.)
	if _, err := db.Exec(`INSERT INTO held_emails (user_id, kind, sender, from_address, external_id)
		VALUES ($1, 'other', 'friend@friends.example', 'friend@friends.example', 'old-receipt')`, userID); err != nil {
		t.Fatal(err)
	}
	h = heldEmails(t, db, userID)
	if len(h) != 1 || h[0].FeedID != feedID || h[0].CanBlock() || h[0].CanFollow() {
		t.Fatalf("held = %+v, want it linked to the feed, without Block or Follow sender", h)
	}
	if err := repo.BlockHeld(t.Context(), userID, h[0].ID); !errors.Is(err, rss.ErrSenderHasFeed) {
		t.Errorf("BlockHeld on a sender with a feed: %v, want rss.ErrSenderHasFeed", err)
	}
}

func TestHeldFromTheReader(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewNewsletterRepository(db)
	userID := newTestUser(t, db)
	var email string
	if err := db.QueryRow(`SELECT email FROM users WHERE id = $1`, userID).Scan(&email); err != nil {
		t.Fatal(err)
	}

	d := held(rss.HeldOther, email, email, "o1")
	d.HoldNow = true
	save(t, db, userID, time.Now(), d)
	h := heldEmails(t, db, userID)
	if len(h) != 1 || !h[0].FromReader || h[0].CanFollow() || h[0].CanBlock() {
		t.Fatalf("held = %+v, want the reader's own mail, without Follow sender or Block", h)
	}
	if _, err := repo.FollowHeld(t.Context(), userID, h[0].ID); !errors.Is(err, rss.ErrCannotFollow) {
		t.Errorf("FollowHeld: %v, want rss.ErrCannotFollow", err)
	}
	if err := repo.BlockHeld(t.Context(), userID, h[0].ID); !errors.Is(err, rss.ErrCannotBlock) {
		t.Errorf("BlockHeld: %v, want rss.ErrCannotBlock", err)
	}

	// The reader's post to a mailing list is keyed by the list, but it's
	// still from the reader.
	onList := held(rss.HeldOther, "list.inbox.example", email, "o2")
	onList.HoldNow = true
	save(t, db, userID, time.Now(), onList)
	for _, h := range heldEmails(t, db, userID) {
		if h.Sender == "list.inbox.example" && (!h.FromReader || h.CanFollow() || h.CanBlock()) {
			t.Errorf("held = %+v, want the reader's own mail, though keyed by the list", h)
		}
	}
}

func TestHeldUnfollowedNewsletters(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewNewsletterRepository(db)
	userID := newTestUser(t, db)

	save(t, db, userID, time.Now(), decision(weekly, "u1"))
	feed := readerFeeds(t, db, userID)[weekly]
	if _, err := db.Exec(`DELETE FROM subscriptions WHERE user_id = $1 AND feed_id = $2`, userID, feed.ID); err != nil {
		t.Fatal(err)
	}
	unfollowed, err := repo.UnfollowedNewsletters(t.Context(), userID)
	if err != nil || len(unfollowed) != 1 || unfollowed[0].ID != feed.ID {
		t.Fatalf("UnfollowedNewsletters = %+v, %v; want the feed", unfollowed, err)
	}
	if got := save(t, db, userID, time.Now(), decision(weekly, "u2")); got != rss.OutcomeMuted {
		t.Errorf("unfollowed: outcome %q, want muted", got)
	}

	// Follow again (Subscribe) resumes its mail.
	if err := NewSubscriptionRepository(db).Subscribe(t.Context(), userID, feed.ID); err != nil {
		t.Fatal(err)
	}
	if got := save(t, db, userID, time.Now(), decision(weekly, "u3")); got != rss.OutcomeNewsletter {
		t.Errorf("followed again: outcome %q, want newsletter", got)
	}
	if unfollowed, _ := repo.UnfollowedNewsletters(t.Context(), userID); len(unfollowed) != 0 {
		t.Errorf("UnfollowedNewsletters after following = %+v", unfollowed)
	}
}

func TestHeldExpiry(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewNewsletterRepository(db)
	userID := newTestUser(t, db)

	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	// Saving deletes expired rows, so the old ones are inserted after.
	for _, tt := range []struct {
		kind rss.HeldKind
		at   time.Time
		id   string
	}{
		{rss.HeldOther, ago(rss.HeldOtherFor - time.Hour), "kept-other"},
		{rss.HeldConfirmation, ago(rss.HeldConfirmationFor - time.Hour), "kept-confirmation"},
	} {
		d := held(tt.kind, tt.id+"@x.example", tt.id+"@x.example", tt.id)
		d.HoldNow = true
		save(t, db, userID, tt.at, d)
	}
	for _, tt := range []struct {
		kind rss.HeldKind
		at   time.Time
	}{
		{rss.HeldOther, ago(rss.HeldOtherFor + time.Hour)},
		{rss.HeldConfirmation, ago(rss.HeldConfirmationFor + time.Hour)},
		{rss.HeldForwarding, ago(rss.HeldConfirmationFor + time.Hour)},
	} {
		if _, err := db.Exec(`INSERT INTO held_emails (user_id, kind, sender, from_address, external_id, received_at)
			VALUES ($1, $2, 'old@x.example', 'old@x.example', $3, $4)`, userID, tt.kind, "old-"+string(tt.kind), tt.at); err != nil {
			t.Fatal(err)
		}
	}
	var dismissed string
	for _, h := range heldEmails(t, db, userID) {
		if h.FromAddress == "kept-confirmation@x.example" {
			dismissed = h.ID
		}
	}
	h := heldEmails(t, db, userID)
	if len(h) != 2 {
		t.Fatalf("held = %+v, want the two still kept", h)
	}
	if _, err := repo.HeldEmail(t.Context(), userID, h[0].ID); err != nil {
		t.Errorf("HeldEmail of a kept email: %v", err)
	}

	// Done (dismissed or confirmed) leaves the page; done twice is fine.
	for range 2 {
		if _, err := repo.HeldDone(t.Context(), userID, dismissed); err != nil {
			t.Fatalf("HeldDone: %v", err)
		}
	}
	if _, err := repo.HeldEmail(t.Context(), userID, dismissed); !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("HeldEmail of a done email: %v, want rss.ErrNoRecord", err)
	}
	if len(heldEmails(t, db, userID)) != 1 {
		t.Error("a done email is still listed")
	}

	// The reader's next email deletes the expired and done rows, except a
	// confirmation done within rss.NewsletterSignupFor, which SignupFeed
	// still matches (#902).
	var rows int
	db.QueryRow(`SELECT count(*) FROM held_emails WHERE user_id = $1`, userID).Scan(&rows)
	if rows != 5 {
		t.Fatalf("%d rows before the next email, want 5", rows)
	}
	save(t, db, userID, time.Now(), decision(weekly, "next"))
	db.QueryRow(`SELECT count(*) FROM held_emails WHERE user_id = $1`, userID).Scan(&rows)
	if rows != 2 {
		t.Errorf("%d rows after the next email, want the one still kept and the confirmation just dismissed", rows)
	}
	if _, err := db.Exec(`UPDATE held_emails SET done_at = now() - make_interval(secs => $2) WHERE id = $1`,
		dismissed, (rss.NewsletterSignupFor + time.Minute).Seconds()); err != nil {
		t.Fatal(err)
	}
	save(t, db, userID, time.Now(), decision(weekly, "later"))
	db.QueryRow(`SELECT count(*) FROM held_emails WHERE user_id = $1`, userID).Scan(&rows)
	if rows != 1 {
		t.Errorf("%d rows once the dismissed confirmation is a day old, want the one still kept", rows)
	}

	// Another reader's held email isn't theirs.
	other := newTestUser(t, db)
	keptID := heldEmails(t, db, userID)[0].ID
	if _, err := repo.HeldEmail(t.Context(), other, keptID); !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("HeldEmail of another reader's: %v, want rss.ErrNoRecord", err)
	}
	if _, err := repo.HeldDone(t.Context(), other, keptID); !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("HeldDone of another reader's: %v, want rss.ErrNoRecord", err)
	}
}

// TestHeldConfirmationStates covers how a waiting confirmation reaches the
// reader (#847): WaitingConfirmations lists only confirmations; Confirm
// records it as opened and leaves it waiting until its newsletter
// arrives; ✕ hides the ones not yet opened from Home's notice, and one
// that arrives later isn't hidden.
func TestHeldConfirmationStates(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	repo := NewNewsletterRepository(db)
	userID := newTestUser(t, db)
	otherUser := newTestUser(t, db)

	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	save(t, db, userID, ago(2*time.Hour), held(rss.HeldConfirmation, "hello@fieldnotes.example", "hello@fieldnotes.example", "s1"))
	save(t, db, userID, ago(time.Hour), held(rss.HeldConfirmation, "hello@ledger.example", "hello@ledger.example", "s2"))
	save(t, db, userID, ago(time.Hour), held(rss.HeldOther, "friend@mail.example", "friend@mail.example", "s3"))
	forwarding := held(rss.HeldForwarding, "forwarding-noreply@google.com", "forwarding-noreply@google.com", "s4")
	forwarding.Hold.ActionURL = "https://mail-settings.google.com/mail/vf-x"
	save(t, db, userID, ago(time.Hour), forwarding)

	waiting := func() []rss.HeldEmail {
		t.Helper()
		w, err := repo.WaitingConfirmations(t.Context(), userID)
		if err != nil {
			t.Fatalf("WaitingConfirmations: %v", err)
		}
		return w
	}
	w := waiting()
	if len(w) != 2 || w[0].FromAddress != "hello@ledger.example" || w[1].FromAddress != "hello@fieldnotes.example" {
		t.Fatalf("waiting = %+v, want the two confirmations, newest first", w)
	}
	for _, h := range w {
		if h.Opened() || !h.NoticeHiddenAt.IsZero() {
			t.Errorf("%s: opened %v, hidden %v; want neither", h.FromAddress, h.OpenedAt, h.NoticeHiddenAt)
		}
	}
	ledger, fieldNotes := w[0], w[1]

	// Confirm records the press and leaves it waiting.
	if err := repo.HeldOpened(t.Context(), userID, fieldNotes.ID); err != nil {
		t.Fatalf("HeldOpened: %v", err)
	}
	if err := repo.HeldOpened(t.Context(), otherUser, ledger.ID); !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("HeldOpened of another reader's: %v, want rss.ErrNoRecord", err)
	}
	h, err := repo.HeldEmail(t.Context(), userID, fieldNotes.ID)
	if err != nil || !h.Opened() {
		t.Fatalf("after HeldOpened: %+v, %v; want it waiting, opened", h, err)
	}

	// One arrives after the notice showed Ledger's, before ✕.
	save(t, db, userID, time.Now(), held(rss.HeldConfirmation, "hello@weekly.example", "hello@weekly.example", "s5"))
	// ✕ hides what the notice showed (received by Ledger's): not the
	// opened one, nor the one that arrived since.
	if err := repo.HideConfirmationNotice(t.Context(), userID, ledger.ReceivedAt); err != nil {
		t.Fatalf("HideConfirmationNotice: %v", err)
	}
	for _, h := range waiting() {
		if hidden := !h.NoticeHiddenAt.IsZero(); hidden != (h.ID == ledger.ID) {
			t.Errorf("%s: hidden = %v, want %v", h.FromAddress, hidden, h.ID == ledger.ID)
		}
	}

	// Dismissed twice is fine, and says what it was.
	weekly := waiting()[0]
	for range 2 {
		h, err := repo.HeldDone(t.Context(), userID, weekly.ID)
		if err != nil || h.Kind != rss.HeldConfirmation || h.Name() != weekly.Name() || h.ActionURL != weekly.ActionURL {
			t.Fatalf("HeldDone: %+v, %v; want the confirmation's kind, name and link", h, err)
		}
	}

	// The lists leave out the emails' bodies.
	if all := heldEmails(t, db, userID); len(all) == 0 || all[0].Content != "" {
		t.Errorf("HeldEmails = %+v, want rows without bodies", all)
	}
	if one, _ := repo.HeldEmail(t.Context(), userID, ledger.ID); one.Content == "" {
		t.Error("HeldEmail left out the body its page shows")
	}

	// Opened longer ago than rss.HeldOpenedFor, it stops waiting: its
	// newsletter may come from an address that can't be matched to it.
	if _, err := db.Exec(`UPDATE held_emails SET opened_at = now() - $2::interval WHERE id = $1`, ledger.ID, "25 hours"); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.HeldEmail(t.Context(), userID, ledger.ID); !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("an opened confirmation past rss.HeldOpenedFor: %v, want rss.ErrNoRecord", err)
	}

	// Its newsletter arriving marks the opened one done.
	news := decision("list.fieldnotes.example", "s6")
	news.Fields.SenderAddress = "news@fieldnotes.example"
	news.Hold.ConfirmKey = rss.ConfirmKey("news@fieldnotes.example")
	save(t, db, userID, time.Now(), news)
	for _, h := range waiting() {
		if h.ID == fieldNotes.ID {
			t.Errorf("Field Notes' confirmation still waits after its newsletter arrived")
		}
	}
}
