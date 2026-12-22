// The usage reader (C5): the one place that runs script inside a claude.ai tab (the security
// lint allows executeJavaScript only here). It reads the same endpoints claude.ai's Settings →
// Usage page uses, from inside that tab's own session, from an isolated world (1001). It reads
// numbers only: no chats, no cookies. Undocumented endpoints: they may change without notice.

import { ACTIVE_ORG_COOKIE, READER_MAX_BYTES, READER_WORLD_ID, STOP_STATUSES, UUID_PATTERN } from '../../shared/constants.js';
import { ACCOUNT_KEYS, ORG_KEYS, pickKeys } from '../../shared/record.js';

const UUID_RE = new RegExp(UUID_PATTERN);

/**
 * The script. It returns the raw objects of C5:
 * {orgs: [{org (the six keys), usage | {__status}}] | {__status}, account: {four keys} | {__status},
 *  fetch_ms}. An HTTP error becomes {__status}; a network error or a reply that is not JSON
 * becomes {__status: 0}. So the script itself never throws once it runs: a throw from
 * executeJavaScript… means the world could not run it, and no request was made.
 */
export const READER_SCRIPT = `(async () => {
  const t0 = Date.now();
  const j = async (u) => {
    try {
      const r = await fetch(u, { credentials: 'include', headers: { accept: 'application/json' } });
      // A redirect to the login page is a real sign-out (the same as a 401).
      if (r.redirected && /\\/(login|logout)(\\/|\\?|$)/.test(new URL(r.url).pathname)) return { __status: 401 };
      if (!r.ok) return { __status: r.status };
      return await r.json();
    } catch (e) {
      return { __status: 0 };
    }
  };
  const ORG = ${JSON.stringify(ORG_KEYS)};
  const ACCT = ${JSON.stringify(ACCOUNT_KEYS)};
  const pick = (o, keys) => { const out = {}; for (const k of keys) if (o && typeof o === 'object' && k in o) out[k] = o[k]; return out; };
  const uuidRe = /${UUID_PATTERN}/;
  const orgs = await j('/api/organizations');
  if (!Array.isArray(orgs)) return { orgs, account: null, fetch_ms: Date.now() - t0 };
  const out = [];
  for (const o of orgs) {
    const org = pick(o, ORG);
    const usage = typeof org.uuid === 'string' && uuidRe.test(org.uuid)
      ? await j('/api/organizations/' + org.uuid + '/usage')
      : { __status: 0 };
    out.push({ org, usage });
  }
  const a = await j('/api/account');
  return { orgs: out, account: a && !a.__status ? pick(a, ACCT) : a, fetch_ms: Date.now() - t0 };
})()`;

const withTimeout = (p, ms, what) =>
  new Promise((resolve, reject) => {
    const h = setTimeout(() => reject(Object.assign(new Error(`${what} timed out`), { readerTimeout: true })), ms);
    h.unref?.();
    p.then(
      (v) => {
        clearTimeout(h);
        resolve(v);
      },
      (e) => {
        clearTimeout(h);
        reject(e);
      },
    );
  });

/**
 * Run the script in the tab. One retry in the main world if the isolated world throws (the
 * world could not run the script: the script itself never throws, so no request was made and
 * the retry does not double them), logged at debug level as `reader: "main"`. A timeout is
 * not retried: the first script may still be running its requests. Fills `active_org` from
 * the `lastActiveOrg` cookie of the tab's own session. Throws when both worlds throw.
 *
 * The main world is the page's own, so a page can forge what it returns. It is used only when the
 * tab's seat account is known (`expectAccount`) and the result's account uuid is that account.
 * With no seat known yet (a tab's first read) the main world is not run at all: the read fails
 * and is tried again, in the isolated world, which the page cannot touch.
 * @param {object} wc the tab's webContents
 * @param {{claudeOrigin: string, log?: object, timeoutMs?: number, expectAccount?: string|null}} opts
 */
