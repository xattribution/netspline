// The window's own top edge, in the Windows app: there the page goes all the way up, and
// the buttons for the window are part of it (theme.js marks the page, desktop/frame_windows.go
// is the other half). The page then scrolls inside #app, so that a scroll bar starts below them.
import { $, h, svg } from './util.js';

const own = document.documentElement.classList.contains('own-frame');
const tell = m => window.chrome.webview.postMessage(m);

/** Whatever scrolls the page: the window in a browser, #app in the Windows app. */
export const page = {
  get y() { return own ? $('#app').scrollTop : scrollY; },
  to: y => (own ? $('#app') : window).scrollTo(0, y),
  by: y => (own ? $('#app') : window).scrollBy(0, y),
};

const mark = d => svg('svg', { viewBox: '0 0 10 10', width: 10, height: 10, fill: 'none', stroke: 'currentColor', 'aria-hidden': 'true' }, svg('path', { d }));
const BOX = 'M.5 .5h9v9h-9z', TWO = 'M.5 2.5h7v7h-7zM2.5 2.5v-2h7v7h-2';

if (own) {
  // the keyboard has Alt+Space and the Windows key for these, so Tab passes them by
  const b = (name, d, m, cls) => h('button', { type: 'button', tabindex: -1, 'aria-label': name + ' window', class: cls, onclick: () => tell(m) }, mark(d));
  const size = b('Maximize', BOX, 'window:size');
  const btns = h('div', { class: 'winbtns' }, b('Minimize', 'M0 5.5h10', 'window:minimize'), size, b('Close', 'M.5 .5l9 9M9.5 .5l-9 9', 'window:close', 'shut'));
  const edge = h('div', { class: 'winedge', onmousedown: e => { if (!e.button) { e.preventDefault(); tell('wails:resize:n-resize'); } } });
  document.body.prepend(h('div', { class: 'wingrip' }));
  document.body.append(edge);

  // a dialog blocks everything outside it, so the buttons go into the one on top
  const lift = () => { const on = [...document.querySelectorAll('dialog:modal')].at(-1) || document.body; if (btns.parentNode !== on) on.append(btns); };
  new MutationObserver(lift).observe(document.body, { subtree: true, attributes: true, attributeFilter: ['open'] });
  lift();

  let full = null;
  const look = () => {
    const now = innerWidth >= screen.availWidth - 1 && innerHeight >= screen.availHeight - 1;
    if (now === full) return;
    full = now;
    document.documentElement.classList.toggle('full', full);
    size.ariaLabel = full ? 'Restore window' : 'Maximize window';
    size.replaceChildren(mark(full ? TWO : BOX));
  };
  addEventListener('resize', look);
  look();

  // these keys scroll the page in a browser without anything being chosen first
  addEventListener('keydown', e => {
    if (e.defaultPrevented || e.target !== document.body || e.ctrlKey || e.altKey || e.metaKey) return;
    const a = $('#app'), step = a.clientHeight - 100;
    const y = { PageDown: step, PageUp: -step, ' ': e.shiftKey ? -step : step, Home: -a.scrollHeight, End: a.scrollHeight, ArrowDown: 48, ArrowUp: -48 }[e.key];
    if (y) { e.preventDefault(); a.scrollBy(0, y); }
  });
}

/** Asks once for a taller window, when that little is all it takes to show the first page whole. */
let asked = !own;
export function fit() {
  if (asked) return;
  asked = true;
  let was = -1, same = 0, tries = 0;
  const wait = setInterval(() => {
    const a = $('#app'), over = a.scrollHeight - a.clientHeight;
    same = over === was ? same + 1 : 0;
    was = over;
    if (same < 3 && ++tries < 25) return; // still filling
    clearInterval(wait);
    if (over > 0 && over <= 400) tell(`window:taller:${over}`);
  }, 200);
}
