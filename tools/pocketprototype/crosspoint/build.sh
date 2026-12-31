#!/bin/bash
set -euo pipefail
here=$(cd "$(dirname "$0")" && pwd)
source_dir=$(cd "$1" && pwd)
output=$2
if [[ "$output" != /* ]]; then output="$PWD/$output"; fi
build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT
cd "$build"
lib="$source_dir/lib"
flags=(-DXML_CONTEXT_BYTES=0 -DXML_GE=0 -I"$lib/expat")
clang -O2 "${flags[@]}" -c "$lib/expat/"{xmlparse,xmlrole,xmltok}.c
clang++ -O2 -std=c++20 "${flags[@]}" -I"$here/stubs" -I"$source_dir/test/koreader_xpath_resolver/stubs" \
  -I"$lib/KOReaderSync" -I"$lib/Epub" -I"$lib/Utf8" -I"$lib/XmlParserUtils" \
  "$here/main.cpp" "$lib/KOReaderSync/"{ChapterXPathResolver,ProgressMapper}.cpp \
  "$lib/Utf8/Utf8.cpp" "$lib/Epub/Epub/htmlEntities.cpp" *.o -o "$output"
reader="$source_dir/src/activities/reader"
clang++ -O2 -std=c++17 -I"$reader" "$here/timing.cpp" "$reader/ReaderSession.cpp" -o timing
./timing
