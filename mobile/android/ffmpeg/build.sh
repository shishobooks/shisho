#!/usr/bin/env bash
# Builds what the :ffmpeg module packages, so the app plays ALAC, which stock
# Android can't decode: FFmpeg with only its ALAC decoder, for each ABI the app
# ships, and Media3's FFmpeg extension, which Google doesn't publish, from the
# Media3 release the app uses (its Java classes and its JNI wrapper).
#
# Every source is pinned here and checked by its SHA-256, and nothing built is
# committed. The result goes into the user's cache folder, under a key made
# from this file, so worktrees and CI build it once per change to this file;
# a symlink, prebuilt (gitignored), points the module at it.
#
#   build.sh         build it unless it's cached, then link prebuilt to it
#   build.sh --key   print the cache key
#   build.sh --dir   print the cached build's folder
#
# Building needs the NDK below, which it installs with sdkmanager when it's
# missing, and make and a C compiler for the host. A cold build takes a minute
# or two; a cached one, a moment.
#
# Licensing: FFmpeg is LGPL 2.1 or later unless it's configured with GPL or
# nonfree parts, which this never does (and checks after configuring). The
# LGPL lets a closed or differently licensed app use the library as long as
# its users can swap in a version of their own, so FFmpeg is linked
# dynamically: libavcodec, libavutil, and libswresample are separate shared
# libraries in the APK, rather than linked statically into the JNI wrapper as
# Media3's own instructions do. The license and a notice saying where the
# source is ship in the app's assets, under licenses/ffmpeg.
set -euo pipefail

FFMPEG_VERSION=8.1.4
# Also checked against FFmpeg's release signing key (FCF986EA15E6E293A5644F10B4322F04D67658D8)
# when it was pinned.
FFMPEG_SHA256=8155bdaf6640bfcec206d543a152832d1737a225eb64edf7d9e4f912f0f04bac

# Must match media3 in gradle/libs.versions.toml, which the module checks.
MEDIA3_VERSION=1.11.1
# The commit the release's tag points at.
MEDIA3_COMMIT=8c6678b657ede1e7883fc164ef73ed483c7796c3
MEDIA3_FILES=(
  "proguard-rules.txt 49b9ae90e4409e8cf12ee555ef308c92cb56516bb767e13b34cd051e3c9cd982"
  "src/main/jni/ffmpeg_jni.cc 68e6919f91cf810a86ee44ca8d045e60df2e45b31a75ed2985b8100043e4ad4b"
  "src/main/java/androidx/media3/decoder/ffmpeg/ExperimentalFfmpegVideoRenderer.java a1c90e367beaf5f72b58103e066f7ed6cfa5015f2b2975079dcf27d4db8711ab"
  "src/main/java/androidx/media3/decoder/ffmpeg/FfmpegAudioDecoder.java 64b5ff45fd9f60b6775d542bda141698e5d32cacdd04ddd96141e86f2c0a51f8"
  "src/main/java/androidx/media3/decoder/ffmpeg/FfmpegAudioRenderer.java 230bcaef26ddd233f7f2ac0cdd7a5896d98e7d8dd8d4c9b2ea1942c483b05c48"
  "src/main/java/androidx/media3/decoder/ffmpeg/FfmpegDecoderException.java 9e73968d0802b2d7f8add911ec4dc5a6e621777e997eca74332e173c5463ad7a"
  "src/main/java/androidx/media3/decoder/ffmpeg/FfmpegLibrary.java a0843232be53210aefe97d8bc0a0268ac781cc7ce72e2d47bf42cd07f8048880"
  "src/main/java/androidx/media3/decoder/ffmpeg/package-info.java 1d75d02151fcec7a1c0036ee4a216e885ae91e1f85e8c9ddfbd72b4def6709be"
)

# The NDK that GitHub's Ubuntu runners have installed, so CI needn't fetch it.
# The app's own native build (app/build.gradle.kts) reads it from here, so
# one NDK builds everything the app ships.
NDK_VERSION=29.0.14206865
# The app's minSdk.
MIN_SDK=29
ABIS=(arm64-v8a armeabi-v7a x86_64 x86)

CONFIGURE_FLAGS=(
  --target-os=android
  --enable-cross-compile
  --enable-shared
  --disable-static
  --enable-pic
  --disable-autodetect
  --disable-everything
  --disable-programs
  --disable-doc
  --disable-avdevice
  --disable-avformat
  --disable-avfilter
  --disable-swscale
  --enable-swresample
  --enable-decoder=alac
  # Google Play requires native libraries aligned for 16 KB pages.
  --extra-ldflags=-Wl,-z,max-page-size=16384
)

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

