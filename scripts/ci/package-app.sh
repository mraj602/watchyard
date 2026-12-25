#!/usr/bin/env bash
# Builds the desktop packages (run from anywhere; never signs, never publishes). On macOS the
# build is tried a second time when it fails: making the dmg now and then ends in
# "hdiutil: couldn't eject ... Resource busy". Used by app.yml and release.yml.
set -euo pipefail
cd "$(dirname "$0")/../../app"

package() { "${NPM:-npm}" run dist -- --publish never; }

package && exit 0
rc=$?
[ "${RUNNER_OS:-}" = macOS ] || exit "$rc"
echo "packaging failed (exit ${rc}); trying once more" >&2
# Detach what the failed try left mounted; electron-builder names the volume after the app.
for v in /Volumes/Watchyard*; do
  if [ -d "$v" ]; then hdiutil detach -force "$v" || true; fi
done
rm -rf dist
sleep "${PACKAGE_RETRY_WAIT:-15}"
package
