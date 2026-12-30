// Plays films and sound whatever file they lie in. What the browser opens by itself it gets
// as it is. For the rest the device sends the same pictures and sound in pieces of MP4
// (/api/media), and sound without a decoder here as FLAC. Used by the app and by the pages
// behind links, so nothing here knows the app.
//
//   const f = film(video, { raw, ask, ext, size, sidecars, failed, told, ready });
//   raw: the file's address. ask(what, more): the address of a question about it, or null.
//   failed(why): it can't be played, in a sentence. told(text): something people should know.
//   ready(info): sounds and subtitles can be chosen. f.sounds, f.sound(id), f.stop().

const Source = globalThis.ManagedMediaSource || globalThis.MediaSource;
const AHEAD = 30, KEEP = 40; // seconds that are fetched before they are needed, and kept behind
const DIRECT = new Set(['mp4', 'm4v', 'mov', 'webm', 'mp3', 'm4a', 'm4b', 'ogg', 'oga', 'opus', 'wav', 'flac', 'aac', 'ogv', '3gp', '3g2', 'weba']);
const KINDS = { mpg: 'MPEG-2', mpeg: 'MPEG-2', vob: 'MPEG-2', wmv: 'Windows Media', wma: 'Windows Media', ape: 'Monkey\u2019s Audio', wv: 'WavPack', amr: 'AMR', dts: 'DTS' };
const can = (kind, codecs) => { try { return !!codecs && !!Source?.isTypeSupported(`${kind}/mp4; codecs="${codecs}"`); } catch { return false; } };
const FLAC = ['flac', 'fLaC'].find(n => can('audio', n)) || 'flac'; // Safari knows it by the second name
const tongue = l => { try { return new Intl.DisplayNames(['en'], { type: 'language' }).of(l); } catch { return l; } };
const wait = (ms, signal) => new Promise((ok, no) => { const t = setTimeout(ok, ms); signal.addEventListener('abort', () => { clearTimeout(t); no(new DOMException('', 'AbortError')); }, { once: true }); });

// what a sound or a line of subtitles is called: its language, its title, or its number
export function names(tracks) {
  const out = tracks.map((t, i) => { const l = t.lang ? tongue(t.lang) : ''; return t.title && t.title.toLowerCase() !== l.toLowerCase() ? (l && !t.title.includes(l) ? `${l}, ${t.title}` : t.title) : l || `Track ${i + 1}`; });
  return out.map((n, i) => (out.indexOf(n) !== out.lastIndexOf(n) ? `${n} (${out.slice(0, i + 1).filter(x => x === n).length})` : n));
}

