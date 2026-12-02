package admin

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/grodier/rss/internal/ingest"
	"github.com/grodier/rss/internal/rss"
	"github.com/grodier/rss/internal/seed"
)

// feedID and siteID are the UUIDs of the nth test feed and site.
func feedID(n int) string { return fmt.Sprintf("20000000-0000-4000-8000-%012d", n) }
func siteID(n int) string { return fmt.Sprintf("30000000-0000-4000-8000-%012d", n) }

// fakeFeeds is a FeedStore: ListFeeds returns rows, keeping the query it
// was asked; Feed and Site return feed and site when their IDs match; the
// actions record their calls and return err.
type fakeFeeds struct {
	mu      sync.Mutex
	rows    []rss.AdminFeedRow
	queries []rss.AdminFeedQuery
	counts  map[string]int
	counted []string
	feed    rss.AdminFeed
	site    rss.AdminSite
	err     error
	calls   []feedCall
	// seed is what SeedList returns, keeping the queries it was asked in
	// seedQueries; seedCounts is what CountSeed returns; and catalog is
	// what Catalog returns.
	seed        []rss.AdminSeedEntry
	seedQueries []rss.AdminSeedQuery
	seedCounts  map[string]int
	catalog     []rss.AdminCatalogSection
	// seedStatus is the status of the lookup QueueSeedLookup returns;
	// seedKeys are the site keys on the list, the others being
	// rss.ErrNoRecord; seedRetried is what RetrySeedLookups returns.
	seedStatus  rss.LookupStatus
	seedKeys    []string
	seedRetried int
	// seedAdded are the lines AddSeedSites was given, which it adds all
	// of, recording the call as "seed-add" with the source.
	seedAdded []seed.Line
	// sites is what ListSites returns, keeping the queries it was asked in
	// siteQueries; siteCounts is what CountSites returns, keeping the
	// searches in siteCounted.
	sites       []rss.AdminSiteRow
	siteQueries []rss.AdminSiteQuery
	siteCounts  map[string]int
	siteCounted []string
	// icon is what SiteIcon returns when its site ID matches.
	icon rss.SiteIcon
	// pick is what PickSites returns, keeping the queries it was asked in
	// pickQueries; pickCounts is what CountPick returns; picks and skips
	// are what SavePicks was given, which returns pickErr; skipped are the
	// feeds Unskip knows, the others being rss.ErrNoRecord.
	pick        []rss.AdminPickSite
	pickQueries []rss.AdminPickQuery
	pickCounts  map[string]int
	picks       []rss.DiscoverPick
	skips       []string
	pickErr     error
	skipped     []string
}

// feedCall is one action the store was asked to make.
type feedCall struct {
	Action, ID string
	By         rss.AuditActor
}

func (f *fakeFeeds) ListFeeds(_ context.Context, q rss.AdminFeedQuery) ([]rss.AdminFeedRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.queries = append(f.queries, q)
	return f.rows, nil
}

func (f *fakeFeeds) CountFeeds(_ context.Context, q string) (map[string]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.counted = append(f.counted, q)
	return f.counts, nil
}

func (f *fakeFeeds) ListSites(_ context.Context, q rss.AdminSiteQuery) ([]rss.AdminSiteRow, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.siteQueries = append(f.siteQueries, q)
	return f.sites, f.err
}

func (f *fakeFeeds) CountSites(_ context.Context, q string) (map[string]int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.siteCounted = append(f.siteCounted, q)
	return f.siteCounts, f.err
}

func (f *fakeFeeds) Feed(_ context.Context, id string) (rss.AdminFeed, error) {
	if id != f.feed.ID {
		return rss.AdminFeed{}, rss.ErrNoRecord
	}
	return f.feed, nil
}

func (f *fakeFeeds) Site(_ context.Context, id string) (rss.AdminSite, error) {
	if id != f.site.Site.ID {
		return rss.AdminSite{}, rss.ErrNoRecord
	}
	return f.site, nil
}

func (f *fakeFeeds) SiteIcon(_ context.Context, id string) (rss.SiteIcon, error) {
	if f.err != nil {
		return rss.SiteIcon{}, f.err
	}
	if id != f.icon.SiteID {
		return rss.SiteIcon{}, rss.ErrNoRecord
	}
	return f.icon, nil
}

func (f *fakeFeeds) call(action, id string, by rss.AuditActor) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, feedCall{action, id, by})
	return f.err
}

func (f *fakeFeeds) ResetBackoff(_ context.Context, id string, by rss.AuditActor) error {
	return f.call("reset", id, by)
}

func (f *fakeFeeds) ClearGone(_ context.Context, id string, by rss.AuditActor) error {
	return f.call("clear", id, by)
}

func (f *fakeFeeds) CheckIcon(_ context.Context, id string, by rss.AuditActor) error {
	return f.call("icon", id, by)
}

func (f *fakeFeeds) CheckForFeeds(_ context.Context, id string, by rss.AuditActor) (rss.Lookup, error) {
	return rss.Lookup{Status: rss.LookupPending}, f.call("lookup", id, by)
}

// testSections are the fake's Discover sections.
var testSections = []rss.Section{
	{ID: "40000000-0000-4000-8000-000000000001", Slug: "science", Name: "Science"},
	{ID: "40000000-0000-4000-8000-000000000002", Slug: "food", Name: "Food"},
	{ID: "40000000-0000-4000-8000-000000000003", Slug: "film-and-tv", Name: "Film and TV"},
}

func (f *fakeFeeds) DiscoverSections(context.Context) ([]rss.Section, error) {
	return testSections, nil
}

// SetDiscoverSection refuses to add a gone feed, as the repository does,
// then records the call as "discover:" and the section's ID.
func (f *fakeFeeds) SetDiscoverSection(_ context.Context, id, sectionID string, by rss.AuditActor) error {
	if sectionID != "" && !f.feed.GoneAt.IsZero() && f.feed.Section.ID != sectionID {
		return rss.ErrFeedGone
	}
	return f.call("discover:"+sectionID, id, by)
}

