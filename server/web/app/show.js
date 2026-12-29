// What a file looks like: pictures one can go close to, texts of any length, tables,
// documents, archives, typefaces and models. film.js plays the rest. Used by the app and by
// the pages behind links, so nothing here knows the app; styles are in show.css.
import { read } from './film.js';

export function el(tag, attrs, ...kids) {
  const e = document.createElement(tag);
  for (const [k, v] of Object.entries(attrs || {})) { if (v == null || v === false) continue; if (k.startsWith('on')) e.addEventListener(k.slice(2), v); else if (k === 'class') e.className = v; else e.setAttribute(k, v === true ? '' : v); }
  for (const k of kids.flat(3)) if (k != null && k !== false) e.append(k);
  return e;
}
const calm = matchMedia('(prefers-reduced-motion: reduce)');
export const size = n => { if (n < 1000) return n === 1 ? '1 byte' : `${n} bytes`; let i = -1; do { n /= 1000; i++; } while (n >= 999.5 && i < 3); return `${n < 9.95 ? n.toFixed(1) : Math.round(n).toLocaleString('en-US')} ${['KB', 'MB', 'GB', 'TB'][i]}`; };

const set = s => new Set(s.split(' '));
const PLAIN = set('jpg jpeg jfif png apng gif webp avif bmp ico svg'), MADE = set('tif tiff heic heif hif jxl psd psb dng cr2 cr3 crw nef nrw arw srf sr2 orf rw2 raf pef srw 3fr erf kdc mos iiq raw rwl');
const FILM = set('mp4 m4v mov qt webm mkv ts mts m2ts m2t avi divx flv f4v 3gp 3g2 ogv mpg mpeg vob wmv'), SOUND = set('mp3 m4a m4b ogg oga opus wav flac aac weba mka aif aiff aifc ac3 eac3 ec3 wma ape wv amr dts alac');
const PAPER = set('docx docm dotx odt rtf epub xlsx xlsm ods pptx ppsx odp zip cbz jar tar tgz tbz tbz2 txz 7z rar'), COVER = set('pages numbers key');
const TEXT = set('txt md markdown csv tsv log srt vtt ass nfo tex diff patch env gitignore editorconfig properties cfg bat cmd vbs r rb php pl swift m mm dart scala clj ex exs erl hs vue svelte astro tf proto graphql gradle plist svgz rst adoc org ics vcf eml'), FONT = set('ttf otf woff woff2'), MODEL = set('stl obj 3mf');
// kindOf says which of the viewers here a file is for, '' for none.
export function kindOf(e) {
  const x = e.ext || '';
  if (PLAIN.has(x)) return 'image';
  if (MADE.has(x)) return 'image';
  if (x === 'ts' && e.kind !== 'video') return 'text';
  if (FILM.has(x)) return 'video';
  if (SOUND.has(x)) return 'audio';
  if (x === 'pdf') return 'pdf';
  if (PAPER.has(x) || /\.tar\.(gz|bz2|xz)$/i.test(e.name || '')) return 'paper';
  if (COVER.has(x)) return 'cover';
  if (FONT.has(x)) return 'font';
  if (MODEL.has(x)) return 'model';
  if (e.kind === 'code' || TEXT.has(x) || !x && e.size > 0 && e.size < 4 << 20) return 'text';
  return '';
}
// needsMade: a picture no browser shows as it is
export const needsMade = e => MADE.has(e.ext);
// hasSmall: the device can make a small picture of it
const SMALL = set('jpg jpeg jfif png apng gif webp bmp mp3 m4a m4b flac epub docx pptx xlsx odt ods odp pages numbers key cbz 3mf stl gcode bgcode');
export const hasSmall = e => SMALL.has(e.ext) || MADE.has(e.ext) || FILM.has(e.ext) && e.kind === 'video' && !/^(ogv|mpg|mpeg|vob|wmv)$/.test(e.ext);

// ---- pictures ----

