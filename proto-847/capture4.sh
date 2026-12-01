#!/bin/bash
# Round 4 decision pack: options P (pa) and F (pf).
S=/tmp/claude-0/-home-user-rss/5806963d-058a-513c-83bb-a408e122cbd5/scratchpad; cd /home/user/rss && set -a && . ./.env && set +a; R=$1; rm -rf $R; mkdir -p $R
SITE=/sites/765eb60b-2d08-4784-8de2-7f75c3013698; STAR=/timelines/bcb38883-be54-4598-81a7-887421333864
q(){ psql "$RSS_DB_DSN" -qAtc "$1"; }
two_on(){ q "INSERT INTO held_emails (user_id, kind, sender, from_name, from_address, subject, content, external_id, action_url, received_at) SELECT id,'confirmation','longreads.beehiiv.com','Weekend Longreads','hello@longreads.beehiiv.com','Please confirm','<p>Confirm</p>','held-2','https://longreads.beehiiv.com/confirm?x=1', now()-interval '1 hour' FROM users WHERE email='alex@example.com'"; }
two_off(){ q "DELETE FROM held_emails WHERE external_id='held-2'"; }
five_on(){ q "INSERT INTO held_emails (user_id, kind, sender, from_name, from_address, subject, content, external_id, action_url, received_at) SELECT u.id,'confirmation',x.s,x.n,'hello@'||x.s,'Please confirm','<p>Confirm</p>','five-'||x.s,'https://'||x.s||'/confirm?x=1', now()-x.i*interval '7 minutes' FROM users u, (VALUES ('longreads.beehiiv.com','Weekend Longreads',1),('morningfield.substack.com','Morning Field',2),('tinybinder.ck.page','The Tiny Binder',3),('citybeat.news','City Beat Daily',4)) x(s,n,i) WHERE u.email='alex@example.com'"; }
five_off(){ q "DELETE FROM held_emails WHERE external_id LIKE 'five-%'"; }
shoot(){ local o=$1 p=$2 st=$3; local O=$R/$o
  PROTO=$p STATE=$st node $S/shot.js $O / "/feeds?kind=newsletters" /feeds /settings /saved
  PROTO=$p STATE=$st THEME=dark node $S/shot.js $O / "/feeds?kind=newsletters"
  PROTO=$p STATE=$st W=390 node $S/shot.js $O $STAR
  q "update users set layout='cards'"; PROTO=$p STATE=$st LAYOUT=cards node $S/shot.js $O /; PROTO=$p STATE=$st LAYOUT=cards THEME=dark W=390 node $S/shot.js $O /; q "update users set layout='headlines'"
  two_on; PROTO=$p STATE=$st W=390 node $S/shot.js $O/two-waiting / "/feeds?kind=newsletters"; two_off
  five_on; PROTO=$p STATE=$st node $S/shot.js $O/five-waiting-first-start / "/feeds?kind=newsletters" /settings; five_off
  q "update users set email_confirmed_at=null"; PROTO=$p STATE=$st W=390 node $S/shot.js $O/email-unconfirmed /; q "update users set email_confirmed_at=now()"
  PROV=1 PROTO=$p STATE=$st W=390 node $S/shot.js $O/signed-up-in-paper-round / "/feeds?kind=newsletters"
}
shoot option-p pa ""
PROTO=pa STATE=hidden W=390 node $S/shot.js $R/option-p/after-close-on-home / "/feeds?kind=newsletters"
shoot option-f-first-page-after-arrival pf flash
PROTO=pf node $S/shot.js $R/option-f-later-pages / /saved
PROTO=pa STATE=opened W=390 node $S/shot.js $R/shared/after-confirm "/feeds?kind=newsletters" /
two_on; PROTO=pa STATE=opened W=390 node $S/shot.js $R/shared/after-confirm-with-another-waiting "/feeds?kind=newsletters"; two_off
PROTO=pa node $S/shot.js $R/site-page/arrived $SITE
PROTO=pa STATE=opened node $S/shot.js $R/site-page/after-confirm $SITE
PROTO=pa STATE=subscribed node $S/shot.js $R/site-page/after-first-issue $SITE
q "update held_emails set done_at=now()"; PROTO=pa STATE=waiting node $S/shot.js $R/site-page/after-sign-up $SITE; PROTO=x node $S/shot.js $R/site-page/before-sign-up $SITE; PROTO=x W=390 node $S/shot.js $R/nothing-waiting / "/feeds?kind=newsletters" /settings; q "update held_emails set done_at=null"
HID=$(q "select id from held_emails where external_id='held-1'"); PROTO=x node $S/shot.js $R/held-email-page /settings/newsletters/held/$HID
python3 $S/rename.py $R
