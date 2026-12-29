---
schema: 1
kind: pr
pr: 2107
title: The web app's menu is split into Watch and Manage
date: 2026-12-29
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened

- An admin's sidebar was one flat list of over 40 links, and Settings had 13 more tabs. Story 11.15 replaces it: a Watch | Manage switch, an account menu, seven collapsible Manage groups with a filter, an Overview at `/manage`, a breadcrumb and a shorter More page.
- Every entry is in one module, `web/src/nav/entries.ts`; the sidebar, tab bar, More page, Overview and breadcrumb all read it.
- Two independent reviews found ten defects before the merge, among them a remembered address that redirected and so trapped the Manage switch, and plugin entries that stayed after the plugin was turned off.

## What we learned

- A page that only redirects must never be remembered as the last page of an area.
- A cache keyed by an ETag may mark the ETag as fetched only after a successful read; marked at the start, one failed read keeps the old answer for good.
- An event that arrives during a request cannot join that request: its answer may be older than the event. Queue one follow-up.
- A menu rename reaches far outside the app: help, install and privacy pages, the website's mockups (`make.mjs`), `dist-manifest.json`, 45 website visual references and 14 desktop frame references.
- A JSON file outside `web/` that a web test imports breaks the image builds, whose typecheck has only the files the Dockerfiles copy. Read it from disk in the test instead.
- `make test-tokens` also checks the website's help mockups; web lint and the unit tests do not.

## Keep doing

- After changing help titles or summaries, run `node make.mjs` in `web/packages/website/design/mockups`, then `make test-tokens` and `make lint-web`, before the first push.
- Take visual references from CI's artifacts, look at each, and tie each difference to a text the pull request changed.

## Open

- The native apps still say "Settings → …" for a few pages that moved.
- A website page's first full-page capture can differ in height from the settled one; the cause is not confirmed.
- Not yet used on a live home.
