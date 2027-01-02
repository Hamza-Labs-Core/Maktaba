---
schema: 1
kind: pr
pr: 2139
title: Fix Manage plan billing link to point to app.maktaba.tv/billing and redirect legacy /billing
date: 2027-01-02
session: c9608b0a-6764-4bd7-84eb-1bfe023a95c3
agent: antigravity
---

## What happened
Fixed `cloudWebFromAPI` in `api/license.go` to map `https://api.<domain>` to `https://app.<domain>` instead of stripping `api.` (which produced `https://maktaba.tv/billing`, returning HTTP 404 on the static marketing site, instead of `https://app.maktaba.tv/billing`). Added `api/license_test.go`, updated `web/src/pages/Settings/SubscriptionSettings.test.tsx`, added a 301 redirect for `/billing` and `/billing/` to `https://app.maktaba.tv/billing` in `web/packages/website/src/worker.ts` (with tests in `worker.test.ts`) so older homes stop hitting 404 immediately, and shipped the bilingual changelog pair.

## What we learned
- `web/packages/website/src/redirects.json` is checked by `scripts/links.mjs` to only hold relative paths on `maktaba.tv`; cross-origin redirects to `https://app.maktaba.tv/...` belong in `worker.ts` directly.
