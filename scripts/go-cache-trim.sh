#!/usr/bin/env bash
# Deletes the Go build cache entries a CI job didn't use, before the job
# saves the cache. Each save restores the last one and adds to it, and Go
# only drops entries unused for 5 days, so without this the cache grows with
# builds of code that has since changed, and the repository's Actions caches
# outgrow GitHub's limit and evict each other.
#
# Go refreshes an entry's modification time when it uses one more than an
# hour old, so an entry modified more than an hour before the job started
# wasn't used by it. As Go's own trim does, this judges each entry (an `-a`
# file, or an `-d` output, which for a cached executable is a directory
# whose own time is the one refreshed) and removes it whole.
#
# Usage:
#   scripts/go-cache-trim.sh start   records the job's start, before any build
#   scripts/go-cache-trim.sh         deletes what the job didn't use
# GOCACHE names the cache, as for go; GO_CACHE_TRIM_STAMP names the file
# that holds the start (default: $RUNNER_TEMP/go-cache-trim-start).
set -euo pipefail

if [ $# -gt 1 ] || { [ $# -eq 1 ] && [ "$1" != start ]; }; then
    echo "usage: $0 [start]" >&2
    exit 2
fi

stamp="${GO_CACHE_TRIM_STAMP:-${RUNNER_TEMP:?}/go-cache-trim-start}"

if [ $# -eq 1 ]; then
    date +%s >"$stamp"
    exit 0
fi

if [ ! -s "$stamp" ]; then
    echo "::warning title=Go cache not trimmed::No job start recorded in $stamp; run '$0 start' before the job builds."
    exit 0
fi

cache="${GOCACHE:-$(go env GOCACHE)}"
if [ ! -d "$cache" ]; then
    echo "No Go build cache at $cache to trim"
    exit 0
fi

before=$(du -sh "$cache" | cut -f1)
# Minutes since the start, rounded up, plus the hour and one more, since
# find rounds an entry's age too.
minutes=$((($(date +%s) - $(cat "$stamp") + 59) / 60 + 61))
# From inside the cache, so its path is never read as a pattern.
(cd "$cache" && find . -mindepth 2 -maxdepth 2 -path './[0-9a-f][0-9a-f]/*' \
    \( -name '*-a' -o -name '*-d' \) -mmin +"$minutes" -exec rm -rf {} +)
echo "Trimmed the Go build cache from $before to $(du -sh "$cache" | cut -f1)"
