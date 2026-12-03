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

// The tests in this file touch only their own readers' rows, so they're
// parallel. What an email becomes is decided by newsletter.Decide, tested
// in internal/newsletter; these give SaveNewsletter decisions directly and
// test what it stores.

// decision returns a decision for an issue of the newsletter keyed sender
// that may start its feed and sets its fields. Its external ID and
// view-online link are unique to the test run, so parallel tests' articles
// are never each other's copies.
func decision(sender, messageID string) rss.NewsletterDecision {
	unique := fmt.Sprintf("%s-%d", messageID, psqltest.Unique())
	link := "https://news.example.com/p/" + unique
	return rss.NewsletterDecision{
		Sender:      sender,
		StartsFeed:  true,
		FeedTitle:   "Example News",
		UpdatesFeed: true,
		Fields: rss.NewsletterFields{
			SenderAddress:       "hello@news.example.com",
			ReplyTo:             "editor@news.example.com",
			UnsubscribeURL:      "https://news.example.com/u/abc",
			UnsubscribeOneClick: true,
		},
		Note: `list-id="weekly.news.example.com" verdict=pass kind=newsletter to-reader=true`,
		Hold: rss.NewsletterHold{
			Kind:        rss.HeldOther,
			FromName:    "Example News",
			FromAddress: "hello@news.example.com",
			ConfirmKey:  "example.com",
			Reason:      "No unsubscribe header; verdict=pass",
		},
		Article: rss.Article{
			ExternalID:   "<" + unique + "@news.example.com>",
			URL:          link,
			CanonicalURL: link,
			Title:        "This week " + messageID,
			Content:      "<p>The issue's text.</p>",
		},
	}
}

// save calls SaveNewsletter with d received at at, failing the test on an
// error.
func save(t *testing.T, db *sql.DB, userID string, at time.Time, d rss.NewsletterDecision) rss.Outcome {
	t.Helper()
	d.Article.PublishedAt = at
	outcome, err := NewInboundRepository(db).SaveNewsletter(t.Context(), userID, d)
	if err != nil {
		t.Fatalf("SaveNewsletter: %v", err)
	}
	return outcome
}

