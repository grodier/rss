package psql

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grodier/rss/internal/psql/psqltest"
	"github.com/grodier/rss/internal/rss"
)

const (
	testDoneTTL   = 24 * time.Hour
	testFailedTTL = time.Hour
	missingID     = "00000000-0000-0000-0000-000000000000"
)

// newLookupKey returns a unique site key whose lookup row is deleted when the
// test ends.
func newLookupKey(t *testing.T, repo *LookupRepository) string {
	t.Helper()
	key := fmt.Sprintf("lk-%d.example.com", psqltest.Unique())
	t.Cleanup(func() {
		if _, err := repo.DB.Exec(`DELETE FROM lookups WHERE site_key = $1`, key); err != nil {
			t.Errorf("cleanup lookup: %v", err)
		}
	})
	return key
}

// lookupPriority returns key's lookup's priority.
func lookupPriority(t *testing.T, db *sql.DB, key string) int {
	t.Helper()
	var p int
	if err := db.QueryRow(`SELECT priority FROM lookups WHERE site_key = $1`, key).Scan(&p); err != nil {
		t.Fatalf("priority of %s: %v", key, err)
	}
	return p
}

// execSQL runs a statement that sets up test state.
func execSQL(t *testing.T, repo *LookupRepository, stmt string, args ...any) {
	t.Helper()
	if _, err := repo.DB.Exec(stmt, args...); err != nil {
		t.Fatalf("exec %q: %v", stmt, err)
	}
}

func getLookup(t *testing.T, repo *LookupRepository, id string) rss.Lookup {
	t.Helper()
	l, err := repo.GetByID(t.Context(), id)
	if err != nil {
		t.Fatalf("GetByID: %v", err)
	}
	return l
}