export function film(el, { raw, ask, ext, size = 0, sidecars = [], failed = () => {}, told = () => {}, ready = () => {}, first = false }) {
  const life = new AbortController(), { signal } = life, video = el.tagName === 'VIDEO';
  let cut = false, away = false, deaf = false, info = null, engine = null, over = false, sound = null, asked = null;
  const on = (k, fn, o) => el.addEventListener(k, fn, { signal, ...o });
  const fail = why => { if (over || signal.aborted) return; over = true; stop(); failed(why, info); };
  const stop = () => { engine?.stop(); engine = null; life.abort(); el.pause(); el.removeAttribute('src'); el.load(); };

  const picture = () => info?.tracks.find(t => t.kind === 'video' && t.default) || info?.tracks.find(t => t.kind === 'video');
  const sounds = () => info?.tracks.filter(t => t.kind === 'audio') || [];
  const plays = t => (can('audio', t.codec === 'flac' ? FLAC : t.codec) ? 'as' : t.as && !deaf && can('audio', FLAC) ? 'flac' : '');
  // the sound to begin with: the file's own first choice, or the first one that can be heard
  const choose = () => { const s = sounds(), d = s.find(t => t.default) || s[0]; return d && !plays(d) ? s.find(plays) || d : d; };

  function direct() { el.src = raw; }
  function pieces() {
    const v = video ? picture() : null, a = sound && plays(sound) ? sound : null;
    if (v && !can('video', v.codec)) return false;
    if (!v && !a || video && !v) return false;
    const flac = a && plays(a) === 'flac';
    engine?.stop();
    engine = play(el, { info, signal, type: `${v ? 'video' : 'audio'}/mp4; codecs="${[v?.codec, a && (flac || a.codec === 'flac' ? FLAC : a.codec)].filter(Boolean).join(',')}"`,
      ask: (what, more) => ask(what, { ...(v && { v: v.id }), ...(a && { a: a.id }), ...(flac && { flac: 1 }), ...more }), fail: x => {
        // a browser may say that it takes FLAC in MP4 and then not do it: the picture plays all the same
        if (!flac || el.currentTime > 1 || x.startsWith('The connection')) { fail(x); return; }
        deaf = true;
        if (pieces()) silent(); else fail(why());
      } });
    return true;
  }
  const silent = () => { if (video && sound && !plays(sound) && !(!engine && PLAIN.includes(sound.name))) told(`The sound is in ${sound.name}, which this browser can\u2019t play.`); };
  const LOST = 'The connection broke off, or the device is off.';
  function why() {
    if (away) return LOST;
    if (cut) return 'This file is incomplete. The end is missing, and with it the part that says how to play it.';
    const v = picture(), kind = !info && KINDS[ext];
    if (kind) return `This ${video ? 'video' : 'sound'} is in ${kind}, which this browser can\u2019t ${video ? 'show' : 'play'}.`;
    if (video && v && !(v.codec && can('video', v.codec))) return `This video is in ${v.name}, which this browser can\u2019t show.`;
    if (!video && sounds().length) return `This sound is in ${sounds()[0].name}, which this browser can\u2019t play.`;
    return `This ${video ? 'video' : 'sound'} is damaged, or of a kind this browser can\u2019t play.`;
  }

  async function learn() {
    if (!ask) return null;
    let r;
    try { r = await fetch(ask('info'), { signal }); } catch { away = true; return null; }
    if (r.status > 499) { away = true; return null; }
    if (!/json/.test(r.headers.get('Content-Type'))) return null;
    if (!r.ok) { cut = (await r.json()).code === 'cut'; return null; }
    const i = await r.json();
    return i?.tracks && i.pieces ? i : null;
  }
  // whether the browser gets everything out of a file it opens by itself
  const PLAIN = ['PCM', 'MP3', 'Vorbis', 'Opus'];
  const whole = () => {
    const v = picture();
    if (video && v?.codec && !can('video', v.codec)) return false;
    return !sound || sound === sounds()[0] && (plays(sound) === 'as' || PLAIN.includes(sound.name));
  };

  async function begin() {
    const known = DIRECT.has(ext);
    if (known && !(first && ask)) direct();
    try { asked = learn(); info = await asked; } catch { info = null; }
    if (signal.aborted) return;
    if (info) sound = choose();
    if (known && !el.src && (!info || whole())) direct(); // first: one question after the other
    if (!info) { // an older device, or a file that isn't what it says
      if (!known && /^mk[va]$/.test(ext)) direct(); else if (!known || el.error) fail(why());
      return;
    }
    texts();
    if (known && !el.error && whole()) { ready(info); return; }
    if (/^mk[va]$/.test(ext) && (picture()?.name === 'VP8' || sound?.name === 'Vorbis')) direct(); // browsers take these only from here
    else if (!pieces()) {
      if (!known || el.error) { fail(why()); return; }
      if (!el.src) direct();
    }
    silent(); ready(info);
  }
  on('error', () => {
    if (engine || signal.aborted) return; // the engine says it itself
    if (el.error?.code === 2 && el.currentTime > 0) { fail('The connection broke off.'); return; }
    if (info) { if (!pieces()) fail(why()); else silent(); } else if (asked) asked.then(i => { if (!i && !signal.aborted) fail(why()); }, () => fail(why())); else fail(why());
  });
  // a video of which only the sound can be decoded says nothing about it by itself
  on('loadeddata', async () => { if (!video || el.videoWidth || engine) return; await asked?.catch(() => {}); if (!signal.aborted && !el.videoWidth && !engine) fail(why()); });

  // ---- subtitles ----
  async function texts() {
    if (!video) return;
    const list = info?.tracks.filter(t => t.kind === 'text') || [], called = names(list);
    for (const s of sidecars) {
      const t = el.addTextTrack('subtitles', s.label, s.lang || '');
      t.mode = 'disabled';
      whenShown(t, async () => { const r = await fetch(s.src, { signal }); if (r.ok) for (const l of subs(read(await r.arrayBuffer()))) cue(t, l); });
    }
    list.forEach((x, i) => {
      const t = el.addTextTrack('subtitles', called[i], x.lang || '');
      t.mode = 'disabled';
      const have = new Set();
      const get = async () => {
        if (t.mode === 'disabled') return;
        const at = pieceAt(info, el.currentTime);
        for (const n of [at, at + 1]) {
          if (n >= info.pieces.length || have.has(n)) continue;
          have.add(n);
          try { const r = await fetch(ask('lines', { s: x.id, n }), { signal }); if (r.ok) for (const l of await r.json()) cue(t, l); } catch (e) { have.delete(n); if (signal.aborted) return; }
        }
      };
      whenShown(t, get); on('timeupdate', get); on('seeking', get);
    });
  }
  const whenShown = (t, fn) => { let once = false; el.textTracks.addEventListener('change', () => { if (t.mode !== 'disabled' && !once) { once = true; fn(); } }, { signal }); };
  const cue = (t, l) => { try { const c = new VTTCue(l.t, l.t + l.d, ''); c.text = l.x.replaceAll('&', '&amp;').replaceAll('<', '&lt;'); t.addCue(c); } catch { /* one line less */ } };

  if (size === 0) queueMicrotask(() => fail('This file is empty.')); else begin();
  return {
    stop, get sounds() { return sounds(); }, get current() { return sound; },
    sound(id) {
      const was = sound, t = el.currentTime, going = !el.paused;
      sound = sounds().find(s => s.id === id);
      if (!pieces()) { sound = was; told('This sound can\u2019t be played here.'); return false; }
      const back = () => { el.currentTime = t; if (going) el.play().catch(() => {}); };
      if (el.readyState) back(); else on('loadedmetadata', back, { once: true });
      silent();
      return true;
    },
  };
}