export async function readTab(wc, opts) {
  const timeoutMs = opts.timeoutMs ?? 60_000;
  let raw;
  try {
    raw = await withTimeout(wc.executeJavaScriptInIsolatedWorld(READER_WORLD_ID, [{ code: READER_SCRIPT }]), timeoutMs, 'reader');
  } catch (err) {
    if (err?.readerTimeout) throw err;
    const expect = typeof opts.expectAccount === 'string' && opts.expectAccount !== '' ? opts.expectAccount : null;
    if (!expect) throw new Error(`the isolated world failed (${err?.message ?? err}) and the tab's account is not known yet, so the main world is not trusted`);
    opts.log?.debug?.('usage: isolated world failed, retrying in the main world:', err?.message ?? err);
    raw = await withTimeout(wc.executeJavaScript(READER_SCRIPT), timeoutMs, 'reader');
    opts.log?.debug?.('usage: reader: "main"');
    if (raw?.account?.uuid !== expect) {
      throw new Error('the main-world read is for another account than the tab\'s seat; ignored');
    }
  }
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return raw;
  let cookies = [];
  try {
    cookies = await wc.session.cookies.get({ url: opts.claudeOrigin, name: ACTIVE_ORG_COOKIE });
  } catch {
    cookies = [];
  }
  const v = cookies[0]?.value;
  return { ...raw, active_org: typeof v === 'string' && UUID_RE.test(v) ? v : null };
}

/** Limits of one org's usage object: it is forwarded to the hub, so its size and shape are bounded. */
const USAGE_MAX_DEPTH = 6;
const USAGE_MAX_KEYS = 64;
const USAGE_MAX_STRING = 256;
const USAGE_MAX_BYTES = 32 * 1024;

/**
 * A clean copy of a usage object, or null when it is not plain JSON data within the limits: only
 * objects, arrays, finite numbers, booleans, null and short strings, at most six levels deep,
 * 64 entries per object or array, 32 KiB in all. No prototype tricks (`__proto__` is refused).
 */
export function cleanUsage(u) {
  const walk = (v, depth) => {
    if (v === null || typeof v === 'boolean') return { v };
    if (typeof v === 'number') return Number.isFinite(v) ? { v } : null;
    if (typeof v === 'string') return v.length <= USAGE_MAX_STRING ? { v } : null;
    if (depth >= USAGE_MAX_DEPTH || typeof v !== 'object') return null;
    if (Array.isArray(v)) {
      if (v.length > USAGE_MAX_KEYS) return null;
      const out = [];
      for (const x of v) {
        const w = walk(x, depth + 1);
        if (!w) return null;
        out.push(w.v);
      }
      return { v: out };
    }
    const proto = Object.getPrototypeOf(v);
    if (proto !== Object.prototype && proto !== null) return null;
    const keys = Object.keys(v);
    if (keys.length > USAGE_MAX_KEYS) return null;
    const out = {};
    for (const k of keys) {
      if (k === '__proto__' || k.length > 64) return null;
      const w = walk(v[k], depth + 1);
      if (!w) return null;
      out[k] = w.v;
    }
    return { v: out };
  };
  if (!isObj(u)) return null;
  const w = walk(u, 0);
  if (!w) return null;
  return Buffer.byteLength(JSON.stringify(w.v)) <= USAGE_MAX_BYTES ? w.v : null;
}

const isStatusObj = (v) => v && typeof v === 'object' && !Array.isArray(v) && Number.isInteger(v.__status);
const isObj = (v) => v && typeof v === 'object' && !Array.isArray(v);

/**
 * Check a reader result in main before use: shapes, total size (≤ 512 KiB), uuids.
 * Returns {kind: 'ok', orgs, account, activeOrg, fetchMs}, or {kind: 'stop', status, message}
 * for a 401 or 429 on any call, or a 403 that leaves no organization to read (a 403 on only some
 * orgs' usage drops those orgs), or {kind: 'retry', message} for anything else wrong.
 * The `orgs[].org` and `account` carry only their listed keys; `usage` is kept whole when it passes
 * cleanUsage (plain JSON data within size limits), else the read retries.
 */
