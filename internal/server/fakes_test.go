package server

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/grodier/rss/internal/discovery"
	"github.com/grodier/rss/internal/fetch"
	"github.com/grodier/rss/internal/mail"
	"github.com/grodier/rss/internal/rss"
)

type fakeFeedStore struct {
	getVisibleFn     func(ctx context.Context, userID, id string) (rss.Feed, error)
	listBySiteFn     func(ctx context.Context, siteID string) ([]rss.Feed, error)
	siteFeedFactsFn  func(ctx context.Context, siteID string) (map[string]rss.FeedFacts, error)
	requestRefreshFn func(ctx context.Context, id string) error
}

// GetVisible returns a feed with just its ID when getVisibleFn is nil.
func (f *fakeFeedStore) GetVisible(ctx context.Context, userID, id string) (rss.Feed, error) {
	if f.getVisibleFn == nil {
		return rss.Feed{ID: id}, nil
	}
	return f.getVisibleFn(ctx, userID, id)
}

func (f *fakeFeedStore) ListBySite(ctx context.Context, siteID string) ([]rss.Feed, error) {
	return f.listBySiteFn(ctx, siteID)
}

func (f *fakeFeedStore) SiteFeedFacts(ctx context.Context, siteID string) (map[string]rss.FeedFacts, error) {
	if f.siteFeedFactsFn == nil {
		return nil, nil
	}
	return f.siteFeedFactsFn(ctx, siteID)
}

func (f *fakeFeedStore) RequestRefresh(ctx context.Context, id string) error {
	if f.requestRefreshFn == nil {
		return nil
	}
	return f.requestRefreshFn(ctx, id)
}

type fakeSiteStore struct {
	getByIDFn    func(ctx context.Context, id string) (rss.Site, error)
	getIconFn    func(ctx context.Context, siteID string) (rss.SiteIcon, error)
	iconHashesFn func(ctx context.Context, siteIDs []string) (map[string]string, error)
	newsletterFn func(ctx context.Context, siteID string) (rss.SiteNewsletter, error)
	matchFn      func(ctx context.Context, candidates []string) ([]rss.SignupMatch, error)
	byHostsFn    func(ctx context.Context, hosts []string) (map[string]rss.Site, error)
}

// GetNewsletter reports no newsletter when newsletterFn is nil.
func (f *fakeSiteStore) GetNewsletter(ctx context.Context, siteID string) (rss.SiteNewsletter, error) {
	if f.newsletterFn == nil {
		return rss.SiteNewsletter{}, rss.ErrNoRecord
	}
	return f.newsletterFn(ctx, siteID)
}

func (f *fakeSiteStore) GetByID(ctx context.Context, id string) (rss.Site, error) {
	return f.getByIDFn(ctx, id)
}

func (f *fakeSiteStore) GetIcon(ctx context.Context, siteID string) (rss.SiteIcon, error) {
	return f.getIconFn(ctx, siteID)
}

// IconHashes reports no icons when iconHashesFn is nil.
func (f *fakeSiteStore) IconHashes(ctx context.Context, siteIDs []string) (map[string]string, error) {
	if f.iconHashesFn == nil {
		return map[string]string{}, nil
	}
	return f.iconHashesFn(ctx, siteIDs)
}

func (f *fakeSiteStore) MatchForSignup(ctx context.Context, candidates []string) ([]rss.SignupMatch, error) {
	return f.matchFn(ctx, candidates)
}

// GetByHosts knows no sites when byHostsFn is nil.
func (f *fakeSiteStore) GetByHosts(ctx context.Context, hosts []string) (map[string]rss.Site, error) {
	if f.byHostsFn == nil {
		return map[string]rss.Site{}, nil
	}
	return f.byHostsFn(ctx, hosts)
}

type fakeUserStore struct {
	createFromInviteFn func(ctx context.Context, tokenHash []byte, name, email, password string) (string, string, error)
	authenticateFn     func(ctx context.Context, email, password string) (string, error)
	getByEmailFn       func(ctx context.Context, email string) (rss.User, error)
	updateNameFn       func(ctx context.Context, id, name string) error
	updateReadingFn    func(ctx context.Context, id, theme, layout string) error
	changePasswordFn   func(ctx context.Context, userID, keepSessionID, current, next string) error
	confirmEmailFn     func(ctx context.Context, hash []byte) (string, error)
	resetPasswordFn    func(ctx context.Context, hash []byte, newPassword string) (rss.User, error)
	deleteFn           func(ctx context.Context, userID, password string) (rss.User, error)
	checkPasswordFn    func(ctx context.Context, userID, password string) error
	changeEmailFn      func(ctx context.Context, hash []byte) (rss.User, string, error)
}

func (f *fakeUserStore) CreateFromInvite(ctx context.Context, tokenHash []byte, name, email, password string) (string, string, error) {
	return f.createFromInviteFn(ctx, tokenHash, name, email, password)
}

func (f *fakeUserStore) Authenticate(ctx context.Context, email, password string) (string, error) {
	return f.authenticateFn(ctx, email, password)
}

func (f *fakeUserStore) GetByEmail(ctx context.Context, email string) (rss.User, error) {
	return f.getByEmailFn(ctx, email)
}

func (f *fakeUserStore) UpdateName(ctx context.Context, id, name string) error {
	return f.updateNameFn(ctx, id, name)
}

func (f *fakeUserStore) UpdateReading(ctx context.Context, id, theme, layout string) error {
	return f.updateReadingFn(ctx, id, theme, layout)
}

