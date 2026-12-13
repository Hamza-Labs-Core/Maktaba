---
schema: 1
kind: pr
pr: 1904
title: "A NAS share is connected and reconnected from the folder picker"
date: 2026-12-13
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
---

## What happened
- The home's NFS mount had dropped. Every library was on it, so the picker showed an empty
  mount point as "No folders inside this one", and the only Remount was on System health.
- #1904 (b5e33e5f5) marks such a folder *Not connected* with Reconnect, remounts by itself
  (30 s refresh, backoff 1 to 30 minutes), and lets an admin add an NFS folder under
  `~/maktaba-network/` (Mac) or `/mnt/maktaba/` (Linux). SMB is guidance only: no password is
  stored.
- Review found that a `.DS_Store` left in the empty mount point stopped the remount. 7b3889b43
  ignores it and Maktaba's own `.maktaba-*.tmp`; the PR's "Not covered" line about it is out
  of date.
- CI then failed three times, none from the feature's own code: a new test on Windows
  (8e9890a5b), new Go advisories and a missing `unzip` (both #1905), and an e2e stack that
  could not bind port 443 on its runner (a rerun passed).

## What we learned
- `resvport` needs root. The NAS accepts an unprivileged `mount_nfs -o rw,nolocks`, so a
  worker that is not root leaves `resvport` out.
- "Operation not permitted" when listing a mounted share from an app on macOS is the privacy
  control on that app. The first guess, that the NAS refused unprivileged mounts, was wrong.
- A remount definition's `local` must start with `/`. On Windows `tmp_path` is `C:/...`, so a
  test that only patches `_platform` to darwin has its definition refused and mounts nothing.

## Keep doing
- Skip on win32 the tests that mount: mounting runs on macOS and Linux only.

## Open
- The feature's tests use fakes: no real NFS mount was made by the new code before the merge.
