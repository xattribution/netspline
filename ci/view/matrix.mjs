// Opens every file ci/view/samples.py made in the web app, against the real program, and
// writes down what one sees: a small picture in the list, whether it opens, how long until
// the first picture, how long a jump takes, what comes over the line, and what is said when
// it can't be shown.
//
//   node ci/view/matrix.mjs SAMPLES [name part]      a table; JSON=<file> keeps the numbers
//
// NETSPLINE_BIN=<program> skips building. SHOTS=<folder> keeps a picture of each. RATE=<Mbit/s>
// slows the line down. CHROME=<path> is another browser.
import crypto from 'node:crypto';
import fs from 'node:fs';
import net from 'node:net';
import os from 'node:os';
import path from 'node:path';
import { createRequire } from 'node:module';
import { execFileSync, execSync, spawn } from 'node:child_process';
import { fileURLToPath } from 'node:url';

const pw = createRequire((process.env.NODE_PATH || execSync('npm root -g').toString().trim()) + '/')('playwright');
const root = fileURLToPath(new URL('../..', import.meta.url)), [data, part = ''] = process.argv.slice(2);
const tmp = fs.mkdtempSync(path.join(os.tmpdir(), 'view-')), at = (...p) => path.join(tmp, ...p);
const wait = ms => new Promise(ok => setTimeout(ok, ms));
const port = await new Promise(ok => { const s = net.createServer().listen(0, '127.0.0.1', () => { const { port } = s.address(); s.close(() => ok(port)); }); });
const bin = process.env.NETSPLINE_BIN || at('netspline');
if (!process.env.NETSPLINE_BIN) execFileSync('go', ['build', '-o', bin, './server'], { cwd: root, stdio: 'inherit' });
execFileSync('openssl', ['req', '-x509', '-newkey', 'ec', '-pkeyopt', 'ec_paramgen_curve:prime256v1', '-nodes', '-days', '2', '-subj', '/CN=localhost', '-addext', 'subjectAltName=DNS:localhost,IP:127.0.0.1', '-keyout', at('key.pem'), '-out', at('cert.pem')], { stdio: 'ignore' });
for (const d of ['drop', 'state', 'home']) fs.mkdirSync(at(d));
const env = { PATH: process.env.PATH, HOME: at('home') };
for (const [k, v] of Object.entries({ ADDR: `127.0.0.1:${port}`, PUBLIC_ADDR: '127.0.0.1:0', DATA: path.resolve(data), DROP: at('drop'), STATE: at('state'), TLS_CERT: at('cert.pem'), TLS_KEY: at('key.pem'), SERVE_CONNECT: `https://localhost:${port}`, NAME: 'Home' })) env['NETSPLINE_' + k] = v;
let log = '';
const server = spawn(bin, [], { env });
for (const s of [server.stdout, server.stderr]) s.on('data', d => { log += d; });
const peak = () => +(/VmHWM:\s+(\d+)/.exec(fs.readFileSync(`/proc/${server.pid}/status`, 'utf8')) || [0, 0])[1] >> 10;
const cpu = () => { const f = fs.readFileSync(`/proc/${server.pid}/stat`, 'utf8').split(') ')[1].split(' '); return (+f[11] + +f[12]) * 10; };