func (f *fakeUserStore) ChangePassword(ctx context.Context, userID, keepSessionID, current, next string) error {
	return f.changePasswordFn(ctx, userID, keepSessionID, current, next)
}

func (f *fakeUserStore) ConfirmEmail(ctx context.Context, hash []byte) (string, error) {
	return f.confirmEmailFn(ctx, hash)
}

func (f *fakeUserStore) ResetPassword(ctx context.Context, hash []byte, newPassword string) (rss.User, error) {
	return f.resetPasswordFn(ctx, hash, newPassword)
}

func (f *fakeUserStore) Delete(ctx context.Context, userID, password string) (rss.User, error) {
	return f.deleteFn(ctx, userID, password)
}

func (f *fakeUserStore) CheckPassword(ctx context.Context, userID, password string) error {
	return f.checkPasswordFn(ctx, userID, password)
}

func (f *fakeUserStore) ChangeEmail(ctx context.Context, hash []byte) (rss.User, string, error) {
	return f.changeEmailFn(ctx, hash)
}

// fakeTokenStore records the tokens created in it, unless createErr is set.
type fakeTokenStore struct {
	createErr error
	getFn     func(ctx context.Context, hash []byte, purpose string) (rss.Token, error)

	created []rss.Token
}

func (f *fakeTokenStore) Create(ctx context.Context, t rss.Token) error {
	if f.createErr != nil {
		return f.createErr
	}
	f.created = append(f.created, t)
	return nil
}

func (f *fakeTokenStore) Get(ctx context.Context, hash []byte, purpose string) (rss.Token, error) {
	return f.getFn(ctx, hash, purpose)
}

// fakeInviteStore keeps invites in memory by token hash.
type fakeInviteStore struct {
	invites map[string]rss.Invite // by string(tokenHash)
}

func (f *fakeInviteStore) GetByToken(ctx context.Context, tokenHash []byte) (rss.Invite, error) {
	inv, ok := f.invites[string(tokenHash)]
	if !ok {
		return rss.Invite{}, rss.ErrNoRecord
	}
	return inv, nil
}

// fakeWaitlistStore keeps entries in memory by token hash, as the
// repository does: Join refreshes an unconfirmed entry with the same email
// and refuses a confirmed one.
type fakeWaitlistStore struct {
	joinErr error // returned by Join instead, when set

	entries map[string]rss.WaitlistEntry // by string(tokenHash)
}

func (f *fakeWaitlistStore) Join(ctx context.Context, e rss.WaitlistEntry, tokenHash []byte) (rss.WaitlistEntry, error) {
	if f.joinErr != nil {
		return rss.WaitlistEntry{}, f.joinErr
	}
	if f.entries == nil {
		f.entries = map[string]rss.WaitlistEntry{}
	}
	for h, old := range f.entries {
		if strings.EqualFold(old.Email, e.Email) {
			if !old.ConfirmedAt.IsZero() {
				return rss.WaitlistEntry{}, rss.ErrDuplicateEmail
			}
			e.ID, e.CreatedAt = old.ID, old.CreatedAt
			delete(f.entries, h)
		}
	}
	if e.ID == "" {
		e.ID, e.CreatedAt = fmt.Sprintf("entry-%d", len(f.entries)+1), time.Now()
	}
	f.entries[string(tokenHash)] = e
	return e, nil
}

func (f *fakeWaitlistStore) GetByToken(ctx context.Context, tokenHash []byte) (rss.WaitlistEntry, error) {
	e, ok := f.entries[string(tokenHash)]
	if !ok {
		return rss.WaitlistEntry{}, rss.ErrNoRecord
	}
	return e, nil
}

func (f *fakeWaitlistStore) Confirm(ctx context.Context, tokenHash []byte) error {
	e, ok := f.entries[string(tokenHash)]
	if !ok {
		return rss.ErrNoRecord
	}
	if e.ConfirmedAt.IsZero() {
		e.ConfirmedAt = time.Now()
	}
	f.entries[string(tokenHash)] = e
	return nil
}

func (f *fakeWaitlistStore) Leave(ctx context.Context, tokenHash []byte) error {
	if _, ok := f.entries[string(tokenHash)]; !ok {
		return rss.ErrNoRecord
	}
	delete(f.entries, string(tokenHash))
	return nil
}

type fakeSessionStore struct {
	createFn       func(ctx context.Context, userID string, idleBefore time.Time) (string, error)
	getFn          func(ctx context.Context, id string) (rss.Session, error)
	touchFn        func(ctx context.Context, id string) error
	deleteFn       func(ctx context.Context, id string) error
	deleteOthersFn func(ctx context.Context, userID, keepID string) (int64, error)
}

func (f *fakeSessionStore) Create(ctx context.Context, userID string, idleBefore time.Time) (string, error) {
	return f.createFn(ctx, userID, idleBefore)
}

func (f *fakeSessionStore) Get(ctx context.Context, id string) (rss.Session, error) {
	return f.getFn(ctx, id)
}

func (f *fakeSessionStore) Touch(ctx context.Context, id string) error {
	return f.touchFn(ctx, id)
}

func (f *fakeSessionStore) Delete(ctx context.Context, id string) error {
	return f.deleteFn(ctx, id)
}

func (f *fakeSessionStore) DeleteOthers(ctx context.Context, userID, keepID string) (int64, error) {
	return f.deleteOthersFn(ctx, userID, keepID)
}

type fakeSearchStore struct {
	searchFn func(ctx context.Context, q, siteKey, host string, limit int) ([]rss.SiteWithFeeds, []rss.SiteGroup, error)
}

