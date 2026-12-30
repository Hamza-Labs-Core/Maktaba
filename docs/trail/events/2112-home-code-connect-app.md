---
schema: 1
kind: pr
pr: 2112
title: Connect an app shows the home's code to everyone
date: 2026-12-30
session: ce8bbcb1-433f-42a6-9d8b-da0897f48ba1
agent: claude-code
---

## What happened

- An app adding a home asks the person to compare a code with the one the home shows. The home showed it only in the server settings, which a member cannot open.
- Account menu, Connect an app now shows the code and the certificate to every member, and the apps' trust message points there.

## What we learned

- The player edition has the Account pages but no server settings pages, and its build fails on any module from `web/src/pages/Settings`. The first push failed there: `ConnectApp` imported `HomeCodeSection` from the settings pages. Unit tests and lint do not see it; only `pnpm build:player` does.

## Keep doing

- A piece both a settings page and an account page use lives in `web/src/components`.
- After a new import between `web/src/pages` folders, run `pnpm build:player` before pushing.
