#!/usr/bin/env bash
# English dictionary from KOReader's catalog. Local tests only.
set -euo pipefail
bash tools/pocketprototype/desktop/run.sh --build
mkdir -p tmp/pocket/gcide
cd tmp/pocket/gcide
if [[ ! -f gcide.tar.gz ]]; then
  curl -fsSL --retry 2 https://build.koreader.rocks/download/dict/gcide.tar.gz -o gcide.part
  mv gcide.part gcide.tar.gz
fi
echo 'be3c1293e3ebcd9bfbfea24b0a73381def27be665dec4c23c03896d4b42ab7f1  gcide.tar.gz' | shasum -a 256 -c -
tar xzf gcide.tar.gz --strip-components=1 gcide/stardict.{ifo,idx,dict.dz,syn}