func (f *fakeSearchStore) Search(ctx context.Context, q, siteKey, host string, limit int) ([]rss.SiteWithFeeds, []rss.SiteGroup, error) {
	return f.searchFn(ctx, q, siteKey, host, limit)
}

type fakeDiscoverStore struct {
	sectionsFn     func(ctx context.Context, userID string, perSection int) ([]rss.DiscoverSection, error)
	listSectionsFn func(ctx context.Context) ([]rss.Section, error)
	sectionFn      func(ctx context.Context, slug string) (rss.Section, error)
	sectionFeedsFn func(ctx context.Context, userID, sectionID string) ([]rss.DiscoverFeed, error)
	sectionPostsFn func(ctx context.Context, userID, sectionID string, before rss.ArticleCursor, limit int) ([]rss.SectionPost, error)
}

func (f *fakeDiscoverStore) Sections(ctx context.Context, userID string, perSection int) ([]rss.DiscoverSection, error) {
	return f.sectionsFn(ctx, userID, perSection)
}

func (f *fakeDiscoverStore) ListSections(ctx context.Context) ([]rss.Section, error) {
	if f.listSectionsFn == nil {
		return nil, nil
	}
	return f.listSectionsFn(ctx)
}

func (f *fakeDiscoverStore) Section(ctx context.Context, slug string) (rss.Section, error) {
	return f.sectionFn(ctx, slug)
}

func (f *fakeDiscoverStore) SectionFeeds(ctx context.Context, userID, sectionID string) ([]rss.DiscoverFeed, error) {
	return f.sectionFeedsFn(ctx, userID, sectionID)
}

func (f *fakeDiscoverStore) SectionPosts(ctx context.Context, userID, sectionID string, before rss.ArticleCursor, limit int) ([]rss.SectionPost, error) {
	return f.sectionPostsFn(ctx, userID, sectionID, before, limit)
}

type fakeLookupStore struct {
	requestFn      func(ctx context.Context, siteKey, url string, homePage bool, doneTTL, failedTTL time.Duration) (rss.Lookup, error)
	getByIDFn      func(ctx context.Context, id string) (rss.Lookup, error)
	getBySiteKeyFn func(ctx context.Context, siteKey string) (rss.Lookup, error)
}

func (f *fakeLookupStore) Request(ctx context.Context, siteKey, url string, homePage bool, doneTTL, failedTTL time.Duration) (rss.Lookup, error) {
	return f.requestFn(ctx, siteKey, url, homePage, doneTTL, failedTTL)
}

func (f *fakeLookupStore) GetByID(ctx context.Context, id string) (rss.Lookup, error) {
	return f.getByIDFn(ctx, id)
}

func (f *fakeLookupStore) GetBySiteKey(ctx context.Context, siteKey string) (rss.Lookup, error) {
	return f.getBySiteKeyFn(ctx, siteKey)
}

type fakeImportStore struct {
	createFn     func(ctx context.Context, userID, filename string, feeds []rss.ImportFeed) (string, error)
	getFn        func(ctx context.Context, id string) (rss.Import, []rss.ImportFeed, error)
	listByUserFn func(ctx context.Context, userID string, limit int) ([]rss.ImportSummary, error)
}

func (f *fakeImportStore) Create(ctx context.Context, userID, filename string, feeds []rss.ImportFeed) (string, error) {
	return f.createFn(ctx, userID, filename, feeds)
}

func (f *fakeImportStore) Get(ctx context.Context, id string) (rss.Import, []rss.ImportFeed, error) {
	return f.getFn(ctx, id)
}

// ListByUser returns no imports when listByUserFn is nil.
func (f *fakeImportStore) ListByUser(ctx context.Context, userID string, limit int) ([]rss.ImportSummary, error) {
	if f.listByUserFn == nil {
		return nil, nil
	}
	return f.listByUserFn(ctx, userID, limit)
}

type fakeRefresher struct {
	refreshFn func(ctx context.Context, feed rss.Feed) (rss.FetchResult, error)
	calls     []rss.Feed
}

func (f *fakeRefresher) Refresh(ctx context.Context, feed rss.Feed) (rss.FetchResult, error) {
	f.calls = append(f.calls, feed)
	return f.refreshFn(ctx, feed)
}

type fakeArticleStore struct {
	getVisibleFn   func(ctx context.Context, userID, id string) (rss.Article, error)
	listByFeedFn   func(ctx context.Context, feedID string, before rss.ArticleCursor, limit int) ([]rss.Article, error)
	listByFeedsFn  func(ctx context.Context, feedIDs []string, before rss.ArticleCursor, limit int) ([]rss.Article, error)
	listTimelineFn func(ctx context.Context, userID string, filter rss.TimelineFilter, before rss.ArticleCursor, limit int) ([]rss.ArticleWithFeed, error)
	listSharedFn   func(ctx context.Context, ownerID string, filter rss.TimelineFilter, limit int) ([]rss.SharedArticle, error)
	reportImageFn  func(ctx context.Context, id string) error
	loadFullFn     func(ctx context.Context, id string) error
	fullArticleFn  func(ctx context.Context, id string) (rss.FullArticle, error)
	publicCopiesFn func(ctx context.Context, canonicalURLs []string) (map[string]bool, error)
}

