import { test } from 'node:test';
import assert from 'node:assert/strict';

import { brandsFor, clientHintsFor, partitionFolder, partitionOf, userAgentFor } from './partition.js';
import { createCookieFlusher, FLUSH_INTERVAL_MS } from './cookies.js';

test('partitionOf: persist:tab-<id>, for both id shapes, nothing else', () => {
  assert.equal(partitionOf('t_9c1e5f0a7b2d4e68'), 'persist:tab-t_9c1e5f0a7b2d4e68');
  assert.equal(partitionOf('9c1e5f0a'), 'persist:tab-9c1e5f0a');
  assert.equal(partitionFolder('9c1e5f0a'), 'tab-9c1e5f0a');
  for (const bad of ['', '../x', 't_9C1E5F0A7B2D4E68', 't_9c1e5f0a7b2d4e6', '9c1e5f0', null, undefined, 7]) {
    assert.throws(() => partitionOf(bad), /bad tab id/, String(bad));
  }
});

test('userAgentFor: Chrome with the real platform, never the Electron token', () => {
  const ua = (platform) => userAgentFor({ platform, chrome: '130.0.6723.0' });
  assert.equal(ua('linux'), 'Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/130.0.0.0 Safari/537.36');
  // Reduced like real Chrome: only the major version, so an Electron patch update changes nothing.
  assert.equal(userAgentFor({ platform: 'linux', chrome: '130.0.9999.42' }), ua('linux'));
  assert.match(ua('darwin'), /Macintosh; Intel Mac OS X 10_15_7/);
  assert.match(ua('win32'), /Windows NT 10\.0; Win64; x64/);
  assert.match(ua('freebsd'), /X11; Linux/);
  for (const p of ['linux', 'darwin', 'win32']) assert.doesNotMatch(ua(p), /Electron/);
});

test('user agent major equals the Chromium major and carries no Electron or app token', () => {
  for (const chrome of ['152.0.7977.167', '130.0.6723.0', '99.0.1']) {
    const major = chrome.split('.')[0];
    for (const platform of ['linux', 'darwin', 'win32']) {
      const ua = userAgentFor({ platform, chrome });
      assert.equal(/Chrome\/(\d+)\./.exec(ua)[1], major);
      assert.doesNotMatch(ua, /Electron|Watchyard/i);
      // the hints' Chromium brand names the same major
      assert.equal(brandsFor(chrome).find((b) => b.brand === 'Chromium').version, major);
    }
  }
});

test('client hints agree with the UA and with what Chromium 152 reports in navigator.userAgentData', () => {
  // Captured from Electron 44.9.2 (Chromium 152.0.7977.167) on Linux: navigator.userAgentData.brands.
  assert.deepEqual(brandsFor('152.0.7977.167'), [{ brand: 'Not?A_Brand', version: '24' }, { brand: 'Chromium', version: '152' }]);
  assert.deepEqual(clientHintsFor({ platform: 'linux', chrome: '152.0.7977.167' }), {
    'Sec-CH-UA': '"Not?A_Brand";v="24", "Chromium";v="152"',
    'Sec-CH-UA-Mobile': '?0',
    'Sec-CH-UA-Platform': '"Linux"',
  });
  assert.equal(clientHintsFor({ platform: 'darwin', chrome: '152.0.1' })['Sec-CH-UA-Platform'], '"macOS"');
  assert.equal(clientHintsFor({ platform: 'win32', chrome: '152.0.1' })['Sec-CH-UA-Platform'], '"Windows"');
  assert.doesNotMatch(JSON.stringify(clientHintsFor({ platform: 'linux', chrome: '152.0.1' })), /Electron/);
});

test('cookie flusher: every 30 s, stop, errors are contained', async () => {
  const flushed = [];
  const sessions = [{ cookies: { flushStore: async () => void flushed.push('a') } }, { cookies: { flushStore: async () => Promise.reject(new Error('disk')) } }];
  let tick;
  let cleared = false;
  const warns = [];
  const f = createCookieFlusher({
    sessions: () => sessions,
    log: { warn: (...a) => warns.push(a.join(' ')) },
    setInterval: (fn, ms) => {
      tick = { fn, ms };
      return 1;
    },
    clearInterval: () => (cleared = true),
  });
  f.start();
  f.start();
  assert.equal(tick.ms, FLUSH_INTERVAL_MS);
  assert.equal(FLUSH_INTERVAL_MS, 30_000);
  tick.fn();
  await f.flush();
  assert.deepEqual(flushed, ['a', 'a']);
  assert.equal(warns.length, 2);
  f.stop();
  assert.equal(cleared, true);
});

test('userAgentFor with electron appends the Electron token and nothing else changes', () => {
  const plain = userAgentFor({ platform: 'linux', chrome: '152.0.7977.167' });
  assert.equal(userAgentFor({ platform: 'linux', chrome: '152.0.7977.167', electron: '44.9.2' }), `${plain} Electron/44.9.2`);
});
