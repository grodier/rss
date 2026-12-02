-- +goose Up
ALTER TABLE feeds ADD COLUMN kind TEXT NOT NULL DEFAULT 'web'
    CHECK (kind IN ('web', 'newsletter')); -- web: fetched from its URL; newsletter: a reader's, made from their mail (owner_id set)
UPDATE feeds SET kind = 'newsletter' WHERE owner_id IS NOT NULL;

-- +goose Down
ALTER TABLE feeds DROP COLUMN kind;
