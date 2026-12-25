---
schema: 1
kind: correction
pr: 1908
title: "app.maktaba.tv is served by the cloud node, not by its Worker"
date: 2026-12-13
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
corrects: 1908-favicons
---

## What happened
- After #1908's deploys, maktaba.tv and plugins.maktaba.tv (store-v0.1.4) served the new
  `favicon.ico`. app.maktaba.tv still answered it with the web page, though "Cloud web deploy"
  had passed.

## What we learned
- app.maktaba.tv's DNS record is not proxied, so the node's Caddy answers (`server: Caddy`, no
  `cf-ray`) and the `maktaba-cloud-web` Worker gets no traffic. "Cloud web deploy" then skips
  its smoke check and passes. The live user app changes only with a "Cloud deploy" run by hand,
  QA then production, of a release; production last had v0.3.174.
- The store's gradual deploy can still serve the old version just after its run passes: check
  the live site again before calling it failed.

## Open
- app.maktaba.tv gets its `favicon.ico` with the first cloud deploy of a release after v0.3.183.
