#!/usr/bin/env bash
set -euo pipefail
case "${1:-}" in
    test) command=(go test); flag=-p; workers=3 ;;
    lint) command=(golangci-lint run); flag=-j; workers=4 ;;
    *) echo "usage: $0 {test|lint} [args...]" >&2; exit 2 ;;
esac
shift

# Local tests also set CI=true. Only GitHub's runners keep the tool defaults.
if [[ ${GITHUB_ACTIONS:-} != true ]]; then
    # Limit both the tool's workers and the Go runtime in each process.
    if [[ ${GOMAXPROCS:-} =~ ^[1-9][0-9]*$ ]] && (( GOMAXPROCS < workers )); then
        workers=$GOMAXPROCS
    fi
    export GOMAXPROCS=$workers
    command+=("$flag" "$workers")
fi
exec "${command[@]}" "$@"
