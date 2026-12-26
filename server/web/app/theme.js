// Runs before the first paint, so a chosen appearance never flashes the other one.
try {
  const t = localStorage.getItem('burrow.theme'); // the app's store() in util.js has its keys under this name
  if (t === 'light' || t === 'dark') document.documentElement.dataset.theme = t;
} catch { /* storage can be off; the system's setting applies */ }
