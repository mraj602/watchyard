#!/usr/bin/env bash
set -euo pipefail

if ! cmp -s window_test.go "$BENCH_TASK_DIR/repo/window_test.go"; then
  echo "window_test.go was modified" >&2
  exit 1
fi

go test ./...
