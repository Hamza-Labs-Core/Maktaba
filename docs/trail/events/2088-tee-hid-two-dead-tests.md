---
schema: 1
kind: pr
pr: 2088
title: A second source for pack files, and two tests that never ran
date: 2026-12-28
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened

- raw.githubusercontent.com answered 503 and failed v0.3.207's Windows packs. A pinned file GitHub does not give now comes from jsDelivr, with the same SHA-256 checked.
- The new test sat at the end of `test_build.sh`, and the job was green while its log said `FAIL` at the first check. The step piped to `tee` without `pipefail`.
- `build.sh` read a catalog it could not parse as a platform with no packs, and passed. It fails now.
- The broadcast edge's rehearsal was dead the same way: it waited for a 404 on `/`, which answers 200. Its 15 checks pass once it starts.

## What we learned

- GitHub's default shell for `run:` is `bash -e` without `pipefail`. `shell: bash` written out, or `set -o pipefail`, is what makes `cmd | tee` fail.
- `done < <(cmd)` hides the command's failure too. Write to a file first and check it.

## Keep doing

- Before merging, read in the job's log that a new test ran, not only that the job is green.

## Open

- `loadtest.yml` and `relay.yml` still pipe to `tee` without `pipefail`; their next lines fail when the output is missing.
