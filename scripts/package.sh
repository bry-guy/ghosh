#!/bin/sh
# Packs dist/ for a release: for each system an archive with its ghosh, and
# beside it the builds for the hosts it may connect to.
set -eu
cd "$(dirname "$0")/../dist"
rm -rf pack ./*.tar.gz
for t in linux-amd64 linux-arm64 darwin-arm64 darwin-amd64; do
  case $t in linux-*) os=Linux ;; *) os=Darwin ;; esac
  case $t in *-amd64) arch=x86_64 ;; *) arch=arm64 ;; esac
  mkdir -p "pack/$t"
  cp ghosh-linux-amd64 ghosh-linux-arm64 ghosh-darwin-arm64 ghosh-darwin-amd64 ../LICENSE "pack/$t/"
  mv "pack/$t/ghosh-$t" "pack/$t/ghosh"
  tar -C "pack/$t" -czf "ghosh_${os}_$arch.tar.gz" .
done
rm -rf pack
sha256sum ghosh_*.tar.gz > checksums.txt
