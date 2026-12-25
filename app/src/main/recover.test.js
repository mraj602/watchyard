import { test } from 'node:test';
import assert from 'node:assert/strict';
import { EventEmitter } from 'node:events';

import { watch, LOAD_RETRY_MS } from './recover.js';

function setup() {
  const wc = new EventEmitter();
  const loads = [];
  let destroyed = false;
  wc.loadURL = async (url) => loads.push(url);
  wc.isDestroyed = () => destroyed;
  const pending = new Set();
  const timers = {
    setTimeout: (fn, ms) => {
      const t = { fn, ms };
      pending.add(t);
      return t;
    },
    clearTimeout: (t) => pending.delete(t),
  };
  watch(wc, { log: {}, timers });
  const fail = (url = 'https://claude.ai/new', code = -106, main = true) => wc.emit('did-fail-load', {}, code, 'ERR', url, main);
  const fire = () => {
    const [t] = pending;
    pending.delete(t);
    t.fn();
    return t.ms;
  };
  return { wc, loads, pending, fail, fire, destroy: () => (destroyed = true) };
}

test('a failed main-frame load is loaded again, slower each time', () => {
  const t = setup();
  const waited = [];
  for (let i = 0; i < 7; i++) {
    t.fail();
    waited.push(t.fire());
    t.wc.emit('did-start-navigation', { isMainFrame: true, isSameDocument: false });
    t.wc.emit('did-navigate', {}, 'chrome-error://chromewebdata/', -1); // the error page
  }
  assert.deepEqual(waited, [...LOAD_RETRY_MS, 60_000, 60_000]);
  assert.equal(t.loads.length, 7);
  assert.equal(t.loads[0], 'https://claude.ai/new');
  t.wc.emit('did-navigate', {}, 'https://claude.ai/new', 200);
  t.fail();
  assert.equal(t.fire(), LOAD_RETRY_MS[0], 'a page that arrived starts over');
});

test('no retry for an aborted load, a subframe, or after another navigation or destroy', () => {
  const t = setup();
  t.fail('https://claude.ai/new', -3);
  t.fail('https://claude.ai/frame', -106, false);
  assert.equal(t.pending.size, 0);
  t.fail();
  t.wc.emit('did-start-navigation', { isMainFrame: true, isSameDocument: false });
  assert.equal(t.pending.size, 0, 'the person went somewhere else');
  t.fail();
  t.wc.emit('did-start-navigation', { isMainFrame: false, isSameDocument: false });
  t.wc.emit('destroyed');
  assert.equal(t.pending.size, 0);
  t.fail();
  t.destroy();
  t.fire();
  assert.deepEqual(t.loads, []);
});
