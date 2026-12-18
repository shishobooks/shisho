#!/usr/bin/env bash
# Exercise the command line without running the test suite or the linter.
set -euo pipefail

script="$(dirname "$0")/go-check.sh"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cat >"$work/go" <<'STUB'
#!/usr/bin/env bash
printf '%s %s' "${GOMAXPROCS-unset}" "${0##*/}"
printf ' <%s>' "$@"
exit 7
STUB
chmod +x "$work/go"
cp "$work/go" "$work/golangci-lint"
export PATH="$work:$PATH" CI=true
unset GOMAXPROCS GITHUB_ACTIONS

for mode in test lint; do
    status=0
    got=$("$script" "$mode" 2>&1) || status=$?
    if [[ "$status" != 2 || "$got" != *"mise $mode:go"* ]]; then
        echo "expected package usage for $mode, got '$got' and exit $status" >&2
        exit 1
    fi
done

expect() {
    local want=$1 got status=0
    shift
    got=$("$script" "$@") || status=$?
    if [[ "$got" != "$want" || "$status" != 7 ]]; then
        echo "want '$want' and exit 7, got '$got' and exit $status" >&2
        exit 1
    fi
}

expect '3 go <test> <-p> <3> <-run> <Test A> <./pkg/books>' test -run 'Test A' ./pkg/books
expect '4 golangci-lint <run> <-j> <4> <./pkg/books> <./pkg/kobo>' lint ./pkg/books ./pkg/kobo
GOMAXPROCS=2 expect '2 go <test> <-p> <2> <./...>' test ./...
GOMAXPROCS=8 expect '4 golangci-lint <run> <-j> <4> <./...>' lint ./...
export GITHUB_ACTIONS=true
expect 'unset go <test> <-race> <./...>' test -race ./...
GOMAXPROCS=8 expect '8 golangci-lint <run> <./...>' lint ./...
echo "go-check tests passed"