func (f *fakeFeeds) SeedList(_ context.Context, q rss.AdminSeedQuery) ([]rss.AdminSeedEntry, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seedQueries = append(f.seedQueries, q)
	return f.seed, f.err
}

func (f *fakeFeeds) CountSeed(context.Context) (map[string]int, error) {
	return f.seedCounts, f.err
}

// QueueSeedLookup returns rss.ErrNoRecord for a site key not in seedKeys;
// otherwise it records the call as "seed-lookup" with the site key, and
// returns a lookup with seedStatus, pending by default.
func (f *fakeFeeds) QueueSeedLookup(_ context.Context, siteKey string, by rss.AuditActor) (rss.Lookup, error) {
	if !slices.Contains(f.seedKeys, siteKey) {
		return rss.Lookup{}, rss.ErrNoRecord
	}
	status := f.seedStatus
	if status == "" {
		status = rss.LookupPending
	}
	return rss.Lookup{Status: status}, f.call("seed-lookup", siteKey, by)
}

// SeedOnList returns which of siteKeys are in seedKeys.
func (f *fakeFeeds) SeedOnList(_ context.Context, siteKeys []string) (map[string]bool, error) {
	out := map[string]bool{}
	for _, k := range siteKeys {
		if slices.Contains(f.seedKeys, k) {
			out[k] = true
		}
	}
	return out, f.err
}

func (f *fakeFeeds) AddSeedSites(_ context.Context, lines []seed.Line, source string, by rss.AuditActor) (int, error) {
	f.mu.Lock()
	f.seedAdded = append(f.seedAdded, lines...)
	f.mu.Unlock()
	return len(lines), f.call("seed-add", source, by)
}

// RetrySeedLookups records the call as "seed-retry" and returns
// seedRetried.
func (f *fakeFeeds) RetrySeedLookups(_ context.Context, by rss.AuditActor) (int, error) {
	return f.seedRetried, f.call("seed-retry", "", by)
}

func (f *fakeFeeds) Catalog(context.Context) ([]rss.AdminCatalogSection, error) {
	return f.catalog, f.err
}

// PickSites returns pick after the site q.After (nothing when it isn't
// one of them), at most q.Limit.
func (f *fakeFeeds) PickSites(_ context.Context, q rss.AdminPickQuery) ([]rss.AdminPickSite, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pickQueries = append(f.pickQueries, q)
	sites := f.pick
	if q.After != "" {
		i := slices.IndexFunc(sites, func(s rss.AdminPickSite) bool { return s.ID == q.After })
		sites = sites[i+1:]
		if i < 0 {
			sites = nil
		}
	}
	return sites[:min(len(sites), q.Limit)], f.err
}

func (f *fakeFeeds) CountPick(context.Context) (map[string]int, error) {
	return f.pickCounts, f.err
}

// SavePicks keeps picks and skips, records the call as "pick", and
// returns pickErr.
func (f *fakeFeeds) SavePicks(_ context.Context, picks []rss.DiscoverPick, skips []string, by rss.AuditActor) error {
	f.mu.Lock()
	f.picks, f.skips = picks, skips
	f.mu.Unlock()
	if err := f.call("pick", "", by); err != nil {
		return err
	}
	return f.pickErr
}

// Unskip returns rss.ErrNoRecord for a feed not in skipped; otherwise it
// records the call as "unskip".
func (f *fakeFeeds) Unskip(_ context.Context, id string, by rss.AuditActor) error {
	if !slices.Contains(f.skipped, id) {
		return rss.ErrNoRecord
	}
	return f.call("unskip", id, by)
}

// fakeRefresher returns res and err, keeping the feeds it refreshed and
// whether their context had a deadline.
type fakeRefresher struct {
	res         rss.FetchResult
	err         error
	refreshed   []string
	hadDeadline bool
}

func (f *fakeRefresher) Refresh(ctx context.Context, feed rss.Feed) (rss.FetchResult, error) {
	f.refreshed = append(f.refreshed, feed.ID)
	_, f.hadDeadline = ctx.Deadline()
	return f.res, f.err
}

// testFeed is feed 1 of site 1, failing with an error that's markup.
func testFeed() rss.AdminFeed {
	return rss.AdminFeed{
		AdminFeedRow: rss.AdminFeedRow{
			Feed: rss.Feed{
				ID: feedID(1), SiteID: siteID(1), Url: "https://example.com/feed.xml", Title: "Example feed",
				LastError: `<script>alert("feed")</script>`, ConsecutiveFailures: 4, PostsPerWeek: 2.25,
				Categories:  []string{"Tech", "<i>News</i>"},
				LastFetched: testNow.Add(-50 * time.Hour), LastAttempt: testNow.Add(-30 * time.Minute), NextFetch: testNow.Add(time.Hour),
			},
			SiteHost: "example.com", Subscribers: 1234,
		},
		Site:     rss.Site{ID: siteID(1), Host: "example.com", URL: "https://example.com/"},
		Articles: 42, EnrichJobs: 3,
	}
}

// testSite is site 1, with testFeed and a failed lookup whose error is
// markup.
func testSite() rss.AdminSite {
	return rss.AdminSite{
		Site: rss.Site{ID: siteID(1), Host: "example.com", URL: "https://example.com/"},
		Icon: rss.SiteDebug{IconNextCheckAt: testNow.Add(24 * time.Hour)},
		Lookup: rss.Lookup{ID: "l1", SiteKey: "example.com", Status: rss.LookupFailed,
			Error: `<img src=x onerror="lookup">`, Attempts: 2, RequestedAt: testNow.Add(-2 * time.Hour), FinishedAt: testNow.Add(-time.Hour)},
		Feeds: []rss.AdminFeedRow{testFeed().AdminFeedRow},
	}
}