// readerFeeds returns userID's newsletter feeds by sender key.
func readerFeeds(t *testing.T, db *sql.DB, userID string) map[string]rss.Feed {
	t.Helper()
	rows, err := db.Query(`SELECT `+feedColumns+` FROM feeds WHERE owner_id = $1`, userID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	feeds := map[string]rss.Feed{}
	for rows.Next() {
		f, err := scanFeed(rows)
		if err != nil {
			t.Fatal(err)
		}
		feeds[f.Sender] = f
	}
	return feeds
}

// feedArticles returns feedID's articles' titles, URLs, timeline positions
// and backlog flags, oldest first.
func feedArticles(t *testing.T, db *sql.DB, feedID string) (titles, urls []string, at []time.Time, backlog []bool) {
	t.Helper()
	rows, err := db.Query(`SELECT title, url, timeline_at, backlog FROM articles WHERE feed_id = $1 ORDER BY timeline_at, id`, feedID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var title, url string
		var ts time.Time
		var b bool
		if err := rows.Scan(&title, &url, &ts, &b); err != nil {
			t.Fatal(err)
		}
		titles, urls, at, backlog = append(titles, title), append(urls, url), append(at, ts), append(backlog, b)
	}
	return titles, urls, at, backlog
}

const weekly = "weekly.news.example.com"

func TestSaveNewsletterCreatesTheFeed(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)
	now := time.Now()

	if got := save(t, db, userID, now.Add(-time.Hour), decision(weekly, "a1")); got != rss.OutcomeNewsletter {
		t.Fatalf("first issue: outcome %q", got)
	}
	feeds := readerFeeds(t, db, userID)
	f, ok := feeds[weekly]
	if len(feeds) != 1 || !ok {
		t.Fatalf("feeds = %v, want one keyed by the decision's sender", feeds)
	}
	if f.Title != "Example News" || f.Url != "newsletter:"+f.ID || f.OwnerID != userID {
		t.Errorf("feed = title %q, url %q, owner %q", f.Title, f.Url, f.OwnerID)
	}
	var site string
	if err := db.QueryRow(`SELECT host FROM sites WHERE id = $1`, f.SiteID).Scan(&site); err != nil || site != rss.NewsletterSiteHost {
		t.Errorf("feed's site = %q (%v), want the newsletters' site", site, err)
	}
	if f.SenderAddress != "hello@news.example.com" || f.ReplyTo != "editor@news.example.com" ||
		f.UnsubscribeURL != "https://news.example.com/u/abc" || !f.UnsubscribeOneClick || f.Forwarded {
		t.Errorf("feed fields = %+v", f)
	}
	if !strings.HasSuffix(f.LastEmailNote, "sorted=new feed") {
		t.Errorf("note = %q, want it to say the email made the feed", f.LastEmailNote)
	}
	if subscriptionCount(t, db, userID, f.ID) != 1 {
		t.Error("the reader doesn't follow the new feed")
	}

	second := decision(weekly, "a2")
	second.Fields.Forwarded, second.Fields.UnsubscribeURL, second.Fields.UnsubscribeOneClick = true, "", false
	if got := save(t, db, userID, now, second); got != rss.OutcomeNewsletter {
		t.Fatalf("second issue: outcome %q", got)
	}
	if feeds := readerFeeds(t, db, userID); len(feeds) != 1 {
		t.Errorf("the second issue made another feed: %d feeds", len(feeds))
	}
	titles, urls, _, _ := feedArticles(t, db, f.ID)
	if len(titles) != 2 || titles[0] != "This week a1" || titles[1] != "This week a2" || urls[1] != second.Article.URL {
		t.Errorf("articles = %q %q, want both issues in order, with their links", titles, urls)
	}
	f = readerFeeds(t, db, userID)[weekly]
	if !f.Forwarded || f.UnsubscribeURL != "" || !strings.HasSuffix(f.LastEmailNote, "sorted=existing feed") {
		t.Errorf("after the second issue: forwarded %v, unsubscribe %q, note %q; want its fields", f.Forwarded, f.UnsubscribeURL, f.LastEmailNote)
	}
}

func TestSaveNewsletterKind(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)

	save(t, db, userID, time.Now(), decision(weekly, "k1"))
	f := readerFeeds(t, db, userID)[weekly]
	if f.Kind != rss.FeedKindNewsletter || !f.IsNewsletter() || !f.IsOwned() {
		t.Errorf("feed kind = %q (newsletter %v, owned %v), want a newsletter", f.Kind, f.IsNewsletter(), f.IsOwned())
	}
}

func TestSaveNewsletterPlacesAsNews(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)
	now := time.Now().Truncate(time.Microsecond)
	week := now.Add(-8 * 24 * time.Hour)

	save(t, db, userID, week, decision(weekly, "p1"))
	f := readerFeeds(t, db, userID)[weekly]
	// Nothing touched the feed since: saveArticles would place its next
	// save as a first save, backlog at its date.
	if _, err := db.Exec(`UPDATE feeds SET last_fetched_at = $2, last_attempt_at = $2 WHERE id = $1`, f.ID, week); err != nil {
		t.Fatal(err)
	}
	save(t, db, userID, now, decision(weekly, "p2"))

	titles, _, at, backlog := feedArticles(t, db, f.ID)
	if len(titles) != 2 {
		t.Fatalf("articles = %q", titles)
	}
	for i, want := range []time.Time{week, now} {
		if !at[i].Equal(want) || backlog[i] {
			t.Errorf("%s: placed at %v (backlog %v), want news at %v, the time received", titles[i], at[i], backlog[i], want)
		}
	}
}

