---
schema: 1
kind: pr
pr: 2111
title: The apps' messages name the Manage pages, and the TV's changes links open
date: 2026-12-30
session: ce8bbcb1-433f-42a6-9d8b-da0897f48ba1
agent: claude-code
---

## What happened

- The new server menu (#2107) moved pages under Manage. Messages in the Apple, Android, Roku and TV apps still sent people to the old places, and links in the TV's list of changes opened old addresses.
- The messages now name the pages as the menu does, in English and Arabic, and the links use the new addresses.

## What we learned

- One test had the old address built in (`Changes.cases.test.tsx`, LTC-19), so it passed on a broken link.
- Roku's strings are edited in `apps/tv/roku/i18n/*.json` and then shaped with `shape_strings.py`; the shaped files are not edited by hand.

## Keep doing

- When a page moves, search every app's strings, the help and the portal for its old name in the same change.
