---
schema: 1
kind: incident
title: "The live home's PostgreSQL 18 PANICked twice when macOS interrupted WAL segment opens (EINTR), with the vnode table at its cap and the startup disk full"
date: 2026-11-30
session: 7529e64d-587c-47c8-84b6-92b183a04bd7
agent: claude-code
prs: [1825, 1826]
---

## What happened
- **06:46:13**, right after the update to v0.3.170: eight relation opens failed with
  `Interrupted system call`. At 06:46:13.643 PANIC on `pg_wal/000000010000056900000040`. A
  backend was terminated by signal 6, crash recovery followed, and every client got "the
  database system is in recovery mode".
- **06:50:47.529:** the same PANIC on `pg_wal/00000001000005690000006A`.
- **The machine:** vnode table at 263168 of 263168; swap 8.7/10 GB; about 40 GB compressed; the
  startup disk full. No third-party Endpoint Security clients, and Time Machine excludes the
  data dir.
- **Cause:** PostgreSQL 18.7 does not retry open() on EINTR, which macOS returns from an open()
  that sleeps. Fixed in the bundled server by #1825. The full startup disk and overcommitted
  memory are addressed by #1826.

## What we learned
- **Read `sysctl kern.num_vnodes kern.maxvnodes` when a Mac's file opens fail with EINTR.**
- **A full startup disk on a Mac takes swap away.** The data disk's free space says nothing
  about it.

## Open
- The fix reaches the live home with the next tagged release. Until then the same conditions can
  crash it again.
