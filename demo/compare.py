#!/usr/bin/env python3
"""Prints demo/out/compare.jsonl as Markdown tables; repeated runs are pooled."""
import json
import os
import sys
from collections import defaultdict

HINTS = {"nvim", "pi", "js", "emacs"}  # programs that send Local Echo Hints
path = os.path.join(os.path.dirname(os.path.abspath(__file__)), "out/compare.jsonl")
runs, apps, links = defaultdict(list), [], []
with open(path) as f:
    for line in f:
        r = json.loads(line)
        link = f"{r['rtt_ms']:.0f} ms" + (f", {r['loss']:.0%} loss" if r["loss"] else "")
        runs[r["app"], link, r["via"]].append(r)
        if r["app"] not in apps:
            apps.append(r["app"])
        if r["via"] != "local" and link not in links:
            links.append(link)
apps.sort(key=lambda a: (a not in HINTS, a))


def pool(app, link, via, kind):
    rs = runs.get((app, link, via), [])
    pre = "edit_" if kind == "edit" else ""
    got = sorted(x for r in rs for x in r.get(pre + "latencies_ms") or [])
    return got, sum(r[pre + "keys"] for r in rs)


def delay(app, link, via, kind):
    got, _ = pool(app, link, via, kind)
    return f"{got[len(got) // 2]:.0f} / {got[len(got) * 95 // 100]:.0f}" if got else "–"


def instant(app, link, via, kind):
    got, keys = pool(app, link, via, kind)
    return f"{sum(x <= 16 for x in got) / keys:.0%}" if keys else "–"


def table(title, value, kind, vias, names):
    print(f"\n**{title}**\n\n| Program | Hints | Link | " + " | ".join(names) + " |")
    print("|---|---|---|" + "---:|" * len(names))
    for app in apps:
        for link in links:
            cells = [value(app, link, v, kind) for v in vias]
            print(f"| {app} | {'yes' if app in HINTS else 'no'} | {link} | " + " | ".join(cells) + " |")


draw = (["ssh", "mosh", "ghossh"], ["ssh", "mosh", "ghossh"])
table("Keys drawn within 16 ms, typing", instant, "type", *draw)
table("Keys drawn within 16 ms, editing in the middle", instant, "edit", *draw)
table("Time to draw, typing (p50 / p95 ms)", delay, "type", *draw)
table("Time to draw, editing in the middle (p50 / p95 ms)", delay, "edit", *draw)
table("Time to confirm, typing (p50 / p95 ms)", delay, "type", ["ssh", "mosh-off", "ghossh-off"], ["ssh", "mosh", "ghossh"])

# The README's second table: one link, draw beside round trip.
NAMES = {"nvim": "Neovim", "emacs": "Emacs", "js": "JavaScript example", "claude": "Claude Code", "codex": "Codex"}
print("\n**Draw and round trip at 150 ms, typing (p50 / p95 ms)**\n")
print("| Program | Hints | ssh, both | mosh draw | mosh round trip | ghossh draw | ghossh round trip |")
print("|---|---|---:|---:|---:|---:|---:|")
for app in apps:
    cells = [delay(app, "150 ms", v, "type") for v in ("ssh", "mosh", "mosh-off", "ghossh", "ghossh-off")]
    print(f"| {NAMES.get(app, app)} | {'yes' if app in HINTS else 'no'} | " + " | ".join(cells) + " |")
print("\nLocal, no network (p50 / p95 ms): " + ", ".join(f"{a} {delay(a, '0 ms', 'local', 'type')}" for a in apps))
for (app, link, via), rs in runs.items():
    bad, back = sum(not r["ends_right"] for r in rs), sum(r["taken_back"] for r in rs)
    if bad or back:
        print(f"{app} {link} {via}: text wrong at the end in {bad} of {len(rs)}, taken back {back} times", file=sys.stderr)
