// The page behind a link that takes files: choosing and dropping files and folders, and
// what is on screen while they go. send.js does the sending. Without scripts the form
// still sends files, in one request.

// ---- a page with files to look at ----
for (const t of document.querySelectorAll('time[datetime]')) t.textContent = new Date(t.dateTime).toLocaleString('en-US', { month: 'short', day: 'numeric', year: Math.abs(Date.now() - new Date(t.dateTime)) > 300 * 864e5 ? 'numeric' : undefined, hour: 'numeric', minute: '2-digit' }); // the server writes its own time zone
// browsers on phones show nothing where a PDF should be: there the icon stays, and Download
for (const f of document.querySelectorAll('[data-pdf]')) if (navigator.pdfViewerEnabled !== false) { f.previousElementSibling.remove(); f.src = f.dataset.pdf; f.hidden = false; }
document.getElementById('find')?.addEventListener('input', e => {
  const q = e.target.value.trim().toLowerCase();
  let n = 0;
  for (const li of document.getElementById('list').children) n += !(li.hidden = !(li.querySelector('.fname') || li.querySelector('a')).textContent.toLowerCase().includes(q));
  document.getElementById('nothing').hidden = n > 0;
});
addEventListener('keydown', e => {
  if (e.altKey || e.ctrlKey || e.metaKey || e.target.closest?.('input, video, audio, pre')) return;
  if (e.key === 'ArrowLeft') document.getElementById('prev')?.click();
  if (e.key === 'ArrowRight') document.getElementById('next')?.click();
});
const stage = document.getElementById('stage');
if (stage?.dataset.show) look(stage);

// look shows the file with the viewers the app has. One question goes first and the others
// wait for its answer: on a link for a number of downloads the first one is counted.
async function look(stage) {
  const v = new URL(import.meta.url).search, { show, ext, name, at } = stage.dataset, bytes = +stage.dataset.size, life = new AbortController(), { signal } = life;
  const to = (action, q) => { const u = new URL(at.replace('ACTION', action), location.href); for (const [k, x] of Object.entries(q || {})) u.searchParams.set(k, x); return u.pathname + u.search; };
  // what is broken and what is only away: the page itself answers which, and that isn't counted
  const trouble = why => fetch(location.pathname + location.search, { method: 'HEAD', cache: 'no-store' }).then(r => r.status !== 503, () => false).then(there => { if (signal.aborted) return; if (there) { say(why); return; } say('This isn\u2019t available right now. It opens here when it is.'); wait(location.href); });
  const say = why => { const p = document.createElement('p'); p.className = 'cant'; p.textContent = why; stage.classList.remove('sound', 'bare'); const small = stage.querySelector('video')?.poster; if (small) { const i = document.createElement('img'); i.src = small; i.alt = ''; const d = document.createElement('div'); d.className = 'cant-in'; d.append(i, p); stage.replaceChildren(d); } else stage.replaceChildren(p); };
  addEventListener('pagehide', () => life.abort());
  try {
    if (show === 'video' || show === 'audio') {
      const { film, names } = await import('./film.js' + v), el = stage.querySelector(show);
      if (show === 'video') el.className = 'film';
      const f = film(el, { raw: to('raw'), ext, size: bytes, first: true, ask: (what, more) => to('media', { what, ...more }), failed: w => (w.startsWith('The connection') ? trouble(w) : say(w)), told: t => { const p = document.createElement('div'); p.className = 'told'; p.textContent = t; stage.append(p); setTimeout(() => p.remove(), 7000); },
        ready: () => {
          const s = f.sounds;
          if (s.length < 2 || document.getElementById('sound')) return;
          const pick = document.createElement('select'), called = names(s);
          pick.id = 'sound'; pick.setAttribute('aria-label', 'Sound');
          pick.append(...s.map((t, i) => new Option(called[i], t.id, false, t.id === f.current?.id)));
          pick.addEventListener('change', () => f.sound(+pick.value));
          stage.after(pick);
        } });
      return;
    }
    const img = stage.querySelector('img');
    if (img) {
      const bad = () => trouble('This picture can\u2019t be shown here. You can download it.');
      if (img.complete && !img.naturalWidth) bad(); else img.addEventListener('error', bad);
      return;
    }
    if (show === 'pdf') return;
    if (!bytes && show !== 'text') { say('This file is empty.'); return; }
    const m = await import('./show.js' + v);
    let el;
    if (show === 'text') el = await m.text(to('raw'), bytes, { signal, label: name });
    else if (show === 'font') el = await m.font(to('raw'), name, signal);
    else if (show === 'model') el = await m.model(to('raw'), ext, signal);
    else if (show === 'paper') {
      const r = await fetch(to('paper'), { signal });
      if (r.status > 499) throw new Error();
      const b = await r.json();
      if (!r.ok) { say(b.code === 'locked' ? 'This document is protected with a password.' : 'This file can\u2019t be shown here. You can download it.'); return; }
      el = m.paper(b, { pic: p => to('paper', { part: p }) });
    }
    if (el) { stage.classList.add('full'); stage.replaceChildren(el); } else say('This file can\u2019t be shown here. You can download it.');
  } catch { if (!signal.aborted) trouble('This file can\u2019t be shown here. You can download it.'); }
}

