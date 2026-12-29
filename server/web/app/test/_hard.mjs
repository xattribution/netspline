// Files made to do harm, slow and breaking connections, and a device that goes off while
// someone looks: in Chromium against the real program, a server and a computer that joins it.
//
//   node server/web/app/test/_hard.mjs [name part]
//
// Needs what _view.mjs needs. NETSPLINE_BIN=<program> skips building, SHOTS=<folder> keeps pictures.
import assert from 'node:assert/strict';
import crypto from 'node:crypto';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { createRequire } from 'node:module';
import { execFileSync, execSync, spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import { hard } from '../../../../ci/view/hard.mjs';

const pw = createRequire((process.env.NODE_PATH || execSync('npm root -g').toString().trim()) + '/')('playwright');
const root = fileURLToPath(new URL('../../../..', import.meta.url)), tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'hard-')), at = (...p) => path.join(tmp, ...p);
const pick = process.argv[2] || '', SHOTS = process.env.SHOTS || '', PASS = 'correct horse ' + crypto.randomUUID();
const wait = ms => new Promise(ok => setTimeout(ok, ms));
const until = async (fn, what, n = 300) => { let last; for (let i = 0; i < n; i++) { try { if (await fn()) return; last = null; } catch (x) { last = x; } await wait(50); } assert.fail(`never happened: ${what}${last ? ' ' + last.message : ''}`); };
const free = () => new Promise(ok => { const s = net.createServer().listen(0, '127.0.0.1', () => { const { port } = s.address(); s.close(() => ok(port)); }); });
const bin = process.env.NETSPLINE_BIN || at('netspline');
if (!process.env.NETSPLINE_BIN) execFileSync('go', ['build', '-o', bin, './server'], { cwd: root, stdio: 'inherit' });
execFileSync('openssl', ['req', '-x509', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:prime256v1', '-nodes', '-days', '2', '-subj', '/CN=localhost', '-addext', 'subjectAltName=DNS:localhost,IP:127.0.0.1', '-keyout', at('key.pem'), '-out', at('cert.pem')], { stdio: 'ignore' });
for (const d of ['drop', 'state', 'stun', 'home', 'data/Hard', 'data/Private', 'pc/Films']) fs.mkdirSync(at(d), { recursive: true });
fs.writeFileSync(at('data/Private/secret.txt'), 'nobody sees this'); fs.writeFileSync(at('data/beside.txt'), 'nor this');

let called = 0; // whoever the files want to talk to: nobody ever gets there
const evil = net.createServer(c => { called++; c.destroy(); }).listen(0, '127.0.0.1'); await new Promise(ok => evil.once('listening', ok));
hard(at('data/Hard'));

// ---- the programs ----
const [home, pub] = [await free(), await free()], CONNECT = `https://localhost:${pub}`, HOME = `https://localhost:${home}`, logs = {}, running = {};
function run(name, args, env) {
  const p = running[name] = spawn(bin, args, { env: { PATH: process.env.PATH, HOME: at('home'), SSL_CERT_FILE: at('cert.pem'), ...env } });
  logs[name] = '';
  for (const s of [p.stdout, p.stderr]) s.on('data', d => { logs[name] += d; });
  return p;
}
run('server', [], { NETSPLINE_ADDR: `127.0.0.1:${home}`, NETSPLINE_PUBLIC_ADDR: `127.0.0.1:${pub}`, NETSPLINE_DATA: at('data'), NETSPLINE_DROP: at('drop'), NETSPLINE_STATE: at('state'), NETSPLINE_TLS_CERT: at('cert.pem'), NETSPLINE_TLS_KEY: at('key.pem'), NETSPLINE_SERVE_CONNECT: CONNECT, NETSPLINE_NAME: 'Home', NETSPLINE_CONNECT_STUN_ADDR: '127.0.0.1:0' });
const pcOn = () => run('pc', ['app', '--shell'], { XDG_CONFIG_HOME: at('pcstate'), NETSPLINE_ADDR: '127.0.0.1:0' }), pcOff = () => new Promise(ok => { running.pc.once('exit', ok); running.pc.kill('SIGKILL'); });
await until(() => /public port/.test(logs.server), 'the server starts');
const browser = await pw.chromium.launch({ args: ['--autoplay-policy=no-user-gesture-required', `--host-resolver-rules=MAP evil.example:* 127.0.0.1:${evil.address().port}`] }), errors = [];
async function page(more = {}) {
  const cx = await browser.newContext({ viewport: { width: 1200, height: 800 }, ignoreHTTPSErrors: true, ...more }), p = await cx.newPage();
  p.setDefaultTimeout(9000);
  p.on('pageerror', e => errors.push(String(e.stack || e)));
  p.on('dialog', d => { errors.push('dialog ' + d.message()); d.dismiss(); });
  p.api = (u, o) => p.evaluate(async ([u, o]) => (await fetch(u, { headers: { 'X-Netspline': '1', 'Content-Type': 'application/json' }, ...o })).json(), [u, o]);
  return p;
}
let failed = 0, ran = 0;
async function test(name, fn) {
  if (!name.includes(pick)) return;
  ran++; errors.length = called = 0; const t0 = Date.now();
  try { await fn(); assert.deepEqual(errors, []); assert.equal(called, 0, 'a file called home'); console.log(`ok   ${name} (${((Date.now() - t0) / 1000).toFixed(1)} s)`); } catch (e) { failed++; console.log(`FAIL ${name}\n     ${String(e.stack || e).split('\n').slice(0, 10).join('\n     ')}`); if (SHOTS) for (const [i, c] of browser.contexts().entries()) await c.pages()[0]?.screenshot({ path: path.join(SHOTS, `failed-${ran}-${i}.png`) }).catch(() => {}); }
}
const shot = async (p, n) => { if (SHOTS) { fs.mkdirSync(SHOTS, { recursive: true }); await p.screenshot({ path: path.join(SHOTS, n + '.png') }); } };
const plays = q => q.evaluate(async e => { const t = e.currentTime; await new Promise(ok => setTimeout(ok, 300)); return (e.videoWidth > 0 || e.tagName === 'AUDIO') && e.currentTime > t; }, null, { timeout: 1500 });

const p = await page(), v = p.locator('.viewer');
await p.goto(HOME + '/');
await p.getByLabel(/Setup key|Username/).first().waitFor();
if (await p.getByLabel('Setup key').count()) { await p.getByLabel('Setup key').fill(/Setup key: (\S+)/.exec(logs.server)[1]); await p.getByRole('button', { name: 'Continue', exact: true }).click(); }
await p.getByLabel('Username').fill('mara'); await p.getByLabel('Password').fill(PASS); await p.getByRole('button', { name: 'Finish' }).click();
await p.getByRole('heading', { name: 'Files', level: 1 }).waitFor();
const here = (await p.api('/api/app/state')).devices.find(d => d.this).id;
// a computer of the same person
fs.copyFileSync(path.join(root, 'internal/media/testdata/film.mkv'), at('pc/Films/film.mkv'));
fs.writeFileSync(at('pc/Films/long.log'), Array.from({ length: 200000 }, (_, i) => `line ${i} of a long file, with some more words in it to make it longer\n`).join(''));
for (const n of ['exif-1.jpg', 'exif-2.jpg', 'phone-turned.heic']) fs.copyFileSync(path.join(root, 'internal/picture/testdata', n), at('pc/Films', n));
fs.copyFileSync(path.join(root, 'internal/paper/testdata/plan.docx'), at('pc/Films/plan.docx'));
let far = '';
{
  pcOn(); await until(() => /"url"/.test(logs.pc), 'the computer starts');
  const pc = await page(); await pc.goto(JSON.parse(logs.pc.split('\n').find(l => l.includes('"url"'))).url);
  await pc.getByRole('button', { name: 'Use my own server' }).first().click(); await pc.getByPlaceholder('connect.example.com').fill(`localhost:${pub}`); await pc.getByRole('button', { name: 'Use this server' }).click();
  const [r] = await Promise.all([pc.waitForResponse(x => x.url().endsWith('/api/app/signin') && x.request().method() === 'POST'), pc.getByRole('button', { name: 'Sign in with a password' }).click()]);
  const c = await page(); await c.goto((await r.json()).url); await c.getByLabel('Username').fill('mara'); await c.getByLabel('Password').fill(PASS); await c.getByRole('button', { name: /^Sign in|^Add|^Continue$/ }).first().click();
  await c.getByRole('button', { name: 'Add this device' }).click();
  await until(async () => (await pc.api('/api/app/state')).phase === 'ready', 'it joins');
  await pc.api('/api/app/folders', { method: 'POST', body: JSON.stringify({ path: at('pc/Films') }) }); await pc.api('/api/app/device', { method: 'PATCH', body: JSON.stringify({ name: 'Tower' }) });
  await pc.context().close(); await c.context().close();
  await until(async () => (far = (await p.api('/api/app/state')).devices.find(d => d.name === 'Tower' && d.online)?.id), 'the server knows it');
}
const open = (n, dev = here, d = 'Hard') => p.goto(`${HOME}/#/files/${dev}/${d}?open=${encodeURIComponent(n)}`);

await test('every file ends in something to see or a sentence, and none of them runs or loads anything', async () => {
  for (const n of fs.readdirSync(at('data/Hard'))) {
    const t0 = Date.now();
    await open(n); await v.locator('#v-name').filter({ hasText: n.replaceAll('  ', ' ') }).waitFor();
    await until(async () => await v.locator('.none p, .photo:not(.soft) .shot[src], .v-text, .v-paper, .v-sheets, .sheet-in, .v-archive, .v-font, canvas, iframe').count() > 0 || await plays(v.locator('video, audio').first()), n);
    await wait(120);
    assert.ok(!(await p.title()).includes('ran'), n + ' ran'); assert.ok(Date.now() - t0 < 9000, `${n} took ${Date.now() - t0} ms`);
    if (/^(script|60000|hurt|outside|names|read|wide|zeros)/.test(n)) await shot(p, 'hard-' + n.replace(/\W/g, '_'));
    const no = await v.locator('.none p').first().textContent({ timeout: 10 }).catch(() => ''); if (process.env.TALK) console.log('    ', n, Date.now() - t0, 'ms', no);
    if (no) await v.locator('.none').getByRole('button', { name: 'Download' }).waitFor();
  }
  await p.keyboard.press('Escape'); await v.waitFor({ state: 'detached' });
});
await test('the same behind a link, and nothing beyond it', async () => {
  const s = await p.api('/api/shares', { method: 'POST', body: JSON.stringify({ path: 'Hard', mode: 'link' }) }), q = await page({ viewport: { width: 420, height: 860 } }), base = `${HOME}/s/${s.id}`;
  for (const n of fs.readdirSync(at('data/Hard'))) {
    await q.goto(`${base}?p=${encodeURIComponent(n)}`); const st = q.locator('#stage');
    await until(async () => await st.count() === 0 || await st.locator('.cant, .v-text, .v-paper, .v-sheets, .sheet-in, .v-archive, .v-font, canvas, iframe').count() > 0 || await st.locator('img').evaluateAll(l => l.some(i => i.complete && i.naturalWidth > 0)) || await st.locator('video, audio').count() && await st.locator('video, audio').evaluate(async e => { e.muted = true; e.play().catch(() => {}); const t = e.currentTime; await new Promise(ok => setTimeout(ok, 300)); return e.currentTime > t; }), n);
    assert.ok(!(await q.title()).includes('ran'), n);
    if (n === 'names.zip') assert.deepEqual(await st.locator('li .num').evaluateAll(l => [...new Set(l.map(x => Math.round(x.parentNode.getBoundingClientRect().right - x.getBoundingClientRect().right)))]), [0], 'the sizes stand at the edge');
    if (/^(script|60000|hurt|zeros|names)/.test(n)) await shot(q, 'link-' + n.replace(/\W/g, '_'));
  }
  const rq = q.context().request, up = ['../Private/secret.txt', '..%2fbeside.txt', '../beside.txt', '/Private/secret.txt', 'script.svg/../../beside.txt', '..\\beside.txt', 'Private/secret.txt'];
  for (const a of ['', '/raw', '/dl', '/thumb', '/media', '/paper', '/zip']) for (const x of up) {
    const r = await rq.get(`${base}${a}?p=${encodeURIComponent(x)}`), b = await r.text();
    assert.ok(r.status() >= 400 && !/nobody sees|nor this|Private|beside/.test(b), `${a} ${x}: ${r.status()}`);
  }
  // the files themselves open as nothing that can act as this site
  for (const n of ['script.svg', 'page.html']) { const r = await rq.get(`${base}/raw?p=${n}`); assert.match(r.headers()['content-security-policy'], /sandbox/); await q.goto(`${base}/raw?p=${n}`).catch(() => {}); await wait(300); assert.ok(!(await q.title()).includes('ran')); }
  for (const u of ['/api/raw?path=Hard/page.html', '/api/thumb?path=Hard/60000.png', '/api/media?path=Hard/hurt.mkv', '/api/paper?path=Hard/outside.epub&as=page', '/api/app/state', '/api/shares']) assert.equal((await rq.get(HOME + u)).status(), 401, u);
  // and the page says nothing about where the folder lies or whose it is
  const page_ = await (await rq.get(base)).text(); assert.ok(!page_.includes(tmp) && !/mara|Private|Tower/.test(page_));
  await q.context().close();
});
await test('names with every sign: a link of theirs, opened by a stranger, and Show in folder back to them', async () => {
  const names = ['100% & #1 ?a=b+c.txt', 'u\u0308ber (composed otherwise).txt', '\u00fcber (as usual).txt', '"quoted" \'single\'.txt', '<b>bold.txt', ' leading and trailing dot..txt', '\u65e5\u672c \ud83c\udf32.txt', 'a%2Fb.txt', 'folder #2 100%'], q = await page();
  for (const n of names) { const f = at('data/Private/Names', n); if (n.startsWith('folder')) { fs.mkdirSync(f, { recursive: true }); fs.writeFileSync(path.join(f, 'inside ?.txt'), n); } else { fs.mkdirSync(at('data/Private/Names'), { recursive: true }); fs.writeFileSync(f, n); } }
  const made = [];
  for (const n of names) { const s = await p.api('/api/shares', { method: 'POST', body: JSON.stringify({ path: 'Private/Names/' + n, mode: 'link' }) }); assert.ok(s.id, n + JSON.stringify(s)); made.push(s.id); }
  for (const [i, n] of names.entries()) {
    await q.goto(`${HOME}/s/${made[i]}`);
    if (n.startsWith('folder')) await q.getByRole('link', { name: 'inside ?.txt', exact: true }).click();
    await q.locator('#stage pre', { hasText: n }).waitFor();
    await p.goto(`${HOME}/#/links/${here}/${made[i]}`); await p.getByRole('link', { name: 'Show in folder' }).click();
    const row = p.locator('.file[aria-selected=true], .file.sel, .file:has([aria-checked=true]), .file:has(input:checked)'); await row.first().waitFor(); assert.equal(await row.count(), 1, n); assert.ok((await row.innerText()).includes(n.trim().normalize()) || (await row.innerText()).includes(n.trim()), `${n}: ${await row.innerText()}`);
    await p.getByRole('heading', { name: 'Names', level: 1 }).waitFor();
  }
  await shot(p, 'names'); await q.context().close();
});
await test('a device that goes off while one looks says so, and goes on when it is back', async () => {
  const off = v.locator('.none', { hasText: 'Tower is offline. The file opens here when it\u2019s back.' }), q = v.locator('video');
  const back = async () => { pcOn(); await until(async () => (await p.api('/api/app/state')).devices.find(d => d.id === far)?.online, 'it is back', 600); };
  // the line breaks in the middle: what has come plays, then it says so, and goes on at that place
  await p.route(/what=piece.*[&]n=[1-9]/, r => r.abort());
  await open('film.mkv', far, 'Films'); await until(() => plays(q), 'it plays'); await v.getByText('Tower didn\u2019t answer, or the connection broke off.').waitFor({ timeout: 40000 }); await shot(p, 'off-film');
  await p.unroute(/what=piece.*[&]n=[1-9]/); await v.getByRole('button', { name: 'Try again' }).click();
  await until(() => q.evaluate(e => e.readyState > 1 && e.currentTime > 2, null, { timeout: 500 }), 'the film goes on where it stopped');
  for (const n of ['exif-1.jpg', 'plan.docx', 'long.log', 'phone-turned.heic', 'film.mkv']) {
    await p.reload(); await p.getByRole('heading', { name: 'Films', level: 1 }).waitFor(); await pcOff();
    await open(n, far, 'Films'); await off.waitFor({ timeout: 20000 }); if (n === 'exif-1.jpg') await shot(p, 'off-photo');
    assert.equal(await v.getByText('damaged').count(), 0, n);
    await back(); await v.locator('.photo:not(.soft) .shot[src], .v-paper h2, .v-text pre, video').first().waitFor({ timeout: 20000 });
  }
  await p.keyboard.press('Escape');
});
await test('a visitor of a link to it reads the same, and sees it as soon as it is back', async () => {
  const s = await p.api('/api/shares', { method: 'POST', body: JSON.stringify({ path: 'Films', mode: 'link', device: far }) }), q = await page({ viewport: { width: 420, height: 860 } });
  assert.ok(s.id, JSON.stringify(s));
  const u = n => `${HOME}/s/${s.id}?p=${n}`, st = q.locator('#stage');
  await q.goto(u('exif-1.jpg')); await until(() => st.locator('img').evaluate(i => i.naturalWidth > 100), 'the photo');
  await q.goto(u('film.mkv')); const f = st.locator('video'); await until(async () => { await f.evaluate(e => { e.muted = true; e.play().catch(() => {}); }); return plays(f); }, 'the film');
  await q.goto('about:blank'); const cut = q.route(/film\.mkv/, r => (/\/(media|raw)/.test(r.request().url()) || r.request().method() === 'HEAD' ? r.fulfill({ status: 503, body: '' }) : r.continue())); await cut;
  await q.goto(u('film.mkv')); await st.getByText('This isn\u2019t available right now. It opens here when it is.').waitFor({ timeout: 40000 }); await shot(q, 'link-off');
  await q.unroute(/film\.mkv/); await pcOff();
  await q.goto(u('exif-1.jpg')); await q.getByRole('heading', { name: 'This isn\u2019t available right now' }).or(q.getByRole('heading', { name: 'This isn\'t available right now' })).waitFor(); assert.ok(!/Tower|Films\//.test(await q.content()), 'the reason is for the owner');
  pcOn(); await until(() => st.locator('img').evaluate(i => i.naturalWidth > 100, null, { timeout: 500 }), 'the photo comes by itself', 900);
  await q.context().close();
});
await test('over a slow line there is something to see soon, and nothing loads on after one went on', async () => {
  const cdp = await p.context().newCDPSession(p); fs.copyFileSync(path.join(root, 'internal/media/testdata/film.mkv'), at('data/Hard/zz film.mkv')); fs.writeFileSync(at('data/Hard/zz large.bmp'), Buffer.concat([Buffer.from('BM'), (() => { const b = Buffer.alloc(52); b.writeUInt32LE(54 + 3000 * 2000 * 3, 0); b.writeUInt32LE(54, 8); b.writeUInt32LE(40, 12); b.writeUInt32LE(3000, 16); b.writeUInt32LE(2000, 20); b.writeUInt16LE(1, 24); b.writeUInt16LE(24, 26); return b; })(), Buffer.alloc(3000 * 2000 * 3, 120)]));
  await cdp.send('Network.enable'); await p.reload(); await cdp.send('Network.emulateNetworkConditions', { offline: false, latency: 300, downloadThroughput: 60000, uploadThroughput: 30000 });
  let t = Date.now(); await open('zz large.bmp'); await v.locator('.photo .shot[src]').waitFor(); assert.ok(Date.now() - t < 6000, `the small picture took ${Date.now() - t} ms`); await shot(p, 'slow-photo');
  t = Date.now(); await p.keyboard.press('ArrowLeft'); await until(() => v.locator('#v-name').filter({ hasText: 'zz film.mkv' }).count(), 'on to the next');
  await until(() => v.locator('video').evaluate(e => e.readyState > 1, null, { timeout: 500 }), 'its first picture', 500); console.log(`     the film begins after ${Date.now() - t} ms at 60 KB/s`);
  await p.keyboard.press('Escape'); await v.waitFor({ state: 'detached' });
  await cdp.send('Network.emulateNetworkConditions', { offline: false, latency: 0, downloadThroughput: -1, uploadThroughput: -1 });
  let late = 0; const count = r => { if (/\/(raw|media|thumb)\?/.test(r.url())) late++; }; await wait(500); p.on('request', count); await wait(1500); p.off('request', count); assert.equal(late, 0);
});
console.log(failed ? `${failed} of ${ran} failed` : `all ${ran} passed`);
await browser.close(); evil.close(); for (const x of Object.values(running)) x.kill('SIGKILL'); fs.rmSync(tmp, { recursive: true, force: true });
process.exit(failed ? 1 : 0);
