#!/usr/bin/env bash
set -euo pipefail
src="$PWD/tools/pocketprototype/desktop"
source tools/pocketprototype/sdk.sh
if [[ ! -f "$base/sample.epub" || ! -f "$base/fixture.epub" || tools/pocketprototype/main.go -nt "$base/sample.epub" ]]; then
  go run ./tools/pocketprototype "$base"
fi
bin="$base/reader"
flags=()
if command -v sdl2-config >/dev/null; then
  # shellcheck disable=SC2207
  flags=(-DPOCKET_SDL $(sdl2-config --cflags --libs))
elif [[ "${1:-}" != --headless && "${1:-}" != --build ]]; then
  echo "Install SDL2 (brew install sdl2) for the window or use --headless." >&2
  exit 1
fi
extra=()
if command -v pkg-config >/dev/null && pkg-config --exists freetype2; then
  flags+=(-DPOCKET_FREETYPE -DFREEINK_FONT_ENABLE_AUTOHINT=1 -DFREEINK_FONT_ENABLE_NATIVE_HINTING=1 $(pkg-config --cflags --libs freetype2))
  extra=(../../font/FreeInkFont/src/{FtFont,Gpos,Gsub}.cpp)
fi
if [[ ! -x "$bin" || "$src/publication.inc" -nt "$bin" || "$src/family.h" -nt "$bin" || "$src/run.sh" -nt "$bin" || "$src/stardict.h" -nt "$bin" || "$src/panels.inc" -nt "$bin" || "$src/reader.cpp" -nt "$bin" || "$src/../../../pocket/reader/reading.h" -nt "$bin" || "$src/../common/sleep.h" -nt "$bin" || "$base/sdk/.$rev" -nt "$bin" || "$(cat "$base/flags" 2>/dev/null || true)" != "${flags[*]}" ]]; then
  (
    cd "$base/sdk/libs/book/FreeInkBook"
    build="$(mktemp -d)"
    trap 'rm -rf "$build"' EXIT
    includes=(-Iinclude -Ithird_party/{expat,miniz,libunibreak,pngle,tjpgd,stb}
      -I../../font/FreeInkFont/{include,third_party/stb})
    for file in src/vendor/*.c; do
      cc -O2 -std=c99 "${includes[@]}" -c "$file" -o "$build/$(basename "$file").o"
    done
    if (( ${#extra[@]} )); then
      cc -O2 -std=c99 "${includes[@]}" -c ../../font/FreeInkFont/src/FontAlloc.c -o "$build/FontAlloc.o"
    fi
    c++ -std=c++17 -O2 -Wall -Wextra "${includes[@]}" src/*.cpp \
      src/{epub,text,css,layout,cache,render}/*.cpp ../../font/FreeInkFont/src/TtfFont.cpp \
      "${extra[@]}" "$src/reader.cpp" "$build"/*.o -lz "${flags[@]}" -o "$build/reader"
    mv "$build/reader" "$bin"
    echo "${flags[*]}" > "$base/flags"
  )
fi
if [[ "$(uname)" == Darwin && ${#flags[@]} -gt 0 ]]; then
  contents="$base/Shisho Pocket.app/Contents"
  app="$contents/MacOS/Shisho Pocket"
  mkdir -p "$contents/MacOS"
  if [[ "$bin" -nt "$app" || "$src/Info.plist" -nt "$contents/Info.plist" ]]; then
    cp "$src/Info.plist" "$contents/Info.plist"
    cp "$bin" "$app.new"
    mv "$app.new" "$app"
  fi
  if [[ "${1:-}" != --headless ]]; then bin="$app"; fi
fi
[[ "${1:-}" == --build ]] || exec "$bin" "$@"
