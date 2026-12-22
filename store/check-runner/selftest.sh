#!/usr/bin/env bash
# The isolated runner end to end, on a Linux machine, as store-check-runner.yml runs it (story
# 54.16 T05, T08): a Rust plugin from the template is built, packed and archived, then
# checked by run.sh inside isolate.sh. Its C10 must pass; a source with another line in it, or
# without its dependencies, must not; and what runs isolated reaches no network, no sudo, no
# socket of the machine and no file of the job.
#
#   selftest.sh <mkp>          (needs sudo, rustup, zstd, python3; CI's plugind job runs it)
set -euo pipefail
here="$(cd "$(dirname "$0")" && pwd)"
mkp="$(cd "$(dirname "$1")" && pwd)/$(basename "$1")"
root=/opt/store-check
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

"$here/setup.sh"
sudo install -m 0755 "$mkp" /usr/local/bin/mkp
PATH="$root/rust/bin:$PATH"

cd "$work"
mkp new rust dev.example.selftest p
# comparing strings needs memcmp, which a no_std component gets from the template's config
python3 - p/src/lib.rs <<'PY'
import sys
p = sys.argv[1]
s = open(p, encoding="utf-8").read()
line = "let s = job::job_subject();"
assert line in s, "the template's run changed: update this test"
s = s.replace(line, line + '\n        if s.id == stage || s.id.as_str() < "a" { log::write(log::Level::Info, "same", "{}"); }')
open(p, "w", encoding="utf-8").write(s)
PY
mkp build p
mkp pack p/package "$root/in/package.mkplugin"
mkp source p "$root/in/source.archive"

check() { # <what> <python expression on the report r>
  sudo "$here/isolate.sh" run.sh "$root/in/package.mkplugin" "$root/in/source.archive" "$root/out/report.json"
  python3 -c 'import json,sys; r = json.load(open(sys.argv[1])); assert eval(sys.argv[2]), r; print("ok:", sys.argv[3])' \
    "$root/out/report.json" "$2" "$1"
}
version="$("$here/rust-version.sh")"
check "the template's plugin rebuilds to the same bytes" \
  "r['c8']['result'] == 'pass' and r['c10']['result'] == 'pass' and r['c10']['reproducible'] is True and r['c10']['toolchain'].startswith('rustc $version ')"

# the project's own folder, whose dependencies are not in it
tar -C p --exclude=./target -czf "$root/in/source.archive" .
check "a source without its dependencies does not pass" "r['c10']['result'] == 'warn' and r['c10']['code'] == 'rebuild_offline'"

sed -i 's/"h-{}"/"x-{}"/' p/src/lib.rs
mkp source p "$root/in/source.archive"
check "another source does not pass" "r['c10']['result'] == 'warn' and r['c10']['code'] == 'rebuild_differs'"

# what the plugin's code can reach from in there
sudo SELFTEST_SECRET=leak "$here/isolate.sh" python3 -c '
import os, socket, subprocess
def refused(what, f):
    try:
        f()
    except (OSError, subprocess.CalledProcessError):
        print("ok: refused:", what)
        return
    raise SystemExit("REACHED: " + what)
refused("an address", lambda: socket.create_connection(("1.1.1.1", 443), 3))
refused("a name", lambda: socket.getaddrinfo("example.com", 443))
refused("the resolver", lambda: socket.create_connection(("127.0.0.53", 53), 3))
refused("sudo", lambda: subprocess.run(["sudo", "-n", "true"], check=True, stderr=subprocess.DEVNULL))
refused("writing the runner", lambda: open("/opt/store-check/runner/run.sh", "a"))
assert os.getuid() != 0 and not os.getgroups(), (os.getuid(), os.getgroups())
assert os.listdir("/home") == [] and os.listdir("/run") == [], "the job'"'"'s files or sockets are here"
extra = set(os.environ) - {"PATH", "HOME", "TMPDIR", "LANG", "LC_CTYPE"}
assert not extra, extra
print("ok: no file, socket or variable of the job")
'