func TestSaveNewsletterFutureReceivedAt(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)
	save(t, db, userID, time.Now().Add(24*time.Hour), decision(weekly, "fu1"))
	_, _, at, _ := feedArticles(t, db, readerFeeds(t, db, userID)[weekly].ID)
	if len(at) != 1 || at[0].After(time.Now()) {
		t.Errorf("placed at %v, want no later than now", at)
	}
}

func TestSaveNewsletterTwoReaders(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	a, b := newTestUser(t, db), newTestUser(t, db)
	save(t, db, a, time.Now(), decision(weekly, "t1"))
	save(t, db, b, time.Now(), decision(weekly, "t1"))

	fa, fb := readerFeeds(t, db, a)[weekly], readerFeeds(t, db, b)[weekly]
	if fa.ID == "" || fb.ID == "" || fa.ID == fb.ID {
		t.Errorf("feeds %q and %q, want one for each reader", fa.ID, fb.ID)
	}
}

func TestSaveNewsletterMuted(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)
	save(t, db, userID, time.Now(), decision(weekly, "m1"))
	f := readerFeeds(t, db, userID)[weekly]
	if err := NewSubscriptionRepository(db).Unsubscribe(t.Context(), userID, f.ID); err != nil {
		t.Fatal(err)
	}

	if got := save(t, db, userID, time.Now(), decision(weekly, "m2")); got != rss.OutcomeMuted {
		t.Errorf("outcome = %q, want muted", got)
	}
	if titles, _, _, _ := feedArticles(t, db, f.ID); len(titles) != 1 {
		t.Errorf("articles = %q, want the muted issue left out", titles)
	}
	if subscriptionCount(t, db, userID, f.ID) != 0 {
		t.Error("a muted newsletter was followed again")
	}
}

func TestSaveNewsletterConcurrentFirstIssues(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)

	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() {
			d := decision(weekly, fmt.Sprintf("c%d", i))
			d.Article.PublishedAt = time.Now()
			_, errs[i] = NewInboundRepository(db).SaveNewsletter(t.Context(), userID, d)
		})
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatalf("SaveNewsletter: %v", err)
		}
	}
	feeds := readerFeeds(t, db, userID)
	if len(feeds) != 1 {
		t.Fatalf("%d feeds, want one", len(feeds))
	}
	f := feeds[weekly]
	if titles, _, _, _ := feedArticles(t, db, f.ID); len(titles) != len(errs) {
		t.Errorf("articles = %q, want all %d issues", titles, len(errs))
	}
	if subscriptionCount(t, db, userID, f.ID) != 1 {
		t.Error("the reader doesn't follow it")
	}
}

func TestSaveNewsletterReplay(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)
	d := decision(weekly, "r1")
	save(t, db, userID, time.Now().Add(-time.Minute), d)
	save(t, db, userID, time.Now(), d)

	f := readerFeeds(t, db, userID)[weekly]
	titles, urls, _, _ := feedArticles(t, db, f.ID)
	if len(titles) != 1 {
		t.Errorf("articles = %q, want the replay to add nothing", titles)
	}
	// The replay isn't an earlier issue repeating the link: it keeps it.
	if len(urls) == 1 && urls[0] != d.Article.URL {
		t.Errorf("url = %q after the replay, want %q", urls[0], d.Article.URL)
	}
}

func TestSaveNewsletterNeedsASender(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)
	d := decision("", "ns1")
	d.Article.PublishedAt = time.Now()
	if _, err := NewInboundRepository(db).SaveNewsletter(t.Context(), userID, d); err == nil {
		t.Error("a decision without a sender was stored")
	}
	if feeds := readerFeeds(t, db, userID); len(feeds) != 0 {
		t.Errorf("feeds = %v", feeds)
	}
}

