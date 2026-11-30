---
schema: 1
kind: pr
pr: 1830
title: "maktaba.tv: the Messages catalogue sits under Help"
date: 2026-11-30
session: aa4f6da6-177c-478d-81fa-7ab103e7cac3
agent: claude-code
---

## What happened
- The top nav dropped Messages (Download · Help); Help is the current item on every
  `/problems/*` page in both shells. Message pages carry Help › Messages › message, the
  catalogue Help › Messages, help topics Help › topic, each with a `BreadcrumbList`. The Help hub
  gained a Messages section outside the topic filter, and each topic lists the messages the
  registry's existing `help` mapping points at it (the reverse of a message's Help with this).
- No address moved: `/problems/<slug>/` is the RFC 9457 `type` URI released homes and apps
  send (`api/internal/httperror/registry.go`), and a test builds every registry slug at its path
  in both languages.
- The delegate could not render references (Docker Desktop would not start) and handed back
  before CI. Shard 4 of the website quality job failed on 57 references; the parent copied each
  `-actual.png` from the `website-visual-diff-4` artifact over its reference after opening one.
- `changed reference images are listed` then failed twice: the body listed bare file names under
  a plain-text line. It needs the full path, one item a line, each with a reason, under a
  `Reference images:` heading. After the body was fixed, the two failed runs stayed in the
  status rollup until they were re-run.

## What we learned
- Run `python3 tools/ci/reference_images.py --body F --files F` on the body before editing the
  PR; it answers locally in a second.
- A check that fails on the PR body leaves its failed runs in `statusCheckRollup` after an
  `edited` run passes; a fail-closed merge watcher keeps refusing until they are re-run.

## Keep doing
- Open one actual render before committing a batch of CI renders as references.