// feedsServer returns a logged-in browser on a server with feeds, refresher
// and audit.
func feedsServer(t *testing.T, feeds *fakeFeeds, refresher *fakeRefresher, audit *fakeAudit) *browser {
	t.Helper()
	cfg := Config{Port: 4001, Env: "development", Version: "test", BaseURL: "http://localhost:4001", AppURL: testAppURL}
	s, _ := newTestServerWithAdminConfig(t, cfg, Services{Database: pinger{}, Feeds: feeds, Refresher: refresher, Audit: audit})
	return loggedIn(t, s)
}

func TestFeedsPageQuery(t *testing.T) {
	tests := []struct {
		query string
		want  rss.AdminFeedQuery
	}{
		{"", rss.AdminFeedQuery{Filter: rss.AdminFeedsFailing, Sort: rss.AdminFeedsBySubscribers}},
		{"?filter=gone", rss.AdminFeedQuery{Filter: rss.AdminFeedsGone, Sort: rss.AdminFeedsBySubscribers}},
		{"?filter=never-fetched", rss.AdminFeedQuery{Filter: rss.AdminFeedsNeverFetched, Sort: rss.AdminFeedsBySubscribers}},
		{"?filter=stale", rss.AdminFeedQuery{Filter: rss.AdminFeedsStale, Sort: rss.AdminFeedsBySubscribers}},
		{"?filter=no-subscribers", rss.AdminFeedQuery{Filter: rss.AdminFeedsNoSubscribers, Sort: rss.AdminFeedsBySubscribers}},
		{"?filter=all&sort=posts", rss.AdminFeedQuery{Filter: rss.AdminFeedsAll, Sort: rss.AdminFeedsByPosts}},
		{"?sort=failures", rss.AdminFeedQuery{Filter: rss.AdminFeedsFailing, Sort: rss.AdminFeedsByFailures}},
		{"?sort=last-success", rss.AdminFeedQuery{Filter: rss.AdminFeedsFailing, Sort: rss.AdminFeedsByLastSuccess}},
		// What the page doesn't offer is its default.
		{"?filter=bogus&sort=title", rss.AdminFeedQuery{Filter: rss.AdminFeedsFailing, Sort: rss.AdminFeedsBySubscribers}},
		{"?q=+lwn.net+", rss.AdminFeedQuery{Filter: rss.AdminFeedsFailing, Q: "lwn.net", Sort: rss.AdminFeedsBySubscribers}},
		{"?after=" + feedID(9), rss.AdminFeedQuery{Filter: rss.AdminFeedsFailing, Sort: rss.AdminFeedsBySubscribers, After: feedID(9)}},
	}
	feeds := &fakeFeeds{rows: []rss.AdminFeedRow{testFeed().AdminFeedRow}}
	b := feedsServer(t, feeds, &fakeRefresher{}, &fakeAudit{})
	for _, tt := range tests {
		rr := b.get(t, "/feeds"+tt.query)
		if rr.Code != http.StatusOK {
			t.Errorf("GET /feeds%s = %d, want 200", tt.query, rr.Code)
			continue
		}
		tt.want.Limit = feedsPageSize + 1
		if got := feeds.queries[len(feeds.queries)-1]; got != tt.want {
			t.Errorf("GET /feeds%s asked %+v, want %+v", tt.query, got, tt.want)
		}
	}

	if rr := b.get(t, "/feeds?after=nope"); rr.Code != http.StatusNotFound {
		t.Errorf("GET /feeds?after=nope = %d, want 404", rr.Code)
	}
	// A page after the last is missing.
	feeds.rows = nil
	if rr := b.get(t, "/feeds?after="+feedID(9)); rr.Code != http.StatusNotFound {
		t.Errorf("GET /feeds?after= past the end = %d, want 404", rr.Code)
	}
}

