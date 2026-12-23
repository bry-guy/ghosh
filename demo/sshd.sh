#!/bin/sh
# Starts a private sshd for the tests: . demo/sshd.sh; ssh -F "$d/cfg" bench
port=${PORT:-2299}
d=$(mktemp -d)
ssh-keygen -q -t ed25519 -N '' -f "$d/host"; ssh-keygen -q -t ed25519 -N '' -f "$d/id"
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
 Port $port
 IdentityFile $d/id
 IdentitiesOnly yes
 StrictHostKeyChecking no
 UserKnownHostsFile /dev/null
 LogLevel ERROR
X
/usr/sbin/sshd -f "$d/sshd" -E "$d/log"; sleep 0.5
