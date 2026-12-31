#!/usr/bin/env bash
# Invoked from the repository root by both local builds.
set -euo pipefail
base="$PWD/tmp/pocket"
rev=f588436f25c226d4d9e9de53ab042d1871a885ac
digest=e1d4f42cb74e87945a339c353c74a3180416a3f9705d9e971a242228316f55cd
mkdir -p "$base"
if [[ ! -f "$base/sdk/.$rev" ]]; then
  if [[ ! -f "$base/sdk.tar.gz" ]]; then
    curl -fsSL "https://codeload.github.com/Free-Ink/freeink-sdk/tar.gz/$rev" -o "$base/sdk.tar.gz.part"
    mv "$base/sdk.tar.gz.part" "$base/sdk.tar.gz"
  fi
  echo "$digest  $base/sdk.tar.gz" | shasum -a 256 -c - >&2
  mkdir -p "$base/sdk"
  tar -xzf "$base/sdk.tar.gz" --strip-components=1 -C "$base/sdk"
  touch "$base/sdk/.$rev"
fi
