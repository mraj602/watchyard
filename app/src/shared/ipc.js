// The one IPC table (docs/spec/desktop.md C3): every channel between the shell and main, its
// argument schema, its direction, the `window.wy` function name the preload exposes for it
// and the module that registers its handler. Pure data and pure validation: main/ipc.js
// checks every call against it, src/preload/shell.cjs mirrors its names (a test checks
// they agree), and the renderer may import it from app://shell/shared/ipc.js.
//
// Adding or changing a channel is a contract change: desktop.md C3
// first, then this table, then the preload.

import { CATEGORY_IDS } from './notify-categories.js';
import { TAB_ID_PATTERN, TAB_KINDS, TAB_NAME_MAX, THEMES } from './constants.js';

export const INVOKE = 'invoke';
export const PUSH = 'push';

// ---- schema helpers (a tiny, closed schema language; see validate below)

const TAB_ID = Object.freeze({ type: 'string', max: 18, pattern: new RegExp(TAB_ID_PATTERN) });
const TAB_NAME = Object.freeze({ type: 'string', min: 1, max: TAB_NAME_MAX });
const BOOL = Object.freeze({ type: 'bool' });
const obj = (props, required = []) => Object.freeze({ type: 'object', props: Object.freeze(props), required: Object.freeze(required) });
const withId = (props = {}, required = []) => obj({ id: TAB_ID, ...props }, ['id', ...required]);

/** Seat ids are made by the hub: 'seat_' + ULID (schema.sql). */
export const SEAT_ID_PATTERN = '^seat_[0-9A-HJKMNP-TV-Z]{26}$';
/** Seat label and colour (api.yaml SeatPatch; null clears). */
export const SEAT_LABEL_PATTERN = '^[a-z0-9][a-z0-9-]{0,23}$';
export const SEAT_COLOUR_PATTERN = '^#[0-9a-f]{6}$';
/** `wy account share` arguments (C11 argv allow-list). */
export const SHARE_FOLDER_PATTERN = '^~?[A-Za-z0-9._/-]{1,200}$';
export const SHARE_SPEC_PATTERN = '^[a-z,=:+-]{1,200}$';
/** Pairing code typed by the person: 123-456 or 123456. */
export const PAIR_CODE_PATTERN = '^\\d{3}-?\\d{3}$';
/** A SHA-256 certificate fingerprint as the shell sends it: 64 hex digits, colons allowed. */
export const CERT_FINGERPRINT_PATTERN = '^[0-9A-Fa-f:]{64,95}$';
/** Hub route: starts '#/', at most 200 characters, no control characters or spaces. */
export const HUB_ROUTE_PATTERN = '^#/[^\\s\\x00-\\x1f\\x7f]*$';

/** Toast levels (push `toast`). */
export const TOAST_LEVELS = Object.freeze(['info', 'warn', 'error']);

/**
 * The table. Keys are channel names. For an invoke channel, `args` is null when the call
 * takes no argument (the preload passes none and main refuses one), else an object schema.
 * `returns` documents the reply (not checked). For a push channel, `args` is the payload
 * schema (checked by main before sending, in tests), and `fn` is null: the renderer
 * subscribes with `window.wy.on(<channel>, cb)`.
 */
