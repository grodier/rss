-- +goose Up
-- Rows the previous version made while #906 deployed, without a kind.
UPDATE feeds SET kind = 'newsletter' WHERE owner_id IS NOT NULL AND kind = 'web';
ALTER TABLE feeds DROP CONSTRAINT feeds_kind_check,
    ADD CONSTRAINT feeds_kind_check CHECK (kind IN ('web', 'newsletter', 'clippings')), -- clippings: a reader's, of the articles they clip
    ADD CONSTRAINT feeds_owned_kind CHECK ((owner_id IS NULL) = (kind = 'web'));
CREATE UNIQUE INDEX feeds_owner_clippings ON feeds (owner_id) WHERE kind = 'clippings'; -- one Clippings feed per reader
-- The internal site of every Clippings feed; never listed, matched, fetched or checked.
INSERT INTO sites (host, url, title, icon_checked_at) VALUES ('clippings', '', 'Clippings', now())
ON CONFLICT (host) DO NOTHING;

-- +goose Down
DELETE FROM feeds WHERE kind = 'clippings';
DELETE FROM sites WHERE host = 'clippings';
DROP INDEX feeds_owner_clippings;
ALTER TABLE feeds DROP CONSTRAINT feeds_owned_kind, DROP CONSTRAINT feeds_kind_check,
    ADD CONSTRAINT feeds_kind_check CHECK (kind IN ('web', 'newsletter'));
