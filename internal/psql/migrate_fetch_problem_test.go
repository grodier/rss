package psql

import (
	"testing"

	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/migrations"
	"github.com/pressly/goose/v3"
)

// Requires a test database; runs in its own schema (newMigrateDB).
func TestMigrateFeedFetchProblem(t *testing.T) {
	t.Parallel()
	db := newMigrateDB(t)
	ctx := t.Context()
	provider, err := goose.NewProvider(goose.DialectPostgres, db, migrations.FS)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.UpTo(ctx, 40); err != nil {
		t.Fatalf("migrate to 40: %v", err)
	}

	siteID, err := upsertSite(ctx, db, rss.Site{Host: "example.com", URL: "https://example.com/", Title: "Example"}, true)
	if err != nil {
		t.Fatal(err)
	}
	// Messages as the fetch recorded them, by the failures in a row.
	tests := []struct {
		lastError string
		failures  int
		gone      bool
		want      rss.FetchProblem
	}{
		{"ingest: feed unreachable: status 404", 2, false, rss.FetchNotFound},
		{"ingest: feed unreachable: status 403", 1, false, rss.FetchForbidden},
		{"ingest: feed unreachable: status 401", 1, false, rss.FetchForbidden},
		{"ingest: feed unreachable: status 503", 1, false, rss.FetchError},
		{"ingest: not a feed: feedparse: not a feed", 4, false, rss.FetchNotFeed},
		{"ingest: feed unreachable: fetch: response too large", 1, false, rss.FetchNotFeed},
		{`ingest: feed unreachable: Get "https://example.com/feed": context deadline exceeded (Client.Timeout exceeded while awaiting headers)`, 1, false, rss.FetchTimeout},
		{`ingest: feed unreachable: Get "https://example.com/feed": dial tcp: lookup example.com: no such host`, 3, false, rss.FetchUnreachable},
		{`ingest: feed unreachable: Get "https://example.com/next": fetch: too many redirects`, 2, false, rss.FetchError},
		{"status 410", 0, true, ""},
		{"", 0, false, ""},
	}
	ids := make([]string, len(tests))
	for i, tt := range tests {
		url := "https://example.com/feed" + string(rune('a'+i))
		id, err := upsertFeed(ctx, db, rss.Feed{SiteID: siteID, Url: url, Title: url})
		if err != nil {
			t.Fatalf("Upsert feed %s: %v", url, err)
		}
		ids[i] = id
		if _, err := db.Exec(`UPDATE feeds SET last_error = $2, consecutive_failures = $3,
				gone_at = CASE WHEN $4 THEN now() END WHERE id = $1`,
			id, tt.lastError, tt.failures, tt.gone); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := provider.UpTo(ctx, 41); err != nil {
		t.Fatalf("migrate to 41: %v", err)
	}

	for i, tt := range tests {
		var got rss.FetchProblem
		if err := db.QueryRow(`SELECT fetch_problem FROM feeds WHERE id = $1`, ids[i]).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != tt.want {
			t.Errorf("last_error %q: fetch_problem = %q, want %q", tt.lastError, got, tt.want)
		}
	}
}
