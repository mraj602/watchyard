// node --test webui/static/*.test.cjs
// Fit view empty state and filter visibility (views/fit.js).

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

function makeDocument() {
  const mk = (tag) => {
    const el = {
      nodeType: 1,
      tagName: tag.toUpperCase(),
      attrs: Object.create(null),
      children: [],
      className: '',
      listeners: Object.create(null),
      setAttribute(k, v) { this.attrs[k] = String(v); },
      getAttribute(k) { return this.attrs[k] ?? null; },
      addEventListener(type, fn) { (this.listeners[type] ||= []).push(fn); },
      append(...nodes) { this.children.push(...nodes); },
    };
    return el;
  };
  return {
    createElement: mk,
    createTextNode: (text) => ({ nodeType: 3, textContent: String(text) }),
  };
}

function findAll(node, pred, out = []) {
  if (!node || node.nodeType !== 1) return out;
  if (pred(node)) out.push(node);
  for (const c of node.children) findAll(c, pred, out);
  return out;
}

function textOf(node) {
  if (!node) return '';
  if (node.nodeType === 3) return node.textContent;
  return (node.children || []).map(textOf).join('');
}

function loadFit(getFit) {
  const document = makeDocument();
  const domSrc = fs.readFileSync(path.join(__dirname, 'components/dom.js'), 'utf8').replace(/^export /gm, '');
  const { h } = vm.runInNewContext(`(function () {\n${domSrc}\nreturn { h };\n})()`, { document, Object, String });

  const provSrc = fs.readFileSync(path.join(__dirname, 'components/providers-fmt.js'), 'utf8').replace(/^export /gm, '');
  const { providerName, fitRows, fitKinds } = vm.runInNewContext(
    `(function () {\n${provSrc}\nreturn { providerName, fitRows, fitKinds };\n})()`,
    { Date, Number, Math, Set, Object, Array, String }
  );

  const fitSrc = fs.readFileSync(path.join(__dirname, 'views/fit.js'), 'utf8')
    .replace(/^import [^\n]+\n/gm, '')
    .replace(/^export /gm, '');
  const events = [];
  const win = { dispatchEvent: (e) => events.push(e) };
  class FakeEvent { constructor(t) { this.type = t; } }
  const mod = vm.runInNewContext(
    `(function () {\n${fitSrc}\nreturn { load, render };\n})()`,
    { h, moreTabs: () => null, providerName, fitRows, fitKinds, getFit, window: win, Event: FakeEvent, URLSearchParams, location: { hash: '#/fit' }, Promise }
  );
  return { ...mod, events };
}

const flush = () => new Promise((r) => setImmediate(r));
const ctx = () => ({ store: { fitAt: null }, route: { query: new URLSearchParams() } });

test('fit view hides Kind select when no jobs are measured, keeping Window select', async () => {
  const fit = loadFit(async () => ({ window: '30d', min_samples: 5, groups: [] }));
  fit.load();

  // Loading state (doc === null): no Kind select, Window select present.
  const loading = fit.render(ctx()).node;
  assert.equal(findAll(loading, (n) => n.attrs['data-key'] === 'fit-kind').length, 0);
  assert.equal(findAll(loading, (n) => n.attrs['data-key'] === 'fit-window').length, 1);

  await flush();

  // Loaded empty state (groups: []): no Kind select or label, Window select and empty message present.
  const empty = fit.render(ctx()).node;
  assert.equal(findAll(empty, (n) => n.attrs['data-key'] === 'fit-kind').length, 0);
  assert.equal(findAll(empty, (n) => n.tagName === 'LABEL' && textOf(n).includes('Kind of job')).length, 0);
  assert.equal(findAll(empty, (n) => n.attrs['data-key'] === 'fit-window').length, 1);
  assert.equal(findAll(empty, (n) => n.attrs['data-key'] === 'fit-empty').length, 1);
  assert.equal(findAll(empty, (n) => n.attrs['data-key'] === 'fit-table').length, 0);
});

test('fit view shows Kind select with options when jobs exist', async () => {
  const fit = loadFit(async () => ({
    window: '30d',
    min_samples: 5,
    groups: [{ provider: 'claude', model: 'claude-opus-4-7', task_kind: 'implement', n: 6, pass_rate: 1, median_cost_usd: 1.5, median_duration_s: 60 }],
  }));
  fit.load();
  fit.render(ctx());
  await flush();

  const view = fit.render(ctx()).node;
  const kindSel = findAll(view, (n) => n.attrs['data-key'] === 'fit-kind');
  assert.equal(kindSel.length, 1);
  assert.deepEqual(kindSel[0].children.map((o) => o.attrs.value), ['implement']);
  assert.equal(findAll(view, (n) => n.attrs['data-key'] === 'fit-window').length, 1);
  assert.equal(findAll(view, (n) => n.attrs['data-key'] === 'fit-table').length, 1);
  assert.equal(findAll(view, (n) => n.attrs['data-key'] === 'fit-empty').length, 0);
});