function pieceAt(info, t) {
  const p = info.pieces;
  let lo = 0, hi = p.length - 1;
  while (lo < hi) { const m = (lo + hi + 1) >> 1; if (p[m] <= t + .001) lo = m; else hi = m - 1; }
  return lo;
}

// play feeds a player with pieces: those around where it is, and some seconds more.
function play(el, { info, type, ask, fail, signal: whole }) {
  const life = new AbortController(), { signal } = life, ms = new Source(), url = URL.createObjectURL(ms);
  whole.addEventListener('abort', () => life.abort(), { once: true });
  const last = info.pieces.length, have = new Set();
  let sb, next = 0, ahead = AHEAD, turn = 0, end = false, getting = null, bad = 0;
  if (globalThis.ManagedMediaSource) el.disableRemotePlayback = true;
  el.src = url;
  const done = () => new Promise((ok, no) => { sb.addEventListener('updateend', ok, { once: true }); sb.addEventListener('error', () => no(new Error('append')), { once: true }); });
  const range = t => { const b = el.buffered; for (let i = 0; i < b.length; i++) if (t >= b.start(i) - .1 && t < b.end(i)) return [b.start(i), b.end(i)]; return null; };

  async function get(n) {
    for (let i = 0; ; i++) {
      try {
        getting = new AbortController();
        const r = await fetch(n < 0 ? ask('setup') : ask('piece', { n }), { signal: AbortSignal.any([signal, getting.signal]) });
        if (r.status === 204) return null;
        if (r.ok && /mp4/.test(r.headers.get('Content-Type'))) return await r.arrayBuffer();
        if (r.status < 500) throw Object.assign(new Error(), { gone: true });
        throw new Error();
      } catch (x) {
        if (signal.aborted || getting.signal.aborted) throw x;
        if (x.gone || i > 4) throw Object.assign(new Error(), { away: !x.gone });
        await wait(Math.min(500 * 2 ** i, 6000), signal);
      } finally { getting = null; }
    }
  }
  async function append(b) {
    for (let i = 0; ; i++) {
      try { sb.appendBuffer(b); await done(); return; } catch (x) {
        if (x.name !== 'QuotaExceededError' || i > 3 || !el.buffered.length) throw x;
        ahead = Math.max(ahead / 2, 6); // a large picture fills the room there is sooner
        const from = el.buffered.start(0), to = Math.max(el.currentTime - 2 - i, from + .1);
        if (to > from) { sb.remove(from, to); await done(); forget(to); }
        else await wait(1000, signal);
      }
    }
  }
  const forget = to => { for (const n of have) if ((info.pieces[n + 1] ?? info.secs) <= to + .5) have.delete(n); };

  async function pump() {
    const me = ++turn;
    let back = 0;
    try {
      while (!signal.aborted && me === turn) {
        const t = el.currentTime, r = range(t);
        if (next >= last) { if (!end && ms.readyState === 'open' && !sb.updating) { end = true; ms.endOfStream(); } return; }
        if (r && r[1] - t > ahead) return;
        if (have.has(next)) { next++; continue; }
        const n = next, b = await get(n);
        if (me !== turn) return;
        if (b) { await append(b); have.add(n); bad = 0; }
        if (me !== turn) return;
        next = b ? n + 1 : last;
        // where a piece begins can be an estimate: the one before may be needed as well
        const now = el.currentTime, c = el.buffered;
        const there = range(now);
        if (there && there[0] > now) el.currentTime = there[0] + .001; // sound or picture begins a moment later: Safari would wait there
        if (!there && c.length) {
          let near = -1;
          for (let i = 0; i < c.length; i++) if (c.start(i) > now && (near < 0 || c.start(i) < near)) near = c.start(i);
          if (near > now && info.loose && n > 0 && back++ < 2 && !have.has(n - 1)) next = n - 1;
          else if (near > now && near - now < 2.5) el.currentTime = near + .01;
        }
        if (!sb.updating && el.currentTime - KEEP > (c.length ? c.start(0) : 0) + 10) { const to = el.currentTime - KEEP; sb.remove(0, to); await done(); forget(to); }
      }
    } catch (x) {
      if (signal.aborted || me !== turn || x.name === 'AbortError') return;
      if (x.away) fail('The connection broke off, or the device is off.');
      else if (bad++ < 3 && !x.gone) { next++; setTimeout(pump, 0); } else fail('Part of this file is damaged.');
    }
  }
  const pumping = () => { if (sb && !sb.updating && !getting) pump(); };
  ms.addEventListener('sourceopen', async () => {
    URL.revokeObjectURL(url);
    try {
      ms.duration = info.secs || info.pieces.at(-1) + 4;
      sb = ms.addSourceBuffer(type);
      const b = await get(-1);
      if (signal.aborted) return;
      await append(b);
      next = pieceAt(info, el.currentTime);
      pump();
    } catch (x) { if (!signal.aborted) fail(x.away ? 'The connection broke off, or the device is off.' : 'This file can\u2019t be played here.'); }
  }, { once: true });
  el.addEventListener('timeupdate', pumping, { signal });
  el.addEventListener('waiting', () => {
    const t = el.currentTime, b = el.buffered;
    for (let i = 0; i < b.length; i++) if (b.start(i) > t && b.start(i) - t < 1) { el.currentTime = b.start(i) + .01; return; } // a hole in the file
    pumping();
  }, { signal });
  el.addEventListener('seeking', () => {
    if (!sb) return;
    const t = el.currentTime, r = range(t), n = pieceAt(info, r ? Math.max(r[1] - .3, t) : t);
    if (!r) { for (const k of [n, n + 1]) have.delete(k); if (end) end = false; }
    if (r && getting && next === n) return;
    getting?.abort();
    next = n;
    if (sb.updating) sb.addEventListener('updateend', () => pump(), { once: true }); else pump();
  }, { signal });
  el.addEventListener('error', () => { if (!signal.aborted) fail('This file can\u2019t be played here.'); }, { signal });
  return { stop() { life.abort(); getting?.abort(); } };
}