// Requires a migrated database; see psqltest.NewDB.
func TestLookupRepositoryRequest(t *testing.T) {
	db := psqltest.NewDB(t)
	repo := NewLookupRepository(db)

	t.Run("new lookup is pending and requesting again returns it unchanged", func(t *testing.T) {
		key := newLookupKey(t, repo)
		url := "https://" + key + "/"

		l, err := repo.Request(t.Context(), key, url, true, testDoneTTL, testFailedTTL)
		if err != nil {
			t.Fatalf("Request: %v", err)
		}
		if l.ID == "" || l.SiteKey != key || l.URL != url || l.Status != rss.LookupPending {
			t.Errorf("got %+v; want a pending lookup for %q", l, key)
		}
		if l.Attempts != 0 || l.SiteID != "" || l.Error != "" || l.RequestedAt.IsZero() || !l.StartedAt.IsZero() || !l.FinishedAt.IsZero() {
			t.Errorf("got %+v; want a fresh lookup", l)
		}

		again, err := repo.Request(t.Context(), key, url, true, testDoneTTL, testFailedTTL)
		if err != nil {
			t.Fatalf("Request again: %v", err)
		}
		if again.ID != l.ID || again.Status != rss.LookupPending || !again.RequestedAt.Equal(l.RequestedAt) {
			t.Errorf("got %+v; want unchanged %+v", again, l)
		}

		byKey, err := repo.GetBySiteKey(t.Context(), key)
		if err != nil {
			t.Fatalf("GetBySiteKey: %v", err)
		}
		if byKey.ID != l.ID {
			t.Errorf("GetBySiteKey id = %q; want %q", byKey.ID, l.ID)
		}
	})

	// Each case starts from a lookup of https://<key>/ in status, finished at
	// finishedAt, with a site when withSite, and requests path on the same key.
	tests := []struct {
		name       string
		status     rss.LookupStatus
		withSite   bool
		finishedAt string
		path       string
		homePage   bool
		wantStatus rss.LookupStatus
	}{
		{"found a site, past doneTTL is reset", rss.LookupDone, true, "now() - interval '2 days'", "/", true, rss.LookupPending},
		{"found a site, within doneTTL is kept", rss.LookupDone, true, "now() - interval '1 minute'", "/", true, rss.LookupDone},
		{"found a site, home page stays cached", rss.LookupDone, true, "now() - interval '1 minute'", "www", true, rss.LookupDone},
		{"found a site, other path re-queues", rss.LookupDone, true, "now() - interval '1 minute'", "/feeds/x.xml", false, rss.LookupPending},
		{"no feeds found uses the failed TTL", rss.LookupDone, false, "now() - interval '2 hours'", "/", true, rss.LookupPending},
		{"no feeds found, within failedTTL is kept", rss.LookupDone, false, "now() - interval '1 minute'", "/", true, rss.LookupDone},
		{"no feeds found, different URL re-queues at once", rss.LookupDone, false, "now() - interval '1 minute'", "www", true, rss.LookupPending},
		{"failed past failedTTL is reset", rss.LookupFailed, true, "now() - interval '2 hours'", "/", true, rss.LookupPending},
		{"failed, same URL waits for its TTL", rss.LookupFailed, false, "now() - interval '1 minute'", "/", true, rss.LookupFailed},
		{"failed, different URL re-queues at once", rss.LookupFailed, false, "now() - interval '1 minute'", "/feeds/x.xml", false, rss.LookupPending},
		{"failed re-check of a site, home page re-queues at once", rss.LookupFailed, true, "now() - interval '1 minute'", "www", true, rss.LookupPending},
		{"in progress, different URL isn't re-queued", rss.LookupRunning, false, "NULL", "/feeds/x.xml", false, rss.LookupRunning},
	}
	// A site found from another address (a feed) hasn't had its home page
	// looked at, so the home page re-queues at once, however recent the
	// result; once the home page has run, it stays cached.
	t.Run("found a site from a feed, home page re-queues at once", func(t *testing.T) {
		key := newLookupKey(t, repo)
		feedURL := "https://" + key + "/feed.xml"
		l, err := repo.Request(t.Context(), key, feedURL, false, testDoneTTL, testFailedTTL)
		if err != nil {
			t.Fatalf("Request: %v", err)
		}
		finish := func(t *testing.T) {
			t.Helper()
			execSQL(t, repo, `UPDATE lookups SET status = 'done', site_id = $2, finished_at = now() - interval '1 minute' WHERE id = $1`,
				l.ID, newTestSite(t, repo.DB))
		}
		finish(t)
		home := "https://" + key + "/"
		got, err := repo.Request(t.Context(), key, home, true, testDoneTTL, testFailedTTL)
		if err != nil || got.Status != rss.LookupPending || got.URL != home {
			t.Fatalf("home page after a feed: status %q url %q, err %v; want pending at %q", got.Status, got.URL, err, home)
		}
		finish(t)
		got, err = repo.Request(t.Context(), key, "https://www."+key+"/", true, testDoneTTL, testFailedTTL)
		if err != nil || got.Status != rss.LookupDone {
			t.Errorf("home page after the home page: status %q, err %v; want done (cached)", got.Status, err)
		}
	})

	// A site on a shared host has its root at a path, and the lookup
	// records whether it ran there.
	t.Run("site root with a path", func(t *testing.T) {
		host := newLookupKey(t, repo)
		finish := func(t *testing.T, l rss.Lookup) {
			t.Helper()
			execSQL(t, repo, `UPDATE lookups SET status = 'done', site_id = $2, finished_at = now() - interval '1 minute' WHERE id = $1`,
				l.ID, newTestSite(t, repo.DB))
		}
		pathKey := func(t *testing.T, name string) string {
			key := host + "/@" + name
			t.Cleanup(func() {
				if _, err := repo.DB.Exec(`DELETE FROM lookups WHERE site_key = $1`, key); err != nil {
					t.Errorf("cleanup lookup: %v", err)
				}
			})
			return key
		}

		t.Run("ran on the root, stays cached", func(t *testing.T) {
			key := pathKey(t, "alice")
			l, err := repo.Request(t.Context(), key, "https://"+host+"/@alice", true, testDoneTTL, testFailedTTL)
			if err != nil || !l.HomePage {
				t.Fatalf("Request: %+v, err %v; want home_page", l, err)
			}
			finish(t, l)
			got, err := repo.Request(t.Context(), key, "https://www."+host+"/@alice", true, testDoneTTL, testFailedTTL)
			if err != nil || got.Status != rss.LookupDone || got.URL != l.URL || !got.HomePage {
				t.Errorf("root again: %+v, err %v; want done (cached) on %q", got, err, l.URL)
			}
		})

		t.Run("ran on its feed, re-queues for the root", func(t *testing.T) {
			key := pathKey(t, "bob")
			l, err := repo.Request(t.Context(), key, "https://"+host+"/feed/@bob", false, testDoneTTL, testFailedTTL)
			if err != nil || l.HomePage {
				t.Fatalf("Request: %+v, err %v; want no home_page", l, err)
			}
			finish(t, l)
			root := "https://" + host + "/@bob"
			got, err := repo.Request(t.Context(), key, root, true, testDoneTTL, testFailedTTL)
			if err != nil || got.Status != rss.LookupPending || got.URL != root || !got.HomePage {
				t.Errorf("root after the feed: %+v, err %v; want pending on %q with home_page", got, err, root)
			}
		})
	})

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			key := newLookupKey(t, repo)
			var siteID any
			if tt.withSite {
				siteID = newTestSite(t, repo.DB)
			}
			l, err := repo.Request(t.Context(), key, "https://"+key+"/", true, testDoneTTL, testFailedTTL)
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			execSQL(t, repo, `UPDATE lookups SET status = $2, site_id = $3, error = 'boom', attempts = 2,
				started_at = now() - interval '3 days', finished_at = `+tt.finishedAt+`,
				requested_at = now() - interval '3 days' WHERE id = $1`,
				l.ID, tt.status, siteID)
			before := getLookup(t, repo, l.ID)

			newURL := "https://" + key + tt.path
			if tt.path == "www" {
				newURL = "https://www." + key + "/"
			}
			got, err := repo.Request(t.Context(), key, newURL, tt.homePage, testDoneTTL, testFailedTTL)
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			if got.ID != l.ID || got.Status != tt.wantStatus {
				t.Fatalf("got id %q status %q; want id %q status %q", got.ID, got.Status, l.ID, tt.wantStatus)
			}
			if got.SiteID != before.SiteID {
				t.Errorf("site_id = %q; want %q kept", got.SiteID, before.SiteID)
			}

			if tt.wantStatus != rss.LookupPending {
				if got != before {
					t.Errorf("got %+v; want unchanged %+v", got, before)
				}
				return
			}
			if got.URL != newURL || got.HomePage != tt.homePage || got.Attempts != 0 || got.Error != "" || !got.StartedAt.IsZero() || !got.FinishedAt.IsZero() {
				t.Errorf("got %+v; want reset with url %q", got, newURL)
			}
			if !got.RequestedAt.After(before.RequestedAt) {
				t.Errorf("requested_at = %v; want after %v", got.RequestedAt, before.RequestedAt)
			}
		})
	}

	// A retry (the server's Try again) requests the same address with the
	// failed TTL cut to its cooldown: that re-runs a failed or empty result
	// past the cooldown, but never one within it, nor a site it found.
	t.Run("short failed TTL bypasses only failed or empty results", func(t *testing.T) {
		const cooldown = 10 * time.Second
		tests := []struct {
			name       string
			status     rss.LookupStatus
			withSite   bool
			finishedAt string
			want       rss.LookupStatus
		}{
			{"failed past the cooldown", rss.LookupFailed, false, "now() - interval '20 seconds'", rss.LookupPending},
			{"no feeds past the cooldown", rss.LookupDone, false, "now() - interval '20 seconds'", rss.LookupPending},
			{"failed within the cooldown", rss.LookupFailed, false, "now() - interval '2 seconds'", rss.LookupFailed},
			{"found a site", rss.LookupDone, true, "now() - interval '2 minutes'", rss.LookupDone},
		}
		for _, tt := range tests {
			t.Run(tt.name, func(t *testing.T) {
				key := newLookupKey(t, repo)
				url := "https://" + key + "/"
				l, err := repo.Request(t.Context(), key, url, true, testDoneTTL, testFailedTTL)
				if err != nil {
					t.Fatalf("Request: %v", err)
				}
				var siteID any
				if tt.withSite {
					siteID = newTestSite(t, repo.DB)
				}
				execSQL(t, repo, `UPDATE lookups SET status = $2, site_id = $3, finished_at = `+tt.finishedAt+` WHERE id = $1`,
					l.ID, tt.status, siteID)

				got, err := repo.Request(t.Context(), key, url, true, testDoneTTL, cooldown)
				if err != nil {
					t.Fatalf("Request: %v", err)
				}
				if got.ID != l.ID || got.Status != tt.want {
					t.Errorf("got id %q status %q; want id %q status %q", got.ID, got.Status, l.ID, tt.want)
				}
			})
		}
	})

	t.Run("Get missing returns ErrNoRecord", func(t *testing.T) {
		if _, err := repo.GetByID(t.Context(), missingID); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("GetByID err = %v; want ErrNoRecord", err)
		}
		if _, err := repo.GetBySiteKey(t.Context(), "missing.invalid"); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("GetBySiteKey err = %v; want ErrNoRecord", err)
		}
	})
}

