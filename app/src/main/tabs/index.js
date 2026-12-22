// Account tabs: one WebContentsView per tab in partition persist:tab-<id>, the
// platform-true Chrome UA, staggered loads, the Cloudflare retry for hidden tabs, lastUrl, cookie
// flushes, Remove, and the tab:* handlers.
//
// Contract: docs/spec/desktop.md C1, C2, C5.
// The tab list lives in app-state.json (`store`), written only here and by usage/ (reading
// flags, `stopped`, `seat`). A change is announced with the bus `tabs` event.

import * as nodeFs from 'node:fs/promises';
import * as nodePath from 'node:path';
import { randomBytes } from 'node:crypto';

import { AGY_OPEN_URL, CLAUDE_ORIGIN, CLAUDE_SESSION_LINK_PATTERN, GROK_ORIGIN, READING_NEVER_ASKED, READING_ON, TAB_KINDS, VIEW_PROVIDER, VIEW_TAB, WARNING_VERSION } from '../../shared/constants.js';
import { isGrokReadable, isGrokUrl } from '../../shared/urls.js';
import { isClaudeUrl, isReadableUrl } from '../../shared/usage.js';
import { createCookieFlusher } from './cookies.js';
import { clientHintsFor, partitionFolder, partitionOf, userAgentFor } from './partition.js';

/** How long a new provider tab waits for `wy providers` before it falls back to a `<kind>-N` name. */
const PROVIDER_LOOKUP_MS = 3000;

/** Start-up loads are staggered by this much per tab, so N tabs don't all hit Cloudflare at once. */
export const LOAD_STAGGER_MS = 1_500;
/** A hidden tab still on Cloudflare's "Just a moment" after this long is reloaded, at most twice. */
export const CF_RETRY_AFTER_MS = 25_000;
export const CF_MAX_RETRIES = 2;
/** lastUrl writes are batched for this long (claude.ai navigates in-page a lot). */
export const LAST_URL_DEBOUNCE_MS = 2_000;

const SESSION_LINK_RE = new RegExp(CLAUDE_SESSION_LINK_PATTERN);

/** A tab's kind: 'claude' (the default, and every tab made before kinds existed), 'grok' or 'agy'. */
export const kindOf = (t) => (TAB_KINDS.includes(t?.kind) ? t.kind : 'claude');
/** Kinds that own a web view: Antigravity has no web page that shows quota, so its tab is a native panel. */
export const hasView = (t) => kindOf(t) !== 'agy';

/**
 * @param {{electron: object, security: object, window: object, store: object, bus: object, ipc: object,
 *          log: object, seats?: () => object[], claudeOrigin?: string, timers?: {setTimeout: Function, clearTimeout: Function},
 *          providerAccounts?: () => {provider: string, key: string, label: string}[],
 *          fs?: object, path?: object, userData?: string, platform?: string, chromeVersion?: string,
 *          random?: (n: number) => Buffer}} deps
 * @returns {{
 *   start(): Promise<void>,                    // create views for the stored tabs, staggered
 *   list(): object[],                          // TabInfo[] (bus.js)
 *   view(id: string): object|undefined,        // the tab's WebContentsView
 *   openLink(url: string, seat?: {id?: string, account: string, org: string}|null, opts?: {quiet?: boolean}): Promise<boolean>,
 *                                              // C7 handoff: a tab of that account (or one made for it, or a new one for it);
 *                                              // with no seat: the first signed-in tab; false = none
 *   flushCookies(): Promise<void>,             // every tab's cookies.flushStore()
 *   stop(): Promise<void>,
 * }}
 */
/** Google's sign-in pages refuse an Electron user agent, so the header carries the plain Chrome one there. */
function isGoogleSignIn(url) {
  try {
    return new URL(url).hostname === 'accounts.google.com';
  } catch {
    return false;
  }
}