// PublicCopies returns none when publicCopiesFn is nil.
func (f *fakeArticleStore) PublicCopies(ctx context.Context, canonicalURLs []string) (map[string]bool, error) {
	if f.publicCopiesFn == nil {
		return map[string]bool{}, nil
	}
	return f.publicCopiesFn(ctx, canonicalURLs)
}

// GetVisible returns an article with just its ID when getVisibleFn is nil.
func (f *fakeArticleStore) GetVisible(ctx context.Context, userID, id string) (rss.Article, error) {
	if f.getVisibleFn == nil {
		return rss.Article{ID: id}, nil
	}
	return f.getVisibleFn(ctx, userID, id)
}

func (f *fakeArticleStore) ListByFeed(ctx context.Context, feedID string, before rss.ArticleCursor, limit int) ([]rss.Article, error) {
	if f.listByFeedFn == nil {
		return nil, nil
	}
	return f.listByFeedFn(ctx, feedID, before, limit)
}

func (f *fakeArticleStore) ListByFeeds(ctx context.Context, feedIDs []string, before rss.ArticleCursor, limit int) ([]rss.Article, error) {
	if f.listByFeedsFn == nil {
		return nil, nil
	}
	return f.listByFeedsFn(ctx, feedIDs, before, limit)
}

func (f *fakeArticleStore) ListTimeline(ctx context.Context, userID string, filter rss.TimelineFilter, before rss.ArticleCursor, limit int) ([]rss.ArticleWithFeed, error) {
	if f.listTimelineFn == nil {
		return nil, nil
	}
	return f.listTimelineFn(ctx, userID, filter, before, limit)
}

func (f *fakeArticleStore) ListShared(ctx context.Context, ownerID string, filter rss.TimelineFilter, limit int) ([]rss.SharedArticle, error) {
	if f.listSharedFn == nil {
		return nil, nil
	}
	return f.listSharedFn(ctx, ownerID, filter, limit)
}

func (f *fakeArticleStore) ReportImageFailed(ctx context.Context, id string) error {
	return f.reportImageFn(ctx, id)
}

func (f *fakeArticleStore) LoadFullArticle(ctx context.Context, id string) error {
	return f.loadFullFn(ctx, id)
}

// FullArticle returns none when fullArticleFn is nil.
func (f *fakeArticleStore) FullArticle(ctx context.Context, id string) (rss.FullArticle, error) {
	if f.fullArticleFn == nil {
		return rss.FullArticle{}, nil
	}
	return f.fullArticleFn(ctx, id)
}

type fakeReadStore struct {
	markReadFn       func(ctx context.Context, userID, articleID string) error
	readArticleIDsFn func(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error)
	timelineLineFn   func(ctx context.Context, userID, timelineID string) (rss.TimelineMark, error)
	markSeenFn       func(ctx context.Context, userID, timelineID string, upTo time.Time) error
}

func (f *fakeReadStore) MarkRead(ctx context.Context, userID, articleID string) error {
	if f.markReadFn == nil {
		return nil
	}
	return f.markReadFn(ctx, userID, articleID)
}

func (f *fakeReadStore) ReadArticleIDs(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error) {
	if f.readArticleIDsFn == nil {
		return map[string]bool{}, nil
	}
	return f.readArticleIDsFn(ctx, userID, articleIDs)
}

func (f *fakeReadStore) TimelineLine(ctx context.Context, userID, timelineID string) (rss.TimelineMark, error) {
	if f.timelineLineFn == nil {
		return rss.TimelineMark{}, nil
	}
	return f.timelineLineFn(ctx, userID, timelineID)
}

func (f *fakeReadStore) MarkSeen(ctx context.Context, userID, timelineID string, upTo time.Time) error {
	if f.markSeenFn == nil {
		return nil
	}
	return f.markSeenFn(ctx, userID, timelineID, upTo)
}

type fakeSubscriptionStore struct {
	subscribeFn         func(ctx context.Context, userID, feedID string) error
	unsubscribeFn       func(ctx context.Context, userID, feedID string) error
	subscribedFeedIDsFn func(ctx context.Context, userID string, feedIDs []string) (map[string]bool, error)
	listByUserFn        func(ctx context.Context, userID string) ([]rss.Subscription, error)
	searchFn            func(ctx context.Context, userID, q string, limit int) ([]rss.Subscription, error)
	countFn             func(ctx context.Context, userID string) (int, error)
	followingFn         func(ctx context.Context, userID string, limit int) (rss.Following, error)
	getFn               func(ctx context.Context, userID, feedID string) (rss.Subscription, error)
	renameFn            func(ctx context.Context, userID, feedID, title string) error
	followInsteadFn     func(ctx context.Context, userID, newsletterID string) (rss.Feed, error)
	keepEmailsFn        func(ctx context.Context, userID, feedID string) error
}

func (f *fakeSubscriptionStore) FollowInstead(ctx context.Context, userID, newsletterID string) (rss.Feed, error) {
	return f.followInsteadFn(ctx, userID, newsletterID)
}

func (f *fakeSubscriptionStore) KeepEmails(ctx context.Context, userID, feedID string) error {
	return f.keepEmailsFn(ctx, userID, feedID)
}

func (f *fakeSubscriptionStore) Subscribe(ctx context.Context, userID, feedID string) error {
	if f.subscribeFn == nil {
		return nil
	}
	return f.subscribeFn(ctx, userID, feedID)
}

func (f *fakeSubscriptionStore) Unsubscribe(ctx context.Context, userID, feedID string) error {
	if f.unsubscribeFn == nil {
		return nil
	}
	return f.unsubscribeFn(ctx, userID, feedID)
}