const browser = await pw.chromium.launch({ executablePath: process.env.CHROME || undefined, args: ['--autoplay-policy=no-user-gesture-required'] });
const cx = await browser.newContext({ viewport: { width: 1280, height: 800 }, ignoreHTTPSErrors: true });
const p = await cx.newPage(), rows = [];
p.on('pageerror', e => console.log('  the page: ' + (e.stack || e).slice(0, 400)));
try {
  const home = `https://localhost:${port}/`;
  for (let i = 0; ; i++) { try { await p.goto(home); break; } catch (x) { if (i > 50) throw new Error(x.message + log); await wait(100); } }
  await p.getByLabel(/Setup key|Username/).first().waitFor();
  if (await p.getByLabel('Setup key').count()) { await p.getByLabel('Setup key').fill(/Setup key: (\S+)/.exec(log)[1]); await p.getByRole('button', { name: 'Continue', exact: true }).click(); }
  await p.getByLabel('Username').fill('mara'); await p.getByLabel('Password').fill('correct horse ' + crypto.randomUUID());
  await p.getByRole('button', { name: 'Finish' }).click();
  await p.getByRole('heading', { name: 'Files', level: 1 }).waitFor();
  const dev = await p.evaluate(async () => (await (await fetch('/api/app/state')).json()).devices.find(d => d.this).id);
  const cdp = await cx.newCDPSession(p);
  await cdp.send('Network.enable');
  if (process.env.RATE) await cdp.send('Network.emulateNetworkConditions', { offline: false, latency: 40, downloadThroughput: process.env.RATE * 125000, uploadThroughput: process.env.RATE * 125000 });
  let bytes = 0;
  cdp.on('Network.dataReceived', e => { bytes += e.encodedDataLength || e.dataLength; });

  for (const dir of fs.readdirSync(data).sort()) {
    const names = fs.readdirSync(path.join(data, dir)).filter(n => `${dir}/${n}`.includes(part)).sort();
    if (!names.length) continue;
    // the list, tall enough for all of it
    await p.setViewportSize({ width: 1280, height: 5600 });
    await p.goto(`${home}#/files/${dev}/${dir}`);
    await p.locator('.files .file').first().waitFor();
    for (let i = 0, was = ''; i < 60; i++) { await wait(500); const now = await p.evaluate(() => document.querySelectorAll('.files .pic img').length + ' ' + document.querySelectorAll('.files .pic.has').length); if (now === was && i > 8 && now.split(' ')[0] === now.split(' ')[1]) break; was = now; }
    const small = new Set(await p.evaluate(() => [...document.querySelectorAll('.files .file')].filter(f => f.querySelector('.pic.has')).map(f => f.querySelector('.fname').textContent)));
    if (process.env.SHOTS) { fs.mkdirSync(process.env.SHOTS, { recursive: true }); await p.screenshot({ path: path.join(process.env.SHOTS, `list-${dir}.png`) }); }
    await p.setViewportSize({ width: 1280, height: 800 });
    for (const name of names) {
      await p.goto(`${home}#/files/${dev}/${dir}`); await p.locator('.viewer').waitFor({ state: 'detached' }); await p.locator('.files .file').first().waitFor(); await wait(150);
      if (process.env.COLD) { await cdp.send('Network.clearBrowserCache'); await wait(50); }
      bytes = 0;
      const c0 = cpu(), t0 = Date.now();
      const r = await p.evaluate(async ({ name, hash }) => {
        const t = performance.now(), wait = ms => new Promise(ok => setTimeout(ok, ms)), ms = () => Math.round(performance.now() - t);
        location.hash = hash;
        const drawn = v => { const c = document.createElement('canvas'); c.width = 64; c.height = 36; const g = c.getContext('2d', { willReadFrequently: true }); g.drawImage(v, 0, 0, 64, 36); const d = g.getImageData(0, 0, 64, 36).data; let lo = 255, hi = 0; for (let i = 0; i < d.length; i += 4) { lo = Math.min(lo, d[i]); hi = Math.max(hi, d[i]); } return hi - lo > 20; };
        let first = 0;
        for (;;) {
          const s = document.querySelector('.viewer .stage'), v = s?.querySelector('video, audio'), i = s?.querySelector('img.shot[src]'), n = s?.querySelector('.none');
          if (i && i.complete && i.naturalWidth && !first) first = ms();
          if (i && i.complete && i.naturalWidth && !i.closest('.soft') && !(s.querySelector('.photo') && s.classList.contains('waiting'))) return { kind: 'picture', first, ms: ms(), size: `${i.naturalWidth}x${i.naturalHeight}` };
          if (v && v.readyState >= 2 && (v.videoWidth ? drawn(v) : v.tagName === 'AUDIO' || v.readyState >= 3)) {
            const out = { kind: v.tagName.toLowerCase(), ms: ms(), secs: Math.round(v.duration) || String(v.duration) };
            v.muted = false; await v.play().catch(() => {});
            await wait(1500);
            if (!v.isConnected) continue; // it was taken away: a sentence stands there now
            const q = v.getVideoPlaybackQuality?.();
            Object.assign(out, { sound: v.webkitAudioDecodedByteCount > 0, picture: v.videoWidth ? `${v.videoWidth}x${v.videoHeight}` : '', plays: v.currentTime > .3, drop: q ? `${q.droppedVideoFrames}/${q.totalVideoFrames}` : '' });
            if (v.duration > 4 && isFinite(v.duration)) { const j = performance.now(); v.currentTime = v.duration * .7; await Promise.race([new Promise(ok => v.addEventListener('seeked', ok, { once: true })), wait(15000)]); for (let k = 0; k < 100 && v.readyState < 2; k++) await wait(50); out.seek = v.seeking || v.readyState < 2 ? 'never' : Math.round(performance.now() - j); }
            out.said = [...s.querySelectorAll('.told span')].map(x => x.innerText).join(' ');
            return out;
          }
          if (n) return { kind: 'none', ms: ms(), said: n.querySelector('p').textContent, can: [...n.querySelectorAll('.btn')].map(b => b.innerText).join(', ') };
          const other = s?.firstElementChild;
          if (other && !v && !i && !other.matches('.loading, .photo, .film') && (other.tagName !== 'PRE' || other.textContent)) return { kind: other.tagName === 'IFRAME' ? 'pdf' : (other.offsetHeight ? '' : 'UNSEEN ') + (other.className.replace('v-', '') || other.tagName.toLowerCase()), ms: ms(), said: (other.innerText || '').replace(/\s+/g, ' ').slice(0, 90) };
          if (performance.now() - t > 25000) return { kind: 'nothing', ms: ms(), said: s ? s.outerHTML.slice(0, 200) : 'no viewer' };
          await wait(8);
        }
      }, { name, hash: `#/files/${dev}/${dir}?open=${encodeURIComponent(name)}` });
      Object.assign(r, { name: `${dir}/${name}`, small: small.has(name), kb: Math.round(bytes / 1024), cpu: cpu() - c0 });
      if (process.env.SHOTS) { await wait(120); await p.screenshot({ path: path.join(process.env.SHOTS, `${dir}-${name}.png`) }); }
      rows.push(r);
      console.log([r.name.padEnd(36), r.small ? 'small' : '  -  ', r.kind.padEnd(8), `${r.first && r.first < r.ms - 30 ? `${r.first}, ` : ''}${r.ms} ms`.padStart(14), `${r.kb} KB`.padStart(10), r.size || r.picture || '', r.sound === false ? 'NO SOUND' : '', r.plays === false ? 'STANDS' : '', r.seek != null ? `jump ${r.seek}` : '', r.drop || '', r.said || '', r.can || ''].join('  '));
    }
  }
  console.log(`the program used at most ${peak()} MB`);
} finally {
  if (process.env.JSON) fs.writeFileSync(process.env.JSON, JSON.stringify({ peak: peak(), rows }, null, 1));
  await browser.close(); server.kill('SIGKILL'); fs.rmSync(tmp, { recursive: true, force: true });
}