export function checkResult(raw) {
  if (!isObj(raw)) return { kind: 'retry', message: 'no data' };
  let size;
  try {
    size = Buffer.byteLength(JSON.stringify(raw));
  } catch {
    return { kind: 'retry', message: 'bad shape' };
  }
  if (size > READER_MAX_BYTES) return { kind: 'retry', message: 'result too large' };

  // Status handling. 401 anywhere: signed out. 429 anywhere: rate limited. A 403 on the
  // organizations list or the account is "not available" for the whole account. A 403 on one
  // org's /usage only drops that org (a Team member belongs to several orgs, and not every one
  // serves usage to a member): the others are read, and only when none is left does the read stop.
  const top = [raw.orgs, raw.account].filter(isStatusObj).map((v) => v.__status);
  const perOrg = Array.isArray(raw.orgs) ? raw.orgs.map((o) => (isStatusObj(o?.usage) ? o.usage.__status : null)) : [];
  const all = [...top, ...perOrg.filter((s) => s !== null)];
  for (const s of [401, 429]) if (all.includes(s)) return { kind: 'stop', status: s, message: stopMessage(s) };
  if (top.includes(403)) return { kind: 'stop', status: 403, message: stopMessage(403) };
  const other = all.filter((s) => s !== 403);
  if (other.length) return { kind: 'retry', message: other[0] === 0 ? 'network error' : `HTTP ${other[0]}` };
  if (Array.isArray(raw.orgs) && raw.orgs.length > 0 && perOrg.every((s) => s === 403)) {
    return { kind: 'stop', status: 403, message: stopMessage(403) };
  }
  if (Array.isArray(raw.orgs)) raw = { ...raw, orgs: raw.orgs.filter((_, i) => perOrg[i] !== 403) };

  if (!Array.isArray(raw.orgs) || raw.orgs.length === 0) return { kind: 'retry', message: 'no organizations' };
  const orgs = [];
  for (const entry of raw.orgs) {
    if (!isObj(entry) || !isObj(entry.org) || !isObj(entry.usage)) return { kind: 'retry', message: 'bad shape' };
    if (typeof entry.org.uuid !== 'string' || !UUID_RE.test(entry.org.uuid)) return { kind: 'retry', message: 'bad org uuid' };
    const usage = cleanUsage(entry.usage);
    if (!usage) return { kind: 'retry', message: 'bad usage' };
    orgs.push({ org: pickKeys(entry.org, ORG_KEYS), usage });
  }
  if (!isObj(raw.account) || typeof raw.account.uuid !== 'string' || !UUID_RE.test(raw.account.uuid)) {
    return { kind: 'retry', message: 'bad account' };
  }
  const active = typeof raw.active_org === 'string' && UUID_RE.test(raw.active_org) ? raw.active_org : null;
  const fetchMs = Number.isInteger(raw.fetch_ms) && raw.fetch_ms >= 0 ? raw.fetch_ms : null;
  return { kind: 'ok', orgs, account: pickKeys(raw.account, ACCOUNT_KEYS), activeOrg: active, fetchMs };
}

/** Text of the error record and the strip for a stop status. */
export function stopMessage(status) {
  if (status === 429) return 'rate limited';
  if (status === 401) return 'signed out';
  if (status === 403) return 'usage not available for this account';
  return `HTTP ${status}`;
}

// ---- Grok (grok.com): the rate limits the web app itself asks for

/**
 * The Grok script: the one request grok.com's own page makes to learn its limits
 * (POST /rest/rate-limits), from inside the tab's session. Undocumented and unofficial: it may
 * change without notice. It returns only the numeric fields named in GROK_LIMIT_KEYS, per model
 * tried, or {__status} on an HTTP or network error. Never a cookie, a token or any other field.
 */
export const GROK_LIMIT_KEYS = Object.freeze(['windowSizeSeconds', 'remainingQueries', 'totalQueries', 'waitTimeSeconds', 'remainingTokens', 'totalTokens']);
export const GROK_MODELS = Object.freeze(['grok-4', 'grok-3']);