sha256() {
  if command -v sha256sum >/dev/null; then sha256sum "$1"; else shasum -a 256 "$1"; fi | cut -d' ' -f1
}

# The module computes the same key to tell whether prebuilt is current.
key=$(sha256 "$here/build.sh" | cut -c1-16)
if [ "$(uname -s)" = Darwin ]; then
  cache="$HOME/Library/Caches/shisho-android-ffmpeg"
else
  cache="${XDG_CACHE_HOME:-$HOME/.cache}/shisho-android-ffmpeg"
fi
out="$cache/$key"

case "${1:-}" in
  --key) echo "$key"; exit 0 ;;
  --dir) echo "$out"; exit 0 ;;
  "") ;;
  *) echo "usage: build.sh [--key | --dir]" >&2; exit 2 ;;
esac

link() {
  ln -sfn "$out" "$here/prebuilt"
  # Marks it used, for the pruning below.
  touch "$out"
}

if [ -f "$out/key" ]; then
  link
  exit 0
fi

# The SDK: a gitignored local.properties, then ANDROID_HOME, as Gradle finds it.
sdk=$(sed -n 's/^ *sdk\.dir *= *//p' "$here/../local.properties" 2>/dev/null | tail -1 | sed 's/\\\(.\)/\1/g' || true)
sdk=${sdk:-${ANDROID_HOME:-}}
if [ -z "$sdk" ]; then
  echo "Set ANDROID_HOME to the Android SDK to build FFmpeg (mise sets it from where Android Studio puts it)" >&2
  exit 1
fi
ndk="$sdk/ndk/$NDK_VERSION"
if [ ! -d "$ndk" ]; then
  sdkmanager="$sdk/cmdline-tools/latest/bin/sdkmanager"
  if [ ! -x "$sdkmanager" ]; then
    echo "FFmpeg needs the Android NDK $NDK_VERSION: install it in Android Studio's SDK Manager, or with sdkmanager \"ndk;$NDK_VERSION\"" >&2
    exit 1
  fi
  echo "Installing the Android NDK $NDK_VERSION to build FFmpeg"
  # yes ends on a broken pipe, which pipefail would count as a failure.
  { yes || true; } | "$sdkmanager" --install "ndk;$NDK_VERSION" >/dev/null
  [ -d "$ndk" ] || { echo "sdkmanager didn't install the NDK $NDK_VERSION" >&2; exit 1; }
fi
case "$(uname -s)" in
  Darwin) host=darwin-x86_64 ;;
  Linux) host=linux-x86_64 ;;
  *) echo "Building FFmpeg needs macOS or Linux" >&2; exit 1 ;;
esac
toolchain="$ndk/toolchains/llvm/prebuilt/$host/bin"
jobs=$(nproc 2>/dev/null || sysctl -n hw.ncpu 2>/dev/null || echo 4)

echo "Building FFmpeg $FFMPEG_VERSION's ALAC decoder and Media3 $MEDIA3_VERSION's FFmpeg extension (once per change to ffmpeg/build.sh)"
mkdir -p "$cache"
work=$(mktemp -d "$cache/build.XXXXXX")
trap 'rm -rf "$work"' EXIT

fetch() { # url, sha256, destination
  curl -fsSL --retry 3 "$1" -o "$3"
  local got
  got=$(sha256 "$3")
  if [ "$got" != "$2" ]; then
    echo "$1 has SHA-256 $got, not the pinned $2" >&2
    exit 1
  fi
}

fetch "https://ffmpeg.org/releases/ffmpeg-$FFMPEG_VERSION.tar.xz" "$FFMPEG_SHA256" "$work/ffmpeg.tar.xz"
tar -xf "$work/ffmpeg.tar.xz" -C "$work"
src="$work/ffmpeg-$FFMPEG_VERSION"
for entry in "${MEDIA3_FILES[@]}"; do
  path=${entry% *}
  mkdir -p "$work/media3/$(dirname "$path")"
  fetch "https://raw.githubusercontent.com/androidx/media/$MEDIA3_COMMIT/libraries/decoder_ffmpeg/$path" "${entry#* }" "$work/media3/$path"
done

stage="$work/stage"
mkdir -p "$stage"

