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

# age PATH SECONDS: sets PATH, in the cache, as last modified SECONDS ago.
age() {
    local when stamp
    when=$(($(date +%s) - $2))
    stamp=$(date -u -d "@$when" +%Y%m%d%H%M.%S 2>/dev/null || date -u -r "$when" +%Y%m%d%H%M.%S)
    TZ=UTC touch -t "$stamp" "$GOCACHE/$1"
}

# file PATH SECONDS: a cache file last modified SECONDS ago.
file() {
    mkdir -p "$(dirname "$GOCACHE/$1")"
    : >"$GOCACHE/$1"
    age "$1" "$2"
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
file ab/used-a 0
file ab/recent-d 3000
file cd/stale-a 7200
file cd/stale-d 7200
# A cached executable: Go refreshes its directory's time, not the binary's.
file ef/usedtool-d/tool 7200
age ef/usedtool-d 0
file ef/staletool-d/tool 7200
age ef/staletool-d 7200
file fuzz/pkg/FuzzThing/corpus 7200
file README 7200
file trim.txt 7200
"$SCRIPT_DIR/go-cache-trim.sh" >/dev/null
expect_kept ab/used-a "an entry the job used"
expect_kept ab/recent-d "an entry from under an hour before the job, which Go doesn't refresh"
expect_gone cd/stale-a "an action entry the job didn't use"
expect_gone cd/stale-d "an output the job didn't use"
expect_kept ef/usedtool-d/tool "an executable the job ran"
expect_gone ef/staletool-d "an executable the job didn't run"
expect_kept fuzz/pkg/FuzzThing/corpus "a fuzz corpus"
expect_kept README "the cache's own files"
expect_kept trim.txt "the cache's own files"

# Without a recorded start, nothing is deleted, and the job goes on.
rm -rf "$GOCACHE" "$GO_CACHE_TRIM_STAMP"
file cd/stale-a 7200
status=0
output=$("$SCRIPT_DIR/go-cache-trim.sh" 2>&1) || status=$?
[ "$status" -eq 0 ] || fail "without a start: exited $status"
[[ "$output" == *"::warning"* ]] || fail "without a start: no warning in: $output"
expect_kept cd/stale-a "without a start"

# With no cache yet, there's nothing to do.
"$SCRIPT_DIR/go-cache-trim.sh" start
rm -rf "$GOCACHE"
status=0
"$SCRIPT_DIR/go-cache-trim.sh" >/dev/null || status=$?
[ "$status" -eq 0 ] || fail "without a cache: exited $status"

# A mistyped argument trims nothing.
file cd/stale-a 7200
status=0
"$SCRIPT_DIR/go-cache-trim.sh" strat 2>/dev/null || status=$?
[ "$status" -eq 2 ] || fail "a mistyped argument: exited $status, want 2"
expect_kept cd/stale-a "a mistyped argument"
status=0
"$SCRIPT_DIR/go-cache-trim.sh" start extra 2>/dev/null || status=$?
[ "$status" -eq 2 ] || fail "an extra argument: exited $status, want 2"

# A cache path with pattern characters in it is still trimmed.
export GOCACHE="$WORK/cache[1]"
"$SCRIPT_DIR/go-cache-trim.sh" start
file cd/stale-a 7200
file ab/used-a 0
"$SCRIPT_DIR/go-cache-trim.sh" >/dev/null
expect_gone cd/stale-a "a cache path with pattern characters"
expect_kept ab/used-a "a cache path with pattern characters"

if ((FAILURES > 0)); then
    echo "$FAILURES failed" >&2
    exit 1
fi
echo "go-cache-trim tests passed"
