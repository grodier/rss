import os, re, sys
root = sys.argv[1]
pages = [(r'__sites_[0-9a-f]{8}_[0-9a-f]{4}_[0-9a-f]{4}_[0-9a-f]{4}_[0-9a-f]{12}', 'site-page'), (r'__timelines_[0-9a-f]{8}_[0-9a-f]{4}_[0-9a-f]{4}_[0-9a-f]{4}_[0-9a-f]{12}', 'home-starred-tab'),
         (r'__feeds_kind_newsletters', 'my-feeds-newsletters-tab'), (r'__feeds_kind_websites', 'my-feeds-websites-tab'),
         (r'__feeds', 'my-feeds-all-tab'), (r'__settings_newsletters_held_[0-9a-f]{8}_[0-9a-f]{4}_[0-9a-f]{4}_[0-9a-f]{4}_[0-9a-f]{12}', 'held-email-page'),
         (r'__settings_newsletters', 'settings-newsletters'), (r'__settings', 'settings'), (r'___', 'home-all-feeds_')]
for d, _, fs in os.walk(root):
    for f in fs:
        if not f.endswith('.png'): continue
        n = re.sub(r'^[a-z0-9]+(-[a-z]+)?(?=_)', '', f)  # drop proto[-state] prefix
        for pat, rep in pages:
            if re.match(pat, n):
                n = re.sub('^' + pat, rep, n); break
        n = n.replace('__', '_').lstrip('_')
        os.rename(os.path.join(d, f), os.path.join(d, n))