func TestFeedsPage(t *testing.T) {
	gone := testFeed().AdminFeedRow
	gone.ID, gone.Title, gone.ConsecutiveFailures, gone.GoneAt = feedID(2), "Gone feed", 0, testNow.Add(-24*time.Hour)
	feeds := &fakeFeeds{rows: []rss.AdminFeedRow{testFeed().AdminFeedRow, gone},
		counts: map[string]int{rss.AdminFeedsFailing: 1, rss.AdminFeedsGone: 1, rss.AdminFeedsAll: 1234}}
	b := feedsServer(t, feeds, &fakeRefresher{}, &fakeAudit{})

	rr := b.get(t, "/feeds?filter=all&q=example&sort=failures")
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /feeds = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		`<a href="/feeds" aria-current="page">Feeds</a>`,
		// The filters keep the search and order, with their counts (0 for
		// one the store didn't count); All is current.
		`<a href="/feeds?filter=gone&amp;q=example&amp;sort=failures">Gone <span class="seg-count">1</span></a>`,
		`<a href="/feeds?filter=stale&amp;q=example&amp;sort=failures">Stale <span class="seg-count">0</span></a>`,
		`<a href="/feeds?filter=all&amp;q=example&amp;sort=failures" aria-current="page">All <span class="seg-count">1,234</span></a>`,
		// Sortable headers keep the filter and search; Problem, which sorts
		// by failures, is current.
		`<th scope="col" aria-sort="descending"><a href="/feeds?filter=all&amp;q=example&amp;sort=failures">Problem <span aria-hidden="true">↓</span></a></th>`,
		`<a href="/feeds?filter=all&amp;q=example&amp;sort=last-success">Last success</a>`,
		`<a href="/feeds?filter=all&amp;q=example">Subscribers</a>`,
		`<th scope="col">Next fetch</th>`,
		// The rows: the problem in words, its error escaped; a late last
		// success in bold, relative, with its UTC time on hover.
		// The host links to its site's page.
		`<a href="/feeds/` + feedID(1) + `">Example feed</a><small><a href="/sites/` + siteID(1) + `">example.com</a></small>`,
		`<span class="problem problem-bad" title="&lt;script&gt;alert(&#34;feed&#34;)&lt;/script&gt;"><strong>Failing 4×</strong><span class="problem-detail"> · &lt;script&gt;alert(&#34;feed&#34;)&lt;/script&gt;</span></span>`,
		`<strong>Gone since 8 Nov 2026</strong>`,
		`1,234`, `2.2`,
		`class="late" datetime="2026-11-07T10:00:00Z" title="2026-11-07 10:00 UTC">2 days ago</time>`,
		`title="2026-11-09 13:00 UTC">in 1 h</time>`,
		`value="example"`, `<a class="btn btn-sm" href="/feeds?filter=all&amp;sort=failures">Clear</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("GET /feeds lacks %s", want)
		}
	}
	if strings.Contains(body, ">Next<") {
		t.Error("GET /feeds with one page offers Next")
	}
	if strings.Contains(body, "<script>alert") {
		t.Error("GET /feeds renders an error as markup")
	}
	// The counts are of the feeds the search matches.
	if got := feeds.counted[len(feeds.counted)-1]; got != "example" {
		t.Errorf("counted feeds matching %q, want %q", got, "example")
	}

	// Last success sorts oldest first.
	body = b.get(t, "/feeds?sort=last-success").Body.String()
	if !strings.Contains(body, `aria-sort="ascending"><a href="/feeds?sort=last-success">Last success <span aria-hidden="true">↑</span>`) {
		t.Error("Last success isn't marked as sorting ascending")
	}

	// A full page links to the next, after its last row.
	feeds.rows = nil
	for i := range feedsPageSize + 1 {
		row := testFeed().AdminFeedRow
		row.ID = feedID(100 + i)
		feeds.rows = append(feeds.rows, row)
	}
	body = b.get(t, "/feeds?filter=stale").Body.String()
	if want := `<a class="btn btn-sm" href="/feeds?after=` + feedID(100+feedsPageSize-1) + `&amp;filter=stale">Next</a>`; !strings.Contains(body, want) {
		t.Errorf("a full page lacks %s", want)
	}
	if strings.Contains(body, feedID(100+feedsPageSize)) {
		t.Error("a full page shows the row past it")
	}

	feeds.rows = nil
	for query, want := range map[string]string{"": "No feeds here.", "?q=nothing": "No feeds here match “nothing”."} {
		if body := b.get(t, "/feeds"+query).Body.String(); !strings.Contains(body, want) {
			t.Errorf("GET /feeds%s lacks %q", query, want)
		}
	}
}

func TestFeedAndSitePagesEscape(t *testing.T) {
	b := feedsServer(t, &fakeFeeds{feed: testFeed(), site: testSite()}, &fakeRefresher{}, &fakeAudit{})

	rr := b.get(t, "/feeds/"+feedID(1))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /feeds/{id} = %d, want 200", rr.Code)
	}
	body := rr.Body.String()
	for _, want := range []string{
		`<h1>Example feed</h1>`,
		// Its site is in the breadcrumbs, so the subtitle is its URL.
		`<p><code>https://example.com/feed.xml</code></p>`,
		`<section class="admin-section health health-bad"`, `<h2 id="health-heading" class="health-title">Failing 4×</h2>`,
		`Last success 2 days ago, last try 30 min ago; next try in 1 h.`,
		`<pre class="health-error"><code>&lt;script&gt;alert(&#34;feed&#34;)&lt;/script&gt;</code></pre>`,
		`href="` + testAppURL + `/feeds/` + feedID(1) + `">In the reader</a>`,
		`href="/audit?target_id=` + feedID(1) + `&amp;target_type=feed">History</a>`,
		`/feeds/` + feedID(1) + `/refresh`, `/feeds/` + feedID(1) + `/reset-backoff`,
		`<dd>1,234</dd>`, `<dd>42</dd>`, `<dd>2.2</dd>`,
		`<tr><th scope="row">Categories</th><td class="wrap">Tech, &lt;i&gt;News&lt;/i&gt;</td></tr>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("feed page lacks %s", want)
		}
	}
	if strings.Contains(body, "<script>alert") {
		t.Error("feed page renders last_error as markup")
	}
	if strings.Contains(body, "<i>News</i>") {
		t.Error("feed page renders a category as markup")
	}
	// Clear gone only for a gone feed.
	if strings.Contains(body, "/clear-gone") {
		t.Error("feed page offers Clear gone for a feed that isn't gone")
	}

	rr = b.get(t, "/sites/"+siteID(1))
	if rr.Code != http.StatusOK {
		t.Fatalf("GET /sites/{id} = %d, want 200", rr.Code)
	}
	body = rr.Body.String()
	for _, want := range []string{
		`<h1>example.com</h1>`,
		// A site's page is under Sites, and its feeds' hosts, its own,
		// aren't links.
		`<a href="/sites" aria-current="page">Sites</a>`,
		`<a href="/feeds/` + feedID(1) + `">Example feed</a><small>example.com</small>`,
		`<code>&lt;img src=x onerror=&#34;lookup&#34;&gt;</code>`,
		`<section class="admin-section health health-bad" aria-labelledby="lookup-heading">`,
		`<p class="health-line">Failed 1 h ago after 2 attempts.</p>`,
		`<a href="/feeds/` + feedID(1) + `">Example feed</a>`,
		`No icon.`, `Next check in 24 h.`, `2026-11-10 12:00`,
		// No icon: an empty tile.
		`<span class="site-icon site-icon-lg"></span>`,
		`/sites/` + siteID(1) + `/lookup`, `/sites/` + siteID(1) + `/check-icon`,
		`href="` + testAppURL + `/sites/` + siteID(1) + `">In the reader</a>`,
	} {
		if !strings.Contains(body, want) {
			t.Errorf("site page lacks %s", want)
		}
	}
	if strings.Contains(body, "<img src=x") {
		t.Error("site page renders the lookup's error as markup")
	}

	for _, path := range []string{"/feeds/nope", "/feeds/" + feedID(2), "/sites/nope", "/sites/" + siteID(2)} {
		if rr := b.get(t, path); rr.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, rr.Code)
		}
	}
}

