#!/usr/bin/env python3
"""Prints demo/out/results.jsonl as a Markdown table (last run of each case)."""
import json, os

path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "out/results.jsonl")
runs = {}
with open(path) as f:
    for line in f:
        r = json.loads(line)
        runs[r["app"], r["rtt_ms"], r["loss"], r["predict"]] = r
print("| App | Link | Off: p50 / p95 | On: p50 / p95 | Within 16 ms | Taken back | Screen right at end |")
print("|---|---|---:|---:|---:|---:|---|")
for (app, rtt, loss, predict), on in runs.items():
    off = runs.get((app, rtt, loss, False))
    if not predict or not off:
        continue
    link = f"{rtt:.0f} ms" + (f", {loss:.0%} loss" if loss else "")
    print(f"| {app} | {link} | {off['p50_ms']:.0f} / {off['p95_ms']:.0f} ms | {on['p50_ms']:.0f} / {on['p95_ms']:.0f} ms"
          f" | {on['instant']:.0%} | {on['taken_back']} | {'yes' if on['ends_right'] else 'NO'} |")
