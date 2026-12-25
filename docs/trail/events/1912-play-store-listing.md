---
schema: 1
kind: pr
pr: 1912
title: "The Android apps' Google Play listings, kept in the repository"
date: 2026-12-16
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
---

## What happened
- Merge df2135884. `apps/play-store` holds each app's Play title, short and full description, store icon, feature graphic, TV banner and screenshots, in `en-US` and `ar`, plus `details.json` (contact support@maktaba.tv, https://maktaba.tv). `tools/ci/play_listing.py check` runs from `tools/ci/tests` on every PR; `play-listing.yml` (push to main on `apps/play-store/**`, or a manual `mode: plan|push`) signs in with WIF using `token_format: access_token` and androidpublisher scope, opens one edit per app, writes what differs (images compared by sha256), and commits.
- The first push run after the merge (49724950299) committed 11 changes for the TV app and similar for the others: the Arabic listings and every image were new on Play. A manual `plan` run right after reported nothing to change for all three. The service account already had Manage store presence.
- Graphics are drawn by `apps/play-store/graphics.html` in headless Chrome on `art.png` (the owner's arch-and-book artwork, 1365x1024, flat #020E1F background), via `render.sh` (Mac only). `sources.json` records each image's sources by sha256, and CI fails when a demo shot, graphics.html or art.png changes until render.sh is run again.

## What we learned
- Play takes no alpha in screenshots, feature graphics or TV banners. The Roborazzi demo shots are RGBA, so render.sh writes them as JPEG. Chrome's `--screenshot` PNGs are RGB (colour type 2), so they pass as they are.
- The Player's demo shots are 1233x2673, over Play's 2:1 limit. They are cut by 207 rows from the top. `sips --cropOffset` is silently ignored on macOS, so ffmpeg `crop=iw:2466:0:207` does the cut. Only a centred `sips -c` works.
- Elements with `position: absolute` paint over static text in flex layouts: the art needed `.words { position: relative; z-index: 1 }`. A CSS background on `<body>` with no height rendered white, so it moved to `html`.
- In an RTL flex container, `justify-content: flex-end` already means the left side. An extra RTL override moved the Arabic text back onto the art.
- Privacy policy URL, Data safety, content rating, category, target audience and app access are not in the edits API (only Data safety has its own endpoint), so the tool does not write them.

## Open
- The Remote had no phone screenshots. A delegated session is adding an Android Remote demo screenshot test (PR pending).
- The realistic icon is being rolled out across the website, web app, desktop, tray and favicon by a delegated session (PR pending). The Play icons already use the art.
- `review.maktaba.tv` was never deployed (no DNS record; the review-home probe skips). It is needed before Play's public review (app access), and the Remote needs a reviewer admin account the review-home design does not give.
