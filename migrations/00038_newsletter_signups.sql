-- +goose Up
-- When a reader last pressed Sign up on a site's newsletter row (#902), so a confirmation that follows within rss.NewsletterSignupFor is expected; the newsletter runner deletes a reader's older rows when it processes their next email.
CREATE TABLE newsletter_signups (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    site_id UUID NOT NULL REFERENCES sites(id) ON DELETE CASCADE,
    signed_up_at TIMESTAMPTZ NOT NULL DEFAULT now(), -- the reader's latest press of Sign up on the site's newsletter row
    PRIMARY KEY (user_id, site_id)
);

-- +goose Down
DROP TABLE newsletter_signups;
