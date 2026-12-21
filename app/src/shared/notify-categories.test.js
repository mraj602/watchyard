import { test } from 'node:test';
import assert from 'node:assert/strict';
import fs from 'node:fs';

import { CATEGORIES, categoryOf, mutedCategories } from './notify-categories.js';

test('the same categories, in order and with the same texts, as the board', () => {
  const board = fs.readFileSync(new URL('../../../webui/static/components/notif-cats.js', import.meta.url), 'utf8');
  const want = [...board.matchAll(/\{ id: '(\w+)', label: '([^']*)', sub: '([^']*)' \}/g)].map((m) => m.slice(1));
  assert.ok(want.length > 0);
  assert.deepEqual(CATEGORIES.map((c) => [c.id, c.label, c.sub]), want);
});

test('every trigger of the hub has its category (internal/hub/push/model)', () => {
  const go = fs.readFileSync(new URL('../../../internal/hub/push/model/model.go', import.meta.url), 'utf8');
  const triggers = [...go.matchAll(/^\s*Trigger\w+\s+Trigger = "(\w+)"/gm)].map((m) => m[1]).filter((t) => t !== 'test');
  assert.ok(triggers.length >= 14, String(triggers));
  for (const t of triggers) assert.ok(categoryOf(t), `${t} has no category`);
  assert.equal(categoryOf('session_moved'), 'switch');
  assert.equal(categoryOf('weekly_drop'), 'usage');
  assert.equal(categoryOf('from_a_newer_hub'), null);
});

test('mutedCategories keeps only known ids', () => {
  assert.deepEqual(mutedCategories(['drain', 'nope', 'sessions']), ['sessions', 'drain']);
  assert.deepEqual(mutedCategories(undefined), []);
});