func (f *fakeSubscriptionStore) SubscribedFeedIDs(ctx context.Context, userID string, feedIDs []string) (map[string]bool, error) {
	if f.subscribedFeedIDsFn == nil {
		return map[string]bool{}, nil
	}
	return f.subscribedFeedIDsFn(ctx, userID, feedIDs)
}

func (f *fakeSubscriptionStore) ListByUser(ctx context.Context, userID string) ([]rss.Subscription, error) {
	if f.listByUserFn == nil {
		return nil, nil
	}
	return f.listByUserFn(ctx, userID)
}

func (f *fakeSubscriptionStore) Following(ctx context.Context, userID string, limit int) (rss.Following, error) {
	if f.followingFn == nil {
		return rss.Following{}, nil
	}
	return f.followingFn(ctx, userID, limit)
}

func (f *fakeSubscriptionStore) Search(ctx context.Context, userID, q string, limit int) ([]rss.Subscription, error) {
	if f.searchFn == nil {
		return nil, nil
	}
	return f.searchFn(ctx, userID, q, limit)
}

// Count returns 0 when countFn is nil.
func (f *fakeSubscriptionStore) Count(ctx context.Context, userID string) (int, error) {
	if f.countFn == nil {
		return 0, nil
	}
	return f.countFn(ctx, userID)
}

func (f *fakeSubscriptionStore) Get(ctx context.Context, userID, feedID string) (rss.Subscription, error) {
	if f.getFn == nil {
		return rss.Subscription{}, rss.ErrNoRecord
	}
	return f.getFn(ctx, userID, feedID)
}

func (f *fakeSubscriptionStore) Rename(ctx context.Context, userID, feedID, title string) error {
	if f.renameFn == nil {
		return nil
	}
	return f.renameFn(ctx, userID, feedID, title)
}

// fakeEmailQueue records the messages queued to it, unless err is set.
type fakeEmailQueue struct {
	err error

	mu   sync.Mutex
	sent []mail.Message
}

func (f *fakeEmailQueue) Enqueue(ctx context.Context, m mail.Message) error {
	if f.err != nil {
		return f.err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, m)
	return nil
}

// messages returns the messages queued so far.
func (f *fakeEmailQueue) messages() []mail.Message {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.sent)
}

type fakeSaveStore struct {
	saveFn            func(ctx context.Context, userID, articleID string) error
	unsaveFn          func(ctx context.Context, userID, articleID string) error
	savedArticleIDsFn func(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error)
	listSavedFn       func(ctx context.Context, userID, q string, before rss.ArticleCursor, limit int) ([]rss.SavedArticle, error)
	hasSavesFn        func(ctx context.Context, userID string) (bool, error)
}

func (f *fakeSaveStore) Save(ctx context.Context, userID, articleID string) error {
	if f.saveFn == nil {
		return nil
	}
	return f.saveFn(ctx, userID, articleID)
}

func (f *fakeSaveStore) Unsave(ctx context.Context, userID, articleID string) error {
	if f.unsaveFn == nil {
		return nil
	}
	return f.unsaveFn(ctx, userID, articleID)
}

func (f *fakeSaveStore) SavedArticleIDs(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error) {
	if f.savedArticleIDsFn == nil {
		return map[string]bool{}, nil
	}
	return f.savedArticleIDsFn(ctx, userID, articleIDs)
}

func (f *fakeSaveStore) ListSaved(ctx context.Context, userID, q string, before rss.ArticleCursor, limit int) ([]rss.SavedArticle, error) {
	if f.listSavedFn == nil {
		return nil, nil
	}
	return f.listSavedFn(ctx, userID, q, before, limit)
}

// HasSaves returns false when hasSavesFn is nil.
func (f *fakeSaveStore) HasSaves(ctx context.Context, userID string) (bool, error) {
	if f.hasSavesFn == nil {
		return false, nil
	}
	return f.hasSavesFn(ctx, userID)
}

type fakeStarStore struct {
	starFn              func(ctx context.Context, userID, articleID string) error
	unstarFn            func(ctx context.Context, userID, articleID string) error
	starredArticleIDsFn func(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error)
	listStarredFn       func(ctx context.Context, userID string, filter rss.TimelineFilter, before rss.ArticleCursor, limit int) ([]rss.StarredArticle, error)
}

func (f *fakeStarStore) Star(ctx context.Context, userID, articleID string) error {
	if f.starFn == nil {
		return nil
	}
	return f.starFn(ctx, userID, articleID)
}

func (f *fakeStarStore) Unstar(ctx context.Context, userID, articleID string) error {
	if f.unstarFn == nil {
		return nil
	}
	return f.unstarFn(ctx, userID, articleID)
}

func (f *fakeStarStore) StarredArticleIDs(ctx context.Context, userID string, articleIDs []string) (map[string]bool, error) {
	if f.starredArticleIDsFn == nil {
		return map[string]bool{}, nil
	}
	return f.starredArticleIDsFn(ctx, userID, articleIDs)
}

func (f *fakeStarStore) ListStarred(ctx context.Context, userID string, filter rss.TimelineFilter, before rss.ArticleCursor, limit int) ([]rss.StarredArticle, error) {
	if f.listStarredFn == nil {
		return nil, nil
	}
	return f.listStarredFn(ctx, userID, filter, before, limit)
}

