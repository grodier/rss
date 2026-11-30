-- +goose Up
-- Mail held for the reader instead of their timeline (#833): confirmations, Gmail's forwarding confirmation, and other mail.
CREATE TABLE held_emails (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('confirmation', 'forwarding', 'other')),
    sender TEXT NOT NULL,                  -- as feeds.sender
    from_name TEXT NOT NULL DEFAULT '',
    from_address TEXT NOT NULL,
    subject TEXT NOT NULL DEFAULT '',
    excerpt TEXT NOT NULL DEFAULT '',      -- as articles.excerpt, for the row and the article Follow sender makes
    image_url TEXT NOT NULL DEFAULT '',    -- as articles.image_url
    content TEXT NOT NULL DEFAULT '',      -- the email's HTML, at most 1 MiB, sanitized when shown
    external_id TEXT NOT NULL,             -- as articles.external_id, so an email processed twice is held once
    url TEXT NOT NULL DEFAULT '',          -- as articles.url: its view-online link
    canonical_url TEXT NOT NULL DEFAULT '', -- as articles.canonical_url
    action_url TEXT NOT NULL DEFAULT '',   -- a confirmation's link, or Gmail's forwarding confirmation's
    reason TEXT NOT NULL DEFAULT '',       -- why it was held, with the authentication verdict; shown in debug mode
    unverified BOOLEAN NOT NULL DEFAULT false, -- its sender failed authentication: never followed
    received_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    done_at TIMESTAMPTZ,                   -- confirmed, followed, or dismissed
    UNIQUE (user_id, external_id)
);
CREATE INDEX held_emails_user ON held_emails (user_id, received_at DESC);

-- Senders without a feed that a reader blocked: their mail is dropped.
CREATE TABLE newsletter_blocks (
    user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    sender TEXT NOT NULL, -- as feeds.sender
    blocked_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (user_id, sender)
);

-- +goose Down
DROP TABLE newsletter_blocks;
DROP TABLE held_emails;
