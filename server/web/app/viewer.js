// Looking at one file in place, with the ones beside it one key, tap or swipe away.
import { h, put, iconBtn, btn, busy, peerURL, size, when, say, icon, keepToast, shown, store, menu, post, toast } from './util.js';
import { S, go, nameOf, device, reachable, onState } from './state.js';
import { download, remove, fileMenu } from './actions.js';
import { shareSheet } from './share.js';
import { kindIcon } from './list.js';
import { film, names, read as letters } from './film.js';
import { kindOf, needsMade, hasSmall, photo, text, table, marks, paper, font, model } from './show.js';

export const previewKind = kindOf;
const picture = (dev, e, size) => peerURL(dev, 'thumb', { path: e.path, v: e.mtime, ...(size && { size }) });

// How fast files came lately, in bytes a millisecond: over a slow line a large photo comes
// as one the size of the screen first.
function speed() {
  const es = performance.getEntriesByType('resource').filter(r => r.encodedBodySize > 1e5 && r.duration > 0 && /\/api\/peer\//.test(r.name)).slice(-5).map(r => r.encodedBodySize / (r.responseEnd - r.responseStart || 1)).sort((a, b) => a - b);
  return es.length ? es[es.length >> 1] : 0;
}
// the server's page under an address of its own on the internet: the files come from there
const OUTSIDE = !/^(localhost|127\.|10\.|192\.168\.|172\.(1[6-9]|2\d|3[01])\.|\[|.*\.(local|lan|home|internal)$)/.test(location.hostname);
function sources(dev, e) {
  const raw = peerURL(dev, 'raw', { path: e.path }), small = hasSmall(e) ? picture(dev, e) : '';
  if (needsMade(e)) return { small, main: picture(dev, e, 'screen'), whole: picture(dev, e, 'whole'), spare: raw };
  const v = speed(), far = navigator.connection?.saveData || (v ? e.size / v > 500 : OUTSIDE && S.state?.host || !device(dev)?.this && device(dev)?.link !== 'home');
  if (/^(jpe?g|jfif|png|webp|bmp)$/.test(e.ext) && (e.size > 24e6 || e.size > 1.5e6 && far)) return { small, main: picture(dev, e, 'screen'), whole: raw, spare: raw };
  return { small, main: raw };
}

// ---- what is remembered ----
const spot = (dev, e) => `${dev}|${e.path}|${e.size}`;
function placeOf(k) { return (store('places') || {})[k]?.[0] || 0; }
function keepPlace(k, t) {
  const all = store('places') || {};
  if (t) all[k] = [Math.round(t), Date.now()]; else delete all[k];
  const ks = Object.keys(all);
  if (ks.length > 200) for (const x of ks.sort((a, b) => all[a][1] - all[b][1]).slice(0, ks.length - 200)) delete all[x];
  store('places', all);
}
const clock = t => { const s = Math.floor(t % 60), m = Math.floor(t / 60) % 60, o = Math.floor(t / 3600); return (o ? `${o}:${String(m).padStart(2, '0')}` : m) + `:${String(s).padStart(2, '0')}`; };

let v = null;
export function closeViewer(silent) { v?.shut(silent); }

// items: [{dev, e}]. at(item) is the address of one, so a preview can be reloaded and
// sent on; out is where closing leads, or says it for the last one shown. Without at (search) the address stays.
export function openViewer(items, i, { canWrite, at, out, gone }) {
  if (v) { v.to(i, items); return; }
  const back = document.activeElement;
  const stage = h('div', { class: 'stage' }), name = h('h2', { id: 'v-name' }), meta = h('span', { class: 'note num' }), extra = h('span', { class: 'v-extra' });
  const prev = iconBtn('back', 'Previous', () => step(-1), { cls: 'nav-prev' }), next = iconBtn('chevron', 'Next', () => step(1), { cls: 'nav-next' });
  const more = iconBtn('more', 'More actions', ev => fileMenu(cur().dev, cur().e, ev.currentTarget, { canWrite, canShare: true, reveal: !at }), { cls: 'plain', 'aria-haspopup': 'menu' });
  const d = h('dialog', { class: 'viewer', tabindex: -1, 'aria-labelledby': 'v-name' },
    h('header', {}, iconBtn('x', 'Close', () => leave(), { cls: 'plain' }), h('div', { class: 'v-title' }, name, meta), extra,
      btn('Share', () => shareSheet(cur().dev, cur().e), { ic: 'link', cls: 'shrink' }),
      btn('Download', () => download(cur().dev, [cur().e]), { ic: 'download', cls: 'shrink' }),
      canWrite && btn('Delete', drop, { ic: 'trash', cls: 'shrink only-wide' }), more),
    stage, prev, next);
  const cur = () => items[i];
  const here = t => (S.state?.shell ? t.replace('his browser', 'his app') : t); // the app's window is a browser, and nobody knows
  let handed = ''; // the file that was given to the computer's own program last
  let ctl, done = false, resume = null, pic = null, player = null, media = null, kind = '', ahead = [];

  async function drop() {
    const x = cur();
    if (!await remove(x.dev, [x.e])) return;
    items = items.filter(y => y !== x);
    if (!items.length) { leave(); return; }
    i = Math.min(i, items.length - 1);
    if (at) go(at(cur()), true); else show();
  }
  function step(n) {
    const j = i + n;
    if (j < 0 || j >= items.length) return false;
    i = j;
    if (at) history.replaceState(history.state, '', at(cur()));
    show(n);
    return true;
  }
  // everything of the file before ends here: what is on its way, and what plays
  function clear() {
    ctl?.abort(); pic?.stop(); player?.stop(); pic = player = media = null;
    for (const x of ahead) x.src = '';
    ahead = [];
  }

  function show(way = 0) {
    const back = resume?.key === spot(cur().dev, cur().e) ? resume : null;
    resume = null;
    clear();
    const { dev, e } = cur(), src = peerURL(dev, 'raw', { path: e.path });
    kind = kindOf(e);
    ctl = new AbortController();
    const token = ctl.signal;
    name.textContent = shown(e.name);
    meta.textContent = `${items.length > 1 ? `${(i + 1).toLocaleString('en-US')} of ${items.length.toLocaleString('en-US')}, ` : ''}${size(e.size)}`;
    prev.disabled = i === 0; next.disabled = i === items.length - 1;
    put(extra);
    say(`${e.name}, ${i + 1} of ${items.length}`);
    d.classList.toggle('dark', ['image', 'video', 'audio', 'cover'].includes(kind));
    let wait = setTimeout(() => stage.classList.add('waiting'), 250);
    const ready = () => { clearTimeout(wait); stage.classList.remove('waiting'); };
    token.addEventListener('abort', ready);
    const swap = el => { if (!token.aborted) { ready(); put(stage, el); if (way && el.classList?.contains('photo')) el.classList.add(way > 0 ? 'from-right' : 'from-left'); } };
    const cant = (why, ...rest) => {
      const n = none(dev, e, why, ...rest);
      swap(n);
      // in the app's window the computer's own program gets it without another question, if someone
      // chose this very file: not on the way through a folder, and not when the app starts with it
      const b = n.querySelector('.none-do .primary');
      if (token.aborted || way || !S.state?.shell || !b || handed === spot(dev, e) || !navigator.userActivation?.hasBeenActive) return;
      handed = spot(dev, e);
      if (b.classList.contains('hand')) openOutside(dev, e, b);
    };
    // before a file is called damaged it is asked whether anything of it comes at all
    const broken = async why => {
      const what = await fetch(src, { signal: token, headers: { Range: 'bytes=0-0' } }).then(r => { r.body?.cancel().catch(() => {}); return r.ok || r.status === 416 ? '' : r.status < 500 ? 'gone' : 'away'; }, () => 'away');
      if (token.aborted) return;
      if (what === 'away') away(); else cant(what ? 'This file isn\u2019t there any more, or it isn\u2019t shared now.' : why);
    };
    // the device went off, or the way to it: it is tried again when the device is back
    const away = () => {
      if (token.aborted) return;
      let off, bad = false;
      const draw = () => {
        const now = !reachable(device(dev));
        if (now === off) return;
        off = now;
        swap(h('div', { class: 'none', role: 'status' }, icon(kindIcon(e)), h('h3', {}, e.name), h('p', {}, off ? `${nameOf(dev)} is offline. The file opens here when it\u2019s back.` : `${nameOf(dev)} didn\u2019t answer, or the connection broke off.`), h('div', { class: 'none-do' }, btn('Try again', () => show(), { cls: 'primary' }))));
      };
      const look = () => { const was = bad; bad = S.down || !reachable(device(dev)); if (was && !bad) show(); else draw(); }, over = onState(look), net = () => show();
      addEventListener('online', net);
      token.addEventListener('abort', () => { over(); removeEventListener('online', net); });
      look();
    };
    const try_ = fn => fn().then(el => (el ? swap(el) : cant('')), x => { if (x.name === 'AbortError' || token.aborted) return; if (x.said) cant(x.said); else broken('This file is damaged, or it\u2019s of another kind than its name says.'); });
    wake();
    if (!e.size && kind !== 'text') { cant('This file is empty.'); return; }
    if (kind === 'image' || kind === 'cover') {
      const srcs = kind === 'cover' ? { small: picture(dev, e), main: picture(dev, e, 'screen') } : sources(dev, e);
      pic = photo({ srcs, alt: e.name, step, tap: () => wake(true), failed: () => { pic?.stop(); pic = null; broken(kind === 'cover' ? '' : needsMade(e) ? 'This picture can\u2019t be shown here. It may be damaged, or of a kind without a preview in it.' : 'This picture can\u2019t be shown here. It may be damaged, too large, or of another kind than its name says.'); }, ready: () => { ready(); if (!token.aborted) beside(); } });
      stage.replaceChildren(pic.node);
      if (way) pic.node.classList.add(way > 0 ? 'from-right' : 'from-left');
      if (kind === 'cover') told('This is the preview that is saved in the document.');
      live(dev, e);
      return;
    }
    if (kind === 'video' || kind === 'audio') { play(dev, e, src, swap, cant, away, back); return; }
    if (kind === 'pdf') { if (navigator.pdfViewerEnabled === false) cant('This window can\u2019t show PDF files.'); else pdf(e, src, token, swap, () => broken('This file can\u2019t be shown here.')); return; }
    if (kind === 'text') { try_(() => words(dev, e, src, token)); return; }
    if (kind === 'paper') { try_(() => read(dev, e, token)); return; }
    if (kind === 'font') { try_(() => font(src, e.name, token)); return; }
    if (kind === 'model') { if (e.size > 200e6) cant('This model is too large to show here.'); else try_(() => model(src, e.ext, token)); return; }
    cant('');
  }
  // the ones beside a picture come while someone looks at it, in the size they will be shown in
  function beside() {
    if (navigator.connection?.saveData) return;
    for (const n of [i + 1, i - 1]) { const y = items[n]; if (!y || kindOf(y.e) !== 'image') continue; const s = sources(y.dev, y.e); if (y.e.size > 30e6 && s.main.includes('/raw?')) continue; const m = new Image(); m.src = s.main; ahead.push(m); }
  }

  // ---- films and sound ----
  function play(dev, e, src, swap, cant, away, back) {
    const film_ = kind === 'video', key = spot(dev, e), vol = store('volume') || {};
    const el = media = h(kind, { class: film_ ? 'film' : '', controls: true, autoplay: !back?.still, playsinline: true, preload: 'auto', 'aria-label': e.name, ...(film_ && hasSmall(e) && { poster: picture(dev, e, 'screen') }) });
    if (vol.v != null) el.volume = vol.v;
    el.muted = !!vol.m;
    el.addEventListener('volumechange', () => store('volume', { v: el.volume, m: el.muted }));
    // subtitle files of the same name: film.srt, film.en.srt
    const stem = e.name.replace(/\.[^.]*$/, ''), sidecars = film_ ? items.filter(y => y.dev === dev && /^(srt|vtt|ass)$/.test(y.e.ext) && y.e.size < 5e6 && y.e.name.startsWith(stem + '.') && y.e.path.slice(0, -y.e.name.length) === e.path.slice(0, -e.name.length)).map(y => { const l = y.e.name.slice(stem.length + 1).split('.').slice(0, -1).join(' '); return { src: peerURL(dev, 'raw', { path: y.e.path }), label: l && names([{ lang: l }])[0] !== 'Track 1' ? safe(l) : 'Subtitles', lang: /^[a-z]{2,3}(-\w+)?$/i.test(l) ? l : '' }; }) : [];
    const mine = ctl.signal;
    player = film(el, { raw: src, ext: e.ext, size: e.size, sidecars, ask: (what, more) => peerURL(dev, 'media', { path: e.path, t: e.mtime, what, ...more }),
      failed: why => { player = media = null; if (why.startsWith('The connection')) { resume = { key, t: now, still }; away(); } else cant(here(why)); }, told: t => { if (!mine.aborted) told(here(t)); }, ready: () => { if (!mine.aborted) tracks(); } });
    let now = back?.t || 0, still = !!back?.still;
    el.addEventListener('timeupdate', () => { if (el.currentTime) now = el.currentTime; });
    el.addEventListener('play', () => { still = false; }); el.addEventListener('pause', () => { if (!mine.aborted && el.readyState && !el.error) still = true; });
    const was = placeOf(key);
    el.addEventListener('loadedmetadata', () => {
      if (back?.t) { el.currentTime = back.t; return; }
      if (was && el.duration > 300 && was < el.duration - 60 && el.currentTime < 5) { el.currentTime = was; told(`Going on at ${clock(was)}.`, 'Start over', () => { el.currentTime = 0; keepPlace(key, 0); }); }
    }, { once: true });
    let at = 0;
    const note = () => { if (el.duration > 300 && el.readyState) keepPlace(key, el.currentTime > 30 && el.currentTime < el.duration * .97 ? el.currentTime : 0); };
    el.addEventListener('timeupdate', () => { if (Math.abs(el.currentTime - at) > 5) { at = el.currentTime; note(); } });
    el.addEventListener('pause', () => { note(); wake(); }); el.addEventListener('play', () => wake());
    if (film_) { swap(el); stage.classList.add('waiting'); const on = () => stage.classList.remove('waiting'); el.addEventListener('loadeddata', on, { once: true }); mine.addEventListener('abort', on); return; }
    const cover = h('span', { class: 'cover' }, icon('audio'), hasSmall(e) && h('img', { alt: '', src: picture(dev, e, 'screen'), onload: ev => ev.target.parentNode.classList.add('has'), onerror: ev => ev.target.remove() }));
    swap(h('div', { class: 'player' }, cover, h('b', {}, e.name), el));
  }
  const safe = l => { try { return new Intl.DisplayNames(['en'], { type: 'language' }).of(l) || l; } catch { return l; } };
  function tracks() {
    const s = player?.sounds || [];
    if (s.length < 2) return;
    const called = names(s);
    put(extra, btn('Sound', ev => menu(ev.currentTarget, s.map((t, n) => [t.codec || t.as ? called[n] : `${called[n]}, ${t.name}`, null, () => player.sound(t.id), { checked: t.id === player.current?.id }]), 'Sound'), { ic: 'audio', cls: 'shrink', 'aria-haspopup': 'menu' }));
  }
  // a phone's moving photo is a picture and a short film of the same name
  function live(dev, e) {
    const stem = e.name.replace(/\.[^.]*$/, '').toLowerCase(), m = /^(hei[cf]|jpe?g)$/.test(e.ext) && items.find(y => y.dev === dev && y.e.ext === 'mov' && y.e.size < 20e6 && y.e.name.toLowerCase() === stem + '.mov');
    if (!m) return;
    put(extra, btn('Live', async () => {
      if (media) { media.pause(); return; }
      const el = media = h('video', { class: 'film', playsinline: true, src: peerURL(dev, 'raw', { path: m.e.path }) }), end = () => { el.remove(); if (media === el) media = null; };
      el.style.position = 'absolute';
      ctl.signal.addEventListener('abort', end);
      for (const k of ['ended', 'pause']) el.addEventListener(k, end);
      el.addEventListener('error', () => { end(); toast(here('This browser can\u2019t play the moving part of this photo.')); });
      el.addEventListener('loadeddata', () => { if (!el.videoWidth) { end(); toast(here('This browser can\u2019t play the moving part of this photo.')); } else { stage.append(el); el.play().catch(end); } });
    }, { ic: 'video', cls: 'shrink' }));
  }

  // ---- everything to read ----
  // a frame can't say why it stayed empty, so the first bytes are asked for before
  async function pdf(e, src, signal, swap, bad) {
    try {
      const r = await fetch(src, { signal, headers: { Range: 'bytes=0-4' } });
      if (!r.ok) throw new Error();
      swap(h('iframe', { src: src + '#view=FitH', title: e.name }));
    } catch (x) { if (x.name !== 'AbortError' && !signal.aborted) bad(); }
  }
  async function words(dev, e, src, signal) {
    const plain = () => text(src, e.size, { signal, label: e.name });
    const nice = /^(md|markdown)$/.test(e.ext) ? marks : /^(csv|tsv)$/.test(e.ext) ? table : null;
    if (!nice || !e.size || e.size > 40e6) { const b = await plain(); if (!b) throw Object.assign(new Error(), { said: 'This doesn\u2019t look like text.' }); return b; }
    const cap = 1 << 20, r = await fetch(src, { signal, headers: { Range: `bytes=0-${cap - 1}` } });
    if (!r.ok) throw new Error('gone');
    const cut = e.size > cap, body = nice(letters((await r.arrayBuffer()).slice(0, cap), cut), cut);
    let raw = false;
    const b = btn('As text', async () => { raw = !raw; try { put(stage, raw ? await plain() : body); b.lastChild.textContent = raw ? 'As a page' : 'As text'; } catch { raw = !raw; } }, { ic: 'code', cls: 'shrink' });
    put(extra, b);
    return body;
  }
  async function read(dev, e, signal) {
    const r = await fetch(peerURL(dev, 'paper', { path: e.path, v: e.mtime }), { signal }), said = why => Object.assign(new Error(), { said: why });
    if (r.status === 404) throw said(`${nameOf(dev)} can\u2019t show this kind of file yet. Update the app there.`);
    const b = await r.json().catch(() => ({}));
    if (!r.ok) throw r.status > 499 ? new Error('gone') : said(b.code === 'locked' ? 'This document is protected with a password.' : 'This document can\u2019t be read. It may be damaged.');
    return paper(b, { pic: p => peerURL(dev, 'paper', { path: e.path, v: e.mtime, part: p }), mark: x => icon(kindIcon({ dir: x.dir, kind: { image: 'image', video: 'video', audio: 'audio', pdf: 'doc', paper: 'doc', text: 'doc', model: '3d' }[kindOf(x)] })) });
  }

  // none says why something can't be shown, with what can be done instead: the computer's own
  // program in the app, and a download everywhere
  const none = (dev, e, why) => {
    const mine = !!S.state?.shell, small = hasSmall(e) && kind !== 'image';
    return h('div', { class: 'none' }, small ? h('img', { class: 'none-pic', alt: '', src: picture(dev, e, 'screen'), onerror: ev => ev.target.replaceWith(icon(kindIcon(e))) }) : icon(kindIcon(e)), h('h3', {}, e.name), h('p', {}, why || 'There\u2019s no preview for this kind of file.'), h('p', { class: 'note' }, `${size(e.size)}, changed ${when(e.mtime)}`),
      h('div', { class: 'none-do' }, mine && e.size > 0 && btn('Open', ev => openOutside(dev, e, ev.currentTarget), { ic: 'open', cls: 'primary hand' }), btn('Download', () => download(dev, [e]), { ic: 'download', cls: mine ? '' : 'primary' })));
  };
  // one line over the file, with at most one thing to do
  function told(what, action, fn) {
    stage.querySelector('.told')?.remove();
    const t = h('div', { class: 'told', role: 'status' }, h('span', {}, what), action && h('button', { type: 'button', class: 'btn', onclick: () => { t.remove(); fn(); } }, action));
    const put_ = () => { stage.append(t); setTimeout(() => t.remove(), action ? 9000 : 7000); };
    if (stage.firstChild) put_(); else setTimeout(put_, 300);
  }

  // ---- the frame goes away while someone looks ----
  let idle;
  function wake(turn) {
    const hide = turn && !d.classList.contains('idle');
    clearTimeout(idle);
    d.classList.toggle('idle', !!hide);
    if (!hide) idle = setTimeout(() => { if (d.classList.contains('dark') && (kind === 'image' ? !!pic : media && !media.paused && kind === 'video') && !d.querySelector('.menu, .dialog, header :focus-visible')) d.classList.add('idle'); }, 2800);
  }
  d.addEventListener('pointermove', ev => { if (ev.pointerType === 'mouse' && (ev.movementX || ev.movementY)) wake(); });
  d.addEventListener('focusin', () => wake());

  function leave() { if (at) go(typeof out === 'function' ? out(cur()) : out, true); shut(!!at); }
  function shut() {
    if (done) return;
    done = true;
    clearTimeout(idle);
    clear();
    v = null;
    put(stage);
    keepToast(d);
    if (d.open) d.close();
    d.remove();
    if (gone) gone(cur()); else if (back?.isConnected) back.focus({ preventScroll: true });
  }
  d.addEventListener('cancel', ev => { ev.preventDefault(); if (document.fullscreenElement) document.exitFullscreen(); else leave(); });
  d.addEventListener('keydown', ev => {
    if (ev.ctrlKey || ev.metaKey || ev.altKey || ev.target.closest('.menu, .dialog, input') || ev.target.closest('video, audio, pre, .v-text, .v-paper, .v-sheets, .v-archive, .v-font, .v-model') && ev.key !== 'Escape' && !(ev.target.matches('.v-text, .v-paper, .sheet-in, .v-archive, .v-font') && /^Arrow(Left|Right)$/.test(ev.key))) return;
    const k = ev.key, on = ev.target.closest('button') && (k === ' ' || k === 'Enter');
    if (on) return;
    if (k === 'ArrowLeft') step(-1); else if (k === 'ArrowRight') step(1);
    else if (k === 'Delete' && canWrite) drop();
    else if (pic && (k === '+' || k === '=')) pic.zoom(1.5); else if (pic && k === '-') pic.zoom(1 / 1.5); else if (pic && k === '0') pic.zoom(0);
    else if (k === 'f' && (pic || media)) { if (document.fullscreenElement) document.exitFullscreen(); else (kind === 'video' ? media : stage)?.requestFullscreen?.().catch(() => {}); }
    else if (media && (k === ' ' || k === 'k')) { if (media.paused) media.play().catch(() => {}); else media.pause(); }
    else if (media && (k === 'j' || k === 'l')) media.currentTime = Math.max(0, media.currentTime + (k === 'j' ? -10 : 10));
    else if (media && k === 'm') media.muted = !media.muted;
    else return;
    ev.preventDefault(); wake();
  });
  let sx = null, sy;
  stage.addEventListener('touchstart', ev => { sx = !pic && ev.touches.length === 1 && (window.visualViewport?.scale || 1) < 1.05 && !ev.target.closest('video, audio, pre, .wide, .v-sheets, .v-model, .v-text') ? ev.touches[0].clientX : null; sy = ev.touches[0].clientY; }, { passive: true });
  stage.addEventListener('touchend', ev => {
    if (sx == null) return;
    const dx = ev.changedTouches[0].clientX - sx, dy = ev.changedTouches[0].clientY - sy;
    if (Math.abs(dx) > 50 && Math.abs(dx) > 2 * Math.abs(dy)) step(dx < 0 ? 1 : -1);
  });
  document.body.append(d);
  d.showModal();
  d.focus();
  v = { shut, to(n, list) { if (list[n].e.path === cur().e.path) { items = list; i = n; return; } items = list; i = n; show(); } };
  show();
}

// openOutside has the program next to the app's window open a file in the computer's own
// program for it. One from another device is fetched first.
export async function openOutside(dev, e, b) {
  const run = async () => {
    const t = setTimeout(() => toast(`Getting ${e.name} from ${nameOf(dev)}`), 700);
    try { const r = await post('/api/app/view', { device: dev, path: e.path }); clearTimeout(t); toast(r.copy ? `Opened a copy of ${e.name}. Changes to it stay on this computer.` : `Opened ${e.name}`); } catch (x) { clearTimeout(t); toast(x.message); }
  };
  return b ? busy(b, run) : run();
}
