#!/usr/bin/env python3
"""Prints a lot over a slow link: every line must arrive once and in order,
and Ctrl-C must still work. Usage: demo/bulk_test.py [lines]"""
import os
import pty
import select
import sys
import time

root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
lines = int(sys.argv[1]) if len(sys.argv) > 1 else 400000


def run(script, until, slow=0.0, act=None):
    pid, fd = pty.fork()
    if pid == 0:
        os.execv(root + "/bin/ghossh", ["ghossh", "--local", "--lag", "100ms", "sh", "-c", script])
    out, tail, start, paced = [], b"", time.time(), 0
    while time.time() - start < 60 and until not in tail:
        if act and time.time() - start > act[0]:
            os.write(fd, act[1])
            act = None
        if select.select([fd], [], [], 0.05)[0]:
            try:
                chunk = os.read(fd, 65536)
                out.append(chunk)
                tail = (tail + chunk)[-200:]
            except OSError:
                break
            if slow:
                paced += len(chunk)
                if paced >= 4096:
                    time.sleep(slow * (paced // 4096))
                    paced %= 4096
    gone, status = 0, 0
    try:
        gone, status = os.waitpid(pid, os.WNOHANG)
        time.sleep(0.2 if until in tail else 0)
    except ChildProcessError:
        pass
    if until not in tail:
        print(f"ended after {time.time() - start:.2f}s, exit status {status if gone else None}, last output {tail!r}")
    return b"".join(out), time.time() - start


def check(name, ok, info=""):
    print("ok  " if ok else "FAIL", name, info)
    if not ok:
        sys.exit(1)


out, secs = run(f"seq {lines}; echo E''ND", b"END")
got = [x for x in out.split() if x.isdigit()]
check("every line, in order", got == [str(i).encode() for i in range(1, lines + 1)], f"{len(got)} lines, {len(out) / secs / 1e6:.0f} MB/s")
out, secs = run(f"seq {lines}; echo E''ND", b"END", slow=0.002)
got = [x for x in out.split() if x.isdigit()]
check("the same to a slow terminal", got == [str(i).encode() for i in range(1, lines + 1)], f"{len(got)} lines")
out, secs = run("trap 'echo STOP''PED; exit' INT; while :; do seq 1000; done", b"STOPPED", slow=0.002, act=(2, b"\x03"))
check("Ctrl-C during a flood", b"STOPPED" in out and secs < 8, f"after {secs - 2:.1f}s")
