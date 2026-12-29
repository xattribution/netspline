// The viewers in the window of the installed Windows app, which is Edge's WebView2: opens the
// small files of the Go tests in it, says what is seen, and has one opened in the computer's
// own program.
//
//   node ci/view/webview.mjs FOLDER OUT
//
// FOLDER has the files in it and is added to the app here. The app has to be running, and
// before it started this has to be in the registry (Wails takes the variable for it away):
//   reg add "HKLM\Software\Policies\Microsoft\Edge\WebView2\AdditionalBrowserArguments" /v "*" /d --remote-debugging-port=9222 /f
// EXPECT=1 fails when something that has to work there doesn't.
import fs from 'node:fs';
import path from 'node:path';
import { createRequire } from 'node:module';
import { execSync } from 'node:child_process';
import { seen } from './measure.mjs';

const [folder, out] = process.argv.slice(2), wait = ms => new Promise(ok => setTimeout(ok, ms));
const pw = createRequire((process.env.NODE_PATH || execSync('npm root -g').toString().trim()) + '/')('playwright');
let b, p;
for (let i = 0; !p && i < 60; i++) { try { b ||= await pw.chromium.connectOverCDP('http://127.0.0.1:9222'); p = b.contexts().flatMap(c => c.pages()).find(x => /127\.0\.0\.1|localhost/.test(x.url())); } catch (x) { b = null; if (i === 59) console.log(x.message); } if (!p) await wait(1000); }
if (!p) throw new Error('no page in the window');
p.on('pageerror', e => console.log('the page: ' + (e.stack || e)));
await p.waitForLoadState('load');
console.log(b.version(), p.url(), await p.evaluate(() => navigator.userAgent));
const api = (u, body) => p.evaluate(async ([u, body]) => { const r = await fetch(u, body ? { method: 'POST', headers: { 'X-Netspline': '1', 'X-Burrow': '1', 'Content-Type': 'application/json' }, body: JSON.stringify(body) } : {}); return { code: r.status, d: await r.json().catch(() => null) }; }, [u, body]);
console.log('decoders', JSON.stringify(await p.evaluate(() => Object.fromEntries(Object.entries({ h264: 'video/mp4; codecs="avc1.640028"', hevc: 'video/mp4; codecs="hvc1.1.6.L93.B0"', hevc10: 'video/mp4; codecs="hvc1.2.4.L93.B0"', av1: 'video/mp4; codecs="av01.0.05M.08"', vp9: 'video/mp4; codecs="vp09.00.41.08"', aac: 'audio/mp4; codecs="mp4a.40.2"', ac3: 'audio/mp4; codecs="ac-3"', eac3: 'audio/mp4; codecs="ec-3"', flac: 'audio/mp4; codecs="flac"', opus: 'audio/mp4; codecs="opus"', alac: 'audio/mp4; codecs="alac"', mp3: 'audio/mp4; codecs="mp4a.6B"' }).map(([k, t]) => [k, MediaSource.isTypeSupported(t)])))), 'PDF', await p.evaluate(() => navigator.pdfViewerEnabled));
const add = await api('/api/app/folders', { path: folder });
if (add.code !== 200) console.log('the folder:', JSON.stringify(add));
const root = path.basename(folder), list = await api(`/api/peer/this/api/ls?path=${encodeURIComponent(root)}`);
const items = list.d.entries.filter(e => !e.dir && !e.is_dir).map(e => ({ dev: 'this', e: { ...e, name: e.name, path: e.path } }));
console.log(`${items.length} files`);
fs.mkdirSync(out, { recursive: true });
const rows = {};
for (const { e } of items) {
  await p.evaluate(async () => (await import('/app/viewer.js')).closeViewer(true)); await wait(100);
  const r = rows[e.name] = await p.evaluate(seen, { name: e.name, items });
  console.log([e.name.padEnd(24), r.kind.padEnd(8), `${r.ms} ms`.padStart(8), r.size || r.picture || '', r.sound === false ? 'NO SOUND' : '', r.plays === false ? 'STANDS' : '', r.seek != null ? `jump ${r.seek}` : '', r.drop || '', r.said || '', r.can || ''].join('  '));
  await wait(/pdf$/.test(e.name) ? 2500 : 150);
  if (/^(film\.mkv|phone-turned|old-divx|plan\.(docx|pdf)|costs\.xlsx|part\.stl|hevc)/.test(e.name)) await p.screenshot({ path: path.join(out, `webview-${e.name}.png`), timeout: 15000 }).catch(x => console.log('no picture: ' + x.message.split('\n')[0]));
}
const got = await api('/api/app/view', { device: 'this', path: `${root}/a note.log` });
console.log('opened outside', JSON.stringify(got));
if (process.env.EXPECT) {
  const bad = [];
  for (const [n, kind] of Object.entries({ 'film.mkv': 'video', 'camera.mts': 'video', 'h264-aac.mp4': 'video', 'flash.flv': 'video', 'vp9-opus.webm': 'video', 'lossless-alac.m4a': 'audio', 'phone-turned.heic': 'picture', 'still.jxl': 'picture', 'raw.dng': 'picture', 'plan.pdf': 'pdf', 'plan.docx': 'paper', 'costs.xlsx': 'sheets', 'part.stl': 'model' })) if (rows[n]?.kind !== kind || rows[n].sound === false || rows[n].plays === false) bad.push(`${n}: ${JSON.stringify(rows[n])}`);
  if (got.code !== 200) bad.push('nothing was opened outside');
  if (bad.length) { console.log('NOT AS EXPECTED\n' + bad.join('\n')); process.exit(1); }
}
await p.evaluate(async () => (await import('/app/viewer.js')).closeViewer(true));
process.exit(0);