// ---- subtitle files that lie beside a film ----

// read makes text of bytes: Unicode if it is, else the letters of western Windows. cut: they
// are the beginning of more.
export function read(b, cut) {
  let a = new Uint8Array(b);
  if (cut && a.includes(10)) a = a.subarray(0, a.lastIndexOf(10) + (a[0] === 0xff && a[1] === 0xfe ? 2 : 1)); // whole lines only
  if (a[0] === 0xff && a[1] === 0xfe) return new TextDecoder('utf-16le').decode(a);
  if (a[0] === 0xfe && a[1] === 0xff) return new TextDecoder('utf-16be').decode(a);
  try { return new TextDecoder('utf-8', { fatal: true }).decode(a); } catch { return new TextDecoder('windows-1252').decode(a); }
}
const clock = s => { const m = s?.length < 60 && /(?:(\d+):)?(\d+):(\d+)[.,](\d+)/.exec(s); return m ? (+m[1] || 0) * 3600 + +m[2] * 60 + +m[3] + +`0.${m[4]}` : NaN; };
const bare = s => s.slice(0, 2000).replace(/\{[^}]*\}/g, '').replace(/<\/?[a-z][^>]*>/gi, '').trim();
// subs takes .srt, .vtt and .ass apart.
export function subs(text) {
  const out = [];
  if (/^\[Script Info\]/m.test(text)) {
    let at = null;
    for (const l of text.split(/\r?\n/)) {
      if (/^Format:/.test(l)) at = l.slice(7).split(',').map(x => x.trim());
      else if (/^Dialogue:/.test(l) && at) {
        const p = l.slice(9).split(','), v = k => p[at.indexOf(k)];
        const t = clock(v('Start')), e = clock(v('End')), x = bare(p.slice(at.length - 1).join(',')).replaceAll('\\N', '\n').replaceAll('\\n', '\n');
        if (e > t && x) out.push({ t, d: e - t, x });
      }
    }
    return out;
  }
  for (const b of text.replace(/\r/g, '').split(/\n\n+/)) {
    const ls = b.split('\n'), i = ls.findIndex(l => l.includes('-->'));
    if (i < 0) continue;
    const [f, g] = ls[i].split('-->'), t = clock(f), e = clock(g), x = bare(ls.slice(i + 1).join('\n'));
    if (e > t && x) out.push({ t, d: e - t, x });
  }
  return out;
}

// still draws one picture of a film the device has no decoder for, but this browser has.
export async function still(src, side = 360) {
  const v = document.createElement('video');
  v.muted = true; v.preload = 'auto';
  try {
    v.src = src;
    await new Promise((ok, no) => { v.onloadeddata = ok; v.onerror = no; setTimeout(no, 8000); });
    if (!v.videoWidth) return null;
    const c = document.createElement('canvas'), k = Math.min(side / Math.max(v.videoWidth, v.videoHeight), 1);
    c.width = Math.round(v.videoWidth * k); c.height = Math.round(v.videoHeight * k);
    c.getContext('2d').drawImage(v, 0, 0, c.width, c.height);
    const b = await new Promise(ok => c.toBlob(ok, 'image/jpeg', .8));
    return b && URL.createObjectURL(b);
  } catch { return null; } finally { v.removeAttribute('src'); v.load(); }
}
