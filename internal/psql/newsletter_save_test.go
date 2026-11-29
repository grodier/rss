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
// parallel.

// newsletterReader makes a reader and returns their ID, their account
// address and their newsletter address.
func newsletterReader(t *testing.T, db *sql.DB) (userID, account, address string) {
	t.Helper()
	userID = newTestUser(t, db)
	if err := db.QueryRow(`SELECT email FROM users WHERE id = $1`, userID).Scan(&account); err != nil {
		t.Fatal(err)
	}
	return userID, account, fmt.Sprintf("reader.%d@in.example.com", psqltest.Unique())
}

// authResults is Cloudflare's Authentication-Results for a DMARC pass of
// domain, as real mail carries it (#869).
func authResults(domain, dmarc string) []string {
	return []string{fmt.Sprintf("mx.cloudflare.net; dkim=%[2]s header.d=%[1]s header.s=s1 header.b=AbCd; dmarc=%[2]s header.from=%[1]s policy.dmarc=reject; arc=none smtp.remote-ip=192.0.2.1", domain, dmarc)}
}

// issue returns a newsletter issue from Example News to address: DMARC
// passes, and its List-Id is aligned, so it's keyed by the List-Id. Its
// Message-ID and view-online link are unique to the test run, so parallel
// tests' articles are never each other's copies.
func issue(address, messageID string) rss.Email {
	unique := fmt.Sprintf("%s-%d", messageID, psqltest.Unique())
	return rss.Email{
		FromName:              "Example News",
		From:                  "hello@news.example.com",
		To:                    []string{address},
		ReplyTo:               "editor@news.example.com",
		Subject:               "This week " + messageID,
		MessageID:             "<" + unique + "@news.example.com>",
		ListID:                "weekly.news.example.com",
		ListName:              "Example News weekly",
		ListUnsubscribe:       "<https://news.example.com/u/abc>",
		ListUnsubscribePost:   "List-Unsubscribe=One-Click",
		AuthenticationResults: authResults("news.example.com", "pass"),
		HTML:                  `<p><a href="https://news.example.com/p/` + unique + `">View online</a></p><p>The issue's text.</p>`,
	}
}