// Requires a migrated database; see psqltest.NewDB.
func TestLookupRepositoryRequestPriority(t *testing.T) {
	db := psqltest.NewDB(t)
	repo := NewLookupRepository(db)

	t.Run("a reader's request moves a pending seed lookup ahead", func(t *testing.T) {
		key := newLookupKey(t, repo)
		execSQL(t, repo, `INSERT INTO lookups (site_key, url, priority) VALUES ($1, $2, 1)`, key, "https://"+key+"/")
		before, err := repo.GetBySiteKey(t.Context(), key)
		if err != nil {
			t.Fatal(err)
		}

		got, err := repo.Request(t.Context(), key, "https://"+key+"/", true, testDoneTTL, testFailedTTL)
		if err != nil {
			t.Fatal(err)
		}
		if got.ID != before.ID || got.Status != rss.LookupPending || !got.RequestedAt.Equal(before.RequestedAt) {
			t.Errorf("got %+v; want the same pending row: %+v", got, before)
		}
		if p := lookupPriority(t, db, key); p != 0 {
			t.Errorf("priority = %d; want 0", p)
		}
	})

	t.Run("a re-queued seed lookup gets a reader's priority", func(t *testing.T) {
		key := newLookupKey(t, repo)
		execSQL(t, repo, `INSERT INTO lookups (site_key, url, priority, status, finished_at) VALUES ($1, $2, 1, 'failed', now() - interval '2 hours')`, key, "https://"+key+"/")

		got, err := repo.Request(t.Context(), key, "https://"+key+"/", true, testDoneTTL, testFailedTTL)
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != rss.LookupPending {
			t.Errorf("status = %q; want pending", got.Status)
		}
		if p := lookupPriority(t, db, key); p != 0 {
			t.Errorf("priority = %d; want 0", p)
		}
	})

	t.Run("a running seed lookup is left as it is", func(t *testing.T) {
		key := newLookupKey(t, repo)
		execSQL(t, repo, `INSERT INTO lookups (site_key, url, priority, status, started_at) VALUES ($1, $2, 1, 'running', now())`, key, "https://"+key+"/")

		if _, err := repo.Request(t.Context(), key, "https://"+key+"/", true, testDoneTTL, testFailedTTL); err != nil {
			t.Fatal(err)
		}
		if p := lookupPriority(t, db, key); p != 1 {
			t.Errorf("priority = %d; want 1", p)
		}
	})
}

