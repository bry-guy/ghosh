#!/usr/bin/env python3
"""A program with a live hint starts another that reads a password, and forgets
to say so (no "-"). What is typed must not show. Usage: demo/password_test.py"""
import os
import pty
import select
import sys
import time

root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
CHILD = r'''
import getpass, os, subprocess, sys, termios, time, tty
if len(sys.argv) > 2:
    getpass.getpass("Password: "); sys.exit()
old = termios.tcgetattr(0); tty.setraw(0)
os.write(1, b"\x1b]7600;?\x1b\\"); os.read(0, 100)
os.write(1, b"\r\n> ab\x1b]7600;" + sys.argv[1].encode() + b"\x1b\\")
time.sleep(1.5)
termios.tcsetattr(0, termios.TCSANOW, old); os.write(1, b"\r\n")
subprocess.run([sys.executable, __file__, "", "child"])
'''
app = "/tmp/ghossh-password-app.py"
with open(app, "w") as f:
    f.write(CHILD)
bad = False
for hint in ("n=0:b=2:w=40", "b=2:w=40", "b=2:w=40:c=r"):
    pid, fd = pty.fork()
    if pid == 0:
        os.execv(root + "/bin/ghossh", ["ghossh", "--local", "--lag", "300ms", "--", sys.executable, app, hint])
    out = b""

    def read(secs):
        global out
        end = time.time() + secs
        while time.time() < end:
            if select.select([fd], [], [], 0.05)[0]:
                try:
                    out += os.read(fd, 65536)
                except OSError:
                    return

    while b"Password" not in out:
        read(0.2)
    read(0.5)
    out = b""
    for c in "QZX":
        os.write(fd, c.encode())
        read(0.05)
    read(0.6)
    leak = [c for c in "QZX" if c.encode() in out]
    print("LEAK" if leak else "ok  ", hint, leak or "")
    bad = bad or bool(leak)
    os.write(fd, b"\r")
    read(1)
    os.close(fd)
os.remove(app)
sys.exit(bad)
