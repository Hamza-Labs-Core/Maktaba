---
schema: 1
kind: pr
pr: 1825
title: The Mac app's PostgreSQL 18 retries open() on EINTR instead of PANICking
date: 2026-11-30
session: 7529e64d-587c-47c8-84b6-92b183a04bd7
agent: claude-code
---

## What happened
- The live home (v0.3.170, macOS 27.0.1, 96 GB, data on an external APFS SSD) had its bundled
  PostgreSQL 18.7 PANIC twice on 2026-11-30, at 06:46:13 and 06:50:47: `could not open file
  "pg_wal/…": Interrupted system call`, after relation opens failed with the same EINTR. Every
  client then saw "the database system is in recovery mode".
- `kern.num_vnodes` on that Mac read 263168 of `kern.maxvnodes` 263168: the vnode table at its
  cap, the condition of the upstream report. An open() that must wait for a vnode to be
  reclaimed can be interrupted. 18.7's `BasicOpenFilePerm()` retries only EMFILE and ENFILE.
- Upstream: bug #16827 and an August 2026 pgsql-hackers patch (`pg_open()`), not committed to
  any branch: REL_18_STABLE's fd.c has no such commit.
- #1825: `payload.sh` builds `postgres-18/bin/postgres` from the pinned 18.7 source
  (`postgres-server.sh`) with `postgres-patches/18-0001-retry-open-on-eintr.patch`, a backend-only
  backport whose retry stops after 1000 interrupted attempts. The build uses the theseus-rs
  binary's configure flags (without LLVM and Python) and prefix, and stops unless `pg_config.h`
  and the loaded libraries match it. The other programs stay theseus-rs's.
- `TestRealOpenEINTR` in mac-app CI runs the payload's server under an interposed open() that
  returns EINTR three times in a row on `pg_wal/` and `base/` paths. CI: the patched server
  survived 246 interrupted WAL opens and 2109 relation opens. The theseus-rs binary, as the
  control, failed to start, or PANICked on `pg_wal/000000010000000000000001` once up.
- First CI run (46373116011): `lint / repo` failed on two `| head` pipes
  (`test_no_head_pipes.py`), fixed in 0bd39ee2f. Merged as c03fe5ae1.

## What we learned
- **The theseus-rs archives carry what is needed to rebuild one binary as a drop-in:**
  `source-input.json` names the tag, `pg_config --configure` the flags, `include/pg_config.h` the
  ABI to compare. Homebrew's icu4c@79, libxml2 and libxslt give the headers.
- **A parallel `make -C src/backend` races the generated headers and libpgport/libpgcommon.**
  Build `generated-headers`, `src/port` and `src/common` first.
- **`nm | grep -q` under pipefail fails silently** (nm takes SIGPIPE). Count with `grep -c` instead.
- **DYLD interposition is an honest test only on an unsigned or ad hoc payload.** The hardened
  runtime ignores it, and pg_ctl (through /bin/sh, under SIP) drops DYLD_ variables, so the test
  runs postgres directly.
- **Same major, same version string:** an update is a plain restart on the same cluster, with no
  pg_upgrade and no dump.

## Open
- The vnode table on the live Mac stays at its cap. Which process holds the vnodes, and whether
  `kern.maxvnodes` should be raised, is not known.
- `AllocateDir()`'s opendir() can return EINTR the same way. Neither upstream nor this patch
  retries it.
- Linux and Windows payloads keep theseus-rs's server.
