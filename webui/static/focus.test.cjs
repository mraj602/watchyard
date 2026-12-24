// node --test webui/static/*.test.cjs
// The focused element is found again after a redraw (components/focus.js).

const test = require('node:test');
const assert = require('node:assert/strict');

const el = (tagName, { key, href, label, text = '' } = {}) => ({
  tagName,
  textContent: text,
  dataset: key ? { key } : {},
  matches: () => tagName !== 'MAIN',
  getAttribute: (n) => ({ href, 'aria-label': label }[n] ?? null),
});
const page = (...els) => ({
  querySelectorAll: () => els,
  querySelector: (s) => els.find((e) => s === `[data-key="${e.dataset.key}"]`) || null,
});

test('a keyed element, a link without a key and the second of two alike are found again', async () => {
  globalThis.CSS = { escape: (s) => s };
  const { focusMark, findMarked } = await import('./components/focus.js');
  const build = (reset) => [
    el('A', { key: 'nav-now', href: '#/' }),
    el('A', { href: '#/more/alerts', text: 'Alerts' }),
    el('A', { href: '#/accounts?seat=a', text: `62% resets ${reset}` }),
    el('SUMMARY', { text: 'Details' }),
    el('SUMMARY', { text: 'Details' }),
  ];
  const old = build('03:28'), fresh = build('03:29');
  for (let i = 0; i < old.length; i++) {
    assert.equal(findMarked(focusMark(old[i], page(...old)), page(...fresh)), fresh[i], `element ${i}`);
  }
  assert.equal(focusMark(el('MAIN'), page()), null);
  assert.equal(findMarked(focusMark(old[1], page(...old)), page()), null, 'gone from the new page');
});
