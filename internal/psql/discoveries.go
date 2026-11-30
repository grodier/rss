package psql

import (
	"context"
	"database/sql"

	"github.com/grodier/rss/internal/rss"
)

type DiscoveryRepository struct {
	DB *sql.DB
}

func NewDiscoveryRepository(db *sql.DB) *DiscoveryRepository {
	return &DiscoveryRepository{DB: db}
}

// Save upserts the site, its feeds (each with SiteID set to the site's ID)
// and each feed's articles (see saveArticles, which also sets the feed's
// last_fetched_at) in one transaction, and returns the site ID. siteFromHome
// says the site's details were read from its home page (see upsertSite);
// only then is newsletter the site's newsletter, saved (its SiteID is
// ignored), or, when nil, deleted, since the home page had no sign-up form.
// A lookup of another page never saw the form, so it leaves the site's
// newsletter alone.
func (r *DiscoveryRepository) Save(ctx context.Context, site rss.Site, siteFromHome bool, newsletter *rss.SiteNewsletter, feeds []rss.FeedWithArticles) (string, error) {
	tx, err := r.DB.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	// The error after a successful Commit is expected and ignored.
	defer tx.Rollback()

	siteID, err := upsertSite(ctx, tx, site, siteFromHome)
	if err != nil {
		return "", err
	}
	if siteFromHome {
		if err := saveSiteNewsletter(ctx, tx, siteID, newsletter); err != nil {
			return "", err
		}
	}

	for _, f := range feeds {
		f.Feed.SiteID = siteID
		id, err := upsertFeed(ctx, tx, f.Feed)
		if err != nil {
			return "", err
		}
		if _, err := saveArticles(ctx, tx, id, f.Articles); err != nil {
			return "", err
		}
	}

	if err := tx.Commit(); err != nil {
		return "", err
	}

	return siteID, nil
}

// saveSiteNewsletter makes n the site's newsletter, or deletes the site's
// newsletter when n is nil.
func saveSiteNewsletter(ctx context.Context, q querier, siteID string, n *rss.SiteNewsletter) error {
	if n == nil {
		_, err := q.ExecContext(ctx, `DELETE FROM site_newsletters WHERE site_id = $1`, siteID)
		return err
	}
	stmt := `INSERT INTO site_newsletters (site_id, platform, signup_url)
		VALUES ($1, $2, $3)
		ON CONFLICT (site_id) DO UPDATE SET
			platform = EXCLUDED.platform,
			signup_url = EXCLUDED.signup_url,
			found_at = now()`
	_, err := q.ExecContext(ctx, stmt, siteID, n.Platform, n.SignupURL)
	return err
}