// what the link leads to is on a computer that is off: asked again while someone looks
const again = document.getElementById('again');
if (again) wait(again.dataset.at);
function wait(at) { setInterval(() => document.hidden || fetch(at, { method: 'HEAD', cache: 'no-store' }).then(r => r.status !== 503 && location.replace(at), () => {}), 15000); }

// ---- a page that takes files ----
// with this page's version, so an update never mixes old and new
const { Send, readDrop, readFolder, readFiles, size, count, time } = await import('./send.js' + new URL(import.meta.url).search);

const form = document.getElementById('drop');
if (form) page();

function page() {
  const $ = id => document.getElementById(id);
  const input = $('files'), zone = form.querySelector('.zone'), rows = $('queue'), button = $('send'), sum = $('up-sum'), line = $('up-line'), more = $('up-more'), bad = $('up-bad'), bar = $('up-bar'), clear = $('clear'), pw = $('up-pw');
  const base = new URL(form.action).pathname.replace(/upload$/, 'send-'), here = base.replace(/\/send-$/, '');
  const max = Number(form.dataset.max || 0);
  // storage can be blocked; nothing here depends on it
  const store = (k, v) => { try { if (v === undefined) return localStorage.getItem(k) || ''; if (v) localStorage.setItem(k, v); else localStorage.removeItem(k); } catch { /* blocked */ } return ''; };
  const OLD = 'burrow-'; // the name before Netspline: a browser finds what it began to send under it
  const who = store(OLD + 'who') || [...crypto.getRandomValues(new Uint8Array(12))].map(b => b.toString(36)).join('');
  store(OLD + 'who', who);
  const oldKey = i => [OLD + 'up', form.action, i.path, i.file.size, i.file.lastModified].join('|'); // from the page before this one
  let send, est = '', reading = '', wake = null, said = '';
  const fresh = () => { send = new Send({ who, line: base + 'line', url: (a, q) => base + a + (q && Object.keys(q).length ? '?' + new URLSearchParams(q) : ''), changed: draw, old: i => store(oldKey(i)) }); est = ''; };

  // ---- choosing ----
  let turn = Promise.resolve();
  function take(read) { // one after the other, so two quick drops don't mix
    turn = turn.then(async () => {
      if (send.state === 'done') fresh();
      reading = 'Reading the list of files'; draw();
      const got = await read(o => { reading = `Reading the list: ${count(o.items.length, 'file')} so far`; draw(); }).catch(() => ({ items: [], bad: [{ path: 'The folder', error: 'can\u2019t be opened' }] }));
      reading = '';
      if (max) got.items = got.items.filter(i => i.file.size <= max || !got.bad.push({ path: i.path, error: `over the ${size(max)} limit` }));
      send.add(got);
      draw();
      if (!send.running) { await guess(); await offer(); }
    });
  }
  let guessed = 0;
  async function guess() {
    est = '';
    if (send.bytes < 64 * 1048576) return;
    if (program && send.bytes > 20 * 1024 ** 3) return void (guessed ||= await send.measure()); // the line about the program says it
    if (!guessed) { est = ', measuring your connection'; draw(); guessed = await send.measure(); }
    est = guessed ? `, ${time(send.bytes / guessed)} at the speed just measured` : '';
    draw();
  }
  // the program for very large sends, where this link can take it
  const program = $('up-program');
  let progURL;
  async function offer() {
    if (!program) return;
    if (send.bytes > 20 * 1024 ** 3) progURL ??= await fetch(base + 'program', { method: 'POST' }).then(r => (r.ok ? r.json() : {}), () => ({})).then(d => d.url || '');
    program.hidden = send.running || !(send.bytes > 20 * 1024 ** 3 && progURL);
    if (program.hidden) return;
    const t = guessed ? time(send.bytes / guessed) : '', a = document.createElement('a');
    a.href = progURL; a.textContent = 'Get the program';
    program.replaceChildren(t ? `Here ${t}, with this page open. With the program ${t} or less, and it goes on by itself after a break. ` : 'This page has to stay open the whole time. The program goes on by itself after a break. ', a);
  }
  input.addEventListener('change', () => { const l = [...input.files]; input.value = ''; if (l.length) take(async () => readFiles(l)); });
  addEventListener('dragover', e => { if ([...e.dataTransfer.types].includes('Files')) { e.preventDefault(); zone.classList.add('over'); } });
  addEventListener('dragleave', e => { if (!e.relatedTarget) zone.classList.remove('over'); });
  addEventListener('drop', e => {
    e.preventDefault(); zone.classList.remove('over');
    let see;
    const list = readDrop(e.dataTransfer, o => see?.(o));
    take(seen => { see = seen; return list; });
  });
  $('pick-files').addEventListener('click', () => input.click());
  const folder = $('pick-folder');
  if (window.showDirectoryPicker) folder.addEventListener('click', async () => { const d = await window.showDirectoryPicker().catch(() => null); if (d) take(seen => readFolder(d, seen)); });
  else {
    const i = document.createElement('input');
    i.type = 'file'; i.webkitdirectory = true;
    i.addEventListener('change', () => { const l = [...i.files]; i.value = ''; if (l.length) take(async () => readFiles(l)); });
    if ('webkitdirectory' in i) folder.addEventListener('click', () => i.click()); else folder.hidden = true;
  }
  clear.addEventListener('click', () => { fresh(); draw(); if (program) program.hidden = true; });
  $('pick').hidden = false;

  // ---- on screen ----
  let raf = 0;
  function draw() { raf ||= setTimeout(() => { raf = 0; paint(); }, 120); }
  const text = (el, s, cls) => { if (el.textContent !== s) el.textContent = s; el.hidden = !s; if (cls != null) el.className = cls; };
  const plain = s => s.replace(/[\u202a-\u202e\u2066-\u2069]/g, '_'); // signs that turn the text after them around
  const items = new Map(); // one line per dropped folder or file
  function paint() {
    const s = send, tops = new Map(), n = s.items.length, busy = s.running;
    for (const i of s.items) {
      const cut = i.path.indexOf('/'), k = cut < 0 ? 'f:' + i.path : 'd:' + i.path.slice(0, cut);
      let t = tops.get(k);
      if (!t) tops.set(k, t = { name: k.slice(2), dir: cut >= 0, files: 0, bytes: 0, done: 0, sent: 0, failed: 0 });
      t.files++; t.bytes += i.file.size;
      if (i.state === 'done') { t.done++; t.sent += i.file.size; } else { t.sent += Math.min(i.got + i.fly, i.file.size); if (i.state === 'failed') t.failed++; }
    }
    for (const d of s.dirs) { const k = 'd:' + d.split('/')[0]; if (!tops.has(k)) tops.set(k, { name: k.slice(2), dir: true, files: 0, bytes: 0, done: 0, sent: 0, failed: 0 }); }
    const show = [...tops].slice(0, 100);
    for (const [k, r] of items) if (!tops.has(k)) { r.li.remove(); items.delete(k); }
    for (const [k, t] of show) {
      let r = items.get(k);
      if (!r) {
        r = { li: document.createElement('li'), name: document.createElement('span'), at: document.createElement('span'), bar: document.createElement('progress') };
        r.name.textContent = t.name;
        r.li.append($(t.dir ? 'i-folder' : 'i-file').content.cloneNode(true), r.name, r.at, r.bar);
        rows.append(r.li); items.set(k, r);
      }
      const all = t.done === t.files, begun = busy || t.sent > 0;
      text(r.at, all && s.state === 'done' ? size(t.bytes) : t.failed && !busy ? `${count(t.failed, 'file')} not sent` : t.dir ? (begun ? `${t.done.toLocaleString('en-US')} of ${count(t.files, 'file')}, ` : count(t.files, 'file') + ', ') + size(t.bytes) : begun && t.bytes ? `${Math.floor(t.sent / t.bytes * 100)}% of ${size(t.bytes)}` : size(t.bytes), t.failed && !busy ? 'err' : 'muted num');
      r.bar.hidden = !begun || s.state === 'done'; r.bar.max = t.bytes || 1; r.bar.value = all ? t.bytes || 1 : t.sent;
    }
    const rest = tops.size - show.length;
    text($('up-rest'), rest > 0 ? `and ${rest.toLocaleString('en-US')} more` : '');

    const bytes = s.bytes, sent = s.sent, failed = s.failed, done = s.state === 'done';
    const total = `${count(n, 'file')}, ${size(bytes)}`;
    text(sum, reading || (!n && !failed.length && !s.dirs.length ? '' : done ? `Sent ${total}. The receiver has all of it, and every file was checked.` : busy || sent ? `${size(sent)} of ${size(bytes)}, ${s.arrived.toLocaleString('en-US')} of ${count(n, 'file')}` : total + est), done ? 'done' : 'sum');
    bar.hidden = done || !(busy || sent) || !n; bar.max = bytes || 1; bar.value = sent;
    const left = s.left;
    text(line, s.trouble ? s.trouble.text : s.state === 'listing' ? 'Comparing with what is there already' : busy ? (s.rate ? `${size(s.rate)} a second${left ? `, ${time(left)} left` : ''}` : 'Sending') : s.fail ? s.fail : s.state === 'failed' ? `${s.arrived.toLocaleString('en-US')} of ${count(n + s.lost.length, 'file')} arrived and were checked.` : s.state === 'paused' ? 'Paused' : said, s.trouble || s.fail ? 'err' : 'muted');
    const there = s.items.filter(i => i.skipped).length, changed = s.items.filter(i => i.changed), renamed = s.items.filter(i => i.state === 'done' && i.saved && i.saved !== plain(i.path));
    const names = l => l.slice(0, 5).map(i => plain(i.path)).join(', ') + (l.length > 5 ? ` and ${l.length - 5} more` : '');
    text(more, [there && `${count(there, 'file')} ${there === 1 ? 'was' : 'were'} there already.`,
      changed.length && `Changed since sending began, so sent from the start: ${names(changed)}.`,
      renamed.length && `Saved under another name: ${names(renamed.map(i => ({ path: `${i.path} as ${i.saved}` })))}.`,
      s.retries && `${count(s.retries, 'request')} had to be repeated${s.waited > 30 ? `, ${time(s.waited)} spent waiting` : ''}. Last reason: ${s.problem}.`,
      busy && 'Keep this page open. If it closes, choose the same files again and only the rest is sent.'].filter(Boolean).join(' '), 'fine');
    zone.classList.toggle('small', n > 0); zone.hidden = done;
    const key = failed.length + (failed[0]?.path || '') + busy;
    if (bad.dataset.k !== key) {
      bad.dataset.k = key; bad.hidden = !failed.length;
      bad.replaceChildren(...failed.slice(0, 200).map(f => { const li = document.createElement('li'); li.textContent = `${f.path}: ${f.error}`; return li; }));
      if (failed.length > 200) { const li = document.createElement('li'); li.textContent = `and ${failed.length - 200} more`; bad.append(li); }
    }
    pw.hidden = !s.trouble?.auth;
    if ($('up-door')) $('up-door').hidden = !s.trouble?.door;
    button.disabled = !!reading && !busy;
    button.textContent = busy ? 'Pause' : s.state === 'paused' ? 'Resume' : s.state === 'failed' ? 'Retry' : 'Send';
    button.hidden = done || (!n && !s.dirs.length && !busy);
    clear.hidden = busy || !(n || failed.length || s.dirs.length);
    clear.textContent = done ? 'Send more' : 'Clear list';
    document.title = busy && bytes ? `${Math.floor(sent / bytes * 100)}% sent, ${title}` : title;
  }
  const title = document.title;

  // ---- sending ----
  const holdScreen = async on => {
    try {
      if (on && !wake && navigator.wakeLock) wake = await navigator.wakeLock.request('screen');
      if (!on && wake) { await wake.release(); wake = null; }
    } catch { wake = null; }
  };
  document.addEventListener('visibilitychange', () => {
    if (!send.running || document.hidden) return;
    wake = null; holdScreen(true); // the browser drops it when the page is hidden
    send.hurry();
  });
  addEventListener('online', () => send.hurry());
  addEventListener('beforeunload', e => { if (send.running) e.preventDefault(); });

  form.addEventListener('submit', async e => {
    e.preventDefault();
    if (send.running) { send.pause(); return; }
    const s = send;
    s.live.forEach(x => x.abort()); // the measuring, if it is still going
    said = '';
    if (program) program.hidden = true;
    holdScreen(true);
    const keep = setInterval(() => { if (s.id) { store(OLD + 'send|' + here, s.id); clearInterval(keep); } }, 500);
    await s.run();
    clearInterval(keep);
    holdScreen(false);
    if (s.state === 'done') {
      store(OLD + 'send|' + here, '');
      for (const i of s.items) store(oldKey(i), '');
      if (form.dataset.reload && !s.items.some(i => i.changed || i.saved)) setTimeout(() => { if (send === s) location.assign(`${here}?uploaded=${s.items.length}`); }, 1500);
    }
    draw();
  });
  pw.querySelector('input').addEventListener('keydown', e => { if (e.key === 'Enter') { e.preventDefault(); pw.querySelector('button').click(); } });
  pw.querySelector('button').addEventListener('click', async () => {
    const r = await fetch(here + '/auth', { method: 'POST', body: new URLSearchParams({ password: pw.querySelector('input').value }) }).catch(() => null);
    pw.querySelector('.err').hidden = !r || r.ok;
    if (r?.ok) { pw.querySelector('input').value = ''; send.hurry(); }
  });

  fresh(); draw();
  // a send that this browser began and didn't finish
  const before = store(OLD + 'send|' + here);
  if (before) send.request('POST', 'check', {}, JSON.stringify({ send: before })).then(({ d }) => {
    if (d?.files && !d.complete) { said = `Not finished yet: ${d.got_files.toLocaleString('en-US')} of ${count(d.files, 'file')} arrived, ${size(d.got_bytes)} of ${size(d.bytes)}. Choose the same files or folders again, and only the rest is sent.`; draw(); } else store(OLD + 'send|' + here, '');
  });
}
