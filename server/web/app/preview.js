// A look at one file beside the list: the picture, what is known, and what can be done.
import { h, put, icon, btn, iconBtn, api, peerURL, size, when, cap, parent, plural } from './util.js';
import { nameOf, href, reachable, device, route } from './state.js';
import { kindIcon } from './list.js';
import { kindOf, needsMade, hasSmall } from './show.js';
import { read } from './film.js';
import { download, fileMenu, whereLink } from './actions.js';
import { shareSheet } from './share.js';

export function preview(dev, e, { canWrite, open, close }) {
  const kind = kindOf(e), pic = size => peerURL(dev, 'thumb', { path: e.path, v: e.mtime, ...(size && { size }) }), src = peerURL(dev, 'raw', { path: e.path }), on = reachable(device(dev));
  const plain = () => h('span', { class: 'look-none' }, icon(kindIcon(e)), e.ext && h('span', { class: 'ext', 'aria-hidden': 'true' }, e.ext));
  const look = h('div', { class: 'look' });
  if (!on) put(look, plain());
  else if (kind === 'image') put(look, h('button', { type: 'button', class: 'look-open', 'aria-label': `Open ${e.name}`, onclick: open }, h('img', { src: needsMade(e) || e.size > 1.5e6 && /^(jpe?g|png|webp)$/.test(e.ext) ? pic('screen') : src, alt: '', onload: () => look.classList.add('has'), onerror: () => put(look, plain()) })));
  else if (kind === 'video' || kind === 'cover' || kind === 'model' && hasSmall(e) || kind === 'paper' && hasSmall(e)) put(look, h('button', { type: 'button', class: 'look-open', 'aria-label': kind === 'video' ? `Play ${e.name}` : `Open ${e.name}`, onclick: open }, plain(), hasSmall(e) && h('img', { src: pic('screen'), alt: '', onload: ev => { ev.target.previousSibling.remove(); look.classList.add('has'); }, onerror: ev => ev.target.remove() }), kind === 'video' && h('span', { class: 'look-play' }, icon('play'))));
  else if (kind === 'audio') put(look, plain(), h('audio', { src, controls: true, preload: 'none', 'aria-label': e.name, onerror: ev => ev.target.remove() }));
  else if (kind === 'text' && e.size > 0) { const pre = h('pre', {}); put(look, pre); fetch(src, { headers: { Range: 'bytes=0-8191' } }).then(r => (r.ok ? r.arrayBuffer() : Promise.reject())).then(b => { const t = read(b.slice(0, 8192), b.byteLength > 8191); if (t.includes('\0')) throw new Error(); pre.textContent = t.slice(0, 4000); }).catch(() => put(look, plain())); } else put(look, plain());
  const facts = h('dl', { class: 'facts' });
  const fact = (k, v) => v && facts.append(h('div', {}, h('dt', {}, k), h('dd', { class: 'num' }, v)));
  fact('Folder', whereLink(dev, e, `${parent(e.path).replaceAll('/', ' / ')} on ${nameOf(dev)}`));
  fact('Changed', cap(when(e.mtime)));
  fact('Size', size(e.size));
  if (on) api(peerURL(dev, 'info', { path: e.path })).then(i => {
    const live = (i.shares || []).filter(s => s.state === 'active');
    if (live.length) fact('Links', h('a', { href: href('links', [dev, live[0].id]) }, plural(live.length, 'link')));
  }).catch(() => {});
  return h('div', { class: 'preview' },
    h('header', {}, h('h2', { class: 'd-title', tabindex: -1 }, e.name), iconBtn('x', 'Close', close, { cls: 'plain' })),
    look,
    on && h('div', { class: 'actions start' }, btn('Share link', () => shareSheet(dev, e), { ic: 'link', cls: 'primary' }), btn('Download', () => download(dev, [e]), { ic: 'download' }),
      iconBtn('more', 'More actions', ev => fileMenu(dev, e, ev.currentTarget, { canWrite, canShare: false, onopen: open, reveal: route().view !== 'files' }), { 'aria-haspopup': 'menu' })),
    facts);
}
