// usage: node shot.js outdir path1 path2 ... ; env THEME, LAYOUT, W (width), H
const { chromium } = require('playwright');
const fs = require('fs');
const colors = ['#c96b3c','#3d6f8e','#7a8a4a','#9b5a7a','#c9a03c','#4a7a72','#6b5a9b'];
(async () => {
  const [out, ...paths] = process.argv.slice(2);
  fs.mkdirSync(out, { recursive: true });
  const b = await chromium.launch();
  const widths = (process.env.W || '1280,390').split(',').map(Number);
  const themes = (process.env.THEME || 'light').split(',');
  for (const w of widths) for (const theme of themes) {
    const ctx = await b.newContext({ viewport: { width: w, height: Number(process.env.H || (w > 700 ? 900 : 844)) }, deviceScaleFactor: w > 700 ? 1 : 2, colorScheme: theme });
    await ctx.route('https://img.test/**', r => { const n = Number(r.request().url().match(/(\d+)\.svg/)[1]); const c = colors[n % colors.length];
      r.fulfill({ contentType: 'image/svg+xml', body: `<svg xmlns="http://www.w3.org/2000/svg" width="800" height="500"><rect width="800" height="500" fill="${c}"/><circle cx="${200+n*70}" cy="220" r="${90+n*10}" fill="#fff" opacity=".25"/><rect y="360" width="800" height="140" fill="#000" opacity=".15"/></svg>` }); });
    if (process.env.PROTO) await ctx.addCookies([{ name: 'proto', value: process.env.PROTO, url: 'http://localhost:8080' }]);
    if (process.env.STATE) await ctx.addCookies([{ name: 'proto_state', value: process.env.STATE, url: 'http://localhost:8080' }]);
    if (process.env.PROV) await ctx.addCookies([{ name: 'proto_prov', value: 'signed-up', url: 'http://localhost:8080' }]);
    if (process.env.DOT) await ctx.addCookies([{ name: 'proto_dot', value: process.env.DOT, url: 'http://localhost:8080' }]);
    const p = await ctx.newPage();
    const st = __dirname + '/state.json';
    if (fs.existsSync(st)) { await ctx.addCookies(JSON.parse(fs.readFileSync(st)).cookies.filter(c => !c.name.startsWith('proto'))); }
    await p.goto('http://localhost:8080/settings');
    if (p.url().includes('/login')) {
      await p.fill('input[name=email]', 'alex@example.com');
      await p.fill('input[name=password]', 'paperround-dev-1');
      await Promise.all([p.waitForNavigation(), p.click('form button[type=submit]')]);
      if (p.url().includes('/login')) throw new Error('login failed');
      const ss = await ctx.storageState(); ss.cookies = ss.cookies.filter(c => !c.name.startsWith('proto')); fs.writeFileSync(st, JSON.stringify(ss));
    }
    for (const path of paths) {
      await p.goto('http://localhost:8080' + path);
      await p.waitForTimeout(250);
      const name = `${process.env.PROTO||'cur'}${process.env.STATE?'-'+process.env.STATE:''}_${path.replace(/[^a-z0-9]+/gi,'_')}_${w}_${theme}${process.env.LAYOUT ? '_' + process.env.LAYOUT : ''}.png`;
      await p.screenshot({ path: `${out}/${name}`, fullPage: !!process.env.FULL });
    }
    await ctx.close();
  }
  await b.close();
})();
