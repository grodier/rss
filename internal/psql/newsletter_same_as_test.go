package psql

import (
	"database/sql"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/grodier/rss/internal/psql/psqltest"
	"github.com/grodier/rss/internal/rss"
)

// The tests in this file make their own posts' URLs, unique to the run, so
// they're parallel.

// postURLs returns n URLs of posts unique to the test run.
func postURLs(n int) []string {
	urls := make([]string, n)
	for i := range urls {
		urls[i] = fmt.Sprintf("https://field.example.com/p/post-%d", psqltest.Unique())
	}
	return urls
}

// webFeedWithPosts returns a new web feed with an article for each of urls.
func webFeedWithPosts(t *testing.T, db *sql.DB, urls ...string) rss.Feed {
	t.Helper()
	feed := newTestFeed(t, db)
	items := make([]rss.Article, len(urls))
	for i, u := range urls {
		items[i] = rss.Article{ExternalID: u, URL: u, CanonicalURL: u, Title: "Post"}
	}
	if _, err := NewFeedRepository(db).SaveFetch(t.Context(), feed, items, feed.NextFetch); err != nil {
		t.Fatalf("SaveFetch: %v", err)
	}
	return feed
}

// issueLinking is an issue of the newsletter keyed sender whose view-online
// link is link ("" for none).
func issueLinking(sender, messageID, link string) rss.NewsletterDecision {
	d := decision(sender, messageID)
	d.Article.URL, d.Article.CanonicalURL = link, link
	return d
}

// saveIssues saves an issue of sender for each of links, an hour apart and
// in order, ending an hour ago, and returns the reader's feed for sender.
func saveIssues(t *testing.T, db *sql.DB, userID, sender string, links ...string) rss.Feed {
	t.Helper()
	start := time.Now().Add(-time.Duration(len(links)+1) * time.Hour)
	for i, link := range links {
		save(t, db, userID, start.Add(time.Duration(i)*time.Hour), issueLinking(sender, fmt.Sprintf("i%d", i), link))
	}
	return readerFeeds(t, db, userID)[sender]
}

func TestSameAsFeedMatchesTwoOfThree(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	posts := postURLs(3)
	web := webFeedWithPosts(t, db, posts...)

	// The first issue alone, then two: one match isn't two.
	userID := newTestUser(t, db)
	if f := saveIssues(t, db, userID, weekly, posts[0], ""); f.SameAsFeedID != "" {
		t.Fatalf("after 1 of 2 matched: same_as_feed_id = %q, want none", f.SameAsFeedID)
	}
	save(t, db, userID, time.Now().Add(-time.Minute), issueLinking(weekly, "i2", posts[2]))
	if f := readerFeeds(t, db, userID)[weekly]; f.SameAsFeedID != web.ID {
		t.Errorf("after 2 of 3 matched: same_as_feed_id = %q, want the web feed %q", f.SameAsFeedID, web.ID)
	}

	// Another reader's newsletter with 1 of 3 doesn't match.
	other := newTestUser(t, db)
	if f := saveIssues(t, db, other, weekly, posts[1], "", ""); f.SameAsFeedID != "" {
		t.Errorf("1 of 3 matched: same_as_feed_id = %q, want none", f.SameAsFeedID)
	}
}

func TestSameAsFeedTwoFeedsMatchNeither(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	posts := postURLs(4)
	webFeedWithPosts(t, db, posts[0])
	webFeedWithPosts(t, db, posts[1])

	// One issue in each of two feeds: neither has two.
	userID := newTestUser(t, db)
	if f := saveIssues(t, db, userID, weekly, posts[0], posts[1], ""); f.SameAsFeedID != "" {
		t.Errorf("issues in two feeds: same_as_feed_id = %q, want none", f.SameAsFeedID)
	}

	// Both of two feeds with two of the issues (a site's feed and its
	// section's): neither, since the offer names one.
	webFeedWithPosts(t, db, posts[2], posts[3])
	webFeedWithPosts(t, db, posts[2], posts[3])
	userID = newTestUser(t, db)
	if f := saveIssues(t, db, userID, weekly, posts[2], posts[3]); f.SameAsFeedID != "" {
		t.Errorf("two feeds with both issues: same_as_feed_id = %q, want none", f.SameAsFeedID)
	}
}

func TestSameAsFeedIgnoresOwnedFeeds(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	posts := postURLs(2)

	// Another reader's newsletter with the same posts is never matched.
	saveIssues(t, db, newTestUser(t, db), weekly, posts...)
	if f := saveIssues(t, db, newTestUser(t, db), weekly, posts...); f.SameAsFeedID != "" {
		t.Errorf("same posts as another reader's newsletter: same_as_feed_id = %q, want none", f.SameAsFeedID)
	}
}

func TestSameAsFeedStopsChecking(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	posts := postURLs(4)
	first := webFeedWithPosts(t, db, posts[0], posts[1])
	webFeedWithPosts(t, db, posts[2], posts[3])

	// Once matched, later issues matching another feed don't change it.
	userID := newTestUser(t, db)
	if f := saveIssues(t, db, userID, weekly, posts...); f.SameAsFeedID != first.ID {
		t.Errorf("matched, then 2 issues of another feed: same_as_feed_id = %q, want the first match %q", f.SameAsFeedID, first.ID)
	}

	// The 9th and 10th issues still match; the 11th and 12th don't.
	late := postURLs(4)
	nine := webFeedWithPosts(t, db, late[0], late[1])
	webFeedWithPosts(t, db, late[2], late[3])
	unmatched := make([]string, 8)
	userID = newTestUser(t, db)
	if f := saveIssues(t, db, userID, weekly, append(unmatched, late[0], late[1])...); f.SameAsFeedID != nine.ID {
		t.Errorf("9th and 10th issues matched: same_as_feed_id = %q, want %q", f.SameAsFeedID, nine.ID)
	}
	userID = newTestUser(t, db)
	if f := saveIssues(t, db, userID, weekly, append(make([]string, 10), late[2], late[3])...); f.SameAsFeedID != "" {
		t.Errorf("11th and 12th issues matched: same_as_feed_id = %q, want none", f.SameAsFeedID)
	}
}

