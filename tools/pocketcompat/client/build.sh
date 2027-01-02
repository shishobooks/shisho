#!/usr/bin/env bash
# Builds the sync clients of CrossPoint and CrossInk 2.1.0 for this machine,
# into tmp/pocket/compat. Their source is fetched at pinned commits, checked,
# and kept in that ignored folder; none of their build scripts run. host.cpp
# stands in for the firmware around the clients: settings, the SD card, and
# HTTP, which it only sends to loopback.
set -euo pipefail
src="$PWD/tools/pocketcompat/client"
mkdir -p tmp/pocket/compat
cd tmp/pocket/compat
fetch() {
  local name=$1 repo=$2 ref=$3 checksum=$4 include=$5
  # A tarball kept from an earlier pin, or cut short, is fetched again.
  if [[ ! -f $name.tgz ]] || ! echo "$checksum  $name.tgz" | shasum -a 256 -c - >/dev/null 2>&1; then
    curl -fsSL --retry 2 "https://codeload.github.com/$repo/tar.gz/$ref" -o "$name.part"
    mv "$name.part" "$name.tgz"
    echo "$checksum  $name.tgz" | shasum -a 256 -c - >/dev/null
  fi
  rm -rf "$name"
  mkdir -p "$name"
  if tar --version 2>/dev/null | grep -q 'GNU tar'; then
    tar xzf "$name.tgz" -C "$name" --strip-components=1 --wildcards "*/$include/*"
  else
    tar xzf "$name.tgz" -C "$name" --strip-components=1 --include="*/$include/*"
  fi
}
# The commits the 2.1.0 tags name: crosspoint-reader's 2.1.0 and CrossInk's v2.1.0.
# After changing one, run POCKET_UPDATE_FIXTURES=1 mise test:pocket:compat to
# record the requests pkg/koreader's tests replay, and rename the fixtures and
# the tests' version to match.
fetch json bblanchon/ArduinoJson refs/tags/v7.4.2 681f703dd237f5b7f1dc1d7009a9cf246e88676b349572e73eae9154e8994a55 src
fetch cp crosspoint-reader/crosspoint-reader 67cd59b8ee37008f0d766fd36ee4be4cebf0fb50 d49c0fadafbef5ee7a85804b988c476b6b4ae3aa5814e0a440c2bd84ff45212a lib/KOReaderSync
fetch ci uxjulia/CrossInk 1a79aeb7d328e44574613245a56668b8608ec906 0b5c837df9f5c2d690176603f43627b794379031e7bd5f5a07e8a66cc63d04c5 lib/KOReaderSync
for reader in cp ci; do
  dir=$reader/lib/KOReaderSync
  name=CrossPoint
  if [[ $reader == ci ]]; then name=CrossInk; fi
  # The single-document requests as the firmware has them, without the
  # includes, which host.cpp replaces, or the batch and change-feed requests
  # after them, which Shisho doesn't offer.
  sed -e '/^#include/d' -e '/^KOReaderSyncClient::Error KOReaderSyncClient::updateProgressBatch/,$d' \
    -e '/^const char\* KOReaderSyncClient::errorString/,$d' "$dir/KOReaderSyncClient.cpp" >"$reader/client.inc"
  sed -e '/^#include/d' "$dir/KOReaderDocumentId.cpp" >"$reader/document.inc"
  c++ -std=c++20 -O1 -D"$reader"_CLIENT -Ijson/src -I"$dir" -I"$reader" "$src/host.cpp" -lcurl -o "$name"
done
