---
schema: 1
kind: pr
pr: 1889
title: "Epic 62: Review & correct, Maktaba's own review plugin"
date: 2026-12-08
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
prs: [1890, 1891, 1892, 1893, 1894, 1895, 1896, 1897, 1898, 1899, 1900, 1901]
---

## What happened
- Goal: turn Epic 61's hand-written review pages into a first-party plugin whose job is to
  let people correct transcription mistakes and then start a fix across the library. The ML
  dataset and training commands stay a CLI. The eval set `ar-eval-v1` (2,909 clips, 4.06 h,
  302 videos, 65 libraries) was built on the home first with `ml eval-sample --persist`, and
  is corrected in the plugin's studio and eval screens.
- Decisions made along the way: first-party plugins may do things third-party ones cannot
  (a `[trusted]` manifest table, `x-trusted-only` keys, host operations written in Go).
  Plugin screens are data that the web app draws, so they can hold buttons and forms.
  Removing a plugin never deletes its data and never runs a migration that drops data or
  schema. Deleting is optional, and the Data page lists exactly what would go; that page
  stays after the plugin is removed.
- The spec went through four review rounds (17 defects, then 9, then 8, then 2) before
  building started.
- #1889 (merge 7f1001df5): the spec, README and stories 62.01-62.11.
- #1890 (8d1219d27), 62.01: trusted screens, actions and data in the first-party manifest.
- #1891 (16aebf5f3), 62.02: the screens and actions API, host operations, session scopes.
- #1892 (e92c413aa), 62.03: the review right (`user_rights`, `authz.CanReview`).
- #1893 (0eece0080), 62.04: plugin screens drawn by the web app.
- #1894 (f52c1badb): wasmtime 50.0.4 and serde_json 1.0.157, for RUSTSEC advisories that the
  cve-gate raised on 62.04.
- #1895 (09fa3b333), 62.05: the declared data inventory: count and delete statements per
  category, a preview, a confirm token, batched keyset deletes under the plugin's role.
- #1896 (6deb17e79), 62.06: itemised data for every plugin; purge on removal is refused
  (409 `plugin_delete_itemised`).
- #1897 (249caaa1b), 62.07: the review plugin package; `word_check` moves into it.
- #1898 (d0217da01), 62.08: review host operations and screens.
- #1899 (5579f7f17), 62.09: Fix everywhere (`review_fix` stage) and fix runs, Postgres only,
  one library at a time, undoable.
- #1900 (f8431bf13), 62.10: correction rules apply only while `review.words` is on at the
  home; transcripts made while it is off are marked `rules_skipped` and offered a catch-up.
- #1901 (fb205e51f), 62.11: off, removed and installed again keep every row; the old
  `/review/*` pages are retired and their addresses open the plugin's screens.

## What we learned
- Update rehearsal 05 (restore under concurrent logins) failed three times on #1899. The
  first guess was a flake; it was not. A machine logging in runs `cluster_node_replica_grant`,
  which GRANTs on every table its copy lacks. Postgres takes no lock for GRANT/REVOKE, so a
  migration changing the same table's ACL at that moment fails with
  `tuple concurrently updated (XX000)`. The migration is rolled back cleanly and the update
  never reaches the step the rehearsal tests. Rehearsal 06 runs the same path without
  logins, which is why only 05 failed.
- The fix: take `LOCK TABLE cluster_nodes IN EXCLUSIVE MODE` before any ACL change. The login
  function already holds a share lock on that table. Fixing only 0248 was not enough: on
  the next run 0247 lost the race instead. In a standalone reproduction the old role block
  failed 17 times in 268 tries, and the locked one 0 times in 362.
- The fix to 0247 was first skipped on the belief that it had already shipped. `git tag
  --contains` showed no release held 0245-0248 (v0.3.181 stops at schema 244). Check
  released vs merged before treating a migration as frozen.
- The migration-lint rule `acl-lock` now refuses GRANT/REVOKE on a table without that lock,
  for slots from 0245 on. The append-only rule now allows an edit to a merged migration only
  when the sole change is adding that lock block.
- Recurring CI gates for a new pipeline stage: help entries in
  `web/src/help/content/{en,ar}/stages.md`, `queue.stage.<stage>.title/desc` in both
  languages, and a rebuilt `web/packages/website/dist-manifest.json` whenever help pages
  change (`npm ci` in `web/packages/website` first; it has its own lockfile). Website
  baseline images that change must be listed under `Reference images:` in the PR body.
- `TestMigrationsDownAfterPartialUp` runs each Down after every prefix of its Up, so every
  Down statement must tolerate missing objects, one table at a time.
- revive refuses builtin names as identifiers (`clear`); when renaming one, keep CLI flag
  names such as `--clear-data` unchanged.

## Keep doing
- Read the full home log from the run's `rehearsal-logs-NN` artifact before calling a
  rehearsal failure a flake; the tail printed in the job log was too short to show the cause.
- Hand each story to one agent with the earlier stories' CI lessons in the brief; 62.10 and
  62.11 avoided most of the earlier failures this way.

## Open
- The Playwright screens walk (en and ar) passes locally but is not run in CI.
- In 62.02 the audit write for a statement action is not in the same transaction as the
  statement; host operations do not have this gap.
- Deferred in the spec: a build-set button in the web, screens on Remote apps, an itemised
  transcription inventory, moving the rules stage. The old `/api/review/*` routes stay for
  one release with both paths.
