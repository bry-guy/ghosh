#!/bin/sh
# Compares real tools over the same bad link: ssh, mosh and ghosh, each with
# its own prediction on and off, and the program run locally.
# ssh and ghosh go through a TCP relay to a private sshd, mosh through a UDP
# relay. Results: demo/out/compare.jsonl; print them with demo/compare.py.
# Programs run side by side, the runs of one program in turn.
# Usage: demo/compare.sh [app...]    Needs mosh: mise install conda:mosh@1.4.0
# ghosh installs itself in ~/.local/bin on this machine, and is removed after.
set -u
root=$(cd "$(dirname "$0")/.." && pwd)
out=$root/demo/out; mkdir -p "$out/work"; cd "$out/work"
. "$root/demo/apps.sh"
export LC_ALL=C.UTF-8 LANG=C.UTF-8 TERM=xterm-256color COLORTERM=truecolor
links=${LINKS:-"-rtt 50ms|-rtt 150ms|-rtt 400ms -jitter 50ms -loss 0.05"}
tools=${TOOLS:-"ssh mosh-off ghosh-off mosh mosh-always ghosh"}

if [ -e "$HOME/.local/bin/ghosh" ]; then echo "~/.local/bin/ghosh exists; move it away first" >&2; exit 1; fi
d=$(mktemp -d)
trap 'kill $(cat "$d/pid"); rm -rf "$d" "$HOME/.local/bin/ghosh"' EXIT
trap 'exit 1' INT TERM
ssh-keygen -q -t ed25519 -N '' -f "$d/host"; ssh-keygen -q -t ed25519 -N '' -f "$d/id"
port=${PORT:-2299}
cat > "$d/sshd" <<X
Port $port
ListenAddress 127.0.0.1
HostKey $d/host
AuthorizedKeysFile $d/id.pub
PidFile $d/pid
StrictModes no
UsePAM no
X
cat > "$d/cfg" <<X
Host bench
 HostName 127.0.0.1
 IdentityFile $d/id
 IdentitiesOnly yes
 StrictHostKeyChecking no
 UserKnownHostsFile /dev/null
 LogLevel ERROR
X
/usr/sbin/sshd -f "$d/sshd" -E "$d/log"; sleep 0.5

run() { # app tool link
  # shellcheck disable=SC2086
  timeout 150 mise x conda:mosh@1.4.0 -- "$root/bin/lagbench" -json -app "$1" -via "$2" $3 -edit -setup "$(setup "$1")" \
    -sshd "127.0.0.1:$port" -ssh-config "$d/cfg" -ghosh "$root/bin/ghosh" -- \
    "cd '$PWD' && PATH='$PATH' COLORTERM=truecolor TERM_PROGRAM= LC_ALL=C.UTF-8 exec '$root/demo/apps.sh' $1" \
    >> "$out/compare.jsonl" 2>> "$out/errors.log" || echo "failed: $1 $2 $3" >&2
}
[ $# -gt 0 ] || set -- nvim emacs pi js bash claude codex agy
jobs=""
for app in "$@"; do
  (
  run "$app" local "-rtt 0ms"
  echo "$links" | tr '|' '\n' | while read -r link; do
    for _ in $(seq "${REPEAT:-3}"); do
      for tool in $tools; do run "$app" "$tool" "$link" < /dev/null; done
    done
  done
  ) & jobs="$jobs $!"
done
# shellcheck disable=SC2086
wait $jobs
