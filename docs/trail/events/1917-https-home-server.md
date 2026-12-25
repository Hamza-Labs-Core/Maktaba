---
schema: 1
kind: pr
pr: 1917
title: "Every machine's web port speaks HTTPS with its cluster-CA certificate (story 35.17, server)"
date: 2026-12-16
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
prs: [1918, 1919]
---

## What happened
- Merge 72ede0359. Story 35.17: the home's port 8088 answers HTTPS with a certificate from the home's cluster CA (`api/internal/cluster/ca`), covering its LAN addresses and mDNS name; 8443 stays an alias. On plain HTTP from the LAN, the API, streams and `/ws` answer 426 `https_required` and browser pages redirect to `https://`. Loopback, `X-Forwarded-Proto: https` and port 8081 (HDHomeRun/Plex) are unchanged. A few public files stay plain: the CA certificate and `ca.json`, `/api/discovery/home`, `/status.json`, `/xmltv.xml`, `/lineup.m3u`.
- Settings → Account shows the home's code (the CA's fingerprint) that apps ask the person to confirm.
- The owner decided three open points: app versions from before HTTPS are refused on the LAN (no `lan_http` fallback); a browser on plain HTTP gets a plain redirect, no explanation page; Samsung, LG and Roku work only with a home that has a Maktaba Cloud HTTPS address (EC5), and say so ("Link this home to Maktaba Cloud"). Roku pinning the CA is story 58.19.

## What we learned
- The web certificate was kept only by the cluster link's loop, which the `core` bundle doesn't run: a core-bundle home refused plain HTTP and had no certificate, so its apps could not connect at all. The bridge cells (`cell bridge`, `cell bridge-published-ports`) and `nas-shapes` caught it; a loop in the core API now issues it at start and every 30 s (EC8).
- The launcher's Playwright tests fell back from the bearer gate's `page.route` onto an earlier `route.abort` for the direct name once the home moved to that name: Playwright's `route.fallback()` goes to the earlier-registered routes, so an abort registered for another test's case has to be conditional.

## Open
- Cast, AirPlay receivers and the TV launchers cannot confirm a home's code; AirPlay of at-home videos now goes through the phone's own proxy, so it needs the phone on the same network.
- A reverse proxy that doesn't send `X-Forwarded-Proto: https` now gets 426.