// photo shows a picture: the small one at once, then one as large as the screen, and all of
// it when someone goes closer. srcs: { small, main, whole, spare }; ready() when it's sharp,
// failed() when there is none, step(n) for a swipe at the picture's edge, tap() for a tap.
export function photo({ srcs, alt, ready = () => {}, failed = () => {}, step, tap = () => {} }) {
  const img = el('img', { class: 'shot', alt, draggable: 'false', decoding: 'async' }), box = el('div', { class: 'photo' }, img);
  const life = new AbortController(), { signal } = life;
  let z = 1, x = 0, y = 0, sharp = false, whole = '', gone = false;
  const load = async src => { const i = new Image(); i.decoding = 'async'; i.src = src; await i.decode(); return i; };
  const swap = (i, src) => { if (gone) return; img.src = src; img.width = i.naturalWidth; img.height = i.naturalHeight; };
  if (srcs.small) load(srcs.small).then(i => { if (!sharp && !gone && i.naturalWidth > 1) { swap(i, srcs.small); box.classList.add('soft'); fit(i); } }, () => {});
  // the small one is drawn as large as the real one will be, so nothing jumps
  function fit(i) { box.style.setProperty('--ratio', i.naturalWidth / i.naturalHeight); }
  (async () => {
    for (const src of [srcs.main, srcs.spare].filter(Boolean)) {
      try { const i = await load(src); if (gone) return; sharp = true; fit(i); swap(i, src); box.classList.remove('soft'); box.classList.toggle('tiny', i.naturalWidth < 260 && i.naturalHeight < 260); ready(); return; } catch { if (gone) return; }
    }
    if (!gone) failed();
  })();

  const area = () => { const b = box.getBoundingClientRect(), r = img.naturalWidth / img.naturalHeight || 1, w = Math.min(b.width, b.height * r, sharp && !srcs.whole ? img.naturalWidth : Infinity); return { b, w, h: w / r }; };
  // how close one gets: until a pixel of the picture is two of the screen, and at least 3 times
  const most = () => Math.max(3, 2 * Math.max(img.naturalWidth, whole ? 0 : srcs.whole ? 6000 : 0) / area().w / devicePixelRatio);
  function put(slow) {
    const { b, w, h } = area(), mx = Math.max(0, (w * z - b.width) / 2), my = Math.max(0, (h * z - b.height) / 2);
    x = Math.min(Math.max(x, -mx), mx); y = Math.min(Math.max(y, -my), my);
    img.style.transition = slow && !calm.matches ? 'transform 180ms ease-out' : '';
    img.style.transform = z === 1 ? '' : `translate(${x}px, ${y}px) scale(${z})`;
    box.classList.toggle('close', z > 1);
    if (z > 1.2 && srcs.whole && !whole) { whole = srcs.whole; load(whole).then(i => { if (!gone && i.naturalWidth >= img.naturalWidth) swap(i, whole); }, () => {}); }
  }
  function to(n, px, py, slow) { // px, py: the place that stays where it is
    const { b } = area(), was = z, cx = px - b.left - b.width / 2, cy = py - b.top - b.height / 2;
    z = Math.min(Math.max(n, 1), most());
    if (z < 1.02) { z = 1; x = y = 0; } else { x = cx - (cx - x) * z / was; y = cy - (cy - y) * z / was; }
    put(slow);
  }
  const mid = () => { const { b } = area(); return [b.left + b.width / 2, b.top + b.height / 2]; };
  box.addEventListener('wheel', e => { e.preventDefault(); if (e.ctrlKey || !e.deltaX || z === 1) to(z * Math.exp(-e.deltaY * (e.deltaMode ? .05 : e.ctrlKey ? .01 : .002)), e.clientX, e.clientY); else { x -= e.deltaX; y -= e.deltaY; put(); } }, { passive: false, signal });

  const at = new Map();
  let gap = 0, from = null, last = 0, lone = 0;
  const two = () => { const [a, b] = [...at.values()]; return { d: Math.hypot(a.x - b.x, a.y - b.y), x: (a.x + b.x) / 2, y: (a.y + b.y) / 2 }; };
  box.addEventListener('pointerdown', e => {
    if (e.button) return;
    box.setPointerCapture(e.pointerId); at.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (at.size === 1) from = { x: e.clientX, y: e.clientY, ox: x, oy: y, t: performance.now(), far: false, touch: e.pointerType !== 'mouse' };
    if (at.size === 2) { const t = two(); gap = t.d; from = { ...t, z, ox: x, oy: y, far: true, pinch: true }; img.style.translate = ''; }
  }, { signal });
  box.addEventListener('pointermove', e => {
    if (!at.has(e.pointerId) || !from) return;
    at.set(e.pointerId, { x: e.clientX, y: e.clientY });
    if (at.size === 2 && from.pinch) { const t = two(), { b } = area(); z = Math.min(Math.max(from.z * t.d / gap, .8), most()); const cx = from.x - b.left - b.width / 2, cy = from.y - b.top - b.height / 2; x = cx - (cx - from.ox) * z / from.z + t.x - from.x; y = cy - (cy - from.oy) * z / from.z + t.y - from.y; put(); return; }
    const dx = e.clientX - from.x, dy = e.clientY - from.y;
    if (Math.hypot(dx, dy) > 6) from.far = true;
    if (from.pinch || !from.far) return;
    if (z > 1) { x = from.ox + dx; y = from.oy + dy; put(); } else if (from.touch && step && Math.abs(dx) > Math.abs(dy)) img.style.translate = `${dx}px 0`;
  }, { signal });
  const up = e => {
    if (!at.delete(e.pointerId) || !from) return;
    if (at.size) { const [p] = at.values(); from = { x: p.x, y: p.y, ox: x, oy: y, far: true, pinch: false, touch: true, still: true }; return; }
    const f = from, dx = e.clientX - f.x, now = performance.now();
    from = null;
    if (z < 1) { z = 1; x = y = 0; put(true); }
    if (img.style.translate) {
      const far = Math.abs(dx) > Math.min(90, innerWidth / 5) || Math.abs(dx) > 30 && now - f.t < 250;
      if (far && e.type === 'pointerup' && !f.still && step(dx < 0 ? 1 : -1)) return;
      img.style.transition = calm.matches ? '' : 'translate 160ms ease-out'; img.style.translate = '';
      return;
    }
    if (f.far || e.type !== 'pointerup') return;
    if (now - last < 320) { clearTimeout(lone); last = 0; if (z > 1) to(1, 0, 0, true); else to(Math.min(Math.max(2.5, img.naturalWidth / area().w / devicePixelRatio), most()), e.clientX, e.clientY, true); return; }
    last = now;
    if (f.touch) lone = setTimeout(tap, 330); else tap();
  };
  box.addEventListener('pointerup', up, { signal }); box.addEventListener('pointercancel', up, { signal });
  const seen = new ResizeObserver(() => put()); seen.observe(box);
  return {
    node: box, get close() { return z > 1; },
    zoom(n) { const [cx, cy] = mid(); to(n ? z * n : 1, cx, cy, true); },
    stop() { gone = true; life.abort(); seen.disconnect(); clearTimeout(lone); img.removeAttribute('src'); },
  };
}