func TestSaveNewsletterWithoutUpdatingTheFeed(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)
	const sender = "hello@news.example.com"

	// A manual forward starts the feed: titled as decided, without fields.
	forward := decision(sender, "w1")
	forward.FeedTitle, forward.UpdatesFeed, forward.Fields, forward.Note = "news.example.com", false, rss.NewsletterFields{}, "forward"
	save(t, db, userID, time.Now().Add(-2*time.Hour), forward)
	f := readerFeeds(t, db, userID)[sender]
	if f.Title != "news.example.com" || f.SenderAddress != "" || f.ReplyTo != "" || f.UnsubscribeURL != "" || f.LastEmailNote != "" {
		t.Errorf("a feed started by a forward = %+v, want its title and no fields", f)
	}

	// The newsletter's own mail sets them, and a later forward leaves them.
	save(t, db, userID, time.Now().Add(-time.Hour), decision(sender, "w2"))
	before := readerFeeds(t, db, userID)[sender]
	if before.SenderAddress == "" || before.Title != "news.example.com" {
		t.Fatalf("after the newsletter's own mail: %+v, want its fields and the first title", before)
	}
	forward = decision(sender, "w3")
	forward.UpdatesFeed, forward.Fields = false, rss.NewsletterFields{SenderAddress: "reader@inbox.example"}
	save(t, db, userID, time.Now(), forward)
	after := readerFeeds(t, db, userID)[sender]
	if after.SenderAddress != before.SenderAddress || after.ReplyTo != before.ReplyTo || after.UnsubscribeURL != before.UnsubscribeURL ||
		after.Forwarded != before.Forwarded || after.LastEmailNote != before.LastEmailNote {
		t.Errorf("a forward changed the feed's fields:\nbefore %+v\nafter  %+v", before, after)
	}
	if titles, _, _, _ := feedArticles(t, db, f.ID); len(titles) != 3 {
		t.Errorf("articles = %q, want all three", titles)
	}
}

func TestSaveNewsletterHeld(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)

	// Already decided: nothing stored.
	for _, outcome := range []rss.Outcome{rss.OutcomeFailedAuth} {
		d := decision(weekly, "h-"+string(outcome))
		d.Outcome = outcome
		if got := save(t, db, userID, time.Now(), d); got != outcome {
			t.Errorf("a decided %q: outcome %q", outcome, got)
		}
	}
	// No feed for the sender, and the email may not start one.
	other := decision("friend@friends.example.com", "h1")
	other.StartsFeed = false
	if got := save(t, db, userID, time.Now(), other); got != rss.OutcomeHeld {
		t.Errorf("mail that can't start a feed: outcome %q, want held", got)
	}
	if feeds := readerFeeds(t, db, userID); len(feeds) != 0 {
		t.Fatalf("held mail made feeds: %v", feeds)
	}

	// Once the reader has a feed for the sender, the same kind of mail is an
	// article of it.
	save(t, db, userID, time.Now(), decision("friend@friends.example.com", "h2"))
	other = decision("friend@friends.example.com", "h3")
	other.StartsFeed = false
	if got := save(t, db, userID, time.Now(), other); got != rss.OutcomeNewsletter {
		t.Errorf("mail from a followed sender: outcome %q, want newsletter", got)
	}
}

func TestSaveNewsletterReaderGone(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	_, err := NewInboundRepository(db).SaveNewsletter(t.Context(), "00000000-0000-0000-0000-000000000000", decision(weekly, "g1"))
	if !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("err = %v, want ErrNoRecord", err)
	}
}

func TestSaveNewsletterRepeatedViewOnlineLink(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID := newTestUser(t, db)
	link := fmt.Sprintf("https://news.example.com/latest-%d", psqltest.Unique())
	for _, id := range []string{"rv1", "rv2"} {
		d := decision(weekly, id)
		d.Article.URL, d.Article.CanonicalURL = link, link
		save(t, db, userID, time.Now(), d)
	}
	_, urls, _, _ := feedArticles(t, db, readerFeeds(t, db, userID)[weekly].ID)
	if len(urls) != 2 || urls[0] != link || urls[1] != "" {
		t.Errorf("urls = %q, want the first issue's link and none on the second", urls)
	}
}