export const CHANNELS = Object.freeze({
  'state:get': { kind: INVOKE, fn: 'state', handler: 'state', args: null, returns: 'ShellState' },
  'view:select': {
    kind: INVOKE, fn: 'selectView', handler: 'window', returns: 'undefined',
    args: obj({ view: { type: 'string', max: 18, enum: ['hub', 'settings'], pattern: new RegExp(TAB_ID_PATTERN) } }, ['view']),
  },
  'hub:route': {
    kind: INVOKE, fn: 'hubRoute', handler: 'hub', returns: 'undefined',
    args: obj({ route: { type: 'string', min: 2, max: 200, pattern: new RegExp(HUB_ROUTE_PATTERN) } }, ['route']),
  },

  'tab:add': { kind: INVOKE, fn: 'addTab', handler: 'tabs', returns: '{id}', args: obj({ name: TAB_NAME, seat: { type: 'string', max: 31, pattern: new RegExp(SEAT_ID_PATTERN) }, kind: { type: 'string', max: 6, enum: TAB_KINDS } }, []) },
  'tab:update': { kind: INVOKE, fn: 'updateTab', handler: 'tabs', returns: 'undefined', args: withId({ name: TAB_NAME }) },
  'tab:remove': { kind: INVOKE, fn: 'removeTab', handler: 'tabs', returns: 'undefined', args: withId() },
  'tab:reorder': {
    kind: INVOKE, fn: 'reorderTabs', handler: 'tabs', returns: 'undefined',
    args: obj({ ids: { type: 'array', items: TAB_ID, max: 100, unique: true } }, ['ids']),
  },
  'tab:reload': { kind: INVOKE, fn: 'reloadTab', handler: 'tabs', returns: 'undefined', args: withId() },
  'tab:home': { kind: INVOKE, fn: 'homeTab', handler: 'tabs', returns: 'undefined', args: withId() },
  'tab:external': { kind: INVOKE, fn: 'openTabExternal', handler: 'tabs', returns: 'undefined', args: withId() },
  'tab:adopt': { kind: INVOKE, fn: 'adoptTab', handler: 'tabs', returns: '{name, label, offer}', args: withId() },
  'tab:logout': { kind: INVOKE, fn: 'logoutTab', handler: 'tabs', returns: 'undefined', args: withId() },

  'usage:accept-warning': {
    kind: INVOKE, fn: 'acceptWarning', handler: 'usage', returns: 'undefined',
    args: withId({ version: { type: 'int', min: 1, max: 1000 } }, ['version']),
  },
  'usage:set-reading': { kind: INVOKE, fn: 'setReading', handler: 'usage', returns: 'undefined', args: withId({ on: BOOL }, ['on']) },
  'usage:set-send': { kind: INVOKE, fn: 'setSend', handler: 'usage', returns: 'undefined', args: withId({ on: BOOL }, ['on']) },
  'usage:resume': { kind: INVOKE, fn: 'resumeReading', handler: 'usage', returns: 'undefined', args: withId() },
  'usage:refresh': { kind: INVOKE, fn: 'refreshUsage', handler: 'usage', returns: 'undefined', args: obj({ id: TAB_ID }) },

  'hub:pair': {
    kind: INVOKE, fn: 'pair', handler: 'hub', returns: '{ok, error?}',
    args: obj({ code: { type: 'string', max: 7, pattern: new RegExp(PAIR_CODE_PATTERN) } }), // {} = local or admin channel
  },
  // {} = through wy (local hub or admin channel); {link} = a pasted owner link (own hub's origin only)
  'hub:owner-sign-in': { kind: INVOKE, fn: 'ownerSignIn', handler: 'hub', returns: '{ok, error?}', args: obj({ link: { type: 'string', min: 8, max: 2048 } }) },
  'hub:owner-sign-out': { kind: INVOKE, fn: 'ownerSignOut', handler: 'hub', args: null, returns: '{ok}' },
  // Connect to a hub without wy: check the address (/health), remember it, pair with the code when given.
  'hub:connect': {
    kind: INVOKE, fn: 'hubConnect', handler: 'hub', returns: '{ok, error?}',
    args: obj({ url: { type: 'string', min: 1, max: 300 }, code: { type: 'string', max: 7, pattern: new RegExp(PAIR_CODE_PATTERN) }, insecureLan: BOOL }, ['url']),
  },
  // Trust the certificate an https hub presents (C6): it must still have this SHA-256 fingerprint; it is pinned with the hub config.
  'hub:trust-cert': {
    kind: INVOKE, fn: 'trustCert', handler: 'hub', returns: '{ok, pinned?, error?, cert?}',
    args: obj({ url: { type: 'string', min: 1, max: 300 }, fingerprint: { type: 'string', max: 200, pattern: new RegExp(CERT_FINGERPRINT_PATTERN) } }, ['url', 'fingerprint']),
  },
  // Revoke this app's device on the hub, forget the token and the board session; forget also drops the remembered address.
  'hub:unpair': { kind: INVOKE, fn: 'hubUnpair', handler: 'hub', returns: '{ok, revoked, warning?}', args: obj({ forget: BOOL }) },
  'hub:retry': { kind: INVOKE, fn: 'hubRetry', handler: 'hub', args: null, returns: '{ok}' },
  'hub:service': {
    kind: INVOKE, fn: 'hubService', handler: 'hub', returns: '{service, health}',
    args: obj({ action: { type: 'string', max: 6, enum: ['status', 'start', 'stop'] } }, ['action']),
  },
  'seat:update': {
    kind: INVOKE, fn: 'updateSeat', handler: 'hub', returns: '{ok, error?}',
    args: obj({
      seat: { type: 'string', max: 31, pattern: new RegExp(SEAT_ID_PATTERN) },
      label: { type: 'string', max: 24, pattern: new RegExp(SEAT_LABEL_PATTERN), nullable: true },
      colour: { type: 'string', max: 7, pattern: new RegExp(SEAT_COLOUR_PATTERN), nullable: true },
    }, ['seat']),
  },
  'accounts:local': { kind: INVOKE, fn: 'localAccounts', handler: 'hub', args: null, returns: 'wy account list --json result' },
  'accounts:share': {
    kind: INVOKE, fn: 'shareAccount', handler: 'hub', returns: '{ok, error?}',
    args: obj({
      folder: { type: 'string', max: 201, pattern: new RegExp(SHARE_FOLDER_PATTERN) },
      share: { type: 'string', max: 200, pattern: new RegExp(SHARE_SPEC_PATTERN) },
    }, ['folder', 'share']),
  },

  'settings:set': {
    kind: INVOKE, fn: 'setSettings', handler: 'settings', returns: 'Settings',
    args: obj({
      keep_running: BOOL, notifications: BOOL, autostart: BOOL, start_hidden: BOOL, theme: { type: 'string', max: 6, enum: THEMES },
      mute_categories: { type: 'array', items: { type: 'string', max: 8, enum: CATEGORY_IDS }, max: CATEGORY_IDS.length, unique: true },
    }),
  },
  // The update notice's link (C8): main opens the release page itself, through openExternalSafe.
  'app:open-release': { kind: INVOKE, fn: 'openRelease', handler: 'hub', args: null, returns: '{ok}' },

  // push (main → shell)
  state: { kind: PUSH, fn: null, handler: 'state', args: { type: 'any' }, returns: null }, // ShellState, debounced 100 ms
  toast: {
    kind: PUSH, fn: null, handler: 'ipc', returns: null,
    args: obj({ level: { type: 'string', max: 5, enum: TOAST_LEVELS }, text: { type: 'string', min: 1, max: 500 } }, ['level', 'text']),
  },
});

