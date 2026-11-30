package psql

import (
	"testing"
	"time"

	"github.com/grodier/rss/migrations"
	"github.com/pressly/goose/v3"
)

// Requires a test database; runs in its own schema (newMigrateDB).
func TestMigrateConfirmationArticles(t *testing.T) {
	t.Parallel()
	db := newMigrateDB(t)
	ctx := t.Context()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 35); err != nil {
		t.Fatalf("migrate to 35: %v", err)
	}

	var userID string
	if err := db.QueryRow(`INSERT INTO users (name, email, hashed_password) VALUES ('Sam', 'sam@example.com', '') RETURNING id`).Scan(&userID); err != nil {
		t.Fatal(err)
	}
	// feed adds a newsletter feed (owner set) or a web feed, which the
	// reader follows, with articles titled titles, oldest first.
	start := time.Now().Add(-time.Hour)
	feed := func(sender, address string, owned bool, titles ...string) (string, []string) {
		t.Helper()
		var id string
		owner := any(nil)
		if owned {
			owner = userID
		}
		err := db.QueryRow(`WITH n AS (SELECT gen_random_uuid() AS id)
			INSERT INTO feeds (id, site_id, url, title, owner_id, sender, sender_address)
			SELECT n.id, s.id, 'newsletter:' || n.id, $1, $2, $3, $4 FROM n, sites s WHERE s.host = 'newsletters'
			RETURNING id`, "Feed "+sender, owner, sender, address).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`INSERT INTO subscriptions (user_id, feed_id) VALUES ($1, $2)`, userID, id); err != nil {
			t.Fatal(err)
		}
		var articles []string
		for i, title := range titles {
			var aid string
			at := start.Add(time.Duration(i) * time.Minute)
			err := db.QueryRow(`INSERT INTO articles (feed_id, external_id, title, content, published_at, created_at, timeline_at)
				VALUES ($1, $2, $3, $4, $5, $5, $5) RETURNING id`, id, sender+title, title, contents[title], at).Scan(&aid)
			if err != nil {
				t.Fatal(err)
			}
			articles = append(articles, aid)
		}
		return id, articles
	}

	// Made by a confirmation alone (Substack's: the link's text says so).
	substack, _ := feed("ledger@substack.com", "ledger@substack.com", true, "Confirm your subscription to The Ledger")
	// Mailchimp's: only the link's URL says so, with &amp; in it.
	mailchimp, _ := feed("hello@fieldnotes.example", "hello@fieldnotes.example", true, "Field Notes: Please Confirm Subscription")
	// Confirmed: an issue came after the confirmation.
	confirmed, confirmedArticles := feed("weekly.example.com", "news@weekly.example.com", true, "Please verify your email", "Issue 1")
	// A newsletter whose later issue happens to say "verify": not first, so kept.
	later, laterArticles := feed("digest.example.com", "digest@example.com", true, "This week", "How we verify sources")
	// A web feed's post saying confirm: never a newsletter's confirmation.
	web, webArticles := feed("", "", false, "Confirm your attendance")

	if _, err := provider.UpTo(ctx, 36); err != nil {
		t.Fatalf("migrate to 36: %v", err)
	}

	feedExists := func(id string) bool {
		var ok bool
		db.QueryRow(`SELECT EXISTS (SELECT 1 FROM feeds WHERE id = $1)`, id).Scan(&ok)
		return ok
	}
	articleExists := func(id string) bool {
		var ok bool
		db.QueryRow(`SELECT EXISTS (SELECT 1 FROM articles WHERE id = $1)`, id).Scan(&ok)
		return ok
	}

	// The feeds only a confirmation made are gone, the confirmations held
	// with their links.
	for _, id := range []string{substack, mailchimp} {
		if feedExists(id) {
			t.Errorf("feed %s, made by a confirmation alone, still exists", id)
		}
	}
	held := map[string]string{}
	rows, err := db.Query(`SELECT from_address, action_url FROM held_emails WHERE user_id = $1 AND kind = 'confirmation'`, userID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var from, action string
		if err := rows.Scan(&from, &action); err != nil {
			t.Fatal(err)
		}
		held[from] = action
	}
	rows.Close()
	want := map[string]string{
		"ledger@substack.com":      "https://ledger.substack.com/api/v1/email-confirm?token=abc",
		"hello@fieldnotes.example": "https://fieldnotes.us1.list-manage.com/subscribe/confirm?u=1&id=2",
	}
	if len(held) != len(want) {
		t.Errorf("held = %v, want %v", held, want)
	}
	for from, action := range want {
		if held[from] != action {
			t.Errorf("held confirmation from %s: link %q, want %q", from, held[from], action)
		}
	}

	// A confirmed feed loses only its confirmation.
	if !feedExists(confirmed) || articleExists(confirmedArticles[0]) || !articleExists(confirmedArticles[1]) {
		t.Error("a confirmed newsletter: want the feed and its issue kept, the confirmation deleted")
	}
	// Everything else is untouched.
	for _, id := range append(laterArticles, webArticles...) {
		if !articleExists(id) {
			t.Errorf("article %s was deleted", id)
		}
	}
	if !feedExists(later) || !feedExists(web) {
		t.Error("a feed that wasn't made by a confirmation was deleted")
	}
}

// contents are the test articles' HTML, by title.
var contents = map[string]string{
	"Confirm your subscription to The Ledger":  `<p><a href="https://substack.com/about">About</a></p><p><a href="https://ledger.substack.com/api/v1/email-confirm?token=abc">Confirm subscription</a></p>`,
	"Field Notes: Please Confirm Subscription": `<p><a href="https://fieldnotes.us1.list-manage.com/subscribe/confirm?u=1&amp;id=2">Yes, subscribe me to this list.</a></p>`,
	"Please verify your email":                 `<p><a href="https://weekly.example.com/verify?t=1">Verify</a></p>`,
}
