\set uid `psql "$RSS_DB_DSN" -Atc "select id from users where email='alex@example.com'"`
UPDATE users SET email_confirmed_at = now() WHERE id = :'uid';
INSERT INTO user_features (user_id, feature, source) VALUES (:'uid','newsletters','admin') ON CONFLICT DO NOTHING;
INSERT INTO newsletter_addresses (user_id, local_part) VALUES (:'uid','alex.k7q2mp') ON CONFLICT DO NOTHING;

-- sites and feeds
WITH s AS (
  INSERT INTO sites (host, url, title, description, icon_checked_at) VALUES
   ('longfield.press','https://longfield.press/','The Long Field','Essays on land, weather and work', now()),
   ('harbornotes.org','https://harbornotes.org/','Harbor Notes','A small newsroom on the coast', now()),
   ('quietcompute.dev','https://quietcompute.dev/','Quiet Compute','Software, slowly', now()),
   ('saltandsignal.net','https://saltandsignal.net/','Salt & Signal','Science for the curious', now()),
   ('openkitchen.blog','https://openkitchen.blog/','Open Kitchen','Recipes and the stories around them', now())
  RETURNING id, host, url, title)
INSERT INTO feeds (site_id, url, site_url, title, last_fetched_at, next_fetch_at, posts_per_week)
SELECT id, url||'feed.xml', url, title, now(), now()+interval '1 day', 4 FROM s;

INSERT INTO subscriptions (user_id, feed_id) SELECT :'uid', f.id FROM feeds f WHERE f.owner_id IS NULL;

-- newsletter feeds
INSERT INTO feeds (site_id, url, site_url, title, owner_id, sender, sender_address, last_fetched_at, next_fetch_at)
SELECT s.id, 'newsletter:'||x.sender, '', x.title, :'uid', x.sender, x.addr, now(), now()+interval '100 years'
FROM sites s, (VALUES ('sundayledger.com','The Sunday Ledger','hello@sundayledger.com'),
                      ('fieldnotes@buttondown.email','Field Notes Weekly','fieldnotes@buttondown.email')) x(sender,title,addr)
WHERE s.host='newsletters';
INSERT INTO subscriptions (user_id, feed_id) SELECT :'uid', f.id FROM feeds f WHERE f.owner_id = :'uid';

-- articles
INSERT INTO articles (feed_id, external_id, url, canonical_url, title, summary, excerpt, image_url, authors, published_at, timeline_at)
SELECT f.id, 'a'||i||f.title, 'https://'||split_part(f.site_url,'/',3)||'/p/'||i, 'https://'||split_part(f.site_url,'/',3)||'/p/'||i||'c',
  t.title, '<p>'||t.ex||'</p>', t.ex,
  CASE WHEN i % 3 <> 1 THEN 'https://img.test/'||(i % 7)||'.svg' ELSE '' END,
  ARRAY[t.author], now() - (i * interval '47 minutes') - (abs(hashtext(f.title)) % 40) * interval '1 minute',
  now() - (i * interval '47 minutes') - (abs(hashtext(f.title)) % 40) * interval '1 minute'
FROM feeds f
JOIN LATERAL (SELECT row_number() OVER () AS i, * FROM (VALUES
 ('The last hay meadow in the valley','Nobody mows by hand anymore, except for one family who never stopped. A season spent learning why.','Mara Quill'),
 ('What the tide tables don''t tell you','Harbor pilots read the water with instruments and instinct. We rode along on the night shift.','Tom Ade'),
 ('A slower way to ship software','Small teams that release monthly report fewer incidents and calmer weeks. Is the cadence the cause?','Ines Varga'),
 ('Why bread rises differently in winter','Your kitchen is a climate. Here is how to read it, and what to change when the dough goes quiet.','Pia Lund'),
 ('The physics of a perfect skipping stone','Angle, spin and a little luck: researchers finally measured all three on a real lake.','Dev Rao'),
 ('Notes from a town meeting about the old pier','Three hours, two hundred residents and one question nobody could answer: who owns the water?','Tom Ade'),
 ('Rewriting a parser without breaking anyone','We swapped the engine under a live product. The trick was boring: twelve weeks of shadow traffic.','Ines Varga')
) v(title, ex, author)) t ON true
WHERE (f.owner_id IS NULL) AND ((t.i + abs(hashtext(f.title))) % 3 <> 0);

INSERT INTO articles (feed_id, external_id, url, title, summary, content, excerpt, authors, published_at, timeline_at)
SELECT f.id, 'n1'||f.title, '', CASE WHEN f.title LIKE 'The Sunday%' THEN 'Five things worth your Sunday' ELSE 'Issue 112: On keeping a notebook' END,
 '', '<p>Hello, readers.</p>', CASE WHEN f.title LIKE 'The Sunday%' THEN 'A long read, a short film and the best soup of the season.' ELSE 'Paper, pens and why the habit sticks when apps don''t.' END,
 '{}', now() - interval '3 hours', now() - interval '3 hours'
FROM feeds f WHERE f.owner_id = :'uid';

-- held confirmation (waiting)
INSERT INTO held_emails (user_id, kind, sender, from_name, from_address, subject, excerpt, content, external_id, action_url, reason, received_at)
VALUES (:'uid','confirmation','theoverlap.substack.com','The Overlap','theoverlap@substack.com','Confirm your subscription to The Overlap',
 'Tap the button below to confirm your subscription.','<p>Hi! Please confirm your subscription to <b>The Overlap</b> by clicking the button below.</p><p><a href="https://theoverlap.substack.com/subscribe/confirm?token=abc">Confirm subscription</a></p><p>If you didn''t sign up, ignore this email.</p>',
 'held-1','https://theoverlap.substack.com/subscribe/confirm?token=abc','a confirmation', now() - interval '6 minutes');
