#!/usr/bin/env bash
# Prints true when HEAD changes the app a store upload ships since the given
# commit, the last one uploaded, else false: `ios` for TestFlight's
# (.github/workflows/testflight.yml), `android` for Google Play's
# (.github/workflows/play.yml). Given that commit, it lists the changes
# itself, renames as both their old and new paths, and compares the API
# types generated for the platform on each side; without one, it reads
# paths from stdin, one per line, and answers from the paths alone.
#
#   scripts/upload-changes.sh ios|android [commit]
#
# An allowlist, unlike scripts/app-changes.sh: a build nobody needed puts a
# needless update on testers' phones, and a server change reaches the app
# only through the API types, which the comparison catches.
set -euo pipefail

platform="${1:-}"
case "$platform" in
    ios) types=swift ;;
    android) types=kotlin ;;
    *)
        echo "usage: $0 ios|android [commit]" >&2
        exit 2
        ;;
esac
shift

app_path() {
    if [ "$platform" = ios ]; then
        case "$1" in
            mobile/ios/ShishoTests/* | mobile/ios/ShishoAPI/Tests/* | *.md) return 1 ;;
            # The app, and the web reader's foliate and fonts it bundles: the
            # folders outside mobile/ios that mobile/ios/project.yml names.
            mobile/ios/* | app/libraries/foliate/* | app/assets/fonts/*) return 0 ;;
            .github/workflows/testflight.yml) return 0 ;;
        esac
        return 1
    fi
    case "$1" in
        mobile/android/*/src/test/* | mobile/android/app/src/debug/* | *.md) return 1 ;;
        # The app, and what its build copies from outside mobile/android
        # (mobile/android/app/build.gradle.kts): the iOS app's fonts, logo,
        # and reader page, and the web reader's foliate and fonts.
        mobile/android/* | app/libraries/foliate/* | app/assets/fonts/*) return 0 ;;
        mobile/ios/Shisho/Resources/Fonts/* | mobile/ios/Shisho/Resources/Assets.xcassets/Logo.imageset/*) return 0 ;;
        mobile/ios/Shisho/Reader/ReaderWeb/*) return 0 ;;
        .github/workflows/play.yml) return 0 ;;
    esac
    return 1
}

if [ $# -eq 0 ]; then
    while IFS= read -r path || [ -n "$path" ]; do
        if app_path "$path"; then
            echo true
            exit 0
        fi
    done
    echo false
    exit 0
fi

base="$1"
# A base this clone doesn't have, such as one a force push dropped, can't
# be compared, so it builds.
if ! git cat-file -e "$base^{commit}" 2>/dev/null; then
    echo true
    exit 0
fi

tmp=$(mktemp -d)
cleanup() {
    git worktree remove --force "$tmp/base" >/dev/null 2>&1 || true
    rm -rf "$tmp"
}
trap cleanup EXIT

# Into a file first: a failed diff inside <(...) would pass for an empty
# one, and skip a build. NUL-separated, so git never quotes a name, which
# would stop it matching its folder.
git diff -z --name-only --no-renames "$base" HEAD >"$tmp/paths"
go_changed=false
while IFS= read -r -d '' path; do
    if app_path "$path"; then
        echo true
        exit 0
    fi
    case "$path" in
        # go.mod too: a dependency's types can reach the API types.
        *.go | go.mod | go.sum | tygo.yaml) go_changed=true ;;
    esac
done <"$tmp/paths"
if [ "$go_changed" = false ]; then
    echo false
    exit 0
fi

# Each side generates with its own generator, as its own build would.
# UPLOAD_APPTYPES stands in for it in the script's tests.
generate() {
    local dir="$1" side="$2"
    (
        cd "$dir"
        if [ -n "${UPLOAD_APPTYPES:-}" ]; then
            "$UPLOAD_APPTYPES" -swift "$tmp/types-$side/swift" -kotlin "$tmp/types-$side/kotlin"
        else
            go run ./tools/apptypes -swift "$tmp/types-$side/swift" -kotlin "$tmp/types-$side/kotlin"
        fi
    ) >/dev/null
}
git worktree add --quiet --detach "$tmp/base" "$base"
generate "$tmp/base" base
generate "$(git rev-parse --show-toplevel)" head
if diff -r "$tmp/types-base/$types" "$tmp/types-head/$types" >/dev/null; then
    echo false
else
    echo true
fi
