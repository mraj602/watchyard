// Partition names and the user agent of an account tab (C1, C2).

import { TAB_ID_RE, TAB_PARTITION_PREFIX } from '../../shared/constants.js';

/** `persist:tab-<id>`; throws for an id that does not match the tab id pattern. */
export function partitionOf(id) {
  if (typeof id !== 'string' || !TAB_ID_RE.test(id)) throw new Error(`bad tab id ${JSON.stringify(id)}`);
  return `${TAB_PARTITION_PREFIX}${id}`;
}

/** The folder name Chromium uses under <userData>/Partitions for a `persist:` partition. */
export function partitionFolder(id) {
  return partitionOf(id).slice('persist:'.length);
}

const PLATFORM_TOKEN = {
  darwin: 'Macintosh; Intel Mac OS X 10_15_7',
  win32: 'Windows NT 10.0; Win64; x64',
  linux: 'X11; Linux x86_64',
};

/**
 * A plain Chrome user agent that names the real platform. claude.ai's bot protection
 * (Cloudflare) rejects Electron's default user agent, which carries an `Electron/x` token, so
 * account tabs send the ordinary Chrome one instead. Policy note: the tab therefore identifies
 * itself as Chrome, not as Watchyard.
 *
 * The version is reduced to the major (`Chrome/152.0.0.0`), as Chrome itself has sent since
 * Chrome 110: a full build number is a string no real Chrome sends, and it changed with every
 * Electron patch update, so claude.ai's "trusted device" check kept asking to verify again.
 *
 * With `electron` set the user agent keeps Electron's own ` Electron/<version>` token. Provider
 * tabs use that form: Cloudflare Turnstile on grok.com fails ("Verification failed") for a
 * plain Chrome user agent, because Electron has no `window.chrome` and the other Chrome-only
 * surface a real Chrome has, and passes when the agent says it is Electron (measured: bare
 * Electron passes, the same session with the plain Chrome string fails, with the token passes).
 * @param {{platform: string, chrome: string, electron?: string}} p  chrome = process.versions.chrome
 */
export function userAgentFor({ platform, chrome, electron }) {
  const token = PLATFORM_TOKEN[platform] ?? PLATFORM_TOKEN.linux;
  const major = /^\d+/.exec(String(chrome))?.[0] ?? '130';
  const tail = electron ? ` Electron/${electron}` : '';
  return `Mozilla/5.0 (${token}) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/${major}.0.0.0 Safari/537.36${tail}`;
}

const HINT_PLATFORM = { darwin: 'macOS', win32: 'Windows', linux: 'Linux' };
const GREASE_CHARS = [' ', '(', ':', '-', '.', '/', ')', ';', '=', '?', '_'];
const GREASE_VERSIONS = ['8', '99', '24'];

/**
 * The brand list Chromium itself reports in navigator.userAgentData.brands for this major
 * (Chromium's GenerateBrandVersionList: a greased "Not?A_Brand" plus "Chromium"; Electron has
 * no "Google Chrome" brand). Verified against Electron 44 / Chromium 152, whose page value is
 * [Not?A_Brand 24, Chromium 152].
 */
export function brandsFor(chrome) {
  const major = Number(/^\d+/.exec(String(chrome))?.[0] ?? 130);
  const grease = { brand: `Not${GREASE_CHARS[major % 11]}A${GREASE_CHARS[(major + 1) % 11]}Brand`, version: GREASE_VERSIONS[major % 3] };
  const list = [grease, { brand: 'Chromium', version: String(major) }];
  return major % 2 === 0 ? list : list.reverse();
}

/**
 * The low-entropy client hints a real Chrome sends on every https request: Sec-CH-UA,
 * Sec-CH-UA-Mobile and Sec-CH-UA-Platform. Electron sends none of them although its pages see
 * navigator.userAgentData, and a bot check (Cloudflare Turnstile on grok.com) reads that gap as
 * automation. The values mirror what the page itself reports (brandsFor), so the user agent,
 * the headers and userAgentData agree.
 * @param {{platform: string, chrome: string}} p
 * @returns {Record<string, string>}
 */
export function clientHintsFor({ platform, chrome }) {
  const ua = brandsFor(chrome).map((b) => `"${b.brand}";v="${b.version}"`).join(', ');
  return {
    'Sec-CH-UA': ua,
    'Sec-CH-UA-Mobile': '?0',
    'Sec-CH-UA-Platform': `"${HINT_PLATFORM[platform] ?? 'Linux'}"`,
  };
}
