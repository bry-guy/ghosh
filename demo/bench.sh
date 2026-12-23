#!/bin/sh
# Types into each program over simulated links, with and without prediction.
# Usage: demo/bench.sh [app...]   Results: demo/out/results.jsonl
# claude and codex run with throwaway homes and fake keys (see demo/apps.sh);
# nothing is submitted, so no model is called.
set -u
root=$(cd "$(dirname "$0")/.." && pwd)
out=$root/demo/out; mkdir -p "$out" "$out/work"; cd "$out/work"
. "$root/demo/apps.sh"
for app in ${@:-bash nvim pi claude codex}; do
  for link in "-rtt 50ms" "-rtt 150ms" "-rtt 300ms" "-rtt 400ms -jitter 50ms -loss 0.05"; do
    for mode in "-no-predict" ""; do
      app_setup=$(setup "$app")
      # shellcheck disable=SC2086
      timeout 120 "$root/bin/lagbench" -json -app "$app" $link $mode -setup "$app_setup" -- "$root/demo/apps.sh" "$app" \
        >> "$out/results.jsonl" 2>> "$out/errors.log" || echo "failed: $app $link $mode" >&2
    done
  done
done