// ---- text ----

const CHUNK = 128 << 10, OVER = 16 << 10, LIVE = 12; // bytes of a part, of its last line, and parts that stay
// text shows a file of any length: only the parts near the screen are fetched and kept,
// and not those someone only scrolls past.
export async function text(src, bytes, { signal, label }) {
  const part = async (a, z) => { const r = await fetch(src, { signal, headers: { Range: `bytes=${a}-${z - 1}` } }); if (!r.ok) throw new Error('gone'); const b = new Uint8Array(await r.arrayBuffer()); return r.status === 206 || !a ? b.subarray(0, z - a) : b.subarray(a, z); };
  const first = await part(0, Math.min(CHUNK + OVER, Math.max(bytes, 1)));
  const wide = first[0] === 0xff && first[1] === 0xfe ? 'utf-16le' : first[0] === 0xfe && first[1] === 0xff ? 'utf-16be' : '';
  let code = wide;
  if (!wide) {
    if (first.subarray(0, 8000).includes(0)) return null; // no text
    code = 'utf-8';
    try { new TextDecoder('utf-8', { fatal: true }).decode(first, { stream: true }); } catch { code = 'windows-1252'; }
  }
  const box = el('div', { class: 'v-text', tabindex: 0, role: 'document', 'aria-label': label });
  if (!bytes) { box.append(el('p', { class: 'note' }, 'This file is empty.')); return box; }
  const n = Math.max(Math.ceil((bytes - OVER) / CHUNK), 1), parts = [];
  // the lines that begin in part i: its first, broken one belongs to the part before
  const lines = async i => {
    const a = i * CHUNK, z = i === n - 1 ? bytes : a + CHUNK, b = i ? await part(a, Math.min(z + OVER, bytes)) : first, d = new TextDecoder(code);
    let s = d.decode(b.subarray(0, z - a), { stream: true }), t = i === n - 1 ? '' : new TextDecoder(code).decode(b.subarray(z - a));
    if (i) { const k = s.indexOf('\n'); s = k < 0 || k > OVER ? s : s.slice(k + 1); }
    const k = t.indexOf('\n');
    return (s + (k < 0 ? '' : t.slice(0, k + 1))).replace(/\r\n?/g, '\n');
  };
  const near = new Set(), watch = new IntersectionObserver(es => { for (const e of es) { const i = parts.indexOf(e.target); if (e.isIntersecting) { near.add(i); setTimeout(() => near.has(i) && fill(i), 90); } else near.delete(i); } tidy(); }, { root: box, rootMargin: '1200px' });
  async function fill(i) {
    const p = parts[i];
    if (p.dataset.on) return;
    p.dataset.on = 1;
    try { p.textContent = await lines(i); p.style.height = ''; } catch (x) { delete p.dataset.on; if (!signal.aborted) p.textContent = 'This part didn\u2019t arrive. Scroll away and back to try again.'; }
  }
  function tidy() { const on = parts.flatMap((p, i) => (p.dataset.on && !near.has(i) ? [i] : [])); if (on.length <= LIVE || !near.size) return; const c = [...near][0]; on.sort((a, b) => Math.abs(b - c) - Math.abs(a - c)); for (const i of on.slice(0, on.length - LIVE)) { const p = parts[i]; p.style.height = `${p.offsetHeight}px`; p.textContent = ''; delete p.dataset.on; } }
  for (let i = 0; i < n; i++) parts.push(el('pre', {}));
  box.append(...parts);
  await fill(0);
  // it is on the page by then: the others are taken to be as tall as the first until they are there
  requestAnimationFrame(() => { const tall = parts[0].offsetHeight; for (const p of parts) { if (!p.dataset.on) p.style.height = `${tall}px`; watch.observe(p); } });
  signal.addEventListener('abort', () => watch.disconnect(), { once: true });
  return box;
}