// Requires a migrated database; see psqltest.NewDB.
func TestLookupRepositoryClaimNext(t *testing.T) {
	db := psqltest.NewDB(t)
	repo := NewLookupRepository(db)

	t.Run("claims the oldest pending lookup", func(t *testing.T) {
		key := newLookupKey(t, repo)
		l, err := repo.Request(t.Context(), key, "https://"+key+"/", true, testDoneTTL, testFailedTTL)
		if err != nil {
			t.Fatalf("Request: %v", err)
		}
		// Other tests share the database, so make this row the oldest.
		execSQL(t, repo, `UPDATE lookups SET requested_at = '2000-01-01' WHERE id = $1`, l.ID)

		got, err := repo.ClaimNext(t.Context())
		if err != nil {
			t.Fatalf("ClaimNext: %v", err)
		}
		if got.ID != l.ID {
			t.Fatalf("claimed %q; want %q", got.ID, l.ID)
		}
		if got.Status != rss.LookupRunning || got.Attempts != 1 || got.StartedAt.IsZero() {
			t.Errorf("got %+v; want running with attempts 1 and started_at set", got)
		}
	})

	t.Run("readers' lookups before the seed list's, even older ones", func(t *testing.T) {
		seedKey, readerKey := newLookupKey(t, repo), newLookupKey(t, repo)
		execSQL(t, repo, `INSERT INTO lookups (site_key, url, priority, requested_at) VALUES ($1, $2, 1, '1999-01-01')`, seedKey, "https://"+seedKey+"/")
		execSQL(t, repo, `INSERT INTO lookups (site_key, url, priority, requested_at) VALUES ($1, $2, 0, '1999-06-01')`, readerKey, "https://"+readerKey+"/")

		got, err := repo.ClaimNext(t.Context())
		if err != nil {
			t.Fatalf("ClaimNext: %v", err)
		}
		if got.SiteKey != readerKey {
			t.Errorf("claimed %q; want the reader's %q", got.SiteKey, readerKey)
		}
	})

	t.Run("concurrent claims never return the same lookup", func(t *testing.T) {
		var ids []string
		for range 2 {
			key := newLookupKey(t, repo)
			l, err := repo.Request(t.Context(), key, "https://"+key+"/", true, testDoneTTL, testFailedTTL)
			if err != nil {
				t.Fatalf("Request: %v", err)
			}
			execSQL(t, repo, `UPDATE lookups SET requested_at = '2000-01-01' WHERE id = $1`, l.ID)
			ids = append(ids, l.ID)
		}

		var wg sync.WaitGroup
		got := make([]rss.Lookup, 2)
		errs := make([]error, 2)
		for i := range 2 {
			wg.Go(func() {
				got[i], errs[i] = repo.ClaimNext(t.Context())
			})
		}
		wg.Wait()

		for i, err := range errs {
			if err != nil {
				t.Fatalf("ClaimNext %d: %v", i, err)
			}
		}
		if got[0].ID == got[1].ID {
			t.Errorf("both claims returned %q", got[0].ID)
		}
		// Hand back anything claimed that this test didn't create, so other
		// tests' rows aren't left running.
		for _, l := range got {
			if l.ID != ids[0] && l.ID != ids[1] {
				execSQL(t, repo, `UPDATE lookups SET status = 'pending', attempts = attempts - 1, started_at = NULL WHERE id = $1`, l.ID)
			}
		}
	})
}