build_abi() { # abi
  local abi=$1 triple arch cpu extra=()
  case "$abi" in
    arm64-v8a) triple=aarch64-linux-android arch=aarch64 cpu=armv8-a ;;
    armeabi-v7a) triple=armv7a-linux-androideabi arch=arm cpu=armv7-a
      extra=(--extra-cflags="-march=armv7-a -mfloat-abi=softfp") ;;
    # As Media3 builds them: their assembly needs nasm.
    x86_64) triple=x86_64-linux-android arch=x86_64 cpu=x86-64 extra=(--disable-asm) ;;
    x86) triple=i686-linux-android arch=x86 cpu=i686 extra=(--disable-asm) ;;
  esac
  local cc="$toolchain/$triple$MIN_SDK-clang"
  local build="$work/build-$abi" prefix="$work/install-$abi"
  mkdir -p "$build"
  (
    cd "$build"
    "$src/configure" \
      --prefix="$prefix" \
      --arch="$arch" \
      --cpu="$cpu" \
      --cc="$cc" \
      --cxx="$cc++" \
      --nm="$toolchain/llvm-nm" \
      --ar="$toolchain/llvm-ar" \
      --ranlib="$toolchain/llvm-ranlib" \
      --strip="$toolchain/llvm-strip" \
      "${CONFIGURE_FLAGS[@]}" ${extra[@]+"${extra[@]}"}
    # The guarantee the notice makes: no GPL or nonfree parts.
    grep -q '^#define FFMPEG_LICENSE "LGPL version 2.1 or later"$' config.h || {
      echo "FFmpeg isn't configured as LGPL 2.1 or later:" >&2
      grep FFMPEG_LICENSE config.h >&2
      exit 1
    }
    make -j"$jobs"
    make install-libs install-headers
  )
  local libs="$stage/jniLibs/$abi"
  mkdir -p "$libs"
  # Built as Media3's CMakeLists.txt builds it, but against the shared
  # libraries; libc++ is linked statically, so the app needn't ship its own.
  "$cc++" -shared -fPIC -O2 -std=c++11 -fvisibility=hidden -fvisibility-inlines-hidden \
    -I"$prefix/include" "$work/media3/src/main/jni/ffmpeg_jni.cc" \
    -L"$prefix/lib" -lswresample -lavcodec -lavutil -landroid -llog \
    -static-libstdc++ -Wl,-z,max-page-size=16384 -Wl,--no-undefined \
    -o "$libs/libffmpegJNI.so"
  local lib
  for lib in avcodec avutil swresample; do
    cp "$prefix/lib/lib$lib.so" "$libs/"
  done
  "$toolchain/llvm-strip" --strip-unneeded "$libs"/*.so
}

# Each ABI builds in its own folder, all at once: configure runs on one core.
pids=()
for abi in "${ABIS[@]}"; do
  build_abi "$abi" >"$work/$abi.log" 2>&1 &
  pids+=($!)
done
failed=0
for i in "${!ABIS[@]}"; do
  if ! wait "${pids[$i]}"; then
    echo "Building FFmpeg for ${ABIS[$i]} failed; the end of its log:" >&2
    tail -40 "$work/${ABIS[$i]}.log" >&2
    failed=1
  fi
done
[ "$failed" = 0 ] || exit 1

mkdir -p "$stage/java"
cp -R "$work/media3/src/main/java/." "$stage/java/"
cp "$work/media3/proguard-rules.txt" "$stage/"

licenses="$stage/assets/licenses/ffmpeg"
mkdir -p "$licenses"
cp "$src/COPYING.LGPLv2.1" "$licenses/"
cat >"$licenses/NOTICE" <<EOF
This app includes FFmpeg $FFMPEG_VERSION (https://ffmpeg.org), copyright the
FFmpeg developers, licensed under the GNU Lesser General Public License version
2.1 or later, whose text is in COPYING.LGPLv2.1 beside this file.

Only FFmpeg's ALAC decoder is built, configured without GPL or nonfree parts
(${CONFIGURE_FLAGS[*]}). It is linked dynamically: libavcodec.so, libavutil.so
and libswresample.so are separate libraries in the app, which a build of your
own can replace.

FFmpeg's source, unmodified:
https://ffmpeg.org/releases/ffmpeg-$FFMPEG_VERSION.tar.xz
(SHA-256 $FFMPEG_SHA256)

The script that builds it is mobile/android/ffmpeg/build.sh in
https://github.com/shishobooks/shisho.

FFmpeg is used through Media3's FFmpeg extension (androidx/media
$MEDIA3_VERSION, libraries/decoder_ffmpeg), licensed under the Apache License
2.0.
EOF

echo "$MEDIA3_VERSION" >"$stage/media3-version"
echo "$key" >"$stage/key"
# Another run may have finished first; either build is as good.
if [ ! -f "$out/key" ]; then
  rm -rf "$out"
  mv "$stage" "$out"
fi
link

# Builds for older versions of this file, unused for a month.
find "$cache" -mindepth 1 -maxdepth 1 -type d ! -name "$key" ! -name 'build.*' -mtime +30 -exec rm -rf {} + 2>/dev/null || true
echo "Built FFmpeg into $out"
