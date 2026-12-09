-- +goose Up
-- A newsletter feed whose emails turned out to be a web feed's posts:
-- 2 of its latest 3 articles share a canonical URL with articles of that one
-- web feed. Set by SaveNewsletter's check after each newsletter article, which
-- stops once it's set or once the newsletter has more than 10 articles.
ALTER TABLE feeds ADD COLUMN same_as_feed_id UUID REFERENCES feeds(id) ON DELETE SET NULL; -- a newsletter feed whose emails are the posts of this web feed
ALTER TABLE feeds ADD COLUMN feed_offer_dismissed_at TIMESTAMPTZ;                        -- when the reader chose to keep the emails

-- +goose Down
ALTER TABLE feeds DROP COLUMN feed_offer_dismissed_at;
ALTER TABLE feeds DROP COLUMN same_as_feed_id;