// TestBreadcrumbs checks a feed's page sits under its site's, and a site's
// under Sites, with the page itself current and unlinked and every label
// escaped.
func TestBreadcrumbs(t *testing.T) {
	trail := func(steps ...string) string {
		return `<ol>` + strings.Join(steps, "") + `</ol>`
	}
	untitled := testFeed()
	untitled.Title = ""
	markup := testFeed()
	markup.Title = `<b>Food</b>`
	markup.Site.Host = `"><i>x</i>`
	tests := []struct {
		name string
		feed rss.AdminFeed
		path string
		want string
	}{
		{"feed", testFeed(), "/feeds/" + feedID(1), trail(
			`<li><a href="/sites">Sites</a></li>`,
			`<li><a href="/sites/`+siteID(1)+`">example.com</a></li>`,
			`<li><span aria-current="page">Example feed</span></li>`)},
		{"feed without a title", untitled, "/feeds/" + feedID(1), trail(
			`<li><a href="/sites">Sites</a></li>`,
			`<li><a href="/sites/`+siteID(1)+`">example.com</a></li>`,
			`<li><span aria-current="page">Feed</span></li>`)},
		{"feed with markup", markup, "/feeds/" + feedID(1), trail(
			`<li><a href="/sites">Sites</a></li>`,
			`<li><a href="/sites/`+siteID(1)+`">&#34;&gt;&lt;i&gt;x&lt;/i&gt;</a></li>`,
			`<li><span aria-current="page">&lt;b&gt;Food&lt;/b&gt;</span></li>`)},
		{"site", testFeed(), "/sites/" + siteID(1), trail(
			`<li><a href="/sites">Sites</a></li>`,
			`<li><span aria-current="page">example.com</span></li>`)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := feedsServer(t, &fakeFeeds{feed: tt.feed, site: testSite()}, &fakeRefresher{}, &fakeAudit{})
			rr := b.get(t, tt.path)
			if rr.Code != http.StatusOK {
				t.Fatalf("GET %s = %d, want 200", tt.path, rr.Code)
			}
			body := rr.Body.String()
			if !strings.Contains(body, `<nav class="breadcrumbs" aria-label="Breadcrumb">`) || !strings.Contains(body, tt.want) {
				t.Errorf("GET %s lacks the breadcrumbs\n%s", tt.path, tt.want)
			}
			if strings.Contains(body, "<b>Food") || strings.Contains(body, "<i>x") {
				t.Errorf("GET %s renders a breadcrumb as markup", tt.path)
			}
		})
	}
}

func TestFeedAndSiteActions(t *testing.T) {
	goneFeed := testFeed()
	goneFeed.GoneAt = testNow
	tests := []struct {
		name  string
		feed  rss.AdminFeed
		path  string
		back  string
		call  string // the store's action, "" for none
		flash string
	}{
		{"reset backoff", testFeed(), "/feeds/" + feedID(1) + "/reset-backoff", "/feeds/" + feedID(1), "reset", "Reset its backoff"},
		{"clear gone", goneFeed, "/feeds/" + feedID(1) + "/clear-gone", "/feeds/" + feedID(1), "clear", "Cleared gone"},
		{"clear gone, not gone", testFeed(), "/feeds/" + feedID(1) + "/clear-gone", "/feeds/" + feedID(1), "", "This feed isn't marked gone."},
		{"check for new feeds", testFeed(), "/sites/" + siteID(1) + "/lookup", "/sites/" + siteID(1), "lookup", "Queued a lookup of example.com"},
		{"check the icon", testFeed(), "/sites/" + siteID(1) + "/check-icon", "/sites/" + siteID(1), "icon", "The icon is checked again"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			feeds := &fakeFeeds{feed: tt.feed, site: testSite()}
			b := feedsServer(t, feeds, &fakeRefresher{}, &fakeAudit{})

			rr := b.post(t, tt.path, nil)
			if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != tt.back {
				t.Fatalf("POST %s = %d to %q, want 303 to %s", tt.path, rr.Code, rr.Header().Get("Location"), tt.back)
			}
			if tt.call == "" {
				if len(feeds.calls) != 0 {
					t.Errorf("store asked %+v, want nothing", feeds.calls)
				}
			} else {
				id := feedID(1)
				if strings.HasPrefix(tt.path, "/sites/") {
					id = siteID(1)
				}
				// The store records the action with who asked.
				if len(feeds.calls) != 1 || feeds.calls[0].Action != tt.call || feeds.calls[0].ID != id ||
					feeds.calls[0].By.AdminEmail != testEmail || feeds.calls[0].By.Via != rss.AuditViaWeb {
					t.Errorf("store asked %+v, want %s of %s by the test admin from the web", feeds.calls, tt.call, id)
				}
			}
			if body := b.get(t, tt.back).Body.String(); !strings.Contains(body, html.EscapeString(tt.flash)) {
				t.Errorf("%s lacks the flash %q", tt.back, tt.flash)
			}
		})
	}

	// An action on what doesn't exist is a 404, and on a store's error a
	// 500.
	b := feedsServer(t, &fakeFeeds{feed: testFeed(), site: testSite(), err: errors.New("boom")}, &fakeRefresher{}, &fakeAudit{})
	for _, path := range []string{"/feeds/" + feedID(2) + "/reset-backoff", "/sites/" + siteID(2) + "/lookup", "/feeds/nope/clear-gone"} {
		if rr := b.post(t, path, nil); rr.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, rr.Code)
		}
	}
	for _, path := range []string{"/feeds/" + feedID(1) + "/reset-backoff", "/sites/" + siteID(1) + "/check-icon"} {
		if rr := b.post(t, path, nil); rr.Code != http.StatusInternalServerError {
			t.Errorf("POST %s with a failing store = %d, want 500", path, rr.Code)
		}
	}
}

