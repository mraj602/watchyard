import { spawnSync } from 'node:child_process';
import { createHash } from 'node:crypto';
import { mkdtempSync, readFileSync, rmSync, writeFileSync } from 'node:fs';
import { tmpdir } from 'node:os';
import { join } from 'node:path';

const ABIS = ['arm64-v8a', 'armeabi-v7a', 'x86_64'];
const SCRIPT = join(__dirname, '..', 'scripts', 'release-manifest.mjs');
const plugin = require('../plugins/with-wy-native.js');

describe('release-manifest.mjs (the files of a release)', () => {
  let dir: string;
  beforeEach(() => {
    dir = mkdtempSync(join(tmpdir(), 'wy-rel-'));
  });
  afterEach(() => rmSync(dir, { recursive: true, force: true }));

  const sha = (s: string) => createHash('sha256').update(s).digest('hex');
  const cert = 'c'.repeat(64);
  const run = () => spawnSync(process.execPath, [SCRIPT, dir, '1.4.0', '10400', '31', cert, 'n'], { encoding: 'utf8' });
  const write = (abis: string[]) => {
    writeFileSync(join(dir, 'watchyard-1.4.0.apk'), 'universal');
    for (const abi of abis) writeFileSync(join(dir, `watchyard-1.4.0-${abi}.apk`), abi);
  };

  it('keeps the universal APK at the top level and lists one per ABI', () => {
    write(ABIS);
    expect(run().status).toBe(0);
    const m = JSON.parse(readFileSync(join(dir, 'manifest.json'), 'utf8'));
    expect(m).toMatchObject({ v: 1, version: '1.4.0', build: 10400, min_sdk: 31, apk: 'watchyard-1.4.0.apk', size: 9, sha256: sha('universal'), cert_sha256: cert });
    expect(Object.keys(m.abis)).toEqual(['arm64-v8a', 'armeabi-v7a', 'x86_64']);
    expect(m.abis['x86_64']).toEqual({ apk: 'watchyard-1.4.0-x86_64.apk', size: 6, sha256: sha('x86_64') });
    const sums = readFileSync(join(dir, 'SHA256SUMS'), 'utf8').trim().split('\n');
    expect(sums).toHaveLength(4);
    expect(sums[0]).toBe(`${sha('universal')}  watchyard-1.4.0.apk`);
  });

  it('refuses a release with a missing APK', () => {
    write(['arm64-v8a', 'x86_64']);
    const r = run();
    expect(r.status).not.toBe(0);
    expect(r.stderr).toContain('armeabi-v7a');
  });

  it('builds the splits only when asked, for exactly the ABIs of the manifest', () => {
    const out: string = plugin.addAbiSplits("apply plugin: 'com.android.application'\n");
    expect(out).toContain("if (findProperty('wy.abiSplits') == 'true')");
    expect(out).toContain(`include ${ABIS.map((a: string) => `'${a}'`).join(', ')}`);
    expect(out).toContain('universalApk true');
    expect(plugin.addAbiSplits(out)).toBe(out);
  });
});
