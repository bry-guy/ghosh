#!/bin/sh
# Builds ghossh, and lagbench for demo/real.sh, for every system into dist/. Hosts get the build for theirs
# from beside the ghossh that connects, so keep the files together.
# Usage: scripts/release.sh [os-arch...]
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"; mkdir -p dist
[ $# -gt 0 ] || set -- linux-amd64 linux-arm64 darwin-arm64 darwin-amd64
for t in "$@"; do
  os=${t%-*} arch=${t#*-}
  case $arch in amd64) cpu=x86_64 ;; arm64) cpu=aarch64 ;; esac
  case $os in
    linux) zig=$cpu-linux-musl ld="-linkmode external -extldflags '-static -s'" ;;
    darwin) zig="$cpu-macos.13.0 -L$root/scripts/macos -F$root/scripts/macos" ld="" ;;
  esac
  lib=$root/.cache/libghostty-$t
  scripts/libghostty.sh "$lib" "${zig%% *}"
  for p in ghossh lagbench; do
    GOOS=$os GOARCH=$arch CGO_ENABLED=1 GHOSSH_LIBGHOSTTY=$lib CC="zig cc -target $zig" CXX="zig c++ -target $zig" \
      PKG_CONFIG="$root/scripts/pkg-config" go build -trimpath -tags netgo,osusergo -ldflags "-s -w $ld" -o "dist/$p-$t" "./cmd/$p"
  done
done
ls -l dist
