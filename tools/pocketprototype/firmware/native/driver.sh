#!/usr/bin/env bash
set -euo pipefail
display=$1
output=$2
# Retain the pinned driver's normal data paths. Reject transition mode before
# requesting a record. Never import the SDK table header into this project.
sed -e 's|#include "../lut/Uc8279cA4Luts.h"|#include "banks.h"|' \
  -e '/^void Uc8279cA4Driver::loadGray3Lut(/,/^}/c\
void Uc8279cA4Driver::loadGray3Lut(EpdBus\&, bool, bool) { abort(); }
' -e '/^void Uc8279cA4Driver::loadGray3LightenLut(/,/^}/c\
void Uc8279cA4Driver::loadGray3LightenLut(EpdBus\&) { abort(); }
' "$display/src/driver/Uc8279cA4Driver.cpp" >"$output"
