#!/usr/bin/env bash
# Tests for scripts/upload-changes.sh, which decides from a push's changed
# paths whether it changes the iOS app TestFlight ships, or the Android app
# Google Play's workflow uploads.
# Run with: ./scripts/upload-changes_test.sh (or `mise test:scripts`).
set -euo pipefail

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
FILTER="$SCRIPT_DIR/upload-changes.sh"

FAILURES=0
expect() {
    local platform="$1" want="$2" label="$3" paths="$4" got
    got=$(printf '%s' "$paths" | "$FILTER" "$platform")
    if [[ "$got" != "$want" ]]; then
        echo "FAIL: $platform: $label: want $want, got $got" >&2
        FAILURES=$((FAILURES + 1))
    fi
}

# What the iOS app is built from.
expect ios true "the app" "mobile/ios/Shisho/Reader/ReaderModel.swift"
expect ios true "the project" "mobile/ios/project.yml"
expect ios true "the build settings" "mobile/ios/Config/Shisho.xcconfig"
expect ios true "the API types' package" "mobile/ios/ShishoAPI/Package.swift"
expect ios true "foliate" "app/libraries/foliate/view.js"
expect ios true "the reader's fonts" "app/assets/fonts/Literata.woff2"
expect ios true "its workflow" ".github/workflows/testflight.yml"

# What it isn't. Go code only counts when the Swift generated from it
# changes, which takes a base to compare against.
expect ios false "the app's tests" "mobile/ios/ShishoTests/ListeningRulesTests.swift"
expect ios false "the API types' tests" "mobile/ios/ShishoAPI/Tests/ShishoAPITests/DecodeTests.swift"
expect ios false "an agent doc inside the app" "mobile/AGENTS.md"
expect ios false "a flow" "mobile/harness/flows/read_and_reopen.yaml"
expect ios false "the Android app" "mobile/android/api/build.gradle.kts"
expect ios false "Google Play's workflow" ".github/workflows/play.yml"
expect ios false "the web app" "app/components/pages/AdminSettings.tsx"
expect ios false "server code" "pkg/mp4/chapters.go"
expect ios false "the iOS CI workflow" ".github/workflows/ios.yml"
expect ios false "no paths" ""

# What the Android app is built from, which includes what its build copies
# from the iOS app (mobile/android/app/build.gradle.kts).
expect android true "the app" "mobile/android/app/src/main/kotlin/com/shishobooks/shisho/MainActivity.kt"
expect android true "core" "mobile/android/core/src/main/kotlin/com/shishobooks/shisho/core/Accounts.kt"
expect android true "the build" "mobile/android/app/build.gradle.kts"
expect android true "the dependencies" "mobile/android/gradle/libs.versions.toml"
expect android true "FFmpeg's build" "mobile/android/ffmpeg/build.sh"
expect android true "the brand's fonts" "mobile/ios/Shisho/Resources/Fonts/Geist.ttf"
expect android true "the logo" "mobile/ios/Shisho/Resources/Assets.xcassets/Logo.imageset/Logo.png"
expect android true "the reader's page" "mobile/ios/Shisho/Reader/ReaderWeb/reader.js"
expect android true "foliate" "app/libraries/foliate/view.js"
expect android true "the reader's fonts" "app/assets/fonts/Literata.woff2"
expect android true "its workflow" ".github/workflows/play.yml"

expect android false "the debug app's own files" "mobile/android/app/src/debug/res/values/strings.xml"
expect android false "core's tests" "mobile/android/core/src/test/kotlin/com/shishobooks/shisho/core/ListeningRulesTest.kt"
expect android false "an agent doc" "mobile/android/AGENTS.md"
expect android false "the iOS app" "mobile/ios/Shisho/Reader/ReaderModel.swift"
expect android false "the debug app's logo" "mobile/ios/Shisho/Resources/Assets.xcassets/LogoDev.imageset/LogoDev.png"
expect android false "TestFlight's workflow" ".github/workflows/testflight.yml"
expect android false "a flow" "mobile/harness/flows/read_and_reopen.yaml"
expect android false "server code" "pkg/mp4/chapters.go"
expect android false "no paths" ""

# One path that counts is enough.
expect ios true "server and app together" "pkg/reading/positions.go
mobile/ios/Shisho/Core/APIClient.swift"
expect android true "server and app together" "pkg/reading/positions.go
mobile/android/app/src/main/kotlin/com/shishobooks/shisho/ApiClient.kt"

# A platform the script doesn't know fails rather than answering.
if printf 'mobile/ios/project.yml' | "$FILTER" windows >/dev/null 2>&1; then
    echo "FAIL: an unknown platform: want a failure" >&2
    FAILURES=$((FAILURES + 1))
fi

