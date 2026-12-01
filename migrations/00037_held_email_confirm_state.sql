-- +goose Up
-- How a waiting confirmation reaches the reader (#847): Confirm is recorded as opened rather than done, since the reader may not finish on the publisher's page, and ✕ on Home's notice hides confirmations from it; both leave them waiting in My feeds and Settings › Newsletters.
ALTER TABLE held_emails ADD COLUMN opened_at TIMESTAMPTZ;        -- when the reader last pressed Confirm; it's done when its newsletter arrives, when dismissed, or at expiry
ALTER TABLE held_emails ADD COLUMN notice_hidden_at TIMESTAMPTZ; -- when the reader hid it from Home's notice

-- +goose Down
ALTER TABLE held_emails DROP COLUMN notice_hidden_at;
ALTER TABLE held_emails DROP COLUMN opened_at;