type fakeTagStore struct {
	createFn   func(ctx context.Context, userID, name string) (rss.Tag, error)
	listFn     func(ctx context.Context, userID string) ([]rss.Tag, error)
	getFn      func(ctx context.Context, userID, id string) (rss.Tag, error)
	renameFn   func(ctx context.Context, userID, id, name string) error
	deleteFn   func(ctx context.Context, userID, id string) error
	feedIDsFn  func(ctx context.Context, userID, id string) (map[string]bool, error)
	setFeedsFn func(ctx context.Context, userID, id string, feedIDs []string) error

	setForSubscriptionFn func(ctx context.Context, userID, feedID string, tagIDs, newNames []string) error
}

func (f *fakeTagStore) Create(ctx context.Context, userID, name string) (rss.Tag, error) {
	if f.createFn == nil {
		return rss.Tag{}, nil
	}
	return f.createFn(ctx, userID, name)
}

func (f *fakeTagStore) List(ctx context.Context, userID string) ([]rss.Tag, error) {
	if f.listFn == nil {
		return nil, nil
	}
	return f.listFn(ctx, userID)
}

func (f *fakeTagStore) Get(ctx context.Context, userID, id string) (rss.Tag, error) {
	if f.getFn == nil {
		return rss.Tag{}, rss.ErrNoRecord
	}
	return f.getFn(ctx, userID, id)
}

func (f *fakeTagStore) Rename(ctx context.Context, userID, id, name string) error {
	if f.renameFn == nil {
		return nil
	}
	return f.renameFn(ctx, userID, id, name)
}

func (f *fakeTagStore) Delete(ctx context.Context, userID, id string) error {
	if f.deleteFn == nil {
		return nil
	}
	return f.deleteFn(ctx, userID, id)
}

func (f *fakeTagStore) FeedIDs(ctx context.Context, userID, id string) (map[string]bool, error) {
	if f.feedIDsFn == nil {
		return map[string]bool{}, nil
	}
	return f.feedIDsFn(ctx, userID, id)
}

func (f *fakeTagStore) SetFeeds(ctx context.Context, userID, id string, feedIDs []string) error {
	if f.setFeedsFn == nil {
		return nil
	}
	return f.setFeedsFn(ctx, userID, id, feedIDs)
}

func (f *fakeTagStore) SetForSubscription(ctx context.Context, userID, feedID string, tagIDs, newNames []string) error {
	if f.setForSubscriptionFn == nil {
		return nil
	}
	return f.setForSubscriptionFn(ctx, userID, feedID, tagIDs, newNames)
}

type fakeDebugStore struct {
	siteDebugFn            func(ctx context.Context, siteID string) (rss.SiteDebug, error)
	feedDebugFn            func(ctx context.Context, feedIDs []string) (map[string]rss.FeedDebug, error)
	articleDebugFn         func(ctx context.Context, userID, articleID string) (rss.ArticleDebug, error)
	articlesByExternalIDFn func(ctx context.Context, feedID string, externalIDs []string) (map[string]rss.Article, error)
}

func (f *fakeDebugStore) SiteDebug(ctx context.Context, siteID string) (rss.SiteDebug, error) {
	return f.siteDebugFn(ctx, siteID)
}

func (f *fakeDebugStore) FeedDebug(ctx context.Context, feedIDs []string) (map[string]rss.FeedDebug, error) {
	return f.feedDebugFn(ctx, feedIDs)
}

func (f *fakeDebugStore) ArticleDebug(ctx context.Context, userID, articleID string) (rss.ArticleDebug, error) {
	return f.articleDebugFn(ctx, userID, articleID)
}

// ArticlesByExternalID reports no stored articles when articlesByExternalIDFn
// is nil.
func (f *fakeDebugStore) ArticlesByExternalID(ctx context.Context, feedID string, externalIDs []string) (map[string]rss.Article, error) {
	if f.articlesByExternalIDFn == nil {
		return map[string]rss.Article{}, nil
	}
	return f.articlesByExternalIDFn(ctx, feedID, externalIDs)
}

// fakeFetcher answers with resp or err, and records the URLs and headers
// it was asked for.
type fakeFetcher struct {
	resp *fetch.Response
	err  error

	urls    []string
	headers []http.Header

	postResp *fetch.Response
	postErr  error
	posts    []fakePost
}

func (f *fakeFetcher) Get(ctx context.Context, rawURL string, header http.Header) (*fetch.Response, error) {
	f.urls = append(f.urls, rawURL)
	f.headers = append(f.headers, header.Clone())
	return f.resp, f.err
}

// PostForm records the post and answers with postResp and postErr.
func (f *fakeFetcher) PostForm(ctx context.Context, rawURL string, form url.Values) (*fetch.Response, error) {
	f.posts = append(f.posts, fakePost{URL: rawURL, Form: form})
	return f.postResp, f.postErr
}

// fakePost is a form fakeFetcher was asked to post.
type fakePost struct {
	URL  string
	Form url.Values
}

// fakeDiscoverer answers with res and err, and records the URLs it was asked
// to discover.
type fakeDiscoverer struct {
	res discovery.Result
	err error

	urls []string
}

func (f *fakeDiscoverer) Discover(ctx context.Context, u *url.URL) (discovery.Result, error) {
	f.urls = append(f.urls, u.String())
	return f.res, f.err
}

