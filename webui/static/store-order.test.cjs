// node --test webui/static/*.test.cjs
// A slow hub can answer two reads out of order: the older answer must not replace the newer.

const test = require('node:test');
const assert = require('node:assert/strict');

test('an older answer never replaces a newer one, and none lands after sign-out', async () => {
  const waiting = [];
  globalThis.fetch = (path) => new Promise((resolve) => waiting.push({ path, resolve }));
  const answer = (i, body) => waiting[i].resolve({ ok: true, status: 200, headers: { get: () => null }, json: async () => body });
  const { store, refreshOverview, openDetail, stop } = await import('./store.js');

  const first = refreshOverview(), second = refreshOverview();
  answer(1, { at: 'new' });
  await second;
  answer(0, { at: 'old' });
  await first;
  assert.deepEqual(store.overview, { at: 'new' });

  const before = openDetail('s1'), after = openDetail('s1');
  answer(3, { state: 'done' });
  await after;
  answer(2, { state: 'working' });
  await before;
  assert.deepEqual(store.detail, { state: 'done' });

  const late = refreshOverview();
  stop(); // signed out
  answer(4, { at: 'late' });
  await late;
  assert.equal(store.overview, null);
});
