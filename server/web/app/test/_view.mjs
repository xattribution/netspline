// Opening files in the app and behind a link, in Chromium against the real program, with the
// small files the Go tests use: what is seen, what is heard, and what is said instead.
//
//   node server/web/app/test/_view.mjs [name part]
//
// Needs Go, openssl and Playwright with Chromium. NETSPLINE_BIN=<program> skips building.
// SHOTS=<folder> keeps pictures. ci/view/matrix.mjs measures with large files.
import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { createRequire } from 'node:module';
import { execFileSync, execSync, spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const pw = createRequire((process.env.NODE_PATH || execSync('npm root -g').toString().trim()) + '/')('playwright');
const root = fileURLToPath(new URL('../../../..', import.meta.url)), tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'view-')), at = (...p) => path.join(tmp, ...p);
const pick = process.argv[2] || '', SHOTS = process.env.SHOTS || '';
const wait = ms => new Promise(ok => setTimeout(ok, ms));
const until = async (fn, what, n = 200) => { let last; for (let i = 0; i < n; i++) { try { if (await fn()) return; } catch (x) { last = x; } await wait(50); } assert.fail(`never happened: ${what}${last ? ' ' + last.message : ''}`); };
const bin = process.env.NETSPLINE_BIN || at('netspline');
if (!process.env.NETSPLINE_BIN) execFileSync('go', ['build', '-o', bin, './server'], { cwd: root, stdio: 'inherit' });
execFileSync('openssl', ['req', '-x509', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:prime256v1', '-nodes', '-days', '2', '-subj', '/CN=localhost', '-addext', 'subjectAltName=DNS:localhost,IP:127.0.0.1', '-keyout', at('key.pem'), '-out', at('cert.pem')], { stdio: 'ignore' });
for (const d of ['drop', 'state', 'home', 'data/See', 'data/Long']) fs.mkdirSync(at(d), { recursive: true });
for (const k of ['media', 'picture', 'paper']) for (const n of fs.readdirSync(path.join(root, 'internal', k, 'testdata'))) fs.copyFileSync(path.join(root, 'internal', k, 'testdata', n), at('data/See', n));
const put = (n, b) => fs.writeFileSync(at('data/See', n), b);
put('a gap.txt', ''); put('latin.txt', Buffer.from('Gr\xf6\xdfe, Caf\xe9\n', 'latin1')); put('page.html', '<script>document.title="ran"</script><b>bold</b>'); put('table.csv', 'Name;Amount\n"Beans; green";1,50\n'); put('plan.dwg', 'x'); put('no film.mp4', 'nothing'); put('picture.jpg', 'nothing');
put('old-divx.srt', '1\n00:00:00,000 --> 00:00:09,000\nnot seen\n'); put('h264-aac.en.srt', '1\n00:00:00,000 --> 00:00:09,000\nFrom <i>beside</i> it\n');
fs.writeFileSync(at('data/Long/large.log'), Array.from({ length: 200000 }, (_, i) => `line ${i} of a long file, with some more words in it to make it longer\n`).join(''));

const port = await new Promise(ok => { const s = net.createServer().listen(0, '127.0.0.1', () => { const { port } = s.address(); s.close(() => ok(port)); }); }), home = `https://localhost:${port}/`;
const env = { PATH: process.env.PATH, HOME: at('home') };
for (const [k, v] of Object.entries({ ADDR: `127.0.0.1:${port}`, PUBLIC_ADDR: '127.0.0.1:0', DATA: at('data'), DROP: at('drop'), STATE: at('state'), TLS_CERT: at('cert.pem'), TLS_KEY: at('key.pem'), SERVE_CONNECT: `https://localhost:${port}`, NAME: 'Home' })) env['NETSPLINE_' + k] = v;
let log = '';
const server = spawn(bin, [], { env });
for (const s of [server.stdout, server.stderr]) s.on('data', d => { log += d; });
const browser = await pw.chromium.launch({ args: ['--autoplay-policy=no-user-gesture-required'] });
const errors = [];
async function page(more = {}) {
  const cx = await browser.newContext({ viewport: { width: 1200, height: 800 }, ignoreHTTPSErrors: true, ...more }), p = await cx.newPage();
  p.setDefaultTimeout(8000);
  p.on('pageerror', e => errors.push(String(e.stack || e)));
  p.on('console', c => { if (c.type() === 'error' && /Content Security|Refused/.test(c.text())) errors.push(c.text()); });
  p.on('request', r => { if (!r.url().startsWith(home) && !/^(blob|data):/.test(r.url())) errors.push('outside request: ' + r.url()); });
  return p;
}
const p = await page();
for (let i = 0; ; i++) { try { await p.goto(home); break; } catch (x) { if (i > 80) { console.log(log); throw x; } await wait(100); } }
await p.getByLabel(/Setup key|Username/).first().waitFor();
if (await p.getByLabel('Setup key').count()) { await p.getByLabel('Setup key').fill(/Setup key: (\S+)/.exec(log)[1]); await p.getByRole('button', { name: 'Continue', exact: true }).click(); }
await p.getByLabel('Username').fill('mara'); await p.getByLabel('Password').fill('correct horse ' + crypto.randomUUID());
await p.getByRole('button', { name: 'Finish' }).click();
await p.getByRole('heading', { name: 'Files', level: 1 }).waitFor();
const api = (u, o) => p.evaluate(async ([u, o]) => (await fetch(u, { headers: { 'X-Netspline': '1', 'Content-Type': 'application/json' }, ...o })).json(), [u, o]);
const dev = (await api('/api/app/state')).devices.find(d => d.this).id;
const folder = d => p.goto(`${home}#/files/${dev}/${d}`), open = (n, d = 'See') => p.goto(`${home}#/files/${dev}/${d}?open=${encodeURIComponent(n)}`), v = p.locator('.viewer'), title = await p.title();

let failed = 0, ran = 0;
async function test(name, fn) {
  if (!name.includes(pick)) return;
  ran++; errors.length = 0; const t0 = Date.now();
  try { await fn(); assert.deepEqual(errors, []); assert.ok(!(await p.title()).includes('ran'), 'a script of the file ran'); console.log(`ok   ${name} (${((Date.now() - t0) / 1000).toFixed(1)} s)`); } catch (e) { failed++; console.log(`FAIL ${name}\n     ${String(e.stack || e).split('\n').slice(0, 10).join('\n     ')}`); if (SHOTS) await p.screenshot({ path: path.join(SHOTS, `failed-${ran}.png`) }).catch(() => {}); }
}
const shot = async n => { if (SHOTS) { fs.mkdirSync(SHOTS, { recursive: true }); await p.screenshot({ path: path.join(SHOTS, n + '.png') }); } };
// what a player shows: size, whether it goes on, whether there is sound
const state = q => q.evaluate(async e => { const t = e.currentTime; await new Promise(ok => setTimeout(ok, 400)); return { w: e.videoWidth || 0, on: e.currentTime > t, sound: e.webkitAudioDecodedByteCount > 0, secs: Math.round(e.duration) }; });

await test('small pictures of everything that has one', async () => {
  await p.setViewportSize({ width: 1200, height: 4200 }); // the list only makes what is on screen
  await folder('See');
  for (const n of ['phone-turned.heic', 'still.jxl', 'layers.psd', 'raw.dng', 'scan-jpeg.tif', 'moves.webp', 'film.mkv', 'camera.mts', 'old-divx.avi', 'hevc-10bit.mov', 'flash.flv', 'vp9-opus.webm', 'cover.mp3', 'cover.flac', 'part.stl', 'book.epub']) await p.locator('.file', { hasText: n }).locator('.pic.has').waitFor();
  await p.setViewportSize({ width: 1200, height: 800 });
});
await test('photos: formats browsers don\u2019t know, going closer, and one that is damaged', async () => {
  for (const [n, w, hi] of [['phone-turned.heic', 300, 400], ['still.jxl', 400, 300], ['raw.dng', 400, 300], ['layers.psd', 320, 240]]) {
    await open(n);
    await v.locator('.photo:not(.soft) .shot[src]').waitFor();
    await until(() => v.locator('.shot').evaluate((i, [w, h]) => i.naturalWidth === w && i.naturalHeight === h, [w, hi]), n);
  }
  await open('exif-6.jpg'); await v.locator('.photo:not(.soft) .shot[src]').waitFor();
  const wide = () => v.locator('.shot').evaluate(i => i.getBoundingClientRect().width), before = await wide();
  await p.mouse.dblclick(600, 400); await until(async () => await wide() > before * 1.8, 'two clicks go closer');
  await p.mouse.move(600, 400); await p.mouse.down(); await p.mouse.move(500, 380, { steps: 4 }); await p.mouse.up();
  assert.ok(await v.locator('#v-name', { hasText: 'exif-6.jpg' }).count(), 'dragging a close picture doesn\u2019t change it');
  await p.keyboard.press('0'); await until(async () => Math.abs(await wide() - before) < 2, '0 shows all of it');
  await p.keyboard.press('+'); await until(async () => await wide() > before * 1.3, '+ goes closer');
  await p.keyboard.press('ArrowRight'); await v.locator('#v-name', { hasText: 'exif-7.jpg' }).waitFor();
  await until(() => v.evaluate(e => e.classList.contains('idle')), 'the frame goes away'); await p.mouse.move(300, 300); await p.mouse.move(320, 310); await until(() => v.evaluate(e => !e.classList.contains('idle')), 'and comes back');
  await shot('photo');
  await open('picture.jpg'); await v.getByText('can\u2019t be shown here. It may be damaged').waitFor(); await v.locator('.none').getByRole('button', { name: 'Download' }).waitFor();
});
await test('films: other containers, other sound, jumping, subtitles', async () => {
  for (const n of ['camera.mts', 'flash.flv', 'h264-mp3.avi', 'vp9-opus.webm', 'h264-aac.mp4', 'film.mkv']) {
    await open(n); const q = v.locator('video');
    await until(async () => { const s = await state(q); return s.w === 160 && s.on && s.sound; }, `${n} plays with sound`);
    await q.evaluate(e => { e.currentTime = 6.5; }); await until(() => q.evaluate(e => !e.seeking && e.readyState > 2 && e.currentTime >= 6.4), `${n} jumps`);
  }
  await v.getByRole('button', { name: 'Sound' }).click(); await p.getByRole('menuitemradio', { name: 'German, Commentary' }).click();
  const q = v.locator('video'); await until(async () => (await state(q)).sound && await q.evaluate(e => e.currentTime > 6), 'the other sound, at the same place');
  await q.evaluate(e => { e.textTracks[0].mode = 'showing'; e.currentTime = 2.5; }); await until(() => q.evaluate(e => e.textTracks[0].activeCues?.[0]?.text === 'Line 2 in English'), 'the words under it');
  await shot('film');
  await open('h264-aac.mp4'); await until(() => v.locator('video').evaluate(e => e.textTracks.length === 1 && e.textTracks[0].label === 'English'), 'a file beside it');
  await v.locator('video').evaluate(e => { e.textTracks[0].mode = 'showing'; }); await until(() => v.locator('video').evaluate(e => e.textTracks[0].activeCues?.[0]?.text === 'From beside it'), 'its words');
  await p.keyboard.press('Escape'); await v.waitFor({ state: 'detached' });
  assert.equal(await p.locator('video').count(), 0, 'nothing plays on');
});
await test('films that can\u2019t be shown say so, with a picture of them', async () => {
  for (const [n, why] of [['old-divx.avi', 'in MPEG-4 Visual'], ['hevc-10bit.mov', 'in HEVC'], ['no film.mp4', 'is damaged, or of a kind this browser can\u2019t play']]) {
    await open(n); await v.locator('.none', { hasText: why }).waitFor(); assert.equal(await v.locator('video').count(), 0);
  }
  await open('old-divx.avi'); await until(() => v.locator('.none-pic').evaluate(i => i.naturalWidth > 100), 'its picture'); await shot('cant');
});
await test('sound: a cover, and kinds that are decoded on the way', async () => {
  for (const n of ['lossless-alac.m4a', 'film.ac3', 'cover.flac']) { await open(n); await until(async () => { const s = await state(v.locator('audio')); return s.on && s.sound && s.secs === 3; }, `${n} is heard`); }
  await until(() => v.locator('.cover.has img').evaluate(i => i.naturalWidth > 100), 'the cover');
});
await test('documents, tables, books, archives and what lies in them', async () => {
  for (const [n, sel, words] of [['plan.docx', '.v-paper h2', 'Garden plan'], ['plan.odt', '.v-paper h2', 'Garden plan'], ['plan.rtf', '.v-paper p', 'Garden plan'], ['book.epub', '.v-paper h1', 'The Garden'], ['costs.xlsx', '.v-sheets td', 'Item 2'], ['talk.pptx', '.v-paper section', 'Part 3'], ['things.7z', '.v-archive li', 'garden/readme.txt'], ['things.rar', '.v-archive li', 'notes.txt'], ['things.tar.xz', '.v-archive .sum', '4 files'], ['readme.md', '.v-paper li, .v-paper .li', 'Squash'], ['table.csv', '.sheet-in td', 'Beans; green'], ['latin.txt', '.v-text pre', 'Gr\u00f6\u00dfe, Caf\u00e9'], ['page.html', '.v-text pre', '<b>bold</b>'], ['a gap.txt', '.v-text', 'This file is empty']]) {
    await open(n); await v.locator(sel, { hasText: words }).first().waitFor();
  }
  await open('readme.md'); assert.equal(await v.locator('a[href^="javascript"], script, .v-paper img').count(), 0); await v.getByRole('button', { name: 'As text' }).click(); await v.locator('.v-text pre', { hasText: '# Garden' }).waitFor();
  await open('plan.docx'); await v.locator('.v-paper img').scrollIntoViewIfNeeded(); await until(() => v.locator('.v-paper img').evaluate(i => i.naturalWidth > 100), 'the picture in it');
  await open('part.3mf'); await v.locator('canvas.v-model').waitFor();
  await open('plan.dwg'); await v.getByText('There\u2019s no preview for this kind of file').waitFor(); assert.equal(await v.getByRole('button', { name: 'Open', exact: true }).count(), 0, 'a browser has no program to open it with');
});
await test('a long text is fetched in parts and jumps to its end', async () => {
  let bytes = 0; const count = r => { if (/large\.log/.test(r.url()) && /raw/.test(r.url())) bytes += +(r.headers()['content-length'] || 0); };
  p.on('response', count);
  await open('large.log', 'Long'); await v.locator('.v-text pre', { hasText: 'line 0 of' }).waitFor(); await wait(300);
  await v.locator('.v-text').press('End'); await until(() => v.locator('.v-text pre').last().evaluate(e => e.textContent.endsWith('line 199999 of a long file, with some more words in it to make it longer\n')), 'the end');
  p.off('response', count);
  assert.ok(bytes > 0 && bytes < 3e6, `${bytes} bytes came of ${fs.statSync(at('data/Long/large.log')).size}`);
  // no line is lost or doubled where two parts meet
  const lines = await v.locator('.v-text').evaluate(async b => { b.scrollTop = 0; const ps = [...b.querySelectorAll('pre')].slice(0, 3); for (let i = 0; i < 100 && !ps.every(q => q.textContent); i++) { ps.find(q => !q.textContent)?.scrollIntoView(); await new Promise(ok => setTimeout(ok, 50)); } return ps.map(q => q.textContent).join('').trimEnd().split('\n').map(l => +l.split(' ')[1]); });
  assert.ok(lines.length > 4000 && lines.every((n, i) => n === i), 'every line once');
});
await test('behind a link: the same viewers, and a limit counts a file once', async () => {
  const s = await api('/api/shares', { method: 'POST', body: JSON.stringify({ path: 'See', mode: 'link' }) }), q = await page({ viewport: { width: 420, height: 860 }, hasTouch: true, isMobile: true });
  const go = n => q.goto(`${home}s/${s.id}?p=${encodeURIComponent(n)}`), stage = q.locator('#stage');
  for (const n of ['film.mkv', 'camera.mts', 'h264-aac.mp4']) { await go(n); await until(async () => { await stage.locator('video').evaluate(e => { e.muted = true; e.play().catch(() => {}); }); const x = await state(stage.locator('video')); return x.w === 160 && x.on && x.sound; }, `${n} plays`); }
  await go('film.mkv'); await q.getByLabel('Sound').waitFor(); if (SHOTS) await q.screenshot({ path: path.join(SHOTS, 'link-film.png') });
  await go('phone-turned.heic'); await until(() => stage.locator('img').evaluate(i => i.naturalWidth === 300), 'the photo');
  await go('plan.docx'); await stage.locator('h2', { hasText: 'Garden plan' }).first().waitFor(); if (SHOTS) await q.screenshot({ path: path.join(SHOTS, 'link-doc.png') });
  await go('things.7z'); await stage.getByText('4 files').waitFor(); await go('latin.txt'); await stage.locator('pre', { hasText: 'Caf\u00e9' }).waitFor(); await go('part.stl'); await stage.locator('canvas').waitFor();
  await go('old-divx.avi'); await stage.getByText('in MPEG-4 Visual, which this browser').waitFor(); await go('picture.jpg'); await stage.getByText('can\u2019t be shown here').waitFor();
  const one = await api('/api/shares', { method: 'POST', body: JSON.stringify({ path: 'See/film.mkv', mode: 'link', max_downloads: 1 }) }), w = await page();
  await w.goto(`${home}s/${one.id}`); await until(async () => { await w.locator('#stage video').evaluate(e => { e.muted = true; e.play().catch(() => {}); }); return (await state(w.locator('#stage video'))).on; }, 'it plays although it is the only time');
  const b = await page(); await b.goto(`${home}s/${one.id}`); assert.equal(await b.locator('#stage').count(), 0, 'and nobody after that');
});
console.log(failed ? `${failed} of ${ran} failed` : `all ${ran} passed`);
await browser.close(); server.kill('SIGKILL'); fs.rmSync(tmp, { recursive: true, force: true });
process.exit(failed ? 1 : 0);