type fakeTimelineStore struct {
	createFn func(ctx context.Context, userID string, t rss.Timeline) (string, error)
	getFn    func(ctx context.Context, userID, id string) (rss.Timeline, error)
	listFn   func(ctx context.Context, userID string) ([]rss.Timeline, error)
	// listWithFiltersFn falls back to listFn when nil.
	listWithFiltersFn func(ctx context.Context, userID string) ([]rss.Timeline, error)
	listByFeedFn      func(ctx context.Context, userID, feedID string) ([]rss.FeedTimeline, error)
	updateFn          func(ctx context.Context, userID string, t rss.Timeline) error
	deleteFn          func(ctx context.Context, userID, id string) error
	moveFn            func(ctx context.Context, userID, id string, up bool) error
	reorderFn         func(ctx context.Context, userID string, ids []string) error

	shareFn        func(ctx context.Context, userID, id, newToken string) (string, error)
	newShareLinkFn func(ctx context.Context, userID, id, newToken string) error
	unshareFn      func(ctx context.Context, userID, id string) error
	getSharedFn    func(ctx context.Context, token string) (rss.Timeline, string, error)
}

func (f *fakeTimelineStore) Create(ctx context.Context, userID string, t rss.Timeline) (string, error) {
	if f.createFn == nil {
		return "", nil
	}
	return f.createFn(ctx, userID, t)
}

func (f *fakeTimelineStore) Get(ctx context.Context, userID, id string) (rss.Timeline, error) {
	if f.getFn == nil {
		return rss.Timeline{}, rss.ErrNoRecord
	}
	return f.getFn(ctx, userID, id)
}

// List returns only Home (the zero rss.Timeline) when listFn is nil, as
// TimelineRepository.List does for a user without custom timelines.
func (f *fakeTimelineStore) List(ctx context.Context, userID string) ([]rss.Timeline, error) {
	if f.listFn == nil {
		return []rss.Timeline{{}}, nil
	}
	return f.listFn(ctx, userID)
}

func (f *fakeTimelineStore) ListWithFilters(ctx context.Context, userID string) ([]rss.Timeline, error) {
	if f.listWithFiltersFn == nil {
		return f.List(ctx, userID)
	}
	return f.listWithFiltersFn(ctx, userID)
}

func (f *fakeTimelineStore) ListByFeed(ctx context.Context, userID, feedID string) ([]rss.FeedTimeline, error) {
	if f.listByFeedFn == nil {
		return nil, nil
	}
	return f.listByFeedFn(ctx, userID, feedID)
}

func (f *fakeTimelineStore) Update(ctx context.Context, userID string, t rss.Timeline) error {
	if f.updateFn == nil {
		return nil
	}
	return f.updateFn(ctx, userID, t)
}

func (f *fakeTimelineStore) Delete(ctx context.Context, userID, id string) error {
	if f.deleteFn == nil {
		return nil
	}
	return f.deleteFn(ctx, userID, id)
}

func (f *fakeTimelineStore) Move(ctx context.Context, userID, id string, up bool) error {
	if f.moveFn == nil {
		return nil
	}
	return f.moveFn(ctx, userID, id, up)
}

func (f *fakeTimelineStore) Reorder(ctx context.Context, userID string, ids []string) error {
	if f.reorderFn == nil {
		return nil
	}
	return f.reorderFn(ctx, userID, ids)
}

func (f *fakeTimelineStore) Share(ctx context.Context, userID, id, newToken string) (string, error) {
	if f.shareFn == nil {
		return newToken, nil
	}
	return f.shareFn(ctx, userID, id, newToken)
}

func (f *fakeTimelineStore) NewShareLink(ctx context.Context, userID, id, newToken string) error {
	if f.newShareLinkFn == nil {
		return nil
	}
	return f.newShareLinkFn(ctx, userID, id, newToken)
}

func (f *fakeTimelineStore) Unshare(ctx context.Context, userID, id string) error {
	if f.unshareFn == nil {
		return nil
	}
	return f.unshareFn(ctx, userID, id)
}

func (f *fakeTimelineStore) GetShared(ctx context.Context, token string) (rss.Timeline, string, error) {
	if f.getSharedFn == nil {
		return rss.Timeline{}, "", rss.ErrNoRecord
	}
	return f.getSharedFn(ctx, token)
}

type fakeDatabase struct {
	pingFn func(ctx context.Context) error
}

func (f *fakeDatabase) PingContext(ctx context.Context) error {
	if f.pingFn == nil {
		return nil
	}
	return f.pingFn(ctx)
}

// observation is one request fakeRecorder was told about.
type observation struct {
	route, method string
	status        int
	d             time.Duration
	bytes         int
}

// fakeRecorder records the requests it's told about.
type fakeRecorder struct {
	mu   sync.Mutex
	seen []observation
}

func (f *fakeRecorder) Observe(route, method string, status int, d time.Duration, bytes int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.seen = append(f.seen, observation{route, method, status, d, bytes})
}

func (f *fakeRecorder) observations() []observation {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]observation(nil), f.seen...)
}

// fakeErrorLog keeps the server errors it's given.
type fakeErrorLog struct {
	mu   sync.Mutex
	errs []rss.ServerError
}

func (f *fakeErrorLog) Record(e rss.ServerError) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.errs = append(f.errs, e)
}

func (f *fakeErrorLog) recorded() []rss.ServerError {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]rss.ServerError(nil), f.errs...)
}

// fakeRUMStore keeps the real-user views it's given, or fails with err.
type fakeRUMStore struct {
	mu    sync.Mutex
	err   error
	views []rss.RUMView
}

func (f *fakeRUMStore) Record(_ context.Context, v rss.RUMView) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	f.views = append(f.views, v)
	return nil
}

func (f *fakeRUMStore) recorded() []rss.RUMView {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]rss.RUMView(nil), f.views...)
}

