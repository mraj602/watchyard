#!/usr/bin/env bash
set -uo pipefail

# Directory setup
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
GROK_LANE="$SCRIPT_DIR/grok-lane"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

FAKE_BIN_DIR="$TMP_DIR/bin"
mkdir -p "$FAKE_BIN_DIR"

# Fake `wy` that prints arguments one per line and can record stdin/calls
cat << 'EOF' > "$FAKE_BIN_DIR/wy"
#!/usr/bin/env bash
if [ -n "${FAKE_WY_CALLED_FILE:-}" ]; then
    touch "$FAKE_WY_CALLED_FILE"
fi
if [ -n "${RECORD_STDIN_FILE:-}" ]; then
    cat > "$RECORD_STDIN_FILE"
fi
printf '%s\n' "$@"
EOF
chmod +x "$FAKE_BIN_DIR/wy"

# Put fake wy first on PATH
ORIGINAL_PATH="$PATH"
export PATH="$FAKE_BIN_DIR:$PATH"

PASS_COUNT=0
FAIL_COUNT=0

pass() {
    local name="$1"
    echo "PASS: $name"
    PASS_COUNT=$((PASS_COUNT + 1))
}

fail() {
    local name="$1"
    local reason="$2"
    echo "FAIL: $name - $reason"
    FAIL_COUNT=$((FAIL_COUNT + 1))
}

# 1. no-args exit code 2
test_no_args() {
    local name="no-args exit code 2"
    local status=0
    local err_file="$TMP_DIR/no_args_err"
    "$GROK_LANE" 2>"$err_file" || status=$?
    if [ "$status" -ne 2 ]; then
        fail "$name" "expected exit code 2, got $status"
        return
    fi
    if ! grep -q "wy grok run" "$err_file"; then
        fail "$name" "usage did not name replacement wy grok run"
        return
    fi
    pass "$name"
}

# 2. env mapping produces the right flags in the right order
test_env_mapping() {
    local name="env mapping produces the right flags in the right order"
    local out_file="$TMP_DIR/env_out"
    local err_file="$TMP_DIR/env_err"

    GROK_LANE_MODEL="grok-beta" \
    GROK_LANE_EFFORT="high" \
    GROK_LANE_MAX_TURNS="10" \
    GROK_LANE_YOLO="1" \
    "$GROK_LANE" "run test prompt" >"$out_file" 2>"$err_file" || {
        fail "$name" "grok-lane exited non-zero"
        return
    }

    local expected
    expected=$(printf '%s\n' \
        "grok" \
        "run" \
        "--model" \
        "grok-beta" \
        "--effort" \
        "high" \
        "--max-turns" \
        "10" \
        "--yolo" \
        "run test prompt")

    local actual
    actual=$(cat "$out_file")
    if [ "$actual" != "$expected" ]; then
        fail "$name" "arguments mismatch. Expected:
$expected
Got:
$actual"
        return
    fi
    pass "$name"
}

# 2b. env mapping with timeout
test_env_timeout() {
    local name="env mapping with timeout"
    local out_file="$TMP_DIR/timeout_out"
    local err_file="$TMP_DIR/timeout_err"

    GROK_LANE_TIMEOUT="10" \
    "$GROK_LANE" "timeout prompt" >"$out_file" 2>"$err_file" || {
        fail "$name" "grok-lane with timeout exited non-zero"
        return
    }

    local expected
    expected=$(printf '%s\n' "grok" "run" "timeout prompt")
    local actual
    actual=$(cat "$out_file")
    if [ "$actual" != "$expected" ]; then
        fail "$name" "arguments mismatch under timeout"
        return
    fi
    pass "$name"
}

# 3. "-" passes stdin through
test_stdin_passthrough() {
    local name="\"-\" passes stdin through"
    local out_file="$TMP_DIR/stdin_out"
    local err_file="$TMP_DIR/stdin_err"
    local stdin_record="$TMP_DIR/recorded_stdin"
    rm -f "$stdin_record"

    printf 'hello world\nline 2' | RECORD_STDIN_FILE="$stdin_record" "$GROK_LANE" - >"$out_file" 2>"$err_file" || {
        fail "$name" "grok-lane exited non-zero"
        return
    }

    local expected_args
    expected_args=$(printf '%s\n' "grok" "run" "-")
    local actual_args
    actual_args=$(cat "$out_file")
    if [ "$actual_args" != "$expected_args" ]; then
        fail "$name" "expected arguments 'grok', 'run', '-', got: $actual_args"
        return
    fi

    if [ ! -f "$stdin_record" ]; then
        fail "$name" "stdin was not received by fake wy"
        return
    fi

    local expected_stdin
    expected_stdin=$(printf 'hello world\nline 2')
    local actual_stdin
    actual_stdin=$(cat "$stdin_record")
    if [ "$actual_stdin" != "$expected_stdin" ]; then
        fail "$name" "stdin content did not match. Expected: $expected_stdin, Got: $actual_stdin"
        return
    fi

    pass "$name"
}

