-- +goose Up
-- A newsletter feed's fields, set by SaveNewsletter: sender when the feed is made, the rest from its latest email that isn't a hand-forward; '' and false on web feeds.
ALTER TABLE feeds ADD COLUMN sender TEXT NOT NULL DEFAULT '';                     -- a newsletter feed's sender key (newsletter.Sender); '' on web feeds
ALTER TABLE feeds ADD COLUMN sender_address TEXT NOT NULL DEFAULT '';             -- the From address of its latest email that isn't a hand-forward
ALTER TABLE feeds ADD COLUMN reply_to TEXT NOT NULL DEFAULT '';                   -- that email's Reply-To, else From
ALTER TABLE feeds ADD COLUMN unsubscribe_url TEXT NOT NULL DEFAULT '';            -- that email's https List-Unsubscribe, only when it was sent to the reader's newsletter address
ALTER TABLE feeds ADD COLUMN unsubscribe_one_click BOOLEAN NOT NULL DEFAULT false; -- whether that email allowed RFC 8058 one-click (List-Unsubscribe-Post)
ALTER TABLE feeds ADD COLUMN forwarded BOOLEAN NOT NULL DEFAULT false;            -- its latest email came forwarded from the reader's own inbox: never unsubscribe it from here
ALTER TABLE feeds ADD COLUMN last_email_note TEXT NOT NULL DEFAULT '';            -- how its latest email was authenticated and sorted, for debug mode; never a subject or body
CREATE UNIQUE INDEX feeds_owner_sender ON feeds (owner_id, sender) WHERE owner_id IS NOT NULL;

-- +goose Down
DROP INDEX feeds_owner_sender;
ALTER TABLE feeds DROP COLUMN last_email_note;
ALTER TABLE feeds DROP COLUMN forwarded;
ALTER TABLE feeds DROP COLUMN unsubscribe_one_click;
ALTER TABLE feeds DROP COLUMN unsubscribe_url;
ALTER TABLE feeds DROP COLUMN reply_to;
ALTER TABLE feeds DROP COLUMN sender_address;
ALTER TABLE feeds DROP COLUMN sender;