// table shows .csv and .tsv as one.
export function table(s, more) {
  const head = s.slice(0, 4000), d = ['\t', ';', ','].map(c => [head.split(c).length, c]).sort((a, b) => b[0] - a[0])[0][1];
  const rows = [];
  let row = [], cell = '', q = false;
  for (let i = 0; i < s.length && rows.length < 3000; i++) {
    const c = s[i];
    if (q) { if (c === '"') { if (s[i + 1] === '"') { cell += c; i++; } else q = false; } else cell += c; } else if (c === '"' && !cell) q = true; else if (c === d) { row.push(cell); cell = ''; } else if (c === '\n') { row.push(cell.replace(/\r$/, '')); rows.push(row); row = []; cell = ''; } else cell += c;
  }
  const cut = more || rows.length >= 3000;
  if (!cut && (cell || row.length)) { row.push(cell); rows.push(row); }
  const wide = rows.some(r => r.length > WIDE), show = rows.slice(0, fits(rows));
  return el('div', { class: 'sheet-in', tabindex: 0, role: 'document', 'aria-label': 'Table' }, grid(show, true), (cut || show.length < rows.length) && el('p', { class: 'note' }, `The first ${show.length.toLocaleString('en-US')} rows. Download the file to see all of it.`), wide && el('p', { class: 'note' }, `Only the first ${WIDE} columns are shown.`));
}
const WIDE = 200; // columns: thousands of them stop the page, and nobody reads them
const numeric = s => s.length < 40 && /^-?[\d.,'\u00a0 ]*\d[\d.,]*\s?[%\u20ac$\u00a3]?$/.test(s);
// fits is how many of the rows a page can hold at once without stopping
const fits = rows => Math.max(Math.floor(1e5 / Math.min(rows.reduce((n, r) => Math.max(n, r.length), 1), WIDE)), 1);
function grid(rows, headed) {
  const w = Math.min(rows.reduce((n, r) => Math.max(n, r.length), 0), WIDE), line = (r, tag) => el('tr', {}, Array.from({ length: w }, (_, i) => el(tag, { class: tag === 'td' && numeric(r[i] || '') && 'num', scope: tag === 'th' && 'col' }, r[i] || '')));
  return el('table', {}, headed && rows.length > 1 && el('thead', {}, line(rows[0], 'th')), el('tbody', {}, rows.slice(headed && rows.length > 1 ? 1 : 0).map(r => line(r, 'td'))));
}

// marks shows Markdown. Everything is made of text and a fixed set of elements; an address
// is followed only when it is one of a web page, and pictures from elsewhere aren't loaded.
export function marks(s) {
  const out = el('div', { class: 'v-paper', tabindex: 0, role: 'document' }), ls = s.replace(/\r\n?/g, '\n').split('\n');
  const inline = t => {
    if (t.length > 20000) return [t]; // no one writes that: a pattern would take minutes with it
    const o = [], re = /`([^`]{1,2000})`|\*\*(.{1,2000}?)\*\*|__(.{1,2000}?)__|\*([^*\s][^*]{0,2000})\*|_([^_\s][^_]{0,2000})_|~~(.{1,2000}?)~~|!\[([^\]]{0,500})\]\([^)]{0,2000}\)|\[([^\][]{1,500})\]\(([^)\s]{1,2000})[^)]{0,500}\)|<(https?:[^>\s]{1,2000})>/g;
    let i = 0, m;
    while ((m = re.exec(t))) {
      if (m.index > i) o.push(t.slice(i, m.index));
      i = re.lastIndex;
      if (m[1] != null) o.push(el('code', {}, m[1])); else if (m[2] ?? m[3]) o.push(el('b', {}, inline(m[2] ?? m[3]))); else if (m[4] ?? m[5]) o.push(el('i', {}, inline(m[4] ?? m[5]))); else if (m[6]) o.push(el('s', {}, inline(m[6]))); else if (m[7] != null) o.push(m[7]);
      else o.push(/^https?:\/\//i.test(m[9] || m[10] || '') ? el('a', { href: m[9] || m[10], target: '_blank', rel: 'noopener noreferrer' }, m[8] || m[10]) : m[8]);
    }
    if (i < t.length) o.push(t.slice(i));
    return o;
  };
  let p = [];
  const end = () => { if (p.length) out.append(el('p', {}, inline(p.join(' ')))); p = []; };
  for (let i = 0; i < ls.length; i++) {
    const l = ls[i], h = /^(#{1,6})\s+(\S.*)$/.exec(l), li = /^(\s*)([-*+]|\d+[.)])\s+(.*)$/.exec(l), f = /^\s*(```|~~~)/.exec(l);
    if (f) { end(); const c = []; while (++i < ls.length && !ls[i].trim().startsWith(f[1])) c.push(ls[i]); out.append(el('pre', {}, c.join('\n'))); } else if (h) { end(); out.append(el('h' + Math.min(h[1].length + 1, 6), {}, inline(h[2].length < 1000 ? h[2].replace(/\s*#+\s*$/, '') : h[2]))); } else if (/^\s*([-*_])(\s*\1){2,}\s*$/.test(l)) { end(); out.append(el('hr')); } else if (li) { end(); out.append(el('p', { class: 'li', style: `--in:${Math.min(li[1].length >> 1, 8)}`, 'data-dot': /\d/.test(li[2]) ? li[2] : '\u2022' }, inline(li[3]))); } else if (/^\s*>/.test(l)) { end(); out.append(el('blockquote', {}, inline(l.replace(/^\s*>\s?/, '')))); } else if (/\|/.test(l) && /^[\s|:-]+$/.test(ls[i + 1] || '') && /-/.test(ls[i + 1])) {
      end();
      const cells = r => r.trim().replace(/^\||\|$/g, '').split('|').map(c => c.trim()), rows = [cells(l)];
      for (i += 2; i < ls.length && ls[i].includes('|'); i++) rows.push(cells(ls[i]));
      i--; out.append(el('div', { class: 'wide' }, grid(rows, true)));
    } else if (!l.trim()) end(); else p.push(l.trim());
  }
  end();
  return out;
}

// ---- documents, tables, books, archives ----

// paper shows what the device read out of one (/api/paper). pic makes the address of a
// picture inside, mark the icon of a file.
export function paper(d, { pic, mark = () => null }) {
  if (d.kind === 'archive') return archive(d, mark);
  const run = r => { let n = document.createTextNode(r.s); if (r.c) n = el('code', {}, n); if (r.b) n = el('b', {}, n); if (r.i) n = el('i', {}, n); if (r.u) n = el('u', {}, n); return r.a && /^https?:/i.test(r.a) ? el('a', { href: r.a, target: '_blank', rel: 'noopener noreferrer' }, n) : n; };
  const block = b => {
    const t = (b.t || []).map(run);
    switch (b.k) {
      case 'h': return el('h' + Math.min(Math.max(b.n || 1, 1) + 1, 6), {}, t);
      case 'li': return el('p', { class: 'li', style: `--in:${b.n || 0}`, 'data-dot': '\u2022' }, t);
      case 'quote': return el('blockquote', {}, t);
      case 'pre': return el('pre', {}, t);
      case 'hr': return el('hr');
      case 'table': { const all = b.rows || [], show = all.slice(0, fits(all)); return el('div', { class: 'wide' }, grid(show, false), show.length < all.length && el('p', { class: 'note' }, `The first ${show.length.toLocaleString('en-US')} rows of this table.`)); }
      case 'img': { const i = el('img', { alt: b.t?.[0]?.s || '', loading: 'lazy', src: pic(b.src) }); i.addEventListener('error', () => i.remove()); return i; }
      default: return el('p', {}, t);
    }
  };
  const parts = d.parts || [];
  if (d.kind === 'sheets') {
    const body = el('div', { class: 'sheet-in', tabindex: 0, role: 'document', 'aria-label': 'Table' }), tabs = el('div', { class: 'tabs', role: 'tablist' });
    const open = i => {
      const all = parts[i].rows || [], show = all.slice(0, fits(all));
      [...tabs.children].forEach((b, k) => b.setAttribute('aria-selected', k === i));
      body.replaceChildren(all.length ? grid(show, true) : el('p', { class: 'note' }, 'This sheet is empty.'), ...(all.length && (parts[i].more || d.more || show.length < all.length) ? [el('p', { class: 'note' }, `The first ${show.length.toLocaleString('en-US')} rows. Open the file in its own program to see all of it.`)] : []));
      body.scrollTo(0, 0);
    };
    tabs.append(...parts.map((p, i) => el('button', { type: 'button', role: 'tab', onclick: () => open(i) }, p.name || `Sheet ${i + 1}`)));
    if (parts.length) open(0); else body.append(el('p', { class: 'note' }, 'There is nothing in this file.'));
    return el('div', { class: 'v-sheets' }, body, parts.length > 1 && tabs);
  }
  const slides = d.kind === 'slides';
  return el('div', { class: slides ? 'v-paper slides' : 'v-paper', tabindex: 0, role: 'document' },
    !slides && d.title && !parts[0]?.blocks?.some(b => b.k === 'h' && b.n === 1 && b.t?.map(r => r.s).join('').trim() === d.title) && el('div', { class: 'front' }, el('h1', {}, d.title), d.by && el('p', { class: 'note' }, d.by)),
    parts.map(p => el('section', {}, slides && el('p', { class: 'note num' }, `Slide ${p.name}`), (p.blocks || []).map(block))),
    d.more && el('p', { class: 'note' }, 'There is more in this document. Open it in its own program to see all of it.'),
    el('p', { class: 'note end' }, slides ? 'These are the words and pictures of the slides. Their design isn\u2019t shown.' : 'This is the text and the pictures. Pages and fonts of the original aren\u2019t shown.'));
}
function archive(d, mark) {
  const all = d.items || [], list = el('ul', {}), count = n => `${n.toLocaleString('en-US')} file${n === 1 ? '' : 's'}`, note = el('p', { class: 'note', role: 'status' });
  const draw = q => {
    const hit = q ? all.filter(i => i.n.toLowerCase().includes(q)) : all.filter(i => !i.d || true), show = hit.slice(0, 1000);
    list.replaceChildren(...show.map(i => { const k = i.n.lastIndexOf('/'), name = i.n.slice(k + 1); return el('li', {}, mark({ name, dir: i.d, ext: name.includes('.') ? name.split('.').pop().toLowerCase() : '' }), el('span', { class: 'n' }, k > 0 && el('span', { class: 'dir' }, i.n.slice(0, k + 1)), name), el('span', { class: 'num' }, i.d ? '' : size(i.s))); }));
    note.textContent = hit.length > show.length ? `The first ${show.length.toLocaleString('en-US')} of ${hit.length.toLocaleString('en-US')} are listed. Search to see others.` : q && !hit.length ? 'No file in it has that name.' : d.more ? 'There are more files in this archive. Only the first ones are listed.' : '';
  };
  const find = el('input', { type: 'search', placeholder: 'Find in this archive', 'aria-label': 'Find in this archive', autocomplete: 'off', oninput: e => draw(e.target.value.trim().toLowerCase()) });
  draw('');
  return el('div', { class: 'v-archive', tabindex: 0, role: 'document' }, el('p', { class: 'sum' }, d.count ? `${count(d.count)}, ${size(d.size || 0)} unpacked` : 'This archive is empty.'), all.length > 20 && find, list, note);
}

// ---- typefaces ----

export async function font(src, name, signal) {
  const r = await fetch(src, { signal });
  if (!r.ok) throw new Error('gone');
  const f = new FontFace('shown-' + Math.random().toString(36).slice(2), await r.arrayBuffer());
  await f.load();
  document.fonts.add(f);
  signal.addEventListener('abort', () => document.fonts.delete(f), { once: true });
  const line = (s, px) => el('p', { style: `font-size:${px}px` }, s), box = el('div', { class: 'v-font', tabindex: 0, role: 'document', 'aria-label': name }, line('The quick brown fox jumps over the lazy dog', 44), line('ABCDEFGHIJKLMNOPQRSTUVWXYZ', 28), line('abcdefghijklmnopqrstuvwxyz', 28), line('0123456789 .,:;!? & @ \u20ac $ % ( ) [ ] { } / + = \u2013 \u2014', 28), line('\u00c4\u00d6\u00dc \u00e4\u00f6\u00fc\u00df \u00e9\u00e8\u00ea\u00e0\u00e7 \u00f1 \u00f8\u00e5\u00e6 \u0142\u017a\u017c', 28), [12, 14, 16, 20, 24].map(n => line(`${n} pixels: The quick brown fox jumps over the lazy dog`, n)));
  box.style.setProperty('--shown', `'${f.family}'`);
  return box;
}

// ---- models for printing ----

export async function model(src, ext, signal) {
  const r = await fetch(src, { signal });
  if (!r.ok) throw new Error('gone');
  const b = await r.arrayBuffer(), v = ext === 'stl' ? stl(b) : ext === 'obj' ? obj(new TextDecoder().decode(b)) : await mf(b);
  if (!v || v.length < 9) return null;
  return turntable(v);
}
function stl(b) {
  const d = new DataView(b), n = b.byteLength > 84 ? d.getUint32(80, true) : 0;
  if (84 + n * 50 === b.byteLength) { const v = new Float32Array(n * 9); for (let i = 0; i < n; i++) for (let k = 0; k < 9; k++) v[i * 9 + k] = d.getFloat32(96 + i * 50 + k * 4, true); return v; }
  const v = [], re = /vertex\s+(\S+)\s+(\S+)\s+(\S+)/g, s = new TextDecoder().decode(b);
  for (let m; (m = re.exec(s));) v.push(+m[1], +m[2], +m[3]);
  return new Float32Array(v.slice(0, Math.floor(v.length / 9) * 9));
}
function obj(s) {
  const p = [], v = [];
  for (const l of s.split('\n')) {
    const f = l.trim().split(/\s+/);
    if (f[0] === 'v') p.push([+f[1], +f[2], +f[3]]);
    else if (f[0] === 'f') { const c = f.slice(1).map(x => { const i = parseInt(x, 10); return p[i < 0 ? p.length + i : i - 1]; }); for (let i = 2; i < c.length; i++) if (c[0] && c[i - 1] && c[i]) v.push(...c[0], ...c[i - 1], ...c[i]); }
  }
  return new Float32Array(v);
}
// a 3MF is a zip with the model as XML in it
async function mf(b) {
  const d = new DataView(b), u = new Uint8Array(b), v = [];
  let e = b.byteLength - 22;
  while (e > 0 && d.getUint32(e, true) !== 0x06054b50) e--;
  let at = d.getUint32(e + 16, true), budget = 256 << 20;
  for (let i = d.getUint16(e + 10, true); i > 0 && d.getUint32(at, true) === 0x02014b50; i--) {
    const how = d.getUint16(at + 10, true), n = d.getUint32(at + 20, true), big = d.getUint32(at + 24, true), nl = d.getUint16(at + 28, true), lo = d.getUint32(at + 42, true), name = new TextDecoder().decode(u.subarray(at + 46, at + 46 + nl));
    at += 46 + nl + d.getUint16(at + 30, true) + d.getUint16(at + 32, true);
    if (!/\.model$/i.test(name) || (budget -= big) < 0) continue;
    const s0 = lo + 30 + d.getUint16(lo + 26, true) + d.getUint16(lo + 28, true), raw = new Blob([u.subarray(s0, s0 + n)]).stream();
    const s = await new Response(how ? raw.pipeThrough(new DecompressionStream('deflate-raw')) : raw).text();
    for (const m of s.split(/<mesh[\s>]/).slice(1)) {
      const p = [], num = (t, k) => { const x = new RegExp(`\\b${k}="([^"]*)"`).exec(t); return x ? +x[1] : 0; };
      for (const t of m.match(/<vertex\s[^>]*>/g) || []) p.push([num(t, 'x'), num(t, 'y'), num(t, 'z')]);
      for (const t of m.match(/<triangle\s[^>]*>/g) || []) { const c = [p[num(t, 'v1')], p[num(t, 'v2')], p[num(t, 'v3')]]; if (c.every(Boolean)) for (const q of c) v.push(q[0], q[1], q[2]); }
    }
  }
  return new Float32Array(v);
}
function turntable(v) {
  const c = el('canvas', { class: 'v-model', tabindex: 0, role: 'img', 'aria-label': 'The model. Drag to turn it, scroll to go closer.' }), gl = c.getContext('webgl', { antialias: true, alpha: true });
  if (!gl) return null;
  const lo = [Infinity, Infinity, Infinity], hi = [-Infinity, -Infinity, -Infinity];
  for (let i = 0; i < v.length; i++) { const k = i % 3; if (v[i] < lo[k]) lo[k] = v[i]; if (v[i] > hi[k]) hi[k] = v[i]; }
  const mid = lo.map((a, i) => (a + hi[i]) / 2), r = Math.hypot(...lo.map((a, i) => hi[i] - a)) / 2 || 1, n = new Float32Array(v.length);
  for (let i = 0; i < v.length; i += 9) {
    const a = [v[i + 3] - v[i], v[i + 4] - v[i + 1], v[i + 5] - v[i + 2]], b = [v[i + 6] - v[i], v[i + 7] - v[i + 1], v[i + 8] - v[i + 2]], m = [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]], l = Math.hypot(...m) || 1;
    for (let k = 0; k < 9; k++) n[i + k] = m[k % 3] / l;
  }
  const sh = (t, s) => { const x = gl.createShader(t); gl.shaderSource(x, s); gl.compileShader(x); return x; }, pr = gl.createProgram();
  gl.attachShader(pr, sh(gl.VERTEX_SHADER, 'attribute vec3 p,n;uniform vec3 m;uniform vec4 t;uniform vec3 f;varying vec3 o;vec3 g(vec3 a){float x=a.x*t.x-a.y*t.y,y=a.x*t.y+a.y*t.x;return vec3(x,a.z*t.z+y*t.w,y*t.z-a.z*t.w);}void main(){vec3 q=g(p-m)*f.z;o=g(n);gl_Position=vec4(q.x*f.x,q.y*f.y,q.z*.1,1.);}'));
  gl.attachShader(pr, sh(gl.FRAGMENT_SHADER, 'precision mediump float;varying vec3 o;void main(){vec3 n=normalize(o);if(n.z>0.)n=-n;float l=.32+.68*max(dot(n,normalize(vec3(-.45,.7,-.6))),0.)+.12*max(-n.y,0.);gl_FragColor=vec4(vec3(.52,.62,.8)*l+.06,1.);}'));
  gl.linkProgram(pr); gl.useProgram(pr); gl.enable(gl.DEPTH_TEST);
  for (const [k, d] of [['p', v], ['n', n]]) { const b = gl.createBuffer(), a = gl.getAttribLocation(pr, k); gl.bindBuffer(gl.ARRAY_BUFFER, b); gl.bufferData(gl.ARRAY_BUFFER, d, gl.STATIC_DRAW); gl.enableVertexAttribArray(a); gl.vertexAttribPointer(a, 3, gl.FLOAT, false, 0, 0); }
  const u = k => gl.getUniformLocation(pr, k);
  gl.uniform3f(u('m'), ...mid);
  let a = .6, b = .5, z = 1, asked = 0;
  const draw = () => { asked = 0; const w = c.clientWidth, h = c.clientHeight, d = devicePixelRatio; if (!w) return; if (c.width !== Math.round(w * d)) c.width = Math.round(w * d); if (c.height !== Math.round(h * d)) c.height = Math.round(h * d); gl.viewport(0, 0, c.width, c.height); gl.clear(gl.COLOR_BUFFER_BIT | gl.DEPTH_BUFFER_BIT); const s = Math.min(w, h); gl.uniform4f(u('t'), Math.cos(a), Math.sin(a), Math.cos(b), Math.sin(b)); gl.uniform3f(u('f'), s / w, s / h, .92 * z / r); gl.drawArrays(gl.TRIANGLES, 0, v.length / 3); };
  const again = () => { asked ||= requestAnimationFrame(draw); }, close = k => { z = Math.min(Math.max(z * k, .4), 20); again(); }, at = new Map();
  let gap = 0;
  c.addEventListener('pointerdown', e => { c.setPointerCapture(e.pointerId); at.set(e.pointerId, [e.clientX, e.clientY]); gap = 0; });
  c.addEventListener('pointermove', e => { const p = at.get(e.pointerId); if (!p) return; at.set(e.pointerId, [e.clientX, e.clientY]); if (at.size === 2) { const [q, w] = [...at.values()], d = Math.hypot(q[0] - w[0], q[1] - w[1]); if (gap) close(d / gap); gap = d; } else { a += (e.clientX - p[0]) * .008; b = Math.min(Math.max(b + (e.clientY - p[1]) * .008, -1.57), 1.57); again(); } });
  for (const k of ['pointerup', 'pointercancel']) c.addEventListener(k, e => at.delete(e.pointerId));
  c.addEventListener('wheel', e => { e.preventDefault(); close(Math.exp(-e.deltaY * .001)); }, { passive: false });
  c.addEventListener('keydown', e => { const k = { ArrowLeft: [-.15, 0], ArrowRight: [.15, 0], ArrowUp: [0, -.15], ArrowDown: [0, .15] }[e.key]; if (k) { a += k[0]; b = Math.min(Math.max(b + k[1], -1.57), 1.57); again(); } else if (e.key === '+' || e.key === '=') close(1.2); else if (e.key === '-') close(1 / 1.2); else return; e.preventDefault(); e.stopPropagation(); });
  new ResizeObserver(again).observe(c);
  return c;
}
