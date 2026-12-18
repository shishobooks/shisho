#!/usr/bin/env bash
# Run go test or golangci-lint for mise with per-command limits on local
# workers. GitHub Actions keeps the runner's settings, even for the full suite.
set -euo pipefail
case "${1:-}" in
    test) command=(go test); flag=-p; workers=3 ;;
    lint) command=(golangci-lint run); flag=-j; workers=4 ;;
    *) echo "usage: $0 {test|lint} [flags] <packages...>" >&2; exit 2 ;;
esac
if [[ $# -eq 1 ]]; then
    echo "usage: mise $1:go ./path/to/package [more packages...]" >&2
    exit 2
fi
shift

# Local tests also set CI=true.
if [[ ${GITHUB_ACTIONS:-} != true ]]; then
    # Limit both the tool's workers and the Go runtime in each process.
    if [[ ${GOMAXPROCS:-} =~ ^[1-9][0-9]*$ ]] && (( GOMAXPROCS < workers )); then
        workers=$GOMAXPROCS
    fi
    export GOMAXPROCS=$workers
    command+=("$flag" "$workers")
fi
exec "${command[@]}" "$@"
