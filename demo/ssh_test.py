#!/usr/bin/env python3
"""End-to-end check of `ghossh host` against an sshd: install, type, lose the
connection, keep typing, resume, clipboard socket, exit code, reattach.

Usage: [GHOSSH=binary] [FORWARD=127.0.0.1:22] demo/ssh_test.py [ssh options] <host>
FORWARD is something that speaks first on a host that is another machine."""
import fcntl, os, pty, re, select, signal, socket, struct, subprocess, sys, tempfile, termios, threading, time

root = os.path.dirname(os.path.dirname(os.path.abspath(__file__)))
ghossh, where = os.environ.get("GHOSSH", root + "/bin/ghossh"), sys.argv[1:]

# ssh, except while the "down" file exists.
work = tempfile.mkdtemp()
down, wrapper = work + "/down", work + "/ssh"
with open(wrapper, "w") as f:
    f.write(f'#!/bin/sh\n[ -e {down} ] && exit 255\nexec /usr/bin/ssh "$@"\n')
os.chmod(wrapper, 0o755)
os.environ["PATH"] = work + ":" + os.environ["PATH"]

clip = work + "/clip"
srv = socket.socket(socket.AF_UNIX); srv.bind(clip); srv.listen()
def serve():
    while True:
        c, _ = srv.accept()
        c.sendall(b"clip:" + c.recv(100)); c.close()
threading.Thread(target=serve, daemon=True).start()

class Term:
    def __init__(self, *args):
        self.out = b""
        self.pid, self.fd = pty.fork()
        if self.pid == 0:
            os.environ["ORANGEADE_SOCKET"], os.environ["HOME"] = clip, work
            os.execv(ghossh, [ghossh, *args])
        fcntl.ioctl(self.fd, termios.TIOCSWINSZ, struct.pack("HHHH", 24, 90, 0, 0))
    def read(self, secs):
        end = time.time() + secs
        while time.time() < end:
            if select.select([self.fd], [], [], 0.05)[0]:
                try: self.out += os.read(self.fd, 65536)
                except OSError: return
    def until(self, want, secs=15):
        end = time.time() + secs
        while want not in self.out:
            if time.time() > end:
                sys.exit(f"FAIL: no {want!r} in {self.out[-600:]!r}")
            self.read(0.1)
    def send(self, s): os.write(self.fd, s.encode())
    def ssh_pid(self):
        all = subprocess.run(["ps", "-axo", "pid=,ppid=,args="], capture_output=True, text=True).stdout
        return int(re.search(rf"(\d+) +{self.pid} \S*ssh ", all).group(1))

def ok(name, extra=""): print("ok  ", name, extra)

t0 = time.time()
t = Term("-L", "28123:" + os.environ.get("FORWARD", "127.0.0.1:28124"), *where, "bash", "--norc")
t.until(b"$ "); ok("connected", f"{time.time()-t0:.2f}s")
for c in "echo o''ne\r": t.send(c); t.read(0.03)
t.until(b"one\r\n"); ok("typing")

t.send("python3 -c 'import socket,os;s=socket.socket(1);s.connect(os.environ[\"ORANGEADE_SOCKET\"]);s.send(b\"h\"+b\"i\");print(s.recv(99))'\r")
t.until(b"b'clip:hi'"); ok("clipboard socket"); t.read(0.5)

t.out = b""
srv2 = socket.socket(); srv2.setsockopt(socket.SOL_SOCKET, socket.SO_REUSEADDR, 1); srv2.bind(("127.0.0.1", 28124)); srv2.listen()
def greet():
    while True: c, _ = srv2.accept(); c.sendall(b"hi"); c.close()
threading.Thread(target=greet, daemon=True).start()
def forwarded():
    with socket.create_connection(("127.0.0.1", 28123), 3) as c: return len(c.recv(2)) == 2
assert forwarded(); ok("port forwarding")
open(down, "w").close()
os.kill(t.ssh_pid(), signal.SIGKILL)
t.read(0.3)
for c in "echo of''fline":
    t.send(c); t.read(0.03)
t.read(0.3)
plain = re.sub(rb"\x1b\[[0-9;?]*[A-Za-z]", b"", t.out)
assert b"echoof''fline" in plain.replace(b" ", b""), plain  # a space over a blank cell isn't painted
ok("typing shows while offline")
t.send("\r"); t.read(0.3)
assert b"offline" not in t.out
os.remove(down); t0 = time.time(); t.until(b"offline\r\n"); ok("resumed", f"{time.time()-t0:.2f}s after the network came back")
t.read(0.5)
assert t.out.count(b"offline\r\n") == 1, "input was run twice"
ok("exactly once")
assert forwarded(); ok("port forwarding after the resume")

