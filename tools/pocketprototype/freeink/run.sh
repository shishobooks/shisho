#!/usr/bin/env bash
# For Free-Ink/freeink-sdk at f588436f25c226d4d9e9de53ab042d1871a885ac.
set -euo pipefail
if [[ $# -lt 3 || $# -gt 4 ]]; then
  echo "Usage: bash $0 SDK_ROOT EPUB OUTPUT_DIR [CHAPTER_OFFSET]" >&2
  exit 2
fi
harness="$(cd "$(dirname "$0")" && pwd)"
sdk="$(cd "$1" && pwd)"
build="$(mktemp -d)"
trap 'rm -rf "$build"' EXIT
(
  cd "$sdk/libs/book/FreeInkBook"
  includes=(-Iinclude -Ithird_party/{expat,miniz,libunibreak,pngle,tjpgd,stb}
    -I../../font/FreeInkFont/{include,third_party/stb})
  for file in src/vendor/*.c; do
    cc -O1 -std=c99 "${includes[@]}" -c "$file" -o "$build/$(basename "$file").o"
  done
  c++ -std=c++17 -O1 -Wall -Wextra "${includes[@]}" src/*.cpp \
    src/{epub,text,css,layout,cache,render}/*.cpp ../../font/FreeInkFont/src/TtfFont.cpp \
    "$harness/probe.cpp" "$build"/*.o -o "$build/freeink"
)
mkdir -p "$3"
"$build/freeink" "$sdk/libs/book/FreeInkBook/test/fixtures/fonts/DejaVuSans.ttf" "${@:2}"