# Given a base, the script lists the changes itself and compares the types
# the API generates for the platform on each side, so only Go changes the
# app sees count. A stand-in generator writes each Go type as Swift, and
# each but SwiftOnly as Kotlin.
REPO=$(mktemp -d)
trap 'rm -rf "$REPO"' EXIT
(
    cd "$REPO"
    git init -q -b master .
    git config user.email test@example.com
    git config user.name test
    git config commit.gpgsign false
    mkdir -p pkg/books bin
    cat >bin/apptypes <<'EOF'
#!/usr/bin/env bash
# Writes the types of pkg/books/types.go as the Swift and Kotlin output.
set -euo pipefail
swift="" kotlin=""
while [ $# -gt 0 ]; do
    case "$1" in
        -swift) swift="$2"; shift 2 ;;
        -kotlin) kotlin="$2"; shift 2 ;;
        *) shift ;;
    esac
done
mkdir -p "$swift" "$kotlin"
{ grep '^type ' pkg/books/types.go; grep '^go ' go.mod; } >"$swift/Books.swift"
{ grep '^type ' pkg/books/types.go | grep -v SwiftOnly || true; grep '^go ' go.mod; } >"$kotlin/Books.kt"
EOF
    chmod +x bin/apptypes
    printf 'package books\n\ntype Book struct{}\n' >pkg/books/types.go
    printf 'package books\n\nfunc List() {}\n' >pkg/books/service.go
    printf 'module example.com/books\n\ngo 1.25\n' >go.mod
    mkdir -p app/assets/fonts
    printf 'font\n' >app/assets/fonts/Literata.woff2
    git add -A
    git commit -q -m base
    git tag base
    printf 'package books\n\nfunc List() { _ = 1 }\n' >pkg/books/service.go
    git commit -q -am "server only"
    git tag server
    printf 'package books\n\ntype Book struct{}\n\ntype Series struct{}\n' >pkg/books/types.go
    git commit -q -am "a new type"
    git tag types
    printf 'package books\n\ntype Book struct{}\n\ntype Series struct{}\n\ntype SwiftOnly struct{}\n' >pkg/books/types.go
    git commit -q -am "a type only Swift has"
    git tag swift-only
    printf 'module example.com/books\n\ngo 1.26\n' >go.mod
    git commit -q -am "a newer Go"
    git tag gomod
    mkdir -p app/vendor
    git mv app/assets/fonts/Literata.woff2 app/vendor/Literata.woff2
    git commit -q -m "a font moved out of the bundle"
    git tag moved
    git tag accented-base
    printf 'font\n' >"app/assets/fonts/Café.woff2"
    git add -A
    git commit -q -m "a font with an accent"
    git tag accented
    printf 'font\n' >'app/assets/fonts/Caf"e.woff2'
    git add -A
    git commit -q -m "a font with a quote"
)
check() {
    local platform="$1" want="$2" label="$3" base="$4" head="$5" got
    got=$(cd "$REPO" && git checkout -q "$head" &&
        UPLOAD_APPTYPES="$REPO/bin/apptypes" "$FILTER" "$platform" "$base")
    if [[ "$got" != "$want" ]]; then
        echo "FAIL: $platform: $label: want $want, got $got" >&2
        FAILURES=$((FAILURES + 1))
    fi
}
for platform in ios android; do
    check "$platform" false "Go that generates the same types" base server
    check "$platform" true "Go that generates new types" server types
    check "$platform" true "Go modules that generate new types" swift-only gomod
    check "$platform" true "a rename out of a bundled folder" gomod moved
    check "$platform" true "a name with an accent" accented-base accented
    check "$platform" true "a name with a quote" accented master
done
check ios true "Go that generates new Swift alone" types swift-only
check android false "Go that generates new Swift alone" types swift-only

# A generator that fails on either side fails the script, rather than
# reading as a change or no change. The head is generated in the clone
# itself, the base in a worktree beside it.
clone=$(cd "$REPO" && pwd -P)
for side in clone worktree; do
    # shellcheck disable=SC2016 # Expanded by the stand-in when it runs.
    if [ "$side" = clone ]; then fails='[ "$(pwd -P)" != "$CLONE" ]'; else fails='[ "$(pwd -P)" = "$CLONE" ]'; fi
    printf '#!/usr/bin/env bash\n%s || exit 1\nexec "%s" "$@"\n' "$fails" "$REPO/bin/apptypes" >"$REPO/bin/fails-in-$side"
    chmod +x "$REPO/bin/fails-in-$side"
    if got=$(cd "$REPO" && git checkout -q types &&
        CLONE="$clone" UPLOAD_APPTYPES="$REPO/bin/fails-in-$side" "$FILTER" ios server 2>/dev/null); then
        echo "FAIL: a generator failing in the $side: want a failure, got $got" >&2
        FAILURES=$((FAILURES + 1))
    fi
done

# A base this clone doesn't have, such as one a force push dropped, builds
# rather than skipping a build that was needed.
check ios true "an unknown base" 0000000000000000000000000000000000000000 master
check android true "an unknown base" 0000000000000000000000000000000000000000 master

if [[ $FAILURES -gt 0 ]]; then
    echo "$FAILURES failure(s)" >&2
    exit 1
fi
echo "upload-changes: all tests passed"
