// node --test webui/static/*.test.cjs
// Leaving Analytics stops its requests (analytics.md, the page).

const test = require('node:test');
const assert = require('node:assert/strict');

test('leave() aborts the six requests of the load in progress', async () => {
  const signals = [];
  let redraws = 0;
  globalThis.window = { dispatchEvent: () => { redraws++; } };
  globalThis.fetch = (path, init) => new Promise((resolve, reject) => {
    signals.push(init.signal);
    init.signal.addEventListener('abort', () => reject(new Error('aborted')));
  });
  const view = await import('./views/analytics.js');
  const loading = view.load();
  assert.equal(signals.length, 6); // five reports and This week
  const before = redraws;
  view.leave();
  assert.deepEqual(signals.map((s) => s.aborted), Array(6).fill(true));
  await loading;
  assert.equal(redraws, before, 'the page that was left does not redraw');
  view.leave(); // nothing running: nothing happens
});
