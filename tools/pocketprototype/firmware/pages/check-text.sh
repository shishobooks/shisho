#!/usr/bin/env bash
# Recompute the A4 text trial from the original font and plain passage.
set -euo pipefail
umask 077
book=false
if [[ ${1:-} == --book ]]; then
  [[ $# == 5 ]] || { echo "Pass --book regular.ttf book.epub serial.log italic.ttf" >&2; exit 2; }
  shift
  book=true
fi
if [[ $# != 3 && $# != 4 ]]; then
  echo "Pass the original TrueType font, UTF-8 passage, serial log and optional italic face" >&2
  exit 2
fi
source tools/pocketprototype/sdk.sh
font="$base/sdk/libs/font/FreeInkFont"
src="$PWD/tools/pocketprototype/firmware/pages"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
if "$book"; then
  go run ./tools/pocketprototype/firmware/card/fixture --reference "$2" >"$work/sample.u16"
else
  iconv -f UTF-8 -t UTF-16LE "$2" >"$work/sample.u16"
fi
(
  cd "$work"
  flags=(-O1 -DFREEINK_FONT_ENABLE_AUTOHINT=1 -I"$font/include" -I"$font/third_party/freetype/include")
  cc "${flags[@]}" -c "$font/src/FontAlloc.c" \
    "$font"/src/freetype/ft_{ftbase,ftsystem,ftinit,ftmm,ftdebug,sfnt,truetype,smooth,autofit}.c
  c++ -std=c++17 "${flags[@]}" "$font"/src/{FtFont,Gpos,Gsub}.cpp \
    "$src/check-text.cpp" ./*.o -lz -o check
)
if "$book"; then
  "$work/check" --book "$1" "$work/sample.u16" "$3" "$4"
else
  "$work/check" "$1" "$work/sample.u16" "${@:3}"
fi
