---
schema: 1
kind: pr
pr: 1796
title: Unreadable library storage on System health, parked jobs and a Remount button
date: 2026-11-29
session: 6add8972-11d9-4698-a569-99ab1078e57e
agent: claude-code
---

## What happened
- The home's NFS mount (path map `/Volumes/Originals/` to a hand-mounted folder) dropped around
  2026-11-10. The mount point stayed as an empty folder, and every Mac job that opened a file failed as
  `item_permanent` for weeks: about 55,000 thumbnail, 2,800 fingerprint and 850 content_hash jobs. The
  only signal was a `cluster_storage_check_failed` log line every 5 minutes.
- #1796 (merge `99c07e566ee3971a3cec31b3c1fc2f220624616c`) adds:
  - **A System health tile** (Dependencies, kind `storage_check`) for each machine whose storage check
    fails. It names the machine, the path map and each folder's cause: `mount_missing`,
    `empty_mount_point`, `permission` or `files_missing`.
  - **Parking:** a `file_missing`/`permission_denied` failure on a machine whose own check reports the
    library unreadable parks on `dependency:storage:<machine>`. The watchers release the jobs when the
    check reads again.
  - **Remount:** the check learns the NFS mount behind each path-map folder (`nfsstat -m`,
    `/proc/mounts`) into `app_settings` `storage.mounts.<machine>`, and an admin can type one in. The
    button posts to `POST /api/cluster/storage/remount` (admin only, with a role test). The machine's
    own worker claims the request with a compare-and-swap and mounts. It never mounts over files,
    never unmounts, mounts only its own path-map folders, and always adds `nosuid,nodev`.
  - **Where the worker cannot mount** (Linux not root, SMB, Windows), the tile shows the exact,
    shell-quoted command to run.
- The jobs that already failed are not re-queued: they stay `item_permanent` from before the change.

## What we learned
- An empty mount point lists. The old `dependency:share:<root>` probe asked whether the root answers,
  and an empty folder answers. Parking now keys on the machine's own read check, which reads library
  files.
- The home never stopped stages on a failed storage check (only nodes do), so a failed check had no
  effect except the log line.
- The wiki generator reads `openapi.yaml` without decoding YAML quoting. A summary with an apostrophe
  (`'machine''s'`) did not match its Arabic overlay entry, and the wiki check reported the Arabic as
  missing. Summaries without apostrophes avoid it.
- `affected-tests` maps source files to test files by an import graph. New test files that cover old
  modules (`test_storage_parking.py` for `failure_policy.py`) are not linked, and need a
  `No-Test-Change` trailer naming them.
- The Windows cluster job gives `tmp_path` as `C:\...`. A test that builds a POSIX mount definition
  from it is refused before the code under test runs.

## Keep doing
- Re-check a stored definition before turning it into a command, in the API (shown command) and in the
  worker (the mount). A settings row is data, not trusted input.

## Open
- The failed jobs since 2026-11-10 need a re-queue once the mount is back. That is a retry of
  `item_permanent` jobs for the affected stages, not done here.
- The API does not check a remount folder against the machine's path map: only the worker does, and
  the worker is what runs the mount.