// TestOwnedFeedAndInternalSite checks that a reader's newsletter feed, and the
// newsletters' internal site, which the store returns as rss.ErrNoRecord
// (psql's AdminFeedRepository.Feed and Site), are a 404 for the page and
// every action, which runs nothing and records nothing.
func TestOwnedFeedAndInternalSite(t *testing.T) {
	feeds := &fakeFeeds{feed: testFeed(), site: testSite()}
	refresher, audit := &fakeRefresher{}, &fakeAudit{}
	b := feedsServer(t, feeds, refresher, audit)
	loggedIn := len(audit.events) // the login's
	owned, internal := "/feeds/"+feedID(3), "/sites/"+siteID(3)

	for _, path := range []string{owned, internal} {
		if rr := b.get(t, path); rr.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d, want 404", path, rr.Code)
		}
	}
	for _, path := range []string{owned + "/refresh", owned + "/reset-backoff", owned + "/clear-gone", owned + "/discover", internal + "/lookup", internal + "/check-icon"} {
		if rr := b.post(t, path, url.Values{"section": {testSections[0].ID}}); rr.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, rr.Code)
		}
	}
	if len(feeds.calls) != 0 || len(refresher.refreshed) != 0 || len(audit.events) != loggedIn {
		t.Errorf("store asked %+v, refreshed %v, recorded %+v; want nothing", feeds.calls, refresher.refreshed, audit.events[loggedIn:])
	}
}

func TestFeedRefresh(t *testing.T) {
	tests := []struct {
		name    string
		res     rss.FetchResult
		err     error
		flash   string
		outcome map[string]any
	}{
		{"saved", rss.FetchResult{New: 2, Updated: 1}, nil, "Refreshed: 2 new articles, 1 updated.",
			map[string]any{"outcome": "saved", "new": 2, "updated": 1}},
		{"not modified", rss.FetchResult{NotModified: true}, nil, "Refreshed: not modified since the last fetch.",
			map[string]any{"outcome": "not_modified"}},
		{"gone", rss.FetchResult{}, fmt.Errorf("%w: status 410", ingest.ErrGone), "The feed answered 410 Gone, so it's marked gone.",
			map[string]any{"outcome": "gone"}},
		{"failed", rss.FetchResult{}, fmt.Errorf("%w: status 500", ingest.ErrUnreachable), "The refresh failed: ingest: feed unreachable: status 500",
			map[string]any{"outcome": "failed", "error": "ingest: feed unreachable: status 500"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			refresher := &fakeRefresher{res: tt.res, err: tt.err}
			audit := &fakeAudit{}
			b := feedsServer(t, &fakeFeeds{feed: testFeed()}, refresher, audit)

			rr := b.post(t, "/feeds/"+feedID(1)+"/refresh", nil)
			if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/feeds/"+feedID(1) {
				t.Fatalf("POST refresh = %d to %q, want 303 to the feed", rr.Code, rr.Header().Get("Location"))
			}
			if len(refresher.refreshed) != 1 || refresher.refreshed[0] != feedID(1) || !refresher.hadDeadline {
				t.Errorf("refreshed %v (deadline %t), want the feed, with a deadline", refresher.refreshed, refresher.hadDeadline)
			}
			if body := b.get(t, "/feeds/"+feedID(1)).Body.String(); !strings.Contains(body, html.EscapeString(tt.flash)) {
				t.Errorf("feed page lacks the flash %q", tt.flash)
			}

			var entry *rss.AuditEvent
			for i, e := range audit.events {
				if e.Action == "feed.refresh" {
					entry = &audit.events[i]
				}
			}
			if entry == nil {
				t.Fatal("no feed.refresh in the audit log")
			}
			if entry.TargetType != "feed" || entry.TargetID != feedID(1) || entry.AdminEmail != testEmail {
				t.Errorf("audit entry = %+v, want the feed, by the test admin", entry)
			}
			if fmt.Sprint(entry.After) != fmt.Sprint(tt.outcome) {
				t.Errorf("audit entry's outcome = %v, want %v", entry.After, tt.outcome)
			}
		})
	}

	t.Run("gone feed", func(t *testing.T) {
		feed := testFeed()
		feed.GoneAt = testNow
		refresher := &fakeRefresher{}
		b := feedsServer(t, &fakeFeeds{feed: feed}, refresher, &fakeAudit{})
		if rr := b.post(t, "/feeds/"+feedID(1)+"/refresh", nil); rr.Code != http.StatusSeeOther {
			t.Fatalf("POST refresh of a gone feed = %d, want 303", rr.Code)
		}
		if len(refresher.refreshed) != 0 {
			t.Error("a gone feed was refreshed")
		}
		if body := b.get(t, "/feeds/"+feedID(1)).Body.String(); !strings.Contains(body, "This feed is marked gone: clear it first.") {
			t.Error("feed page lacks the gone flash")
		}
	})

	t.Run("store error", func(t *testing.T) {
		b := feedsServer(t, &fakeFeeds{feed: testFeed()}, &fakeRefresher{err: errors.New("database down")}, &fakeAudit{})
		if rr := b.post(t, "/feeds/"+feedID(1)+"/refresh", nil); rr.Code != http.StatusInternalServerError {
			t.Errorf("POST refresh with a failing store = %d, want 500", rr.Code)
		}
	})

	t.Run("audit fails", func(t *testing.T) {
		audit := &fakeAudit{}
		b := feedsServer(t, &fakeFeeds{feed: testFeed()}, &fakeRefresher{}, audit)
		audit.err = errors.New("audit down")
		if rr := b.post(t, "/feeds/"+feedID(1)+"/refresh", nil); rr.Code != http.StatusInternalServerError {
			t.Errorf("POST refresh that can't be recorded = %d, want 500", rr.Code)
		}
	})
}

