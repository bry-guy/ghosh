#!/bin/sh
# Packs dist/ for a release: for each system an archive with its ghossh, and
# beside it the builds for the hosts it may connect to.
set -eu
cd "$(dirname "$0")/../dist"
rm -rf pack ./*.tar.gz
for t in linux-amd64 linux-arm64 darwin-arm64 darwin-amd64; do
  case $t in linux-*) os=Linux ;; *) os=Darwin ;; esac
  case $t in *-amd64) arch=x86_64 ;; *) arch=arm64 ;; esac
  mkdir -p "pack/$t"
  cp ghossh-linux-amd64 ghossh-linux-arm64 ghossh-darwin-arm64 ghossh-darwin-amd64 ../LICENSE "pack/$t/"
  mv "pack/$t/ghossh-$t" "pack/$t/ghossh"
  tar -C "pack/$t" -czf "ghossh_${os}_$arch.tar.gz" .
done
rm -rf pack
sha256sum ghossh_*.tar.gz > checksums.txt