export function create(deps) {
  const { electron, security, window, store, bus, ipc, log } = deps;
  const claudeOrigin = deps.claudeOrigin ?? CLAUDE_ORIGIN;
  const timers = deps.timers ?? { setTimeout, clearTimeout };
  const fs = deps.fs ?? nodeFs;
  const path = deps.path ?? nodePath;
  const platform = deps.platform ?? process.platform;
  const chrome = deps.chromeVersion ?? process.versions.chrome ?? '130.0.0.0';
  const ua = userAgentFor({ platform, chrome });
  // Provider tabs keep the Electron token (Turnstile on grok.com rejects a plain Chrome string); only Google's own
  // sign-in pages get the plain Chrome header, because Google refuses Electron there.
  const providerUa = userAgentFor({ platform, chrome, electron: deps.electronVersion ?? process.versions.electron });
  const hints = clientHintsFor({ platform, chrome });
  const homeUrl = `${claudeOrigin}/new`;

  /** @type {Map<string, {view: object, ses: object, loaded: boolean, cfRetries: number, cfTimer: any, loadTimer: any, urlTimer: any, pendingUrl: string|null}>} */
  const views = new Map();
  const cookies = createCookieFlusher({ sessions: () => [...views.values()].map((v) => v.ses), log });
  let handlersRegistered = false;
  let started = false;

  const records = () => store.get().tabs ?? [];
  const rec = (id) => records().find((t) => t.id === id) ?? null;

  const liveUrl = (id) => {
    try {
      return views.get(id)?.view.webContents.getURL() ?? '';
    } catch {
      return '';
    }
  };

  function info(t) {
    const v = views.get(t.id);
    const kind = kindOf(t);
    return {
      id: t.id,
      kind,
      account_key: t.account_key ?? null,
      name: t.name,
      reading: t.reading,
      warning_accepted: t.warning_accepted ?? 0,
      send_to_hub: t.send_to_hub !== false,
      stopped: t.stopped ?? null,
      seat: t.seat ?? null,
      expect: t.expect ?? null,
      last_url: t.last_url ?? null,
      signed_in: kind === 'grok' ? isGrokReadable(liveUrl(t.id)) : kind === 'agy' ? false : isReadableUrl(liveUrl(t.id), claudeOrigin),
      loaded: !!v?.loaded,
    };
  }
  const list = () => records().map(info);
  const emit = () => bus.emit('tabs', { tabs: list() });

  // ---- one view

  function createView(t, loadDelayMs) {
    const id = t.id;
    const ses = electron.session.fromPartition(partitionOf(id));
    const kind = kindOf(t);
    const secKind = kind === 'claude' ? 'tab' : VIEW_PROVIDER;
    const tabUa = kind === 'claude' ? ua : providerUa;
    ses.setUserAgent(tabUa);
    // Provider tabs: send the client hints Electron leaves out, so they match navigator.userAgentData.
    if (kind !== 'claude') {
      ses.webRequest?.onBeforeSendHeaders({ urls: ['https://*/*'] }, (details, cb) => {
        const out = { ...details.requestHeaders, ...hints };
        if (isGoogleSignIn(details.url)) out['User-Agent'] = ua;
        cb({ requestHeaders: out });
      });
    }
    security.guardSession(ses, secKind);
    const view = new electron.WebContentsView({
      // The partition names the same session as `ses` (session.fromPartition is idempotent).
      webPreferences: security.webPreferences(secKind, { partition: partitionOf(id), backgroundThrottling: false }),
    });
    view.setBackgroundColor?.('#0F1115');
    const wc = view.webContents;
    wc.setUserAgent?.(tabUa);
    security.guardView(wc, secKind, {});
    const v = { view, ses, loaded: false, cfRetries: 0, cfTimer: null, loadTimer: null, urlTimer: null, pendingUrl: null };
    views.set(id, v);

    wc.on('did-finish-load', () => {
      v.loaded = true;
      scheduleCloudflareCheck(id, v);
      emit();
    });
    const onNav = (_e, url) => {
      const u = typeof url === 'string' ? url : wc.getURL();
      rememberUrl(id, v, u, kind);
      emit();
    };
    wc.on('did-navigate', onNav);
    wc.on('did-navigate-in-page', onNav);

    view.setVisible?.(false);
    window.addView(id, view, VIEW_TAB);

    const start = kind === 'grok'
      ? (t.last_url && isGrokUrl(t.last_url) ? t.last_url : `${GROK_ORIGIN}/`)
      : (t.last_url && isClaudeUrl(t.last_url, claudeOrigin) ? t.last_url : `${claudeOrigin}/`);
    v.loadTimer = timers.setTimeout(() => {
      v.loadTimer = null;
      if (wc.isDestroyed()) return;
      Promise.resolve(wc.loadURL(start)).catch((err) => log.warn?.(`tabs: ${id}: load failed:`, err?.message ?? err));
    }, loadDelayMs);
    return v;
  }

  /** Cloudflare's interstitial can stall: reload a hidden tab still on it, never the visible one. */
  function scheduleCloudflareCheck(id, v) {
    if (v.cfTimer != null) timers.clearTimeout(v.cfTimer);
    v.cfTimer = timers.setTimeout(() => {
      v.cfTimer = null;
      const wc = v.view.webContents;
      if (wc.isDestroyed()) return;
      const title = wc.getTitle?.() ?? '';
      if (!/just a moment/i.test(title)) {
        v.cfRetries = 0;
        return;
      }
      if (window.selected() === id) return;
      if (v.cfRetries < CF_MAX_RETRIES) {
        v.cfRetries += 1;
        wc.reload();
      }
    }, CF_RETRY_AFTER_MS);
  }

  /** lastUrl: remembered per tab, written after a short debounce. */
  function rememberUrl(id, v, url, kind = 'claude') {
    // A Grok tab remembers only grok.com pages (never the x.ai sign-in hop); a Claude tab only claude.ai.
    if (kind === 'grok' ? !isGrokReadable(url) : !isClaudeUrl(url, claudeOrigin)) return;
    if (new URL(url).pathname.replace(/\/+$/, '') === '/logout') return;
    v.pendingUrl = url;
    if (v.urlTimer != null) timers.clearTimeout(v.urlTimer);
    v.urlTimer = timers.setTimeout(() => {
      v.urlTimer = null;
      void writeUrl(id, v);
    }, LAST_URL_DEBOUNCE_MS);
  }

  async function writeUrl(id, v) {
    const url = v.pendingUrl;
    v.pendingUrl = null;
    if (!url || !rec(id) || rec(id).last_url === url) return;
    await store.update((d) => {
      const t = d.tabs?.find((x) => x.id === id);
      if (t) t.last_url = url;
    });
  }

  function disposeView(id) {
    const v = views.get(id);
    if (!v) return null;
    for (const k of ['cfTimer', 'loadTimer', 'urlTimer']) if (v[k] != null) timers.clearTimeout(v[k]);
    v.cfTimer = v.loadTimer = v.urlTimer = null;
    views.delete(id);
    return v;
  }

  // ---- handlers

  const newId = () => `t_${(deps.random ?? randomBytes)(8).toString('hex')}`;

  const hubSeats = () => {
    try {
      return deps.seats?.() ?? [];
    } catch {
      return [];
    }
  };

  /** The tab that stands for a hub account (matched by account uuid, never by email): the one signed in as it, else one made for it. */
  function tabForAccount(account) {
    if (typeof account !== 'string' || !account) return null;
    const live = records().filter((t) => views.has(t.id) && kindOf(t) === 'claude');
    return live.find((t) => t.seat?.account === account) ?? live.find((t) => t.expect?.account === account) ?? null;
  }

  /** A new tab, named by the account's label, that expects the account's seat. */
  async function makeTab({ name, expect = null, url = homeUrl, kind = 'claude', accountKey = null }) {
    const t = {
      id: newId(),
      ...(kind !== 'claude' ? { kind } : {}),
      ...(accountKey ? { account_key: accountKey } : {}),
      name: name.slice(0, 24),
      last_url: kind === 'agy' ? null : kind === 'grok' ? GROK_ORIGIN + '/' : url,
      reading: READING_NEVER_ASKED,
      warning_accepted: 0,
      send_to_hub: true,
      stopped: null,
      seat: null,
      ...(kind === 'agy' ? { reading: READING_ON, warning_accepted: WARNING_VERSION } : {}),
      ...(expect ? { expect } : {}),
    };
    await store.update((d) => {
      (d.tabs ??= []).push(t);
    });
    if (hasView(t)) createView(t, 0);
    emit();
    return t;
  }

  const expectOf = (s) => ({ seat: s.id ?? null, account: s.account, org: s.org, label: String(s.label ?? s.email ?? s.org_name ?? 'account').slice(0, 24) });

  /** The provider account a new Grok / Antigravity tab stands for: the first of that provider with no tab yet, else a fresh `<kind>-N` label. */
  async function providerTarget(kind) {
    let accounts = [];
    let timer;
    try {
      // `wy providers` probes the CLIs and can take many seconds; a slow answer falls back to `<kind>-N`.
      const slow = new Promise((resolve) => { timer = timers.setTimeout(() => resolve([]), PROVIDER_LOOKUP_MS); });
      accounts = ((await Promise.race([deps.providerAccounts?.(), slow])) ?? []).filter((a) => a && a.provider === kind && typeof a.key === 'string');
    } catch {
      accounts = [];
    } finally {
      timers.clearTimeout(timer);
    }
    const taken = new Set(records().filter((t) => kindOf(t) === kind).map((t) => t.account_key));
    const free = accounts.find((a) => !taken.has(a.key));
    if (free) return { accountKey: free.key, name: String(free.label || free.key) };
    if (kind === 'grok') {
      // One tab per Grok account: with every known account (or the default one) already open, "+ Grok" selects it.
      const have = records().find((t) => kindOf(t) === 'grok');
      if (have) return { existing: have.id };
    }
    if (kind === 'agy') {
      // One panel per agy account: a second panel would show the same numbers.
      const have = records().find((t) => kindOf(t) === 'agy');
      if (have && accounts.length <= taken.size) return { existing: have.id };
    }
    let n = 1;
    const names = new Set(records().map((t) => t.name));
    while (names.has(`${kind}-${n}`)) n += 1;
    return { accountKey: accounts.length ? null : 'default', name: `${kind}-${n}` };
  }

  async function addTab({ name, seat, kind = 'claude' }) {
    if (kind !== 'claude') {
      if (!TAB_KINDS.includes(kind)) throw new Error('no such tab kind');
      const target = await providerTarget(kind);
      if (target.existing) return { id: target.existing };
      const trimmed = String(name ?? '').trim();
      return { id: (await makeTab({ name: trimmed || target.name, kind, accountKey: target.accountKey })).id };
    }
    if (seat) {
      const s = hubSeats().find((x) => x.id === seat);
      if (!s) throw new Error('no such hub account');
      const have = tabForAccount(s.account);
      if (have) return { id: have.id };
      const e = expectOf(s);
      return { id: (await makeTab({ name: e.label, expect: e })).id };
    }
    const trimmed = String(name ?? '').trim();
    if (!trimmed) throw new Error('a tab needs a name');
    return { id: (await makeTab({ name: trimmed })).id };
  }

  /**
   * "Use this tab for <the account it is signed in as>": the tab becomes that account's. A hub account:
   * named by its label, `expect` = its seat. An account the hub does not know: `expect` cleared (the
   * tab follows what is signed in), named by the usage reader's display name, else "account".
   * Returns what the shell needs for its toast: `offer` is the account the tab was made for, when it
   * now has no tab (the existing add-for-account flow).
   */
  async function adoptTab({ id }) {
    const t = rec(id);
    if (!t) throw new Error('no such tab');
    const account = t.seat?.account;
    if (!account) throw new Error('this tab is not signed in as an account yet');
    const before = t.expect ?? null;
    const seats = hubSeats();
    const s = seats.find((x) => x.account === account && x.org === t.seat.org) ?? seats.find((x) => x.account === account) ?? null;
    const expect = s ? expectOf(s) : null;
    const name = (expect ? expect.label : String(t.account_name ?? '').trim().slice(0, 24)) || 'account';
    await store.update((d) => {
      const x = d.tabs.find((y) => y.id === id);
      if (!x) return;
      x.name = name;
      if (expect) x.expect = expect;
      else delete x.expect;
    });
    emit();
    let offer = null;
    if (before?.account && before.account !== account && !tabForAccount(before.account)) {
      const o = seats.find((x) => x.account === before.account && typeof x.id === 'string');
      if (o) offer = { seat: o.id, label: before.label };
    }
    return { name, label: expect ? expect.label : null, offer };
  }

  /** Sign out in this tab: claude.ai's own logout page, loaded in the tab. */
  async function logoutTab({ id }) {
    const kind = kindOf(rec(id));
    // Grok has no logout page of its own to load: clearing the tab's session is the sign-out.
    if (kind === 'grok') {
      const v = withView(id);
      await v.ses.clearStorageData({ storages: ['cookies', 'localstorage'] });
      await v.view.webContents.loadURL(`${GROK_ORIGIN}/`);
      return;
    }
    await withView(id).view.webContents.loadURL(`${claudeOrigin}/logout`);
  }

  async function updateTab({ id, name }) {
    if (!rec(id)) throw new Error('no such tab');
    if (name === undefined) return;
    const trimmed = String(name).trim();
    if (!trimmed) throw new Error('a tab needs a name');
    await store.update((d) => {
      const t = d.tabs.find((x) => x.id === id);
      if (t) t.name = trimmed.slice(0, 24);
    });
    emit();
  }

  /** Remove: the tab, its view, its partition's storage, then the partition's folder. */
  async function removeTab({ id }) {
    if (!rec(id)) throw new Error('no such tab');
    const v = disposeView(id);
    await store.update((d) => {
      d.tabs = (d.tabs ?? []).filter((t) => t.id !== id);
    });
    if (window.selected() === id) window.select('hub');
    if (v) {
      window.removeView(id);
      const storagePath = v.ses.getStoragePath?.() ?? null;
      try {
        v.view.webContents.close?.();
      } catch (err) {
        log.warn?.(`tabs: ${id}: closing the view failed:`, err?.message ?? err);
      }
      try {
        await v.ses.clearStorageData();
        await v.ses.clearCache?.();
      } catch (err) {
        log.warn?.(`tabs: ${id}: clearing storage failed:`, err?.message ?? err);
      }
      await removePartitionFolder(id, storagePath);
    } else {
      // No view (a tab not made yet in this run): its folder may still
      // exist from an earlier run. Remove it all the same;
      // the folder is derived from the id only, so the same path guard holds.
      await removePartitionFolder(id, null);
    }
    emit();
  }

  async function removePartitionFolder(id, storagePath) {
    const userData = deps.userData ?? electron.app.getPath('userData');
    const root = path.resolve(userData, 'Partitions');
    let dir;
    try {
      dir = path.join(root, partitionFolder(id));
    } catch (err) {
      log.warn?.(`tabs: ${id}: no partition folder for that id; leaving it`);
      return;
    }
    // Only ever a tab's own folder directly under <userData>/Partitions.
    if (path.dirname(path.resolve(dir)) !== root) {
      log.warn?.(`tabs: ${id}: ${dir} is not under ${root}; leaving it`);
      return;
    }
    if (storagePath && path.resolve(storagePath) !== path.resolve(dir)) {
      log.warn?.(`tabs: ${id}: storage path ${storagePath} is not the expected folder; leaving it`);
      return;
    }
    try {
      await fs.rm(dir, { recursive: true, force: true });
    } catch (err) {
      log.warn?.(`tabs: ${id}: removing ${dir} failed:`, err?.message ?? err);
    }
  }

  async function reorderTabs({ ids }) {
    await store.update((d) => {
      const byId = new Map((d.tabs ?? []).map((t) => [t.id, t]));
      const out = [];
      for (const id of ids) if (byId.has(id)) out.push(byId.get(id));
      for (const t of d.tabs ?? []) if (!ids.includes(t.id)) out.push(t);
      d.tabs = out;
    });
    emit();
  }

  const withView = (id) => {
    const v = views.get(id);
    if (!v) throw new Error('no such tab');
    return v;
  };

  function register() {
    if (handlersRegistered) return;
    handlersRegistered = true;
    ipc.register('tab:add', addTab);
    ipc.register('tab:update', updateTab);
    ipc.register('tab:adopt', adoptTab);
    ipc.register('tab:logout', logoutTab);
    ipc.register('tab:remove', removeTab);
    ipc.register('tab:reorder', reorderTabs);
    ipc.register('tab:reload', async ({ id }) => {
      withView(id).view.webContents.reload();
    });
    ipc.register('tab:home', async ({ id }) => {
      await withView(id).view.webContents.loadURL(kindOf(rec(id)) === 'grok' ? `${GROK_ORIGIN}/` : homeUrl);
    });
    ipc.register('tab:external', async ({ id }) => {
      if (kindOf(rec(id)) === 'agy') return security.openExternalSafe(AGY_OPEN_URL); // no page: the product's own site
      const url = withView(id).view.webContents.getURL();
      if (url) await security.openExternalSafe(url);
    });
  }

  // ---- interface

  return {
    async start() {
      if (started) return;
      started = true;
      register();
      records().filter(hasView).forEach((t, i) => createView(t, i * LOAD_STAGGER_MS));
      cookies.start();
      emit();
    },
    list,
    view: (id) => views.get(id)?.view,
    async openLink(url, seat = null, { quiet = false } = {}) {
      if (typeof url !== 'string' || !SESSION_LINK_RE.test(url)) return false;
      const claudeOnly = (t) => kindOf(t) === 'claude';
      let id;
      if (seat && typeof seat.account === 'string' && seat.account) {
        // Never another account's tab: claude.ai says the session does not exist there.
        id = tabForAccount(seat.account)?.id;
        if (!id) {
          const known = hubSeats().find((x) => x.account === seat.account) ?? {};
          id = (await makeTab({ name: expectOf({ ...seat, ...known }).label, expect: expectOf({ ...seat, ...known }), url })).id;
        } else {
          void views.get(id).view.webContents.loadURL(url);
        }
      } else {
        id = records().find((t) => claudeOnly(t) && views.has(t.id) && isReadableUrl(liveUrl(t.id), claudeOrigin))?.id;
        if (!id) return false;
        void views.get(id).view.webContents.loadURL(url);
      }
      window.select(id);
      // A link a page handed over (quiet) selects the tab but never raises or focuses the window.
      if (!quiet) window.showWindow();
      return true;
    },
    flushCookies: () => cookies.flush(),
    async stop() {
      cookies.stop();
      await cookies.flush();
      for (const [id, v] of views) if (v.pendingUrl) await writeUrl(id, v);
      for (const v of views.values()) {
        for (const k of ['cfTimer', 'loadTimer', 'urlTimer']) if (v[k] != null) timers.clearTimeout(v[k]);
        v.cfTimer = v.loadTimer = v.urlTimer = null;
      }
    },
  };
}
