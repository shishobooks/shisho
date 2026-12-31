#!/usr/bin/env bash
# Process the monitor's private capture. Never open a serial device here.
set -euo pipefail
umask 077
unset SHISHO_A4_LIVE
if [[ ${1:-} == --live ]]; then
  export SHISHO_A4_LIVE=1
  shift
fi
if [[ $# != 2 || ! -f "$1" || ! -f "$2" ]]; then
  echo 'Pass [--live] book.epub timestamped-serial.log' >&2
  exit 2
fi
SHISHO_A4_EPUB=$(realpath "$1")
SHISHO_A4_LOG=$(realpath "$2")
export SHISHO_A4_EPUB SHISHO_A4_LOG
log=$(mktemp)
trap 'rm -f "$log"' EXIT
if ! ./scripts/go-check.sh test -tags pocket,koreaderharness -run '^TestPocketCard' -count=1 -v \
     ./tools/koreaderharness >"$log" 2>&1; then
  tail -18 "$log" >&2
  exit 1
fi
if [[ -n ${SHISHO_A4_LIVE:-} ]]; then
  # Keep the reply separate from Go's logs. The caller must check exit
  # status before forwarding the decoded packet to the waiting program.
  answer=$(sed -nE 's/^.*A4_RETURN ([0-9a-f]{48}) group=.*/\1/p' "$log")
  [[ $answer =~ ^[0-9a-f]{48}$ ]] || exit 1
  printf '%s\n' "$answer"
else
  grep -E 'A4 isolated turns|Verified source text|Replayed [0-9]+ visits|^--- PASS: TestPocketCardReplay' "$log"
fi
