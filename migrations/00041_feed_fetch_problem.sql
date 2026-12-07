-- +goose Up
ALTER TABLE feeds ADD COLUMN fetch_problem TEXT NOT NULL DEFAULT ''
    CHECK (fetch_problem IN ('', 'unreachable', 'timeout', 'not_found', 'forbidden', 'error', 'not_feed')); -- why the last attempt failed, as readers are told it (rss.FetchProblem); '' after a success
-- Failing feeds get theirs from the message the fetch recorded.
UPDATE feeds SET fetch_problem = CASE
        WHEN last_error LIKE 'ingest: not a feed%' OR last_error LIKE '%response too large%' THEN 'not_feed'
        WHEN last_error ~ 'status 404$' THEN 'not_found'
        WHEN last_error ~ 'status (401|403)$' THEN 'forbidden'
        WHEN last_error ~ 'status [0-9]+$' OR last_error LIKE '%too many redirects%' THEN 'error'
        WHEN last_error ILIKE '%timeout%' OR last_error LIKE '%deadline exceeded%' THEN 'timeout'
        ELSE 'unreachable'
    END
WHERE consecutive_failures > 0 AND gone_at IS NULL AND last_error <> '';

-- +goose Down
ALTER TABLE feeds DROP COLUMN fetch_problem;
