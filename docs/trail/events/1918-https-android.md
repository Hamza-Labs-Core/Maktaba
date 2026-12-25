---
schema: 1
kind: pr
pr: 1918
title: "Android: every home over HTTPS, its CA pinned on first contact (story 35.17)"
date: 2026-12-16
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
prs: [1917, 1919]
---

## What happened
- Merge 606269812, after #1917. The Player, Remote, Android TV and the desktop Player reach every home by `https://`; on first contact they show the home's code and pin its CA per address once the person taps **It matches**. Saved `http://` homes move to `https://` on the same host and port and ask once. `usesCleartextTraffic` is gone; the TV app's network security config allows cleartext only to the device itself, for its UI tests' mock server. The Remote's review clips go through the pinned connection.
- `docs/app-privacy.md` now says all data is encrypted in transit and lists the Maktaba Cloud sign-in email, so Play's Data safety can answer Yes once this ships.
