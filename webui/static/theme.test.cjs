// node --test webui/static/*.test.cjs
// The theme of a device (theme.js, pwa.md): System by default, kept in localStorage.

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const src = fs.readFileSync(path.join(__dirname, 'theme.js'), 'utf8');

function load({ stored = null, dark = false, noStorage = false } = {}) {
  const items = new Map(stored === null ? [] : [['wy-theme', stored]]);
  const listeners = {};
  const media = { matches: dark, addEventListener: (_, fn) => { listeners.media = fn; } };
  const meta = (c) => ({ c, getAttribute: () => c, setAttribute(_, v) { this.c = v; } });
  const metas = [meta('#light'), meta('#dark')];
  const root = { dataset: {} };
  const window = { matchMedia: () => media, addEventListener: (k, fn) => { listeners[k] = fn; } };
  const localStorage = {
    getItem: (k) => { if (noStorage) throw new Error('blocked'); return items.get(k) ?? null; },
    setItem: (k, v) => { if (noStorage) throw new Error('blocked'); items.set(k, v); },
    removeItem: (k) => { if (noStorage) throw new Error('blocked'); items.delete(k); },
  };
  vm.runInNewContext(src, { window, localStorage, document: { documentElement: root, querySelectorAll: () => metas } });
  return { theme: window.wyTheme, root, metas, items, media, listeners };
}

test('System is the default and follows the system, also when it changes', () => {
  const t = load();
  assert.equal(t.theme.get(), 'system');
  assert.equal(t.root.dataset.theme, 'light');
  t.media.matches = true;
  t.listeners.media();
  assert.equal(t.root.dataset.theme, 'dark');
  assert.deepEqual(t.metas.map((m) => m.c), ['#light', '#dark']);
});

test('a stored choice wins over the system and colours the browser bar', () => {
  const t = load({ stored: 'light', dark: true });
  assert.equal(t.root.dataset.theme, 'light');
  assert.deepEqual(t.metas.map((m) => m.c), ['#F3F4F1', '#F3F4F1']);
  t.theme.set('dark');
  assert.equal(t.items.get('wy-theme'), 'dark');
  assert.equal(t.root.dataset.theme, 'dark');
  t.theme.set('system');
  assert.equal(t.items.has('wy-theme'), false);
  assert.deepEqual(t.metas.map((m) => m.c), ['#light', '#dark']);
});

test('junk in storage and blocked storage fall back to System', () => {
  assert.equal(load({ stored: 'sepia' }).theme.get(), 'system');
  const t = load({ noStorage: true, dark: true });
  assert.equal(t.root.dataset.theme, 'dark');
  t.theme.set('light');
  assert.equal(t.root.dataset.theme, 'light');
});

test('the browser bar colour is the page colour in both themes', () => {
  const read = (f) => fs.readFileSync(path.join(__dirname, f), 'utf8');
  const [light, dark] = [...read('styles/base.css').matchAll(/--ground: (#\w+);/g)].map((m) => m[1]);
  const bar = load({ stored: 'light' });
  assert.equal(bar.metas[0].c, light);
  bar.theme.set('dark');
  assert.equal(bar.metas[0].c, dark);
  const html = read('index.html');
  for (const [scheme, colour] of [['light', light], ['dark', dark]]) {
    assert.ok(html.includes(`content="${colour}" media="(prefers-color-scheme: ${scheme})"`), scheme);
  }
});

test('the needs-you count is readable on its pill in both themes, board and desktop app', () => {
  const lum = (hex) => [1, 3, 5]
    .map((i) => parseInt(hex.slice(i, i + 2), 16) / 255)
    .map((x) => (x <= 0.03928 ? x / 12.92 : ((x + 0.055) / 1.055) ** 2.4))
    .reduce((sum, x, i) => sum + x * [0.2126, 0.7152, 0.0722][i], 0);
  for (const f of ['styles/base.css', '../../app/src/renderer/styles/tokens.css']) {
    const css = fs.readFileSync(path.join(__dirname, f), 'utf8');
    const all = (name) => [...css.matchAll(new RegExp(`--${name}: (#\\w{6});`, 'g'))].map((m) => m[1]);
    const pills = all('needs'), inks = all('on-needs');
    assert.equal(pills.length, 2, f);
    pills.forEach((pill, i) => {
      const [hi, lo] = [lum(pill), lum(inks[i])].sort((a, b) => b - a);
      assert.ok((hi + 0.05) / (lo + 0.05) >= 4.5, `${f}: ${inks[i]} on ${pill}`);
    });
  }
});
