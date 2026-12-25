// A view that did not load, or whose renderer died, comes back by itself (C2): the window, the
// account tabs and the hub view. A main-frame load that failed (no network yet at login, the far
// end restarting) leaves Chromium's blank error page and nothing loads it again, so the failed
// address is loaded again after 5, 10, 20, 40 and then every 60 s until a page arrives. A page
// whose renderer process crashed or was killed (out of memory after days) is reloaded, at most
// CRASH_RELOADS times in CRASH_WINDOW_MS so that a page that always crashes is left alone.

export const LOAD_RETRY_MS = Object.freeze([5_000, 10_000, 20_000, 40_000, 60_000]);
export const CRASH_RELOADS = 3;
export const CRASH_WINDOW_MS = 300_000;
export const CRASH_DELAY_MS = 1_000;
/** Chromium's ERR_ABORTED: a navigation that was replaced, stopped or refused by a guard. */
const ABORTED = -3;

/**
 * @param {object} wc a webContents
 * @param {{log?: object, now?: () => number, timers?: {setTimeout: Function, clearTimeout: Function}}} [deps]
 */
export function watch(wc, deps = {}) {
  const log = deps.log ?? console;
  const timers = deps.timers ?? { setTimeout, clearTimeout };
  let failures = 0;
  let retry = null;
  const now = deps.now ?? Date.now;
  let crashes = [];

  const cancel = () => {
    if (retry !== null) timers.clearTimeout(retry);
    retry = null;
  };

  wc.on('did-fail-load', (_e, code, description, url, isMainFrame) => {
    if (!isMainFrame || code === ABORTED || !url) return;
    cancel();
    const ms = LOAD_RETRY_MS[Math.min(failures, LOAD_RETRY_MS.length - 1)];
    failures += 1;
    log.debug?.(`recover: load failed (${description || code}); again in ${ms / 1000} s`);
    retry = timers.setTimeout(() => {
      retry = null;
      if (wc.isDestroyed()) return;
      Promise.resolve(wc.loadURL(url)).catch(() => {}); // another did-fail-load schedules the next try
    }, ms);
    retry?.unref?.();
  });
  // Any other navigation of the page replaces the pending retry.
  wc.on('did-start-navigation', (event, _url, isInPlace, isMainFrame) => {
    if ((event?.isMainFrame ?? isMainFrame) && !(event?.isSameDocument ?? isInPlace)) cancel();
  });
  // A page that arrived (an error page has no HTTP response).
  wc.on('did-navigate', (_e, _url, httpResponseCode) => {
    if (!(httpResponseCode < 0)) failures = 0;
  });
  wc.on('render-process-gone', (_e, details) => {
    if (details?.reason === 'clean-exit') return;
    cancel();
    const t = now();
    crashes = crashes.filter((c) => t - c < CRASH_WINDOW_MS);
    if (crashes.length >= CRASH_RELOADS) {
      log.warn?.(`recover: a page crashed again (${details?.reason}); left as it is`);
      return;
    }
    crashes.push(t);
    log.warn?.(`recover: a page crashed (${details?.reason}); reloading it`);
    retry = timers.setTimeout(() => {
      retry = null;
      if (!wc.isDestroyed()) wc.reload();
    }, CRASH_DELAY_MS);
    retry?.unref?.();
  });
  wc.on('destroyed', cancel);
}
