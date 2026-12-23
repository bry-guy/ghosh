#!/usr/bin/env python3
"""Checks leh.el in a real terminal: hints while typing, silence while a
password is read or a search runs, and nothing without a reply.

Usage: sdk/emacs/tty_test.py [emacs]"""
import fcntl
import os
import pty
import re
import select
import signal
import struct
import sys
import tempfile
import termios
import time

here = os.path.dirname(os.path.abspath(__file__))
emacs = sys.argv[1] if len(sys.argv) > 1 else "emacs"


class Emacs:
    def __init__(self, reply):
        self.reply = reply
        home = tempfile.mkdtemp()
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            os.environ.update(HOME=home, TERM="xterm-256color")
            os.execvp(emacs, [emacs, "-nw", "-Q", "--eval", "(setq native-comp-jit-compilation nil)",
                              "-l", here + "/leh.el", "-f", "leh-mode", home + "/t.txt"])
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 80, 0, 0))
        for _ in range(20):  # Emacs first waits for answers this test doesn't give
            if "?" in self.read(0.5):
                break
        else:
            sys.exit("FAIL emacs never asked")
        self.read(0.5)

    def read(self, secs):
        """The hints sent in this time."""
        got, end = b"", time.time() + secs
        while time.time() < end:
            if select.select([self.fd], [], [], 0.05)[0]:
                b = os.read(self.fd, 65536)
                got += b
                if self.reply and b"\x1b]7600;?" in b:
                    os.write(self.fd, b"\x1b]7600;v=1\x1b\\")
        return [m.decode() for m in re.findall(rb"\x1b\]7600;([^\x1b]*)\x1b\\", got)]

    def keys(self, s):
        os.write(self.fd, s.encode())
        return self.read(0.5)

    def end(self):
        os.kill(self.pid, signal.SIGKILL)
        os.waitpid(self.pid, 0)


def check(name, ok, got):
    print("ok  " if ok else "FAIL", name, "" if ok else got)
    if not ok:
        sys.exit(1)


e = Emacs(True)
got = e.keys("a")
check("hint while typing", got and got[-1].startswith("b=1:a=0:"), got)
got = e.keys("\x13")
check("off in a search", got == ["-"], got)
check("nothing while searching", e.keys("a") == [], got)
e.keys("\x07")  # the search failed, so this only drops what was not found
got = e.keys("\x07")
check("back after the search", got and got[-1].startswith("b="), got)
got = e.keys("\x1b:") + e.keys('(read-passwd "Pw: ")')
check("hint in the minibuffer", got and got[-1].startswith("b="), got)
got = e.keys("\r")
check("off for a password", got and got[-1] == "-", got)
got = e.keys("s") + e.keys("ecret")
check("nothing while a password is typed", got == [], got)
got = e.keys("\r")
check("back after the password", got and got[-1].startswith("b="), got)
e.end()
e = Emacs(False)
got = e.keys("abc")
check("nothing without a reply", got == [], got)
e.end()
