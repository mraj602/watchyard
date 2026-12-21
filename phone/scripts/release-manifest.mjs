#!/usr/bin/env node
// Writes SHA256SUMS and manifest.json (docs/spec/phone.md P16.1) for the APKs release-apk.sh put
// in a folder: the universal watchyard-<version>.apk, which the top-level fields describe (all
// that older apps and hubs read), and one watchyard-<version>-<abi>.apk per ABI under `abis`.
// Usage: node release-manifest.mjs <dir> <version> <build> <min sdk> <cert sha256> [notes]
import { createHash } from 'node:crypto';
import { readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';

export const ABIS = ['arm64-v8a', 'armeabi-v7a', 'x86_64'];

/** Writes both files and returns the APK names; throws when one of the four APKs is missing. */
export function writeRelease(dir, { version, build, minSdk, cert, notes = '', now = new Date() }) {
  const sums = [];
  const file = (apk) => {
    const bytes = readFileSync(join(dir, apk));
    const sha256 = createHash('sha256').update(bytes).digest('hex');
    sums.push(`${sha256}  ${apk}\n`);
    return { apk, size: bytes.length, sha256 };
  };
  const universal = file(`watchyard-${version}.apk`);
  const abis = Object.fromEntries(ABIS.map((abi) => [abi, file(`watchyard-${version}-${abi}.apk`)]));
  const manifest = {
    v: 1, version, build: Number(build), min_sdk: Number(minSdk), ...universal,
    cert_sha256: cert, notes, published_at: now.toISOString(), abis,
  };
  writeFileSync(join(dir, 'SHA256SUMS'), sums.join(''));
  writeFileSync(join(dir, 'manifest.json'), `${JSON.stringify(manifest)}\n`);
  return [universal.apk, ...Object.values(abis).map((a) => a.apk)];
}

if (import.meta.url === `file://${process.argv[1]}`) {
  const [dir, version, build, minSdk, cert, notes] = process.argv.slice(2);
  if (!cert) {
    console.error('usage: release-manifest.mjs <dir> <version> <build> <min sdk> <cert sha256> [notes]');
    process.exit(2);
  }
  writeRelease(dir, { version, build, minSdk, cert, notes });
}
