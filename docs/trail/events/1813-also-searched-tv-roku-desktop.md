---
schema: 1
kind: pr
pr: 1813
title: "Android TV, Roku and the Desktop Player show what else a search searched"
date: 2026-11-30
session: aa4f6da6-177c-478d-81fa-7ab103e7cac3
agent: claude-code
---

## What happened
- Story 5.8 (#1810) translates a search's query once and also searches the translation. The web,
  Android Player and Apple Player showed the line "Also searched: …" / «بحثنا أيضًا عن: …». #1813
  adds it to Android TV (the shared core `SearchModel`), the Desktop Player (its own model) and
  Roku (`source/search.brs`, hidden on the AI mode tab), with tests on each and the 5.8 plan
  marking them done.
- The branch was built on #1810's branch while #1810 was open. After #1810 merged, a rebase onto
  main dropped #1810's commits cleanly and left the one commit.

## What we learned
- A delegate's branch stays checked out in its own worktree after the delegate ends. A second
  `git worktree add` of the same branch fails, so rebase it in the worktree that holds it.
- The end-to-end app run (#1814) used the bundled `server/postgres/` first, which is
  PostgreSQL 16 without `pg_textsearch`. There, stemmed search silently never runs, so a branch
  stack for app tests must use `server/postgres-18/` with `pg_textsearch` preloaded, as homes do.

## Keep doing
- Build a follow-up on its prerequisite's branch while the prerequisite is in CI, then rebase
  it onto main once that merges, instead of waiting to start.
