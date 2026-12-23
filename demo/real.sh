#!/bin/sh
# The comparison over a real network, with bash and Neovim on a Linux host that
# you can ssh to. mosh needs UDP 60000-61000 open, and is left out if it isn't
# there. Usage: demo/real.sh user@address [identity file]
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
out=$root/demo/out; mkdir -p "$out"; d=$(mktemp -d); trap 'rm -rf "$d"' EXIT
addr=${1#*@}
printf 'Host bench\n HostName %s\n User %s\n StrictHostKeyChecking accept-new\n LogLevel ERROR\n' "$addr" "${1%@*}" > "$d/cfg"
[ $# -lt 2 ] || printf ' IdentityFile %s\n IdentitiesOnly yes\n' "$2" >> "$d/cfg"
export TERM=xterm-256color
tar -C "$root/sdk" -cf - nvim | ssh -F "$d/cfg" bench 'mkdir -p /tmp/ghosh-bench && tar -C /tmp/ghosh-bench -xf -'
tools="ssh ghosh-off ghosh"
! ssh -F "$d/cfg" bench 'command -v mosh-server' > /dev/null || tools="ssh mosh-off ghosh-off mosh ghosh"
for app in "bash --norc" "nvim --clean -n --cmd 'set rtp+=/tmp/ghosh-bench/nvim'"; do
  ssh -F "$d/cfg" bench "command -v ${app%% *}" > /dev/null || { echo "no ${app%% *} on the host" >&2; continue; }
  setup=; [ "${app%% *}" = bash ] || setup=i
  for _ in 1 2 3; do for tool in $tools; do
    timeout 150 mise x conda:mosh@1.4.0 -- "$root/bin/lagbench" -real -edit -rtt 0 -app "${app%% *}" -via "$tool" -setup "$setup" \
      -sshd "$addr:22" -ssh-config "$d/cfg" -ghosh "$root/bin/ghosh" ${JSON:+-json} -- "exec $app" || echo "failed: $tool" >&2
  done; done
done
