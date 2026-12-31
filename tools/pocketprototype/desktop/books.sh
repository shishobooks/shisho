#!/usr/bin/env bash
set -euo pipefail
bash tools/pocketprototype/desktop/run.sh --build
cd tmp/pocket
mkdir -p books corpus
for id in 11 1342 1513 1661 174 17989 2000 2600 2701 345 84 98; do
  path="books/$id.epub"
  if [[ ! -s "$path" ]]; then
    curl -fsSL --retry 2 "https://www.gutenberg.org/cache/epub/$id/pg$id-images-3.epub" -o "$path.part"
    mv "$path.part" "$path"
  fi
  shasum -a 256 "$path"
  mkdir -p "corpus/$id"
  printf 'export 24\nexport 32\n' | ./reader --headless --file "$path" --state "corpus/$id" >"corpus/$id/state"
done
