#!/usr/bin/env bash
# Tests for scripts/go-cache-trim.sh.
# Run with: ./scripts/go-cache-trim_test.sh (or `mise test:scripts`).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
WORK=$(mktemp -d)
trap 'rm -rf "$WORK"' EXIT
export GOCACHE="$WORK/gocache"
export GO_CACHE_TRIM_STAMP="$WORK/start"

FAILURES=0
fail() {
    echo "FAIL: $1" >&2
    FAILURES=$((FAILURES + 1))
}

# entry PATH SECONDS: a cache file last modified SECONDS before now.
entry() {
    local stamp
    mkdir -p "$(dirname "$GOCACHE/$1")"
    stamp=$(date -u -d "@$(($(date +%s) - $2))" +%Y%m%d%H%M.%S 2>/dev/null || date -u -r "$(($(date +%s) - $2))" +%Y%m%d%H%M.%S)
    TZ=UTC touch -t "$stamp" "$GOCACHE/$1"
}

expect_kept() {
    [ -e "$GOCACHE/$1" ] || fail "$2: $1 was deleted"
}

expect_gone() {
    [ ! -e "$GOCACHE/$1" ] || fail "$2: $1 was kept"
}

# The job started now, so Go would have refreshed every entry it used and
# that was over an hour old.
"$SCRIPT_DIR/go-cache-trim.sh" start
entry ab/used-a 0
entry ab/recent-d 3000
entry cd/stale-a 7200
entry cd/stale-d 7200
entry README 7200
entry trim.txt 7200
"$SCRIPT_DIR/go-cache-trim.sh" >/dev/null
expect_kept ab/used-a "an entry the job used"
expect_kept ab/recent-d "an entry from under an hour before the job, which Go doesn't refresh"
expect_gone cd/stale-a "an action entry the job didn't use"
expect_gone cd/stale-d "an output the job didn't use"
expect_kept README "the cache's own files"
expect_kept trim.txt "the cache's own files"

# Without a recorded start, nothing is deleted, and the job goes on.
rm -rf "$GOCACHE" "$GO_CACHE_TRIM_STAMP"
entry cd/stale-a 7200
status=0
output=$("$SCRIPT_DIR/go-cache-trim.sh" 2>&1) || status=$?
[ "$status" -eq 0 ] || fail "without a start: exited $status"
[[ "$output" == *"::warning"* ]] || fail "without a start: no warning in: $output"
expect_kept cd/stale-a "without a start"

if ((FAILURES > 0)); then
    echo "$FAILURES failed" >&2
    exit 1
fi
echo "go-cache-trim tests passed"
