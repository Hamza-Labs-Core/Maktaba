---
schema: 1
kind: incident
title: "v0.3.176's release stopped when GitHub kept an upload it had answered with a 504, and the next try was refused as already there"
date: 2026-11-30
session: 22950dd1-d653-434c-af7e-1a11024cfbfa
agent: claude-code
prs: [1851]
---

## What happened
- **release.yml run 46455984560, "sign + publish release":** `gh release upload v0.3.176 …
  --clobber` got `HTTP 504` on `runtime.ml-0.3.176-linux-arm64.tar.zst.part2` (about 1 GB).
  gh-retry.sh treated it as transient and tried again.
- **The next try got `HTTP 422 … ReleaseAsset.name already exists`.** GitHub had kept the file
  despite the 504, and `--clobber` did not remove it: it was a `starter` asset, or it was made
  between gh's look and its upload. A 4xx is never retried, so the step failed and nothing
  published the draft. desktop-release.yml's last check then failed with `release not found`.
- **Fix (#1851):** release-assets.sh uploads one file per call. On a draft, a 422 that says the
  name already exists has its asset looked up by name, deleted (`starter` or `uploaded`, since
  neither can be trusted after a 504) and uploaded again. The new copy must be `uploaded` at the
  file's size. A published release's asset is never deleted: the step fails. `publish` counts
  only `uploaded` assets, so a `starter` one never completes a draft.

## What we learned
- **A 504 on a GitHub upload does not mean the file was not kept.** The REST assets list shows
  `starter` assets that `--clobber` misses.

## Open
- v0.3.176's draft still has to be finished by a re-run of its release job once #1851 is on
  main (the release session's call; no tag or dispatch was done here).
