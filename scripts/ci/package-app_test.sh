#!/usr/bin/env bash
# scripts/ci/package-app.sh with a fake npm: one retry on macOS, none elsewhere.
# Works on a copy, so app/dist of the real tree is never touched.
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/scripts/ci" "$tmp/app"
cp "$here/package-app.sh" "$tmp/scripts/ci/"
cat > "$tmp/npm" <<'NPM'
#!/usr/bin/env bash
# Fails the first $FAILS calls.
echo x >> "$CALLS"
[ "$(wc -l < "$CALLS")" -gt "$FAILS" ]
NPM
chmod +x "$tmp/npm"

check() { # os, failing calls, want success (yes|no), want calls
  : > "$tmp/calls"
  got=yes
  RUNNER_OS="$1" FAILS="$2" CALLS="$tmp/calls" NPM="$tmp/npm" PACKAGE_RETRY_WAIT=0 \
    bash "$tmp/scripts/ci/package-app.sh" 2>/dev/null || got=no
  n=$(wc -l < "$tmp/calls" | tr -d ' ')
  if [ "$got" != "$3" ] || [ "$n" != "$4" ]; then
    echo "FAIL: $1 with $2 failing tries: success=$got calls=$n, want $3 $4"
    exit 1
  fi
}
check macOS 0 yes 1
check macOS 1 yes 2
check macOS 2 no 2
check Linux 1 no 1
check Windows 0 yes 1
echo "package-app.sh: ok"
