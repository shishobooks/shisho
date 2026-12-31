#!/bin/bash
# Reproduce the published A4 controller image without including any vendor program.
set -euo pipefail
dest="$PWD/tmp/pocket/a4/touch.bin"
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
cd "$work"
curl -fsSL --retry 2 https://github.com/chromanaut/gslx680-lab/releases/download/v0.2.1/gslx680-a4-v0.2.1.tar.gz -o touch.tgz
echo 'b5b6c7614c6af77fb164ff4cdb8e23d7bdbcafd2b29c798939a65ea4b76619cb  touch.tgz' | shasum -a 256 -c -
docker run --rm -i -v "$PWD:/result" debian:bookworm-slim sh -eu <<'BUILD'
apt-get -o Acquire::http::Timeout=8 -o Acquire::Retries=2 -qq update
apt-get -o Acquire::http::Timeout=8 -o Acquire::Retries=2 install -y --no-install-recommends llvm-14 >/dev/null
cd /tmp
tar xzf /result/touch.tgz
cd gslx680-a4-v0.2.1
head -3 LICENSE
llvm-mc-14 -triple=sparc -filetype=obj -I firmware firmware/combined.s -o touch.o
llvm-objcopy-14 -O binary -j .text touch.o touch.text
# Each page has its page number followed by 32 little-endian words.
perl -0777 -ne 'die unless length($_) && length($_) <= 2816 && length($_) % 4 == 0;
  $_ .= "\0" x (2816 - length($_));
  for $page (0..21) {print pack "CV32", $page, unpack "N32", substr($_,128*$page,128)}' touch.text > touch.bin
wc -c touch.bin
echo 'e8bb0a02196e87552b1972ec6edb425032e7e41e27b14cc7e46de3879b525e32  touch.bin' | sha256sum -c -
cp touch.bin /result/
BUILD
mkdir -p "$(dirname "$dest")"
install -m 600 touch.bin "$dest"