type fakeNewsletterStore struct {
	currentFn func(ctx context.Context, userID string) (rss.NewsletterAddress, error)
	newFn     func(ctx context.Context, userID, localPart string) (rss.NewsletterAddress, error)
	made      []string // local parts NewAddress was asked for

	// held is the held mail by ID, every reader's; nil holds nothing.
	held       map[string]rss.HeldEmail
	done       []string  // held IDs HeldDone was asked for
	opened     []string  // held IDs HeldOpened was asked for
	hid        []string  // readers HideConfirmationNotice was asked for
	hidUpTo    time.Time // its upTo, the last time
	waitingErr error     // WaitingConfirmations' error
	followFn   func(ctx context.Context, userID, id string) (string, error)
	blockFn    func(ctx context.Context, userID, id string) error
	unblocked  []string
	blocked    []rss.BlockedSender
	unfollowed []rss.Feed

	// signups are the reader's recent presses of Sign up, newest first,
	// every reader's alike; recorded the site IDs RecordSignup was asked
	// for; signupFeeds the feed SignupFeed finds by site ID.
	signups     []rss.NewsletterSignup
	recorded    []string
	signupFeeds map[string]string
}

func (f *fakeNewsletterStore) RecordSignup(ctx context.Context, userID, siteID string) error {
	f.recorded = append(f.recorded, siteID)
	return nil
}

func (f *fakeNewsletterStore) RecentSignups(ctx context.Context, userID string) ([]rss.NewsletterSignup, error) {
	return f.signups, nil
}

func (f *fakeNewsletterStore) SignupFeed(ctx context.Context, userID string, s rss.NewsletterSignup) (string, error) {
	if id, ok := f.signupFeeds[s.SiteID]; ok {
		return id, nil
	}
	return "", rss.ErrNoRecord
}

func (f *fakeNewsletterStore) HeldEmails(ctx context.Context, userID string) ([]rss.HeldEmail, error) {
	var out []rss.HeldEmail
	for _, h := range f.held {
		if h.UserID == userID {
			out = append(out, h)
		}
	}
	slices.SortFunc(out, func(a, b rss.HeldEmail) int { return b.ReceivedAt.Compare(a.ReceivedAt) })
	return out, nil
}

// HeldEmail finds a waiting held email: not one HeldDone marked done.
func (f *fakeNewsletterStore) HeldEmail(ctx context.Context, userID, id string) (rss.HeldEmail, error) {
	h, ok := f.held[id]
	if !ok || h.UserID != userID || slices.Contains(f.done, id) {
		return rss.HeldEmail{}, rss.ErrNoRecord
	}
	return h, nil
}

func (f *fakeNewsletterStore) WaitingConfirmations(ctx context.Context, userID string) ([]rss.HeldEmail, error) {
	if f.waitingErr != nil {
		return nil, f.waitingErr
	}
	all, _ := f.HeldEmails(ctx, userID)
	var out []rss.HeldEmail
	for _, h := range all {
		if h.Kind == rss.HeldConfirmation {
			out = append(out, h)
		}
	}
	return out, nil
}

func (f *fakeNewsletterStore) HeldOpened(ctx context.Context, userID, id string) error {
	if _, err := f.HeldEmail(ctx, userID, id); err != nil {
		return err
	}
	f.opened = append(f.opened, id)
	return nil
}

func (f *fakeNewsletterStore) HideConfirmationNotice(ctx context.Context, userID string, upTo time.Time) error {
	f.hid = append(f.hid, userID)
	f.hidUpTo = upTo
	return nil
}

// HeldDone marks the held email done; done twice is fine, as in the
// repository.
func (f *fakeNewsletterStore) HeldDone(ctx context.Context, userID, id string) (rss.HeldEmail, error) {
	h, ok := f.held[id]
	if !ok || h.UserID != userID {
		return rss.HeldEmail{}, rss.ErrNoRecord
	}
	f.done = append(f.done, id)
	return h, nil
}

func (f *fakeNewsletterStore) FollowHeld(ctx context.Context, userID, id string) (string, error) {
	if f.followFn == nil {
		return "", rss.ErrNoRecord
	}
	return f.followFn(ctx, userID, id)
}

func (f *fakeNewsletterStore) BlockHeld(ctx context.Context, userID, id string) error {
	if f.blockFn == nil {
		return rss.ErrNoRecord
	}
	return f.blockFn(ctx, userID, id)
}

func (f *fakeNewsletterStore) Unblock(ctx context.Context, userID, sender string) error {
	f.unblocked = append(f.unblocked, sender)
	return nil
}

func (f *fakeNewsletterStore) BlockedSenders(ctx context.Context, userID string) ([]rss.BlockedSender, error) {
	return f.blocked, nil
}

func (f *fakeNewsletterStore) UnfollowedNewsletters(ctx context.Context, userID string) ([]rss.Feed, error) {
	return f.unfollowed, nil
}

func (f *fakeNewsletterStore) CurrentAddress(ctx context.Context, userID string) (rss.NewsletterAddress, error) {
	if f.currentFn == nil {
		return rss.NewsletterAddress{}, rss.ErrNoRecord
	}
	return f.currentFn(ctx, userID)
}

func (f *fakeNewsletterStore) NewAddress(ctx context.Context, userID, localPart string) (rss.NewsletterAddress, error) {
	f.made = append(f.made, localPart)
	if f.newFn == nil {
		return rss.NewsletterAddress{UserID: userID, LocalPart: localPart}, nil
	}
	return f.newFn(ctx, userID, localPart)
}
