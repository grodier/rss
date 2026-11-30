-- +goose Up
-- A newsletter a site offers, found from a sign-up form on its home page by a lookup (#836).
CREATE TABLE site_newsletters (
    site_id UUID PRIMARY KEY REFERENCES sites(id) ON DELETE CASCADE,
    platform TEXT NOT NULL,   -- substack, ghost, buttondown, beehiiv, mailchimp, kit or mailerlite
    signup_url TEXT NOT NULL, -- where the reader signs up: the platform's sign-up page, else the page with the form
    found_at TIMESTAMPTZ NOT NULL DEFAULT now() -- when a lookup of the home page last found it
);

-- +goose Down
DROP TABLE site_newsletters;