/** Invoke channel names, in table order. */
export const INVOKE_CHANNELS = Object.freeze(Object.keys(CHANNELS).filter((c) => CHANNELS[c].kind === INVOKE));
/** Push channel names, in table order. */
export const PUSH_CHANNELS = Object.freeze(Object.keys(CHANNELS).filter((c) => CHANNELS[c].kind === PUSH));
/** window.wy function name → channel. */
export const FUNCTIONS = Object.freeze(Object.fromEntries(INVOKE_CHANNELS.map((c) => [CHANNELS[c].fn, c])));

/** IpcArgError is what validate throws; main/ipc.js turns it into a rejected invoke. */
export class IpcArgError extends Error {
  constructor(channel, path, msg) {
    super(`${channel}: ${path || 'args'}: ${msg}`);
    this.name = 'IpcArgError';
    this.channel = channel;
  }
}

/**
 * Validates the arguments of one call and returns a clean copy (only schema keys, no
 * prototype tricks). Throws IpcArgError for an unknown channel, a missing or unknown key, a
 * wrong type, a string over its cap, a value outside its enum or pattern.
 * @param {string} channel
 * @param {unknown} args
 */
export function validate(channel, args) {
  const ch = Object.hasOwn(CHANNELS, channel) ? CHANNELS[channel] : null;
  if (!ch) throw new IpcArgError(channel, '', 'unknown channel');
  if (ch.args === null) {
    if (args !== undefined) throw new IpcArgError(channel, '', 'takes no arguments');
    return undefined;
  }
  return check(channel, '', ch.args, args);
}

