-- +goose Up
-- Before #833, a confirmation carrying List-Unsubscribe or List-Id started a
-- newsletter feed (#829's stopgap), so it sat in the reader's timeline as an
-- article. #833 holds confirmations on Settings › Newsletters instead, and
-- this moves those articles there.
--
-- A feed's confirmation is its first article (a confirmation comes before
-- its newsletter) whose subject reads as one, as newsletter.Classify's
-- confirmWords do. When the feed has nothing else, the confirmation was the
-- only thing that made it: it waits as a held confirmation (kept 14 days from
-- when it arrived, as any is), and the feed is deleted, as the newsletter
-- starts it again once it's confirmed. When issues have arrived since, it was
-- confirmed, and the article is just deleted. Its link is found as
-- newsletter.ConfirmLink finds it, as closely as a pattern can: the first
-- https link whose text, else whose URL, says confirm, verify or activate.
CREATE TEMP TABLE confirmation_articles ON COMMIT DROP AS
SELECT a.id, a.feed_id, f.owner_id, f.sender, f.title AS feed_title,
    coalesce(nullif(f.sender_address, ''), f.sender) AS from_address,
    a.title, a.excerpt, a.image_url, a.content, a.external_id, a.url, a.canonical_url,
    coalesce(a.published_at, a.created_at) AS received_at,
    NOT EXISTS (SELECT 1 FROM articles o WHERE o.feed_id = a.feed_id AND o.id <> a.id) AS alone
FROM (
    SELECT DISTINCT ON (a.feed_id) a.id
    FROM articles a JOIN feeds f ON f.id = a.feed_id
    WHERE f.owner_id IS NOT NULL
    ORDER BY a.feed_id, a.created_at, a.id
) firsts
JOIN articles a ON a.id = firsts.id
JOIN feeds f ON f.id = a.feed_id
WHERE a.title ~* '\m(confirm|confirmation|verify|verification|activate|activation|double[- ]opt[- ]in)\M';

INSERT INTO held_emails (user_id, kind, sender, from_name, from_address, subject, excerpt, image_url,
    content, external_id, url, canonical_url, action_url, reason, received_at)
SELECT owner_id, 'confirmation', sender, feed_title, from_address, title, excerpt, image_url,
    content, external_id, url, canonical_url,
    replace(coalesce(
        substring(content from '(?i)<a\s[^>]*href="(https://[^"]+)"[^>]*>[^<]*(?:confirm|verify|activat)'),
        substring(content from '(?i)href="(https://[^"]*(?:confirm|verify|activat)[^"]*)"'),
        ''), '&amp;', '&'),
    'Subject looks like a confirmation; moved from the timeline (made an article before #833)',
    received_at
FROM confirmation_articles
WHERE alone
ON CONFLICT (user_id, external_id) DO NOTHING;

DELETE FROM feeds WHERE id IN (SELECT feed_id FROM confirmation_articles WHERE alone);
DELETE FROM articles WHERE id IN (SELECT id FROM confirmation_articles WHERE NOT alone);

-- +goose Down
-- Nothing: the confirmations wait on Settings › Newsletters, where #833's
-- code expects them.
SELECT 1;
