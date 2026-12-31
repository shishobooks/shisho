#!/bin/bash
# Disposable host experiment. Nothing is flashed to a reader.
set -euo pipefail
cd "$(dirname "$0")/../.."
probe=tools/pocketprototype
out=$(mktemp -d)
echo "Results in $out"
source_dir=$(mktemp -d)
trap 'rm -rf "$source_dir"' EXIT
fetch_source() {
  mkdir -p "$source_dir/$1"
  curl -fsSL --retry 2 "https://codeload.github.com/$2/tar.gz/$3" | tar xzf - -C "$source_dir/$1" --strip-components=1
}
fetch_source sdk Free-Ink/freeink-sdk f588436f25c226d4d9e9de53ab042d1871a885ac
fetch_source reader crosspoint-reader/crosspoint-reader 67cd59b8ee37008f0d766fd36ee4be4cebf0fb50
mise exec -- go run ./"$probe" "$out"
mise koreader xpointers --file "$out/fixture.epub" > "$out/ko.json"
bash "$probe/crosspoint/build.sh" "$source_dir/reader" "$out/crosspoint"
bash "$probe/freeink/run.sh" "$source_dir/sdk" "$out/fixture.epub" "$out"
mise exec -- go run ./"$probe" "$out" analyze
mise exec -- node "$probe/foliate.mjs" "$out"
mise test:go -- -count=1 -v ./"$probe"