function check(channel, path, s, v) {
  const fail = (msg) => {
    throw new IpcArgError(channel, path, msg);
  };
  if (v === null && s.nullable) return null;
  switch (s.type) {
    case 'any':
      return v;
    case 'bool':
      if (typeof v !== 'boolean') fail('must be a boolean');
      return v;
    case 'int':
      if (!Number.isSafeInteger(v)) fail('must be an integer');
      if (s.min !== undefined && v < s.min) fail(`must be >= ${s.min}`);
      if (s.max !== undefined && v > s.max) fail(`must be <= ${s.max}`);
      return v;
    case 'string': {
      if (typeof v !== 'string') fail('must be a string');
      if (v.length > s.max) fail(`longer than ${s.max}`);
      if (s.min !== undefined && v.length < s.min) fail(`shorter than ${s.min}`);
      const inEnum = s.enum ? s.enum.includes(v) : false;
      const inPattern = s.pattern ? s.pattern.test(v) : false;
      if ((s.enum || s.pattern) && !inEnum && !inPattern) fail('not an allowed value');
      return v;
    }
    case 'array': {
      if (!Array.isArray(v)) fail('must be an array');
      if (v.length > s.max) fail(`more than ${s.max} items`);
      const out = v.map((x, i) => check(channel, `${path}[${i}]`, s.items, x));
      if (s.unique && new Set(out).size !== out.length) fail('items must be unique');
      return out;
    }
    case 'object': {
      if (typeof v !== 'object' || v === null || Array.isArray(v)) fail('must be an object');
      const proto = Object.getPrototypeOf(v);
      if (proto !== Object.prototype && proto !== null) fail('must be a plain object');
      const out = {};
      for (const k of Object.keys(v)) {
        if (!Object.hasOwn(s.props, k)) fail(`unknown key ${JSON.stringify(k.slice(0, 40))}`);
      }
      for (const k of s.required) {
        if (!Object.hasOwn(v, k) || v[k] === undefined) fail(`missing ${k}`);
      }
      for (const [k, ps] of Object.entries(s.props)) {
        if (Object.hasOwn(v, k) && v[k] !== undefined) out[k] = check(channel, path ? `${path}.${k}` : k, ps, v[k]);
      }
      return out;
    }
    default:
      fail(`bad schema type ${s.type}`);
  }
}

