#!/bin/sh
# The comparison over a real network, with bash and (if the host has it) Neovim.
# Needs only ssh to a Linux host. Installs nothing there and removes what it
# copied. mosh is included if the host has it and UDP 60000-61000 is open.
# Usage: [PORT=22] demo/real.sh user@host [identity file]
set -eu
root=$(cd "$(dirname "$0")/.." && pwd)
os=$(uname -s | tr A-Z a-z); case $(uname -m) in x86_64) arch=amd64 ;; *) arch=arm64 ;; esac
bench=$root/dist/lagbench-$os-$arch ghossh=$root/dist/ghossh-$os-$arch
[ -x "$bench" ] && [ -x "$ghossh" ] || { echo "run scripts/release.sh first" >&2; exit 1; }
addr=${1#*@} port=${PORT:-22} d=$(mktemp -d)
cat > "$d/cfg" <<X
Host bench
 HostName $addr
 User ${1%@*}
 Port $port
 HostKeyAlias bench
 UserKnownHostsFile $d/known
 StrictHostKeyChecking accept-new
 LogLevel ERROR
X
[ $# -lt 2 ] || printf ' IdentityFile %s\n IdentitiesOnly yes\n' "$2" >> "$d/cfg"
host() { ssh -F "$d/cfg" bench "$@"; }
export TERM=xterm-256color
# LogLevel INFO shows a login link, if the host sends one.
had=$(ssh -F "$d/cfg" -o LogLevel=INFO bench 'for f in .cache/ghossh .local/state/ghossh; do [ ! -e "$HOME/$f" ] || echo "$f"; done')
clean() {
  rm='rm -rf /tmp/ghossh-bench'
  for f in .cache/ghossh .local/state/ghossh; do case $had in *$f*) ;; *) rm="$rm \"\$HOME/$f\"" ;; esac; done
  host "$rm" || true
  rm -rf "$d"
}
trap clean EXIT; trap 'exit 1' INT TERM
tar -C "$root/sdk" -cf - nvim | host 'mkdir -p /tmp/ghossh-bench && tar -C /tmp/ghossh-bench -xf - 2>/dev/null'
tools="ssh ghossh-off ghossh" with=
if host 'command -v mosh-server' > /dev/null; then
  tools="ssh mosh-off ghossh-off mosh ghossh"
  mosh-client -c > /dev/null 2>&1 || with="mise x conda:mosh@1.4.0 --"
fi
"$ghossh" --list -F "$d/cfg" bench > /dev/null # installs, so that no run waits for it; stops here if it can't
for app in "bash --norc" "nvim --clean -n --cmd 'set rtp+=/tmp/ghossh-bench/nvim'"; do
  host "command -v ${app%% *}" > /dev/null || { echo "(no ${app%% *} on the host)"; continue; }
  setup=; [ "${app%% *}" = bash ] || setup=i
  for _ in 1 2 3; do for tool in $tools; do
    printf '%-10s' "$tool"
    $with "$bench" -real -edit -rtt 0 -app "${app%% *}" -via "$tool" -setup "$setup" -sshd "$addr:$port" \
      -ssh-config "$d/cfg" -ghossh "$ghossh" ${JSON:+-json} -- "exec $app" || echo "failed"
  done; done
done