func TestProblemOf(t *testing.T) {
	tests := []struct {
		name string
		feed rss.Feed
		want feedProblem
	}{
		{"gone, whatever else", rss.Feed{GoneAt: testNow, ConsecutiveFailures: 5, LastError: "status 410"},
			feedProblem{Text: "Gone since 9 Nov 2026", Bad: true}},
		{"failing", rss.Feed{ConsecutiveFailures: rss.AdminFailingAfter, LastError: "status 503", LastFetched: testNow},
			feedProblem{Text: "Failing 3×", Detail: "status 503", Bad: true}},
		{"failed, under the threshold", rss.Feed{ConsecutiveFailures: 2, LastError: "status 500", LastFetched: testNow},
			feedProblem{Text: "Failed 2×", Detail: "status 500"}},
		{"never fetched", rss.Feed{}, feedProblem{Text: "Never fetched"}},
		{"failing, never fetched", rss.Feed{ConsecutiveFailures: 4, LastError: "x"},
			feedProblem{Text: "Failing 4×", Detail: "x", Bad: true}},
		{"fine", rss.Feed{LastFetched: testNow}, feedProblem{}},
	}
	for _, tt := range tests {
		if got := problemOf(rss.AdminFeedRow{Feed: tt.feed}); got != tt.want {
			t.Errorf("%s: problemOf = %+v, want %+v", tt.name, got, tt.want)
		}
	}
}

func TestIsLate(t *testing.T) {
	old := testNow.Add(-rss.AdminStaleAfter - time.Minute)
	tests := []struct {
		name string
		row  rss.AdminFeedRow
		want bool
	}{
		{"subscribed, over a day", rss.AdminFeedRow{Feed: rss.Feed{LastFetched: old}, Subscribers: 1}, true},
		{"subscribed, under a day", rss.AdminFeedRow{Feed: rss.Feed{LastFetched: testNow.Add(-time.Hour)}, Subscribers: 1}, false},
		{"no subscribers", rss.AdminFeedRow{Feed: rss.Feed{LastFetched: old}}, false},
		{"gone", rss.AdminFeedRow{Feed: rss.Feed{LastFetched: old, GoneAt: testNow}, Subscribers: 1}, false},
		{"never fetched", rss.AdminFeedRow{Subscribers: 1}, false},
	}
	for _, tt := range tests {
		if got := isLate(tt.row, testNow); got != tt.want {
			t.Errorf("%s: isLate = %t, want %t", tt.name, got, tt.want)
		}
	}
}

func TestAgo(t *testing.T) {
	tests := []struct {
		d    time.Duration
		want string
	}{
		{-30 * time.Second, "just now"},
		{30 * time.Second, "just now"},
		{-36 * time.Minute, "36 min ago"},
		{-time.Hour, "1 h ago"},
		{-47 * time.Hour, "47 h ago"},
		{-50 * time.Hour, "2 days ago"},
		{3 * time.Hour, "in 3 h"},
		{6 * 24 * time.Hour, "in 6 days"},
	}
	for _, tt := range tests {
		if got := ago(testNow, testNow.Add(tt.d)); got != tt.want {
			t.Errorf("ago(%v) = %q, want %q", tt.d, got, tt.want)
		}
	}
}

func TestLookupSummary(t *testing.T) {
	hourAgo := testNow.Add(-time.Hour)
	tests := []struct {
		lookup rss.Lookup
		want   feedProblem
	}{
		{rss.Lookup{}, feedProblem{Text: "No lookup of this site yet."}},
		{rss.Lookup{ID: "l", Status: rss.LookupPending, RequestedAt: hourAgo}, feedProblem{Text: "Waiting to run, asked for 1 h ago."}},
		{rss.Lookup{ID: "l", Status: rss.LookupRunning, StartedAt: hourAgo, Attempts: 2}, feedProblem{Text: "Running, started 1 h ago (2 attempts)."}},
		{rss.Lookup{ID: "l", Status: rss.LookupDone, FinishedAt: hourAgo, Attempts: 1, SiteID: "s"}, feedProblem{Text: "Done 1 h ago, found feeds (1 attempt)."}},
		{rss.Lookup{ID: "l", Status: rss.LookupDone, FinishedAt: hourAgo, Attempts: 1}, feedProblem{Text: "Done 1 h ago, found no feeds (1 attempt)."}},
		{rss.Lookup{ID: "l", Status: rss.LookupFailed, FinishedAt: hourAgo, Attempts: 3, Error: "boom"}, feedProblem{Text: "Failed 1 h ago after 3 attempts.", Detail: "boom", Bad: true}},
	}
	for _, tt := range tests {
		if got := lookupSummary(tt.lookup, testNow); got != tt.want {
			t.Errorf("lookupSummary(%s) = %+v, want %+v", tt.lookup.Status, got, tt.want)
		}
	}
}

// TestFeedPageStates checks the feed page's status panel in the states
// the failing testFeed doesn't cover: its heading and line, and which
// actions it offers.
func TestFeedPageStates(t *testing.T) {
	late, fine, gone, never := testFeed(), testFeed(), testFeed(), testFeed()
	for _, f := range []*rss.AdminFeed{&late, &fine, &gone, &never} {
		f.ConsecutiveFailures, f.LastError = 0, ""
	}
	fine.LastFetched = testNow.Add(-36 * time.Minute)
	gone.GoneAt, gone.LastError = testNow.Add(-24*time.Hour), "status 410"
	never.LastFetched, never.LastAttempt = time.Time{}, time.Time{}
	never.Categories = nil
	tests := []struct {
		name          string
		feed          rss.AdminFeed
		want          []string
		refresh, gone bool
	}{
		{"late", late, []string{`class="health-title">Last fetched 2 days ago</h2>`, `Last success 2 days ago; next fetch in 1 h.`}, true, false},
		{"fine", fine, []string{`class="health-title">Fetching normally</h2>`, `Last success 36 min ago; next fetch in 1 h.`}, true, false},
		{"gone", gone, []string{`health-bad`, `class="health-title">Gone since 8 Nov 2026</h2>`, `It answered 410 Gone on 2026-11-08 12:00 UTC, so it isn’t fetched any more. Its last success was 2 days ago.`}, false, true},
		{"never fetched", never, []string{`class="health-title">Never fetched</h2>`, `No fetch has worked yet, and none has been tried. Next try in 1 h.`,
			`<tr><th scope="row">Categories</th><td class="wrap">None</td></tr>`}, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := feedsServer(t, &fakeFeeds{feed: tt.feed}, &fakeRefresher{}, &fakeAudit{})
			body := b.get(t, "/feeds/"+feedID(1)).Body.String()
			for _, want := range tt.want {
				if !strings.Contains(body, want) {
					t.Errorf("feed page lacks %s", want)
				}
			}
			if strings.Contains(body, "health-error") {
				t.Error("feed page shows an error with no failures")
			}
			if strings.Contains(body, "/reset-backoff") {
				t.Error("feed page offers Reset backoff with no failures")
			}
			if got := strings.Contains(body, "/refresh"); got != tt.refresh {
				t.Errorf("offers Refresh now = %t, want %t", got, tt.refresh)
			}
			if got := strings.Contains(body, "/clear-gone"); got != tt.gone {
				t.Errorf("offers Clear gone = %t, want %t", got, tt.gone)
			}
		})
	}
}

