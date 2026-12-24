#!/usr/bin/env bash
# The Go tests of ci.yml under the race detector, in two shards that run on separate runners:
#
#   scripts/ci/go-test-shard.sh sims   the picker and mover simulators (CPU-bound, minutes)
#   scripts/ci/go-test-shard.sh rest   every other package
#
# "rest" is what is left of ./..., so a new package is tested without being listed here.
# --list prints the shard's packages instead of testing them.
set -euo pipefail
cd "$(dirname "$0")/../.."

sims='/internal/(picker|mover)$'
all="$(go list ./...)"
case "${1:-}" in
  sims) pkgs="$(grep -E "$sims" <<<"$all")"; want=2 ;;
  rest) pkgs="$(grep -vE "$sims" <<<"$all")"; want= ;;
  *) echo "usage: go-test-shard.sh sims|rest [--list]" >&2; exit 2 ;;
esac
# A renamed simulator package must not drop out of the job unnoticed.
if [ -n "$want" ] && [ "$(wc -l <<<"$pkgs" | tr -d ' ')" != "$want" ]; then
  echo "go-test-shard.sh: expected $want simulator packages, found: $pkgs" >&2
  exit 1
fi
if [ "${2:-}" = --list ]; then echo "$pkgs"; exit 0; fi
# -timeout 20m: a busy macOS runner has needed over Go's default 10 minutes for one package.
# shellcheck disable=SC2086 # one argument per package
exec go test -race -timeout 20m $pkgs
