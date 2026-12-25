---
schema: 1
kind: pr
pr: 1844
title: "dbsafe: a rehearsal removes its passfile; the start sweeps the ones left"
date: 2026-11-30
session: 2357451f-416c-40fa-9f7c-26adba5e3598
agent: claude-code
---

## What happened
- The live home's keys dir held 155 `pgpass-maktaba_admin@127.0.0.1-<port>-maktaba_rehearse_<8 hex>`
  files (Oct 28 to Nov 25). Cause: `dbsafe` `rehearse()` ran its migrate with
  `dsn.ProcessEnv(..., config.KeysDir())`, which writes a passfile named after the connections, and
  nothing removed it. The scratch database name is random, so every rehearsal left a new file.
- The same dir also held 6 `pgpass-*-tvheld_<hex>` files. `serve_tvheld_test.go` (`scratchHome`)
  ran the TV slots' env on a developer Mac without `MAKTABA_CONFIG`, so `config.KeysDir()` was the
  real keys dir. The dbsafe pg rig (`newPGRig`) leaked the same way through its rehearsals.
- #1844 (merge 6f0320b8d2ca657911e5939af8511148646502cc): `rehearse()` defers removing the
  `PGPASSFILE` that ProcessEnv returned, only when its base name contains the scratch database
  name. `dbsafe.SweepRehearsePassFiles(dir, 2h, now)` runs at the server's start next to
  `DropScratch`. It removes regular files matching
  `^pgpass-.*-maktaba_rehearse_[0-9a-f]{8}(\+.*)?$` that are older than 2 hours, so the 155 files
  go on the next start. The tvheld files are not rehearsal-owned and stay on disk. Both tests now
  set `MAKTABA_CONFIG` to a temp dir. With the removal commented out, the pg rehearsal test failed
  and found 2 files left.

## What we learned
- `dsn.ProcessEnv` leaves a file on disk. A caller whose connection name is unique per run (a
  random scratch db) must remove the file itself. Shared names are reused and do not pile up.
- A test that builds a child env (supervisor slots, rehearsals, anything calling
  `dsn.ProcessEnv(.., config.KeysDir())`) writes into the developer's real keys dir unless it sets
  `MAKTABA_CONFIG` to a temp dir.

## Keep doing
- Set `t.Setenv("MAKTABA_CONFIG", <tempdir>/server.toml)` in any test that reaches
  `config.KeysDir()`.

## Open
- The 6 `tvheld_` passfiles from earlier test runs are still in the live keys dir. They are
  harmless and can be removed by hand.