/**
 * Shapes carried over IPC (C3). Documentation only; state.js assembles ShellState.
 *
 * @typedef {object} ShellState
 * @property {TabState[]} tabs              in display order
 * @property {{seat: string, label: string}[]} [missing]  hub accounts with no tab on this computer
 * @property {'hub'|'settings'|string} view  the selected view: 'hub', 'settings' or a tab id
 * @property {HubState} hub
 * @property {Settings} settings
 * @property {{level: 'info'|'warn'|'error', text: string}[]} [banners]  e.g. "wy not found: run wy setup"
 * @property {{app: string, electron: string, chrome: string, platform: string}} [about]  versions for Settings, About
 * @property {UpdateNotice|null} [update]  this app's version against the hub's and wy's (shared/version.js)
 *
 * @typedef {object} TabState
 * @property {string} id
 * @property {'claude'|'grok'|'agy'} kind  a Claude account tab (the default), a Grok web tab, or the native Antigravity panel
 * @property {string} name
 * @property {string|null} note       a line about the reading ("grok.com limits…"), Grok and Antigravity tabs
 * @property {string|null} label      seat label from the hub when known
 * @property {string|null} colour     seat colour from the hub when known
 * @property {string|null} seat       hub seat id (seat_…) when known; seat:update needs it
 * @property {'on'|'off'|'never_asked'} reading
 * @property {boolean} needs_warning  true when the warning dialog should show (C5)
 * @property {boolean} send_to_hub
 * @property {'idle'|'reading'|'retrying'|'stopped'|'off'} read_state
 * @property {{status: number, at: string}|null} stopped
 * @property {string|null} retry_at   RFC 3339, while retrying
 * @property {string|null} last_read  RFC 3339
 * @property {StripWindow[]} windows  the strip: hub seat windows when known, else the local parse
 * @property {'hub'|'local'|null} windows_source
 * @property {boolean} signed_in
 * @property {string|null} expected   label of the hub account this tab was made for
 * @property {{expected: string, actual: string|null, shared: boolean}|null} mismatch  signed in as another account than expected (matched by uuid); shared: another tab is already signed in as that account
 *
 * @typedef {object} StripWindow
 * @property {string} key             five_hour, seven_day, seven_day_opus, …
 * @property {string|null} label
 * @property {number|null} used_pct
 * @property {string|null} resets_at  RFC 3339
 *
 * @typedef {object} HubState
 * @property {string|null} url
 * @property {boolean} connected      wy is connected to a hub (wy desktop info)
 * @property {boolean} reachable
 * @property {boolean} paired         the app holds a desktop token for url
 * @property {boolean} owner          the hub view has an owner session
 * @property {string|null} version
 * @property {boolean} local          the hub runs on this machine
 * @property {'running'|'stopped'|'missing'|null} service
 * @property {string|null} admin      admin channel ('local', a command prefix) or null
 * @property {number} needs_you
 * @property {boolean} removed        the hub refused this app's token (its device was removed): pair again
 * @property {boolean} direct          the app dials the hub itself (no wy, or wy has no hub)
 * @property {string|null} owner_until  RFC 3339, when the owner session ends (owner only)
 * @property {string|null} last_seen    RFC 3339, when the hub was last reached or lost
 * @property {string} machine           this computer's name
 * @property {boolean} board_blocked  the board asked for its own sign-in and main could not answer it: the board is hidden
 * @property {HubCert|null} cert      the hub's https certificate is not trusted (no pin) or not the pinned one (changed): status is 'unreachable' until it is trusted
 * @property {boolean} insecure       the hub URL is plain http to another computer: the token crosses the network unencrypted
 * @property {boolean} pinned         the hub's https certificate is pinned (trusted on first use)
 * @property {string|null} wy_version wy's version from `wy desktop info`
 * @property {'ok'|'no_wy'|'not_connected'|'dial'|'needs_pairing'|'unreachable'} status
 *
 * @typedef {object} HubCert
 * @property {string} url             the hub URL that was probed
 * @property {string} origin          https://host:port
 * @property {string} fingerprint     SHA-256 of the certificate the hub presents (AB:CD:…)
 * @property {string|null} pinned     the pinned fingerprint when the certificate changed, else null
 * @property {boolean} changed        true when a pin exists and the hub presents another certificate
 * @property {boolean} trusted        the presented certificate passes normal validation
 * @property {string|null} reason     why normal validation fails (Node's code, e.g. DEPTH_ZERO_SELF_SIGNED_CERT)
 * @property {string|null} subject
 * @property {string|null} issuer
 * @property {string|null} valid_to
 *
 * @typedef {object} UpdateNotice
 * @property {'update'|'older'} kind  update: the hub or wy runs a newer release; older: they run an older one
 * @property {string} app             this app's version
 * @property {string} version         the other version
 * @property {'hub'|'wy'} from
 *
 * @typedef {object} Settings
 * @property {boolean} keep_running
 * @property {boolean} notifications
 * @property {boolean} start_hidden
 * @property {boolean} autostart      read from the OS (autostart.js), not stored
 * @property {boolean} close_notice_shown
 * @property {'system'|'light'|'dark'} theme
 * @property {string[]} mute_categories  notification categories turned off (C9)
 * @property {'basic_text'|string|null} [storage_backend]  safeStorage backend; 'basic_text' shows a warning
 */
