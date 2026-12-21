#!/usr/bin/env bash
# Deletes the Go build cache entries a CI job didn't use, before the job
# saves the cache. Each save restores the last one and adds to it, and Go
# only drops entries unused for 5 days, so without this the cache grows with
# builds of code that has since changed, and the repository's Actions caches
# outgrow GitHub's limit and evict each other.
#
# Go refreshes an entry's modification time when it uses one more than an
# hour old, so an entry modified more than an hour before the job started
# wasn't used by it.
#
# Usage:
#   scripts/go-cache-trim.sh start   records the job's start, before any build
#   scripts/go-cache-trim.sh         deletes what the job didn't use
# GOCACHE names the cache, as for go; GO_CACHE_TRIM_STAMP names the file
# that holds the start (default: $RUNNER_TEMP/go-cache-trim-start).
set -euo pipefail

stamp="${GO_CACHE_TRIM_STAMP:-${RUNNER_TEMP:?}/go-cache-trim-start}"

if [ "${1:-}" = start ]; then
    date +%s >"$stamp"
    exit 0
fi

if [ ! -s "$stamp" ]; then
    echo "::warning title=Go cache not trimmed::No job start recorded in $stamp; run '$0 start' before the job builds."
    exit 0
fi

cache="${GOCACHE:-$(go env GOCACHE)}"
cutoff=$(($(cat "$stamp") - 3600))
cutoff_time=$(date -u -d "@$cutoff" +%Y%m%d%H%M.%S 2>/dev/null || date -u -r "$cutoff" +%Y%m%d%H%M.%S)
reference=$(mktemp)
trap 'rm -f "$reference"' EXIT
TZ=UTC touch -t "$cutoff_time" "$reference"

before=$(du -sh "$cache" | cut -f1)
# Entries sit in subdirectories; the cache's own files at its top stay.
find "$cache" -mindepth 2 -type f ! -newer "$reference" -delete
echo "Trimmed the Go build cache from $before to $(du -sh "$cache" | cut -f1)"