func TestFeedDiscoverPanel(t *testing.T) {
	science, food := testSections[0], testSections[1]
	inFood := testFeed()
	inFood.Section = food
	tests := []struct {
		name string
		feed rss.AdminFeed
		want []string
	}{
		{"not in Discover", testFeed(), []string{
			`<h2 id="discover-heading" class="health-title">Not in Discover</h2>`,
			`<option value="">Not in Discover</option>`,
		}},
		{"in Discover", inFood, []string{
			`<h2 id="discover-heading" class="health-title">In Discover under Food</h2>`,
			`<option value="` + food.ID + `" selected>Food</option>`,
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := feedsServer(t, &fakeFeeds{feed: tt.feed}, &fakeRefresher{}, &fakeAudit{})
			body := b.get(t, "/feeds/"+feedID(1)).Body.String()
			for _, want := range append(tt.want, `action="/feeds/`+feedID(1)+`/discover"`, `<option value="`+science.ID+`">Science</option>`) {
				if !strings.Contains(body, want) {
					t.Errorf("feed page lacks %s", want)
				}
			}
			if strings.Count(body, " selected>") > 1 {
				t.Error("feed page selects more than one section")
			}
		})
	}

	// The site page's feed table names each feed's section.
	site := testSite()
	site.Feeds[0].Section = food
	b := feedsServer(t, &fakeFeeds{site: site}, &fakeRefresher{}, &fakeAudit{})
	if body := b.get(t, "/sites/"+siteID(1)).Body.String(); !strings.Contains(body, `<small>example.com · Discover: Food</small>`) {
		t.Error("site page doesn't name its feed's Discover section")
	}
}

func TestFeedDiscover(t *testing.T) {
	science, food := testSections[0], testSections[1]
	gone := testFeed()
	gone.GoneAt = testNow
	goneInFood := gone
	goneInFood.Section = food
	tests := []struct {
		name    string
		feed    rss.AdminFeed
		section string
		call    string // the store's action, "" for none
		flash   string // after the redirect; "" when the form is shown again with 422
		error   string
	}{
		{"set", testFeed(), science.ID, "discover:" + science.ID, "In Discover under Science.", ""},
		{"remove", testFeed(), "", "discover:", "Not in Discover.", ""},
		{"unknown section", testFeed(), "40000000-0000-4000-8000-000000000099", "", "", "Choose one of the sections."},
		{"a section's name", testFeed(), "Science", "", "", "Choose one of the sections."},
		{"gone", gone, science.ID, "", "", "This feed is gone, so it can&#39;t be in Discover."},
		{"gone, taken out", goneInFood, "", "discover:", "Not in Discover.", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			feeds := &fakeFeeds{feed: tt.feed}
			b := feedsServer(t, feeds, &fakeRefresher{}, &fakeAudit{})
			path := "/feeds/" + feedID(1) + "/discover"

			rr := b.post(t, path, url.Values{"section": {tt.section}})
			if tt.flash == "" {
				if rr.Code != http.StatusUnprocessableEntity {
					t.Fatalf("POST %s = %d, want 422", path, rr.Code)
				}
				body := rr.Body.String()
				for _, want := range []string{`<p class="error" id="section-error">` + tt.error, `aria-invalid="true"`} {
					if !strings.Contains(body, want) {
						t.Errorf("422 page lacks %s", want)
					}
				}
			} else {
				if rr.Code != http.StatusSeeOther || rr.Header().Get("Location") != "/feeds/"+feedID(1) {
					t.Fatalf("POST %s = %d to %q, want 303 back to the feed", path, rr.Code, rr.Header().Get("Location"))
				}
				if body := b.get(t, "/feeds/"+feedID(1)).Body.String(); !strings.Contains(body, tt.flash) {
					t.Errorf("feed page lacks the flash %q", tt.flash)
				}
			}
			// The store records the change with who made it.
			var calls []string
			for _, c := range feeds.calls {
				calls = append(calls, c.Action)
				if c.ID != feedID(1) || c.By.AdminEmail != testEmail || c.By.Via != rss.AuditViaWeb {
					t.Errorf("store asked %+v, want the feed by the test admin from the web", c)
				}
			}
			if want := []string{tt.call}; tt.call == "" && len(calls) != 0 || tt.call != "" && !slices.Equal(calls, want) {
				t.Errorf("store asked %v, want %q", calls, tt.call)
			}
		})
	}

	b := feedsServer(t, &fakeFeeds{feed: testFeed(), err: errors.New("boom")}, &fakeRefresher{}, &fakeAudit{})
	for _, path := range []string{"/feeds/" + feedID(2) + "/discover", "/feeds/nope/discover"} {
		if rr := b.post(t, path, url.Values{"section": {testSections[0].ID}}); rr.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404", path, rr.Code)
		}
	}
	if rr := b.post(t, "/feeds/"+feedID(1)+"/discover", url.Values{"section": {testSections[0].ID}}); rr.Code != http.StatusInternalServerError {
		t.Errorf("POST with a failing store = %d, want 500", rr.Code)
	}
}
