#!/bin/bash
S=/tmp/claude-0/-home-user-rss/5806963d-058a-513c-83bb-a408e122cbd5/scratchpad; cd /home/user/rss && set -a && . ./.env && set +a; R=$1; rm -rf $R; mkdir -p $R
SITE=/sites/765eb60b-2d08-4784-8de2-7f75c3013698; STAR=/timelines/bcb38883-be54-4598-81a7-887421333864
q(){ psql "$RSS_DB_DSN" -qAtc "$1"; }
two_on(){ q "INSERT INTO held_emails (user_id, kind, sender, from_name, from_address, subject, content, external_id, action_url, received_at) SELECT id,'confirmation','longreads.beehiiv.com','Weekend Longreads','hello@longreads.beehiiv.com','Please confirm','<p>Confirm</p>','held-2','https://longreads.beehiiv.com/confirm?x=1', now()-interval '1 hour' FROM users WHERE email='alex@example.com'"; }
two_off(){ q "DELETE FROM held_emails WHERE external_id='held-2'"; }
shoot(){ local o=$1 p=$2 d=$3 st=$4; local O=$R/$o
  PROTO=$p DOT=$d STATE=$st node $S/shot.js $O / "/feeds?kind=newsletters" "/feeds?kind=websites" /feeds /settings
  PROTO=$p DOT=$d STATE=$st THEME=dark node $S/shot.js $O / "/feeds?kind=newsletters"
  PROTO=$p DOT=$d STATE=$st W=390 node $S/shot.js $O $STAR
  q "update users set layout='cards'"; PROTO=$p DOT=$d STATE=$st W=390 LAYOUT=cards node $S/shot.js $O /; q "update users set layout='headlines'"
  two_on; PROTO=$p DOT=$d STATE=$st W=390 node $S/shot.js $O/two-waiting / "/feeds?kind=newsletters"; two_off
  q "update users set email_confirmed_at=null"; PROTO=$p DOT=$d STATE=$st W=390 node $S/shot.js $O/email-unconfirmed /; q "update users set email_confirmed_at=now()"
  PROTO=$p DOT=$d STATE=opened W=390 node $S/shot.js $O/after-confirm / "/feeds?kind=newsletters"
  PROV=1 PROTO=$p DOT=$d STATE=$st W=390 node $S/shot.js $O/signed-up-in-paper-round / "/feeds?kind=newsletters"
}
shoot option-a na "" ""
shoot option-b-accent-dot nb "" ""
shoot option-b-sunrise-dot nb sunrise ""
shoot option-c-first-home-visit nc sunrise first-visit
PROTO=nc DOT=sunrise node $S/shot.js $R/option-c-later-home-visits /
PROTO=nb node $S/shot.js $R/site-page/arrived $SITE
PROTO=nb STATE=opened node $S/shot.js $R/site-page/after-confirm $SITE
q "update held_emails set done_at=now()"; PROTO=nb STATE=waiting node $S/shot.js $R/site-page/after-sign-up $SITE; PROTO=x node $S/shot.js $R/site-page/before-sign-up $SITE; PROTO=x W=390 node $S/shot.js $R/nothing-waiting / "/feeds?kind=newsletters" /settings; q "update held_emails set done_at=null"
q "INSERT INTO held_emails (user_id, kind, sender, from_name, from_address, subject, content, external_id, action_url, received_at) SELECT id,'forwarding','forwarding-noreply@google.com','Gmail Team','forwarding-noreply@google.com','Gmail Forwarding Confirmation','<p>Confirm</p>','held-3','https://mail-settings.google.com/mail/vf-abc', now()-interval '2 minutes' FROM users WHERE email='alex@example.com'"
for o in "option-a:na:" "option-b-sunrise-dot:nb:sunrise"; do IFS=: read on p d <<< "$o"; PROTO=$p DOT=$d node $S/shot.js $R/$on/gmail-forwarding-also-waiting /settings /; done
q "DELETE FROM held_emails WHERE external_id='held-3'"
HID=$(q "select id from held_emails where external_id='held-1'"); PROTO=x node $S/shot.js $R/held-email-page /settings/newsletters/held/$HID
python3 $S/rename.py $R
q "INSERT INTO held_emails (user_id, kind, sender, from_name, from_address, subject, content, external_id, action_url, received_at) SELECT u.id,'confirmation',x.s,x.n,'hello@'||x.s,'Please confirm','<p>Confirm</p>','five-'||x.s,'https://'||x.s||'/confirm?x=1', now()-x.i*interval '7 minutes' FROM users u, (VALUES ('longreads.beehiiv.com','Weekend Longreads',1),('morningfield.substack.com','Morning Field',2),('tinybinder.ck.page','The Tiny Binder',3),('citybeat.news','City Beat Daily',4)) x(s,n,i) WHERE u.email='alex@example.com'"
for o in "option-a:na::" "option-b-sunrise-dot:nb:sunrise:" "option-c-first-home-visit:nc:sunrise:first-visit"; do IFS=: read on p d st <<< "$o"; PROTO=$p DOT=$d STATE=$st node $S/shot.js $R/$on/five-waiting-first-start / "/feeds?kind=newsletters"; done
q "DELETE FROM held_emails WHERE external_id LIKE 'five-%'"
python3 $S/rename.py $R
