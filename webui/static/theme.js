// The theme of this device (pwa.md, Theme): 'system' (default), 'light' or 'dark', kept in
// localStorage. A classic script in <head>, so data-theme is set before the first paint. An
// external file: the CSP allows no inline script.
(() => {
  const KEY = 'wy-theme';
  const CHOICES = ['system', 'light', 'dark'];
  // The browser bar colour of each theme (base.css --ground).
  const BAR = { light: '#F3F4F1', dark: '#17191B' };
  const media = window.matchMedia('(prefers-color-scheme: dark)');
  const metas = [...document.querySelectorAll('meta[name="theme-color"]')].map((el) => ({ el, system: el.getAttribute('content') }));

  let choice = read();

  function read() {
    try {
      const v = localStorage.getItem(KEY);
      return CHOICES.includes(v) ? v : 'system';
    } catch { return 'system'; }
  }

  function apply() {
    const dark = choice === 'dark' || (choice === 'system' && media.matches);
    document.documentElement.dataset.theme = dark ? 'dark' : 'light';
    for (const m of metas) m.el.setAttribute('content', choice === 'system' ? m.system : BAR[choice]);
  }

  window.wyTheme = {
    get: () => choice,
    set(v) {
      choice = CHOICES.includes(v) ? v : 'system';
      try {
        if (choice === 'system') localStorage.removeItem(KEY);
        else localStorage.setItem(KEY, choice);
      } catch { /* private mode: the choice lasts for this page */ }
      apply();
    },
  };

  media.addEventListener('change', apply);
  // Another tab of this browser changed it.
  window.addEventListener('storage', (e) => { if (e.key === KEY || e.key === null) { choice = read(); apply(); } });
  apply();
})();