// Requires a migrated database; see psqltest.NewDB.
func TestLookupRepositoryFinishAndFail(t *testing.T) {
	db := psqltest.NewDB(t)
	repo := NewLookupRepository(db)

	newRunning := func(t *testing.T) rss.Lookup {
		t.Helper()
		key := newLookupKey(t, repo)
		l, err := repo.Request(t.Context(), key, "https://"+key+"/", true, testDoneTTL, testFailedTTL)
		if err != nil {
			t.Fatalf("Request: %v", err)
		}
		execSQL(t, repo, `UPDATE lookups SET status = 'running', started_at = now(), attempts = 1 WHERE id = $1`, l.ID)
		return l
	}

	t.Run("Finish with a site sets done and site_id", func(t *testing.T) {
		l := newRunning(t)
		siteID := newTestSite(t, repo.DB)
		if err := repo.Finish(t.Context(), l.ID, siteID); err != nil {
			t.Fatalf("Finish: %v", err)
		}
		got := getLookup(t, repo, l.ID)
		if got.Status != rss.LookupDone || got.SiteID != siteID || got.FinishedAt.IsZero() {
			t.Errorf("got %+v; want done with site_id %q and finished_at set", got, siteID)
		}
	})

	t.Run("Finish without a site keeps an existing site_id", func(t *testing.T) {
		l := newRunning(t)
		siteID := newTestSite(t, repo.DB)
		execSQL(t, repo, `UPDATE lookups SET site_id = $2, error = 'old' WHERE id = $1`, l.ID, siteID)
		if err := repo.Finish(t.Context(), l.ID, ""); err != nil {
			t.Fatalf("Finish: %v", err)
		}
		got := getLookup(t, repo, l.ID)
		if got.Status != rss.LookupDone || got.SiteID != siteID || got.Error != "" {
			t.Errorf("got %+v; want done with site_id %q kept and error cleared", got, siteID)
		}
	})

	t.Run("Finish without a site leaves site_id empty", func(t *testing.T) {
		l := newRunning(t)
		if err := repo.Finish(t.Context(), l.ID, ""); err != nil {
			t.Fatalf("Finish: %v", err)
		}
		if got := getLookup(t, repo, l.ID); got.Status != rss.LookupDone || got.SiteID != "" {
			t.Errorf("got %+v; want done without site_id", got)
		}
	})

	t.Run("Fail sets failed and the error", func(t *testing.T) {
		l := newRunning(t)
		if err := repo.Fail(t.Context(), l.ID, "fetch: timeout"); err != nil {
			t.Fatalf("Fail: %v", err)
		}
		got := getLookup(t, repo, l.ID)
		if got.Status != rss.LookupFailed || got.Error != "fetch: timeout" || got.FinishedAt.IsZero() {
			t.Errorf("got %+v; want failed with error and finished_at set", got)
		}
	})

	t.Run("Fail truncates long messages", func(t *testing.T) {
		l := newRunning(t)
		if err := repo.Fail(t.Context(), l.ID, strings.Repeat("é", maxErrorLen)); err != nil {
			t.Fatalf("Fail: %v", err)
		}
		if got := getLookup(t, repo, l.ID); len(got.Error) != maxErrorLen {
			t.Errorf("len(error) = %d; want %d", len(got.Error), maxErrorLen)
		}
	})

	// Postgres refuses invalid UTF-8 and NUL bytes in text, so a message
	// carrying a remote server's stray byte would fail the write that records
	// the failure.
	for _, msg := range []string{"fetch: bad \xff byte", "fetch: bad \x00 byte"} {
		t.Run(fmt.Sprintf("Fail stores %q", msg), func(t *testing.T) {
			l := newRunning(t)
			if err := repo.Fail(t.Context(), l.ID, msg); err != nil {
				t.Fatalf("Fail: %v", err)
			}
			if got := getLookup(t, repo, l.ID); got.Error != "fetch: bad � byte" {
				t.Errorf("error = %q; want the byte replaced", got.Error)
			}
		})
	}

	t.Run("missing ID returns ErrNoRecord", func(t *testing.T) {
		if err := repo.Finish(t.Context(), missingID, ""); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("Finish err = %v; want ErrNoRecord", err)
		}
		if err := repo.Fail(t.Context(), missingID, "x"); !errors.Is(err, rss.ErrNoRecord) {
			t.Errorf("Fail err = %v; want ErrNoRecord", err)
		}
	})
}

