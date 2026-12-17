#!/usr/bin/env bash
# Tests for scripts/ci-retry.sh.
# Run with: ./scripts/ci-retry_test.sh (or `mise test:scripts`).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
export CI_RETRY_WAIT=0
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT

FAILURES=0
# expect STATUS TRIES LABEL PASSES_ON: a command that passes on its
# PASSES_ON'th try, or never for 0, and exits with 7 until then.
expect() {
    local want_status="$1" want_tries="$2" label="$3" passes_on="$4" status=0 tries
    : >"$WORK/tries"
    # shellcheck disable=SC2016 # The inner shell expands these.
    "$SCRIPT_DIR/ci-retry.sh" bash -c \
        'echo x >>"$1"; [ "$(wc -l <"$1")" -eq "$2" ] || exit 7' _ "$WORK/tries" "$passes_on" >/dev/null || status=$?
    tries=$(($(wc -l <"$WORK/tries")))
    if [[ "$status $tries" != "$want_status $want_tries" ]]; then
        echo "FAIL: $label: want status $want_status after $want_tries tries, got $status after $tries" >&2
        FAILURES=$((FAILURES + 1))
    fi
}

expect 0 1 "passes at once" 1
expect 0 3 "passes on the last try" 3
expect 7 3 "never passes, and keeps the command's status" 0

if ((FAILURES > 0)); then
    echo "$FAILURES failed" >&2
    exit 1
fi
echo "ci-retry tests passed"