# 4. the stderr notice text
test_stderr_notice() {
    local name="the stderr notice text"
    local err_file="$TMP_DIR/notice_err"

    # 4a. Short prompt
    "$GROK_LANE" "short prompt" >/dev/null 2>"$err_file" || {
        fail "$name" "short prompt invocation failed"
        return
    }
    local line1 line2
    line1=$(sed -n '1p' "$err_file")
    line2=$(sed -n '2p' "$err_file")
    if [ "$line1" != 'grok-lane is retired; use: wy grok run "short prompt"' ]; then
        fail "$name" "line 1 mismatch: $line1"
        return
    fi
    if [ "$line2" != 'see docs/grok.md' ]; then
        fail "$name" "line 2 mismatch: $line2"
        return
    fi

    # 4b. "-" stdin prompt
    "$GROK_LANE" - >/dev/null 2>"$err_file" </dev/null || {
        fail "$name" "'-' prompt invocation failed"
        return
    }
    line1=$(sed -n '1p' "$err_file")
    line2=$(sed -n '2p' "$err_file")
    if [ "$line1" != 'grok-lane is retired; use: wy grok run -' ]; then
        fail "$name" "line 1 mismatch for '-': $line1"
        return
    fi
    if [ "$line2" != 'see docs/grok.md' ]; then
        fail "$name" "line 2 mismatch for '-': $line2"
        return
    fi

    # 4c. Long prompt (> 60 chars, truncated with ...)
    local long_prompt="123456789012345678901234567890123456789012345678901234567890EXTRA"
    "$GROK_LANE" "$long_prompt" >/dev/null 2>"$err_file" || {
        fail "$name" "long prompt invocation failed"
        return
    }
    line1=$(sed -n '1p' "$err_file")
    local expected_line1='grok-lane is retired; use: wy grok run "123456789012345678901234567890123456789012345678901234567890..."'
    if [ "$line1" != "$expected_line1" ]; then
        fail "$name" "truncated line 1 mismatch: $line1"
        return
    fi

    # 4d. With flags
    GROK_LANE_MODEL="grok-beta" GROK_LANE_YOLO="1" \
    "$GROK_LANE" "flagged" >/dev/null 2>"$err_file" || {
        fail "$name" "flagged prompt invocation failed"
        return
    }
    line1=$(sed -n '1p' "$err_file")
    local expected_flagged='grok-lane is retired; use: wy grok run --model grok-beta --yolo "flagged"'
    if [ "$line1" != "$expected_flagged" ]; then
        fail "$name" "flagged line 1 mismatch: $line1"
        return
    fi

    pass "$name"
}

# 5. PRINT_ONLY exits 0 without calling the fake wy
test_print_only() {
    local name="PRINT_ONLY exits 0 without calling the fake wy"
    local err_file="$TMP_DIR/print_only_err"
    local called_file="$TMP_DIR/wy_called"
    rm -f "$called_file"

    local status=0
    FAKE_WY_CALLED_FILE="$called_file" \
    GROK_LANE_SHIM_PRINT_ONLY="1" \
    "$GROK_LANE" "dry run prompt" >/dev/null 2>"$err_file" || status=$?

    if [ "$status" -ne 0 ]; then
        fail "$name" "expected exit code 0, got $status"
        return
    fi
    if [ -f "$called_file" ]; then
        fail "$name" "fake wy was called but should not have been"
        return
    fi

    local line1 line2
    line1=$(sed -n '1p' "$err_file")
    line2=$(sed -n '2p' "$err_file")
    if [ "$line1" != 'grok-lane is retired; use: wy grok run "dry run prompt"' ]; then
        fail "$name" "stderr line 1 mismatch: $line1"
        return
    fi
    if [ "$line2" != 'see docs/grok.md' ]; then
        fail "$name" "stderr line 2 mismatch: $line2"
        return
    fi

    pass "$name"
}

# 6. a PATH without wy exits 3
test_path_without_wy() {
    local name="a PATH without wy exits 3"
    local err_file="$TMP_DIR/no_wy_err"

    # Construct a PATH that excludes any directories containing an executable `wy`
    local no_wy_path=""
    local dir
    IFS=':' read -ra ADDR <<< "$ORIGINAL_PATH"
    for dir in "${ADDR[@]}"; do
        if [ -d "$dir" ] && [ ! -x "$dir/wy" ]; then
            if [ -z "$no_wy_path" ]; then
                no_wy_path="$dir"
            else
                no_wy_path="$no_wy_path:$dir"
            fi
        fi
    done

    local status=0
    PATH="$no_wy_path" "$GROK_LANE" "test" >/dev/null 2>"$err_file" || status=$?

    if [ "$status" -ne 3 ]; then
        fail "$name" "expected exit code 3, got $status"
        return
    fi

    if ! grep -q "grok-lane: wy is not installed" "$err_file"; then
        fail "$name" "expected 'grok-lane: wy is not installed' in stderr, got: $(cat "$err_file")"
        return
    fi

    pass "$name"
}

# Run all test cases
test_no_args
test_env_mapping
test_env_timeout
test_stdin_passthrough
test_stderr_notice
test_print_only
test_path_without_wy

echo "Summary: $PASS_COUNT passed, $FAIL_COUNT failed"
if [ "$FAIL_COUNT" -gt 0 ]; then
    exit 1
fi
exit 0