// Requires a migrated database; see psqltest.NewDB.
func TestLookupRepositoryResetStale(t *testing.T) {
	db := psqltest.NewDB(t)
	repo := NewLookupRepository(db)

	newRunning := func(t *testing.T, startedAt string, attempts int) string {
		t.Helper()
		key := newLookupKey(t, repo)
		l, err := repo.Request(t.Context(), key, "https://"+key+"/", true, testDoneTTL, testFailedTTL)
		if err != nil {
			t.Fatalf("Request: %v", err)
		}
		execSQL(t, repo, `UPDATE lookups SET status = 'running', started_at = `+startedAt+`, attempts = $2 WHERE id = $1`, l.ID, attempts)
		return l.ID
	}

	retry := newRunning(t, "now() - interval '10 minutes'", 1)
	giveUp := newRunning(t, "now() - interval '10 minutes'", 3)
	fresh := newRunning(t, "now() - interval '1 minute'", 1)

	n, err := repo.ResetStale(t.Context(), 5*time.Minute, 3)
	if err != nil {
		t.Fatalf("ResetStale: %v", err)
	}
	// Rows from other tests may also be reset, so only check a lower bound.
	if n < 2 {
		t.Errorf("ResetStale changed %d rows; want at least 2", n)
	}

	if got := getLookup(t, repo, retry); got.Status != rss.LookupPending || got.Attempts != 1 || !got.StartedAt.IsZero() {
		t.Errorf("retry: got %+v; want pending with attempts 1 and started_at cleared", got)
	}
	if got := getLookup(t, repo, giveUp); got.Status != rss.LookupFailed || got.Error == "" || got.FinishedAt.IsZero() {
		t.Errorf("give up: got %+v; want failed with an error and finished_at set", got)
	}
	if got := getLookup(t, repo, fresh); got.Status != rss.LookupRunning {
		t.Errorf("fresh: got %+v; want still running", got)
	}
}