def close(t):  # what a terminal does when its window closes
    os.close(t.fd); os.waitpid(t.pid, 0)
def sessions(): return subprocess.run([ghossh, "--list", *where], capture_output=True, text=True).stdout.split()
def running(what): return subprocess.run(["ssh", *where, f"pgrep -fx '{what}'"], capture_output=True).returncode == 0

t.send("echo before''close\r"); t.until(b"beforeclose\r\n")
with open(work + "/.ghossh", "w") as f: f.write(f"Host other\n  OnWindowClose end\nHost {where[-1]}\n  OnWindowClose keep\n")
os.close(t.fd); os.waitpid(t.pid, 0)  # it read the setting when it started, so this one ends
assert not sessions(); ok("closing the window ends the session")

t = Term(*where, "bash", "--norc"); t.until(b"$ ")
t.send("echo before''close\r"); t.until(b"beforeclose\r\n"); close(t); time.sleep(0.3)
a = Term("--resume", *where); a.until(b"beforeclose"); ok("OnWindowClose keep: reattached with the screen")
os.remove(work + "/.ghossh")

t = Term("--resume", *where); t.until(b"beforeclose")
a.until(b"another window"); _, st = os.waitpid(a.pid, 0); ok("a second window takes over, and the first says so")
t.out = b""; t.send("echo st''ill\r"); t.until(b"still\r\n"); ok("and keeps it")

for guess in "yes", "no":  # only typing that is drawn here shows while offline
    with open(work + "/.ghossh", "w") as f: f.write(f"Host {where[-1]}\n  Guess {guess}\n")
    b = Term(*where, "bash", "--norc"); b.until(b"$ "); b.read(0.5); b.out = b""
    open(down, "w").close(); os.kill(b.ssh_pid(), signal.SIGKILL); b.read(0.3)
    for c in "QZX": b.send(c); b.read(0.05)
    b.read(0.3); shown = all(c in b.out for c in (b"Q", b"Z", b"X")); some = any(c in b.out for c in (b"Q", b"Z", b"X"))
    assert (shown if guess == "yes" else not some), (guess, b.out)
    os.remove(down); b.until(b"QZX" if guess == "no" else b""); b.read(1.5); close(b)
os.remove(work + "/.ghossh"); ok("Guess no: bash isn't guessed at")

b = Term(*where, "sleep 98761"); b.read(1); assert running("sleep 98761")
close(b); time.sleep(0.5); assert not running("sleep 98761"); ok("closing the window ends the program")
b = Term(*where, "sleep 98762"); b.read(1)
open(down, "w").close(); os.kill(b.ssh_pid(), signal.SIGKILL); b.read(0.3); os.close(b.fd); time.sleep(2)
os.remove(down); os.waitpid(b.pid, 0); time.sleep(0.5)
assert not running("sleep 98762"); ok("also when offline for a moment")

t.send("exit 7\r"); t.read(1.5)
_, st = os.waitpid(t.pid, 0)
assert os.waitstatus_to_exitcode(st) == 7, os.waitstatus_to_exitcode(st)
ok("exit code")
assert not sessions(), sessions()
ok("nothing left behind")

t = Term(*where, "sleep 98763"); t.read(1); id = sessions()[0]
files = lambda: subprocess.run(["ssh", *where, f'find "${{XDG_RUNTIME_DIR:-/nowhere}}/ghossh" ~/.local/state/ghossh -name "{id}*" 2>/dev/null'], capture_output=True, text=True).stdout.split()
assert files()
subprocess.run(["ssh", *where, f"pkill -KILL -f '[_]session {id}'"]); t.read(2); os.waitpid(t.pid, 0)
assert not files(), files(); ok("a killed server leaves no files")

r = subprocess.run([ghossh, *where, "cat; echo err >&2; exit 5"], input=b"a\0b", capture_output=True)
assert (r.stdout, r.returncode) == (b"a\0b", 5) and b"err" in r.stderr, r
ok("pipes go through plain ssh")
r = subprocess.run([ghossh, *where[:-1], "-o", "ConnectTimeout=2", "-p", "1", where[-1]], capture_output=True)
assert r.returncode == 255, r
ok("exit code 255 when unreachable")
t = Term(*where[:-1], "-p", "1", where[-1]); t.read(2)
_, st = os.waitpid(t.pid, 0)
assert os.waitstatus_to_exitcode(st) == 255 and t.out.count(b"refused") == 1, t.out
ok("ssh's own error, once")
