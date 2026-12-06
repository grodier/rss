-- +goose Up
-- A feed's article's text, extracted from its web page when a reader asked
-- for it (Load full article), shared by every reader of the article; the
-- feed's own summary and content stay in articles. A row is written once
-- its job ends: content '' means the page had no article to extract, or
-- couldn't be fetched, and it isn't fetched again. See
-- ArticleRepository.LoadFullArticle.
CREATE TABLE full_articles (
    article_id UUID PRIMARY KEY
        REFERENCES articles(id)
        ON DELETE CASCADE,
    content TEXT NOT NULL DEFAULT '', -- raw HTML from enrich.Extract; sanitize before rendering as HTML
    created_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- A reader asked for the article's full text: the job extracts it from the
-- page and writes full_articles when it ends, and is claimed whether or not
-- the feed is wanted.
ALTER TABLE enrich_jobs ADD COLUMN full_article BOOLEAN NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE enrich_jobs DROP COLUMN full_article;
DROP TABLE full_articles;
