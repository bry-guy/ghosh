#!/bin/sh
# Builds the pinned libghostty-vt static library into .cache/libghostty.
# The pin must match the go.mitchellh.com/libghostty version in go.mod.
set -eu
REV=eab9d18bcf61cf4899616fdc6ece62db7914f26d
root=$(cd "$(dirname "$0")/.." && pwd)
src=$root/.cache/ghostty-src
out=${1:-$root/.cache/libghostty}
target=${2:-}
if [ "$(cat "$out/REV" 2>/dev/null || true)" = "$REV" ]; then exit 0; fi
if [ ! -d "$src/.git" ]; then
  mkdir -p "$src"
  git -C "$src" init -q
  git -C "$src" remote add origin https://github.com/ghostty-org/ghostty.git
fi
git -C "$src" fetch -q --depth 1 origin "$REV"
git -C "$src" checkout -q FETCH_HEAD
cd "$src"
zig build -Demit-lib-vt -Demit-xcframework=false -Doptimize=ReleaseFast -Dcpu=baseline ${target:+-Dtarget=$target} --prefix "$out"
echo "$REV" > "$out/REV"
