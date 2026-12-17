#!/usr/bin/env bash
# Runs a command that downloads something in CI, again when it fails, so a
# package server's bad moment doesn't fail the run. A script rather than
# nick-fields/retry, so a composite action and a step's middle can use it.
# Usage: scripts/ci-retry.sh COMMAND [ARGUMENT...]
# Tries 3 times, 20 seconds apart; CI_RETRY_WAIT changes the seconds.
set -uo pipefail

if [ $# -eq 0 ]; then
    echo "usage: $0 COMMAND [ARGUMENT...]" >&2
    exit 2
fi

tries=3
for ((try = 1; ; try++)); do
    "$@"
    status=$?
    if [ "$status" -eq 0 ] || [ "$try" -eq "$tries" ]; then
        exit "$status"
    fi
    echo "::warning title=Retried a download::Try $try of $tries failed with exit code $status: $*"
    sleep "${CI_RETRY_WAIT:-20}"
done