func TestFollowInstead(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	posts := postURLs(2)
	web := webFeedWithPosts(t, db, posts...)
	userID := newTestUser(t, db)
	newsletter := saveIssues(t, db, userID, weekly, posts...)
	repo := NewSubscriptionRepository(db)

	// Another reader can't, nor can anyone for a newsletter with no match.
	if _, err := repo.FollowInstead(t.Context(), newTestUser(t, db), newsletter.ID); !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("another reader's FollowInstead: err = %v, want ErrNoRecord", err)
	}
	unmatchedReader := newTestUser(t, db)
	unmatched := saveIssues(t, db, unmatchedReader, weekly, "")
	if _, err := repo.FollowInstead(t.Context(), unmatchedReader, unmatched.ID); !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("FollowInstead without a match: err = %v, want ErrNoRecord", err)
	}

	got, err := repo.FollowInstead(t.Context(), userID, newsletter.ID)
	if err != nil {
		t.Fatalf("FollowInstead: %v", err)
	}
	if got.ID != web.ID {
		t.Errorf("FollowInstead returned feed %q, want the web feed %q", got.ID, web.ID)
	}
	subscribed, err := repo.SubscribedFeedIDs(t.Context(), userID, []string{web.ID, newsletter.ID})
	if err != nil {
		t.Fatal(err)
	}
	if !subscribed[web.ID] || subscribed[newsletter.ID] {
		t.Errorf("after FollowInstead: following web feed %t, newsletter %t; want true, false", subscribed[web.ID], subscribed[newsletter.ID])
	}

	// The newsletter is muted: its next issue is dropped.
	if got := save(t, db, userID, time.Now(), issueLinking(weekly, "after", "")); got != rss.OutcomeMuted {
		t.Errorf("an issue after FollowInstead: outcome %q, want %q", got, rss.OutcomeMuted)
	}
}

func TestFollowInsteadIsOneTransaction(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	posts := postURLs(2)
	web := webFeedWithPosts(t, db, posts...)
	userID := newTestUser(t, db)
	newsletter := saveIssues(t, db, userID, weekly, posts...)

	// Unfollowing the newsletter fails, after the web feed was followed (a
	// trigger rejects the delete): neither happens.
	trigger := fmt.Sprintf("reject_unsub_%d", psqltest.Unique())
	if _, err := db.Exec(fmt.Sprintf(`CREATE FUNCTION %[1]s() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN IF OLD.feed_id = '%[2]s' THEN RAISE EXCEPTION 'rejected'; END IF; RETURN OLD; END $$;
		CREATE TRIGGER %[1]s BEFORE DELETE ON subscriptions FOR EACH ROW EXECUTE FUNCTION %[1]s();`, trigger, newsletter.ID)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Exec(fmt.Sprintf(`DROP TRIGGER %[1]s ON subscriptions; DROP FUNCTION %[1]s();`, trigger))
	})

	repo := NewSubscriptionRepository(db)
	if _, err := repo.FollowInstead(t.Context(), userID, newsletter.ID); err == nil {
		t.Fatal("FollowInstead with the unfollow rejected: no error")
	}
	subscribed, err := repo.SubscribedFeedIDs(t.Context(), userID, []string{web.ID, newsletter.ID})
	if err != nil {
		t.Fatal(err)
	}
	if subscribed[web.ID] || !subscribed[newsletter.ID] {
		t.Errorf("after a failed FollowInstead: following web feed %t, newsletter %t; want false, true", subscribed[web.ID], subscribed[newsletter.ID])
	}
}

func TestKeepEmails(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	posts := postURLs(2)
	webFeedWithPosts(t, db, posts...)
	userID := newTestUser(t, db)
	newsletter := saveIssues(t, db, userID, weekly, posts...)
	if !newsletter.OffersFeed() {
		t.Fatal("a matched newsletter doesn't offer its feed")
	}
	repo := NewSubscriptionRepository(db)

	if err := repo.KeepEmails(t.Context(), newTestUser(t, db), newsletter.ID); !errors.Is(err, rss.ErrNoRecord) {
		t.Errorf("another reader's KeepEmails: err = %v, want ErrNoRecord", err)
	}
	if err := repo.KeepEmails(t.Context(), userID, newsletter.ID); err != nil {
		t.Fatalf("KeepEmails: %v", err)
	}
	kept := readerFeeds(t, db, userID)[weekly]
	if kept.FeedOfferDismissedAt.IsZero() || kept.OffersFeed() {
		t.Errorf("after KeepEmails: dismissed at %v, offers %t; want a time, false", kept.FeedOfferDismissedAt, kept.OffersFeed())
	}
}

func TestPublicCopies(t *testing.T) {
	t.Parallel()
	db := psqltest.NewDB(t)
	posts := postURLs(3)
	webFeedWithPosts(t, db, posts[0])
	// posts[1] is only in a reader's newsletter, which isn't public.
	saveIssues(t, db, newTestUser(t, db), weekly, posts[1])

	got, err := NewArticleRepository(db).PublicCopies(t.Context(), []string{posts[0], posts[1], posts[2], ""})
	if err != nil {
		t.Fatal(err)
	}
	if !got[posts[0]] || got[posts[1]] || got[posts[2]] || got[""] || len(got) != 1 {
		t.Errorf("PublicCopies = %v, want only %q", got, posts[0])
	}
}
