#!/usr/bin/env bash
# Runs a command with nothing to reach and nothing to steal (story 54.16 §1: no plugin code
# runs with a network or a secret). As root, after setup.sh:
#
#   sudo isolate.sh run.sh <package> <source> <report.json>
#
# The command runs
#   - in a network namespace of its own, with only its own loopback: no interface leads out,
#     so there is no packet to filter and no DNS (the machine's own network stays as it is:
#     the job still uploads the report afterwards);
#   - as `store-check`, with no capability, no new privilege and no supplementary group: a
#     build script of the plugin's source cannot sudo, use docker or read another process;
#   - without /home (the checkout, the job's token and files) and /run (the sockets of docker,
#     D-Bus and the resolver), each an empty folder here;
#   - in a process namespace of its own: whatever it leaves running dies with it;
#   - with no environment but PATH, HOME and TMPDIR.
set -euo pipefail
root=/opt/store-check
if [ "${1:-}" = --inside ]; then
  shift
  ip link set lo up
  mount -t tmpfs -o mode=0755 tmpfs /home
  mount -t tmpfs -o mode=0755 tmpfs /run
  # (a kernel may list tunnel devices in every namespace: down and with no route, they lead
  # nowhere, so what is checked is that nothing else is up)
  if ip -o link show up | grep -qv ': lo:' || [ -n "$(ip route show)" ]; then
    echo "isolate.sh: this namespace has a way out" >&2
    exit 1
  fi
  home="$(mktemp -d /tmp/store-check-home.XXXXXX)"
  chown store-check "$home"
  cd "$home"
  exec setpriv --reuid=store-check --regid=store-check --clear-groups --no-new-privs \
    --inh-caps=-all --bounding-set=-all \
    env -i PATH="$root/runner:$root/rust/bin:/usr/local/bin:/usr/bin:/bin" HOME="$home" TMPDIR=/tmp LANG=C.UTF-8 "$@"
fi
[ "$(id -u)" = 0 ] || { echo "isolate.sh: run it as root" >&2; exit 1; }
exec unshare --net --mount --ipc --uts --pid --fork --kill-child --mount-proc -- "$0" --inside "$@"
