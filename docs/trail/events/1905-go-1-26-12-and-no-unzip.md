---
schema: 1
kind: pr
pr: 1905
title: "Go 1.26.12 and x/net v0.64.0; the Windows build needs no unzip"
date: 2026-12-13
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
---

## What happened
- The CVE gate failed on #1904 for advisories its change had nothing to do with:
  GO-2026-7037, 7039, 7049, 7051 and 7052. b33cd1fa7 moves every `go.mod` toolchain line to
  go1.26.12 and `golang.org/x/net` to v0.64.0; nothing is suppressed.
- The next run failed in `win-app` with exit 127: the runner image `windows-2025-vs2026`
  20261207.335.1 has no `unzip`. eac9fa43c unpacks with `%SystemRoot%\System32\tar.exe`, in
  the workflow and in `tools/release/win-app/payload.sh`, which the release runs too.
- The branch was merged into #1904 before it reached main, so both ran CI at once.

## What we learned
- Windows' own `tar.exe` is bsdtar and reads zip files; Git Bash's `tar` is GNU's and does not.
- `tidy` to x/crypto v0.60.0 adds `golang.org/x/crypto/openpgp v0.1.0-deprecated` as an
  indirect module: upstream split it out.
- `gh run rerun --job` is refused while the run is still in progress.
- Auto-merge is not available on this repository.

## Keep doing
- `tools/security/cve-gate.sh --go-only` checks a Go bump locally before the push.

## Stop doing
- `go build ./...` in `tools/healthcheck` and `tools/test-budget` leaves an untracked binary
  there: do not `git add -A` after it.
