// What one sees of a file after it was opened, and how long it took. Runs in the page: hash is
// the address of the open file, or items are given to the viewer itself.
export const seen = async ({ name, hash, items }) => {
  const t = performance.now(), wait = ms => new Promise(ok => setTimeout(ok, ms)), ms = () => Math.round(performance.now() - t);
  if (hash) location.hash = hash; else (await import('/app/viewer.js')).openViewer(items, items.findIndex(x => x.e.name === name), { canWrite: false });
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
      Object.assign(out, { sound: v.webkitAudioDecodedByteCount == null ? undefined : v.webkitAudioDecodedByteCount > 0, picture: v.videoWidth ? `${v.videoWidth}x${v.videoHeight}` : '', plays: v.currentTime > .3, drop: q ? `${q.droppedVideoFrames}/${q.totalVideoFrames}` : '' });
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
};
