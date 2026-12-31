#!/usr/bin/env bash
# Source stays in ignored scratch space. No upstream build scripts are run.
set -euo pipefail
src="$PWD/tools/pocketprototype/protocol"
mkdir -p tmp/pocket/sources
cd tmp/pocket/sources
fetch() {
  local name=$1 repo=$2 ref=$3 checksum=$4 include=$5
  if [[ ! -f $name.tgz ]]; then
    curl -fsSL --retry 2 "https://codeload.github.com/$repo/tar.gz/$ref" -o "$name.part"
    mv "$name.part" "$name.tgz"
  fi
  echo "$checksum  $name.tgz" | shasum -a 256 -c -
  mkdir -p "$name"
  if tar --version | grep -q 'GNU tar'; then
    tar xzf "$name.tgz" -C "$name" --strip-components=1 --wildcards "*/$include/*"
  else
    tar xzf "$name.tgz" -C "$name" --strip-components=1 --include="*/$include/*"
  fi
}
fetch json bblanchon/ArduinoJson refs/tags/v7.4.2 681f703dd237f5b7f1dc1d7009a9cf246e88676b349572e73eae9154e8994a55 src
fetch cp crosspoint-reader/crosspoint-reader 67cd59b8ee37008f0d766fd36ee4be4cebf0fb50 d49c0fadafbef5ee7a85804b988c476b6b4ae3aa5814e0a440c2bd84ff45212a lib/KOReaderSync
fetch ci uxjulia/CrossInk 1a79aeb7d328e44574613245a56668b8608ec906 0b5c837df9f5c2d690176603f43627b794379031e7bd5f5a07e8a66cc63d04c5 lib/KOReaderSync
for reader in cp ci; do
  dir=$reader/lib/KOReaderSync
  name=CrossPoint
  if [[ $reader == ci ]]; then name=CrossInk; fi
  # Use the firmware implementations through the single-document PUT.
  # The host supplies includes, credentials, temporary storage and HTTP.
  sed -e '/^#include/d' -e '/^KOReaderSyncClient::Error KOReaderSyncClient::updateProgressBatch/,$d' \
    -e '/^const char\* KOReaderSyncClient::errorString/,$d' "$dir/KOReaderSyncClient.cpp" >"$reader/client.inc"
  c++ -std=c++20 -O1 -D"$reader"_CLIENT -Ijson/src -I"$dir" -I"$reader" "$src/host.cpp" -lcurl -o "$name"
done