// save calls SaveNewsletter, failing the test on an error.
func save(t *testing.T, db *sql.DB, userID, address string, at time.Time, e rss.Email) rss.Outcome {
	t.Helper()
	outcome, err := NewInboundRepository(db).SaveNewsletter(t.Context(), userID, address, at, e)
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

// feedArticles returns feedID's articles' titles, timeline positions and
// backlog flags, oldest first.
func feedArticles(t *testing.T, db *sql.DB, feedID string) (titles []string, at []time.Time, backlog []bool) {
	t.Helper()
	rows, err := db.Query(`SELECT title, timeline_at, backlog FROM articles WHERE feed_id = $1 ORDER BY timeline_at, id`, feedID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var title string
		var ts time.Time
		var b bool
		if err := rows.Scan(&title, &ts, &b); err != nil {
			t.Fatal(err)
		}
		titles, at, backlog = append(titles, title), append(at, ts), append(backlog, b)
	}
	return titles, at, backlog
}

func TestSaveNewsletterCreatesTheFeed(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, _, address := newsletterReader(t, db)
	now := time.Now()

	if got := save(t, db, userID, address, now.Add(-time.Hour), issue(address, "a1")); got != rss.OutcomeNewsletter {
		t.Fatalf("first issue: outcome %q", got)
	}
	feeds := readerFeeds(t, db, userID)
	f, ok := feeds["weekly.news.example.com"]
	if len(feeds) != 1 || !ok {
		t.Fatalf("feeds = %v, want one keyed by the List-Id", feeds)
	}
	if f.Title != "Example News" || f.Url != "newsletter:"+f.ID || f.OwnerID != userID {
		t.Errorf("feed = title %q, url %q, owner %q", f.Title, f.Url, f.OwnerID)
	}
	var site string
	if err := db.QueryRow(`SELECT s.host FROM sites s WHERE s.id = $1`, f.SiteID).Scan(&site); err != nil || site != rss.NewsletterSiteHost {
		t.Errorf("feed's site = %q (%v), want the newsletters' site", site, err)
	}
	if f.SenderAddress != "hello@news.example.com" || f.ReplyTo != "editor@news.example.com" ||
		f.UnsubscribeURL != "https://news.example.com/u/abc" || !f.UnsubscribeOneClick || f.Forwarded {
		t.Errorf("feed fields = %+v", f)
	}
	if subscriptionCount(t, db, userID, f.ID) != 1 {
		t.Error("the reader doesn't follow the new feed")
	}

	if got := save(t, db, userID, address, now, issue(address, "a2")); got != rss.OutcomeNewsletter {
		t.Fatalf("second issue: outcome %q", got)
	}
	if feeds := readerFeeds(t, db, userID); len(feeds) != 1 {
		t.Errorf("the second issue made another feed: %d feeds", len(feeds))
	}
	titles, _, _ := feedArticles(t, db, f.ID)
	if len(titles) != 2 || titles[0] != "This week a1" || titles[1] != "This week a2" {
		t.Errorf("articles = %q, want both issues in order", titles)
	}
	var url, canonical string
	if err := db.QueryRow(`SELECT url, canonical_url FROM articles WHERE feed_id = $1 AND title = 'This week a2'`, f.ID).Scan(&url, &canonical); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(url, "https://news.example.com/p/a2-") || canonical == "" {
		t.Errorf("article url %q, canonical %q, want the view-online link", url, canonical)
	}
}

func TestSaveNewsletterPlacesAsNews(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, _, address := newsletterReader(t, db)
	now := time.Now().Truncate(time.Microsecond)
	week := now.Add(-8 * 24 * time.Hour)

	save(t, db, userID, address, week, issue(address, "p1"))
	f := readerFeeds(t, db, userID)["weekly.news.example.com"]
	// Nothing touched the feed since: saveArticles would place its next
	// save as a first save, backlog at its date.
	if _, err := db.Exec(`UPDATE feeds SET last_fetched_at = $2, last_attempt_at = $2 WHERE id = $1`, f.ID, week); err != nil {
		t.Fatal(err)
	}
	e := issue(address, "p2")
	e.Date = week.Add(-30 * 24 * time.Hour) // its own Date is ignored
	save(t, db, userID, address, now, e)

	titles, at, backlog := feedArticles(t, db, f.ID)
	if len(titles) != 2 {
		t.Fatalf("articles = %q", titles)
	}
	for i, want := range []time.Time{week, now} {
		if !at[i].Equal(want) || backlog[i] {
			t.Errorf("%s: placed at %v (backlog %v), want news at %v, the time received", titles[i], at[i], backlog[i], want)
		}
	}
}

func TestSaveNewsletterTwoReaders(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	a, _, addressA := newsletterReader(t, db)
	b, _, addressB := newsletterReader(t, db)
	save(t, db, a, addressA, time.Now(), issue(addressA, "t1"))
	save(t, db, b, addressB, time.Now(), issue(addressB, "t1"))

	fa, fb := readerFeeds(t, db, a)["weekly.news.example.com"], readerFeeds(t, db, b)["weekly.news.example.com"]
	if fa.ID == "" || fb.ID == "" || fa.ID == fb.ID {
		t.Errorf("feeds %q and %q, want one for each reader", fa.ID, fb.ID)
	}
}

func TestSaveNewsletterMuted(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, _, address := newsletterReader(t, db)
	save(t, db, userID, address, time.Now(), issue(address, "m1"))
	f := readerFeeds(t, db, userID)["weekly.news.example.com"]
	if err := NewSubscriptionRepository(db).Unsubscribe(t.Context(), userID, f.ID); err != nil {
		t.Fatal(err)
	}

	if got := save(t, db, userID, address, time.Now(), issue(address, "m2")); got != rss.OutcomeMuted {
		t.Errorf("outcome = %q, want muted", got)
	}
	if titles, _, _ := feedArticles(t, db, f.ID); len(titles) != 1 {
		t.Errorf("articles = %q, want the muted issue left out", titles)
	}
	if subscriptionCount(t, db, userID, f.ID) != 0 {
		t.Error("a muted newsletter was followed again")
	}
}

func TestSaveNewsletterConcurrentFirstIssues(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, _, address := newsletterReader(t, db)

	var wg sync.WaitGroup
	errs := make([]error, 4)
	for i := range errs {
		wg.Go(func() {
			_, errs[i] = NewInboundRepository(db).SaveNewsletter(t.Context(), userID, address, time.Now(), issue(address, fmt.Sprintf("c%d", i)))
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
	f := feeds["weekly.news.example.com"]
	if titles, _, _ := feedArticles(t, db, f.ID); len(titles) != len(errs) {
		t.Errorf("articles = %q, want all %d issues", titles, len(errs))
	}
	if subscriptionCount(t, db, userID, f.ID) != 1 {
		t.Error("the reader doesn't follow it")
	}
}

func TestSaveNewsletterReplay(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, _, address := newsletterReader(t, db)
	e := issue(address, "r1")
	save(t, db, userID, address, time.Now().Add(-time.Minute), e)
	save(t, db, userID, address, time.Now(), e)

	f := readerFeeds(t, db, userID)["weekly.news.example.com"]
	if titles, _, _ := feedArticles(t, db, f.ID); len(titles) != 1 {
		t.Errorf("articles = %q, want the replay to add nothing", titles)
	}
}

func TestSaveNewsletterManualForward(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, account, address := newsletterReader(t, db)

	// A newsletter without a List-Id is keyed by its From, which a manual
	// forward's forwarded block names too.
	direct := issue(address, "f1")
	direct.ListID, direct.ListName = "", ""
	save(t, db, userID, address, time.Now().Add(-time.Hour), direct)
	before := readerFeeds(t, db, userID)["hello@news.example.com"]
	if before.ID == "" {
		t.Fatalf("feeds = %v", readerFeeds(t, db, userID))
	}

	forward := rss.Email{
		FromName:              "The Reader",
		From:                  account,
		To:                    []string{address},
		Subject:               "Fwd: an older issue",
		MessageID:             "<fwd-1@example.com>",
		AuthenticationResults: authResults("example.com", "pass"),
		HTML:                  "<p>---------- Forwarded message ---------<br>From: Example News &lt;hello@news.example.com&gt;</p>",
		ForwardedFrom:         "hello@news.example.com",
	}
	if got := save(t, db, userID, address, time.Now(), forward); got != rss.OutcomeNewsletter {
		t.Fatalf("outcome = %q", got)
	}
	after := readerFeeds(t, db, userID)["hello@news.example.com"]
	if titles, _, _ := feedArticles(t, db, before.ID); len(titles) != 2 {
		t.Errorf("articles = %q, want the forward added", titles)
	}
	if after.SenderAddress != before.SenderAddress || after.ReplyTo != before.ReplyTo || after.UnsubscribeURL != before.UnsubscribeURL ||
		after.Forwarded != before.Forwarded || after.LastEmailNote != before.LastEmailNote {
		t.Errorf("the forward changed the feed's fields:\nbefore %+v\nafter  %+v", before, after)
	}

	// A first manual forward makes a feed titled with the forwarded
	// sender's domain, not the reader's name.
	forward.MessageID, forward.ForwardedFrom = "<fwd-2@example.com>", "letters@other.example.org"
	save(t, db, userID, address, time.Now(), forward)
	made := readerFeeds(t, db, userID)["letters@other.example.org"]
	if made.ID == "" || made.Title != "other.example.org" {
		t.Errorf("first forwarded feed = %+v, want one titled other.example.org", made)
	}
	if made.SenderAddress != "" || made.UnsubscribeURL != "" || made.ReplyTo != "" {
		t.Errorf("the forward set the new feed's sender fields: %+v", made)
	}
}

func TestSaveNewsletterForwardedFromTheInbox(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, _, address := newsletterReader(t, db)

	// Auto-forwarded from the reader's own inbox: its original To is that
	// inbox, and its List-Unsubscribe is the inbox's.
	auto := issue(address, "i1")
	auto.To = []string{"reader@inbox.example"}
	save(t, db, userID, address, time.Now().Add(-time.Hour), auto)
	f := readerFeeds(t, db, userID)["weekly.news.example.com"]
	if !f.Forwarded || f.UnsubscribeURL != "" || f.UnsubscribeOneClick {
		t.Errorf("auto-forwarded: forwarded %v, unsubscribe %q, one-click %v; want forwarded and no unsubscribe", f.Forwarded, f.UnsubscribeURL, f.UnsubscribeOneClick)
	}

	save(t, db, userID, address, time.Now(), issue(address, "i2"))
	f = readerFeeds(t, db, userID)["weekly.news.example.com"]
	if f.Forwarded || f.UnsubscribeURL != "https://news.example.com/u/abc" || !f.UnsubscribeOneClick {
		t.Errorf("sent to the address: forwarded %v, unsubscribe %q; want not forwarded, with the unsubscribe link", f.Forwarded, f.UnsubscribeURL)
	}
}

func TestSaveNewsletterDropped(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, _, address := newsletterReader(t, db)

	failed := issue(address, "d1")
	failed.AuthenticationResults = authResults("news.example.com", "fail")
	fromApp := issue(address, "d2")
	fromApp.From, fromApp.AuthenticationResults = "hello@paperround.app", authResults("paperround.app", "pass")
	gmail := rss.Email{
		From: "forwarding-noreply@google.com", To: []string{address}, Subject: "Gmail Forwarding Confirmation",
		AuthenticationResults: authResults("google.com", "pass"), HTML: "<p>https://mail-settings.google.com/mail/vf-x</p>",
	}
	other := rss.Email{
		From: "friend@friends.example.com", To: []string{address}, Subject: "Hello", MessageID: "<o1@friends.example.com>",
		AuthenticationResults: authResults("friends.example.com", "pass"), HTML: "<p>Hi.</p>",
	}
	confirmation := other
	confirmation.Subject, confirmation.MessageID = "Please confirm your subscription", "<o2@friends.example.com>"

	for _, tt := range []struct {
		name string
		e    rss.Email
		want rss.Outcome
	}{
		{"failed authentication", failed, rss.OutcomeFailedAuth},
		{"from the app", fromApp, rss.OutcomeFailedAuth},
		{"Gmail's forwarding confirmation", gmail, rss.OutcomeHeld},
		{"other mail", other, rss.OutcomeHeld},
		{"a confirmation without List-Unsubscribe or List-Id", confirmation, rss.OutcomeHeld},
	} {
		if got := save(t, db, userID, address, time.Now(), tt.e); got != tt.want {
			t.Errorf("%s: outcome %q, want %q", tt.name, got, tt.want)
		}
	}
	if feeds := readerFeeds(t, db, userID); len(feeds) != 0 {
		t.Errorf("dropped mail made feeds: %v", feeds)
	}

	// A confirmation carrying List-Unsubscribe is a newsletter until #833.
	confirmation.ListUnsubscribe = "<https://friends.example.com/u>"
	if got := save(t, db, userID, address, time.Now(), confirmation); got != rss.OutcomeNewsletter {
		t.Errorf("a confirmation with List-Unsubscribe: outcome %q, want newsletter", got)
	}
	// Other mail from a sender the reader already has a feed for is an
	// article of it.
	other.MessageID = "<o3@friends.example.com>"
	if got := save(t, db, userID, address, time.Now(), other); got != rss.OutcomeNewsletter {
		t.Errorf("other mail from a followed sender: outcome %q, want newsletter", got)
	}
	f := readerFeeds(t, db, userID)["friend@friends.example.com"]
	if titles, _, _ := feedArticles(t, db, f.ID); len(titles) != 2 {
		t.Errorf("articles = %q, want the confirmation and the later mail", titles)
	}
}

func TestSaveNewsletterReaderGone(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	_, err := NewInboundRepository(db).SaveNewsletter(t.Context(), "00000000-0000-0000-0000-000000000000", "x@in.example.com", time.Now(), issue("x@in.example.com", "g1"))
	if !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("err = %v, want ErrNoRecord", err)
	}
}

func TestSaveNewsletterNoteHoldsNoText(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, _, address := newsletterReader(t, db)
	e := issue(address, "n1")
	save(t, db, userID, address, time.Now(), e)

	note := readerFeeds(t, db, userID)["weekly.news.example.com"].LastEmailNote
	if note == "" || strings.Contains(note, e.Subject) || strings.Contains(note, "issue's text") {
		t.Errorf("note = %q, want one without the subject or body", note)
	}
}

func TestSaveNewsletterFields(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, account, address := newsletterReader(t, db)

	// A feed first made by a manual forward has none of the sender fields
	// until the newsletter's own mail arrives.
	forward := rss.Email{
		From: account, To: []string{address}, Subject: "Fwd: hi", MessageID: fmt.Sprintf("<fw-%d@example.com>", psqltest.Unique()),
		AuthenticationResults: authResults("example.com", "pass"), HTML: "<p>Forwarded</p>", ForwardedFrom: "hello@news.example.com",
	}
	save(t, db, userID, address, time.Now().Add(-time.Hour), forward)
	direct := issue(address, "fl1")
	direct.ListID, direct.ListName, direct.ReplyTo = "", "", "" // keyed by From, with no Reply-To
	save(t, db, userID, address, time.Now(), direct)
	f := readerFeeds(t, db, userID)["hello@news.example.com"]
	if f.Title != "news.example.com" {
		t.Errorf("title = %q, want the first forward's", f.Title)
	}
	if f.SenderAddress != "hello@news.example.com" || f.ReplyTo != "hello@news.example.com" || f.UnsubscribeURL == "" {
		t.Errorf("after the newsletter's own mail: sender %q, Reply-To %q (want From), unsubscribe %q", f.SenderAddress, f.ReplyTo, f.UnsubscribeURL)
	}
	if !strings.Contains(f.LastEmailNote, "sorted=existing feed") {
		t.Errorf("note = %q, want it sorted into the existing feed", f.LastEmailNote)
	}
}

func TestSaveNewsletterConfirmationWithListID(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, _, address := newsletterReader(t, db)
	e := issue(address, "cl1")
	e.Subject, e.ListUnsubscribe, e.ListUnsubscribePost = "Please confirm your subscription", "", ""
	if got := save(t, db, userID, address, time.Now(), e); got != rss.OutcomeNewsletter {
		t.Errorf("a confirmation with only List-Id: outcome %q, want newsletter", got)
	}
}

func TestSaveNewsletterFutureReceivedAt(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, _, address := newsletterReader(t, db)
	save(t, db, userID, address, time.Now().Add(24*time.Hour), issue(address, "fu1"))
	_, at, _ := feedArticles(t, db, readerFeeds(t, db, userID)["weekly.news.example.com"].ID)
	if len(at) != 1 || at[0].After(time.Now()) {
		t.Errorf("placed at %v, want no later than now", at)
	}
}

func TestSaveNewsletterRefusedSenders(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, account, address := newsletterReader(t, db)

	// Without a From, DMARC can't pass; with no policy and DKIM from some
	// domain it's PassVia, which would key it " via <domain>" under an empty
	// title.
	noFrom := issue(address, "rs1")
	noFrom.From, noFrom.FromName = "", ""
	noFrom.AuthenticationResults = []string{"mx.cloudflare.net; dkim=pass header.d=attacker.example header.s=s1; dmarc=none; arc=none"}
	// Mail the reader sends themselves, with list headers, would be keyed by
	// their own address.
	own := issue(address, "rs2")
	own.From, own.ListID = account, ""
	own.AuthenticationResults = authResults("example.com", "pass")
	// A forward from the reader's address that only passes as PassVia:
	// anyone can sign it on a domain without DMARC.
	forged := rss.Email{
		From: account, To: []string{address}, Subject: "Fwd: news", MessageID: fmt.Sprintf("<fg-%d@example.com>", psqltest.Unique()),
		ListUnsubscribe:       "<https://attacker.example/u>",
		AuthenticationResults: []string{"mx.cloudflare.net; dkim=pass header.d=attacker.example header.s=s1; dmarc=none header.from=example.com; arc=none"},
		HTML:                  "<p>Forwarded</p>", ForwardedFrom: "hello@news.example.com",
	}
	for name, e := range map[string]rss.Email{"no From": noFrom, "the reader's own mail": own} {
		if got := save(t, db, userID, address, time.Now(), e); got != rss.OutcomeHeld {
			t.Errorf("%s: outcome %q, want held", name, got)
		}
	}
	save(t, db, userID, address, time.Now(), forged)
	if _, ok := readerFeeds(t, db, userID)["hello@news.example.com"]; ok {
		t.Error("a forward without DMARC made a feed for the sender it names")
	}
	for sender := range readerFeeds(t, db, userID) {
		if sender == "" || strings.EqualFold(sender, account) {
			t.Errorf("a feed keyed %q", sender)
		}
	}
}

func TestSaveNewsletterRepeatedViewOnlineLink(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	userID, _, address := newsletterReader(t, db)
	link := fmt.Sprintf("https://news.example.com/latest-%d", psqltest.Unique())
	for _, id := range []string{"rv1", "rv2"} {
		e := issue(address, id)
		e.HTML = `<p><a href="` + link + `">View online</a></p><p>Text.</p>`
		save(t, db, userID, address, time.Now(), e)
	}
	f := readerFeeds(t, db, userID)["weekly.news.example.com"]
	rows, err := db.Query(`SELECT url FROM articles WHERE feed_id = $1 ORDER BY timeline_at`, f.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var urls []string
	for rows.Next() {
		var u string
		if err := rows.Scan(&u); err != nil {
			t.Fatal(err)
		}
		urls = append(urls, u)
	}
	if len(urls) != 2 || urls[0] != link || urls[1] != "" {
		t.Errorf("urls = %q, want the first issue's link and none on the second", urls)
	}
}