export const GROK_SCRIPT = `(async () => {
  const KEYS = ${JSON.stringify(GROK_LIMIT_KEYS)};
  const out = [];
  let status = 0;
  for (const modelName of ${JSON.stringify(GROK_MODELS)}) {
    try {
      const r = await fetch('/rest/rate-limits', {
        method: 'POST', credentials: 'include',
        headers: { accept: 'application/json', 'content-type': 'application/json' },
        body: JSON.stringify({ requestKind: 'DEFAULT', modelName }),
      });
      status = r.status;
      if (!r.ok) continue;
      const b = await r.json();
      const pick = {};
      for (const k of KEYS) if (b && typeof b[k] === 'number' && Number.isFinite(b[k])) pick[k] = b[k];
      if (Object.keys(pick).length) out.push({ model: modelName, ...pick });
    } catch (e) {
      status = 0;
    }
  }
  return out.length ? { limits: out } : { __status: status };
})()`;

/** Run the Grok script in the tab's isolated world (never the page's own world: it could forge the numbers). */
export async function readGrokTab(wc, opts = {}) {
  return withTimeout(wc.executeJavaScriptInIsolatedWorld(READER_WORLD_ID, [{ code: GROK_SCRIPT }]), opts.timeoutMs ?? 60_000, 'grok reader');
}

const spanOf = (s) => {
  if (!Number.isFinite(s) || s <= 0) return null;
  if (s % 86400 === 0) return `${s / 86400}d`;
  if (s % 3600 === 0) return `${s / 3600}h`;
  if (s % 60 === 0) return `${s / 60}m`;
  return `${Math.round(s)}s`;
};

/**
 * What the Grok script returned, as a bounded reading for `wy providers web-reading`:
 *   {kind: 'ok', reading: {at, windows[{key, label, span, used_pct, resets_at, remaining, total}], note}}
 *   {kind: 'wait', status, message}   // signed out (401/403): not an error, read again later until the person signs in
 *   {kind: 'retry', message}          // anything else: back off
 * Windows are labelled "grok.com limits": these are the web app's limits, which need not be Grok
 * Build's quota. A model whose total is not a positive number has no percentage.
 */
export function checkGrokResult(raw, now = Date.now()) {
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return { kind: 'retry', message: 'the Grok reader returned nothing usable' };
  if (!Array.isArray(raw.limits)) {
    const status = Number.isSafeInteger(raw.__status) ? raw.__status : 0;
    if (status === 401 || status === 403) return { kind: 'wait', status, message: `waiting for sign-in: sign in to grok.com in this tab (HTTP ${status})` };
    return { kind: 'retry', message: `grok.com limits not available (HTTP ${status})` };
  }
  const windows = [];
  for (const l of raw.limits.slice(0, 4)) {
    if (!l || typeof l !== 'object' || typeof l.model !== 'string' || !/^[A-Za-z0-9._-]{1,40}$/.test(l.model)) continue;
    const total = Number.isFinite(l.totalQueries) && l.totalQueries > 0 ? l.totalQueries : null;
    const remaining = Number.isFinite(l.remainingQueries) && l.remainingQueries >= 0 ? l.remainingQueries : null;
    if (total === null || remaining === null) continue;
    const used = Math.min(100, Math.max(0, ((total - remaining) / total) * 100));
    const wait = Number.isFinite(l.waitTimeSeconds) && l.waitTimeSeconds > 0 && l.waitTimeSeconds < 366 * 86400 ? l.waitTimeSeconds : null;
    windows.push({
      key: `grok.web.${l.model}`,
      label: `grok.com limits (${l.model})`,
      span: spanOf(l.windowSizeSeconds) ?? '',
      used_pct: Math.round(used * 10) / 10,
      resets_at: wait ? new Date(now + wait * 1000).toISOString() : '',
      remaining,
      total,
    });
  }
  if (!windows.length) return { kind: 'retry', message: 'grok.com limits had no query counts' };
  return { kind: 'ok', reading: { at: new Date(now).toISOString(), windows, note: 'grok.com limits (the web app’s own rate limits, not Grok Build’s quota)' } };
}
