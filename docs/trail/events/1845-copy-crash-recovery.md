---
schema: 1
kind: pr
pr: 1845
title: "After the home's Postgres crashed, its machine's copy rebuilt the whole 134 GB database, and its table copies stalled mid-COPY for hours"
date: 2026-11-30
session: 2357451f-416c-40fa-9f7c-26adba5e3598
agent: claude-code
---

## What happened
- **06:46 and 06:50 (home's local time):** the live home's PostgreSQL 18 PANICked twice
  (EINTR, see d20261130-postgres-eintr-panic and #1825).
- **06:50:25:** the full machine (windows-pc) subscribed anew, reporting "the home's changes
  keep failing to apply". Its error streak ended only once the copy followed again. So an error
  early in a first copy, or a crash's handful of errors, counted ten minutes later as a copy
  that cannot follow, and the whole database was copied again.
- **About 07:45:** 153 of 178 tables were copied. In 7 of the last 8 table COPYs, the walsender
  had sent no bytes in 3 minutes: they were waiting in `ClientWrite` on the machine. The 8
  table-sync slots each held 1.6–10 GB of WAL (pg_wal 10 GB), toward the 20 GB
  `max_slot_wal_keep_size`. `wal_sender_timeout` does not cover a walsender running a COPY, and
  keepalives were answered.
- **By 09:00:** the machine had subscribed anew again (oid 6257067), with 27 of 178 tables
  copied. The earlier sync slots were gone with the old subscription.
- **The fix (#1845, merge e005f77ed):**
  - **On the machine:**
    - An error streak ends after 3 quiet minutes, and errors while the home does not answer do
      not count.
    - A first copy counts as stalled only when no table finishes and no COPY receives anything.
    - A table COPY that receives nothing for 15 minutes has its worker ended, so only that table
      is copied again.
    - The report names each table still syncing and its slot.
  - **On the home, every minute:**
    - A machine's COPY that has sent nothing for 30 minutes is ended, and one whose slot the cap
      lost is ended at once.
    - A table-sync slot that its own machine's report disowns is dropped.
    - On the bundled Postgres the cap is held at no more than half of the data disk's free space
      plus pg_wal.
  - **For the admin:** **Copy details** on the machine's card shows per-table state and WAL per
    slot, with **Repair** (admin only, English and Arabic).

## What we learned
- **A walsender running a table sync's COPY has no timeout of its own.** Only something outside
  Postgres ends one that waits on a reader who never reads.
- **The live "stuck in startup" walsenders were COPYs, not handshakes.** `pg_stat_progress_copy`
  showed which ones still moved.
- **A first copy shorter than the cap allows is required.** On a home writing about 2–10 GB of
  WAL an hour, a 20 GB cap gives a slow machine's largest tables only a few hours.

## Open
- Why the Windows machine stopped reading 7 COPYs at once is unknown: a lock, its disk, or
  Defender scanning the data folder. Copy details now shows each worker's wait event.
- The live home gets the fix with the next tagged release, on both the home and the machine.
