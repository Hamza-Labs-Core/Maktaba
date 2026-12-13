---
schema: 1
kind: pr
pr: 1908
title: "A 48 px favicon.ico on maktaba.tv, and one on app and plugins.maktaba.tv"
date: 2026-12-13
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
---

## What happened
- maktaba.tv's icon was missing from Google. The site was not at fault: its icon links worked
  and Google's favicon service already returned the icon. No maktaba.tv page turned up in web
  searches, so the site is probably not indexed yet; an icon shows only beside an indexed page.
- Two real gaps were fixed. maktaba.tv's `favicon.ico` held only 32 px (Google recommends at
  least 48), and app and plugins.maktaba.tv answered `/favicon.ico` with a web page. All three
  now serve the home app's `web/public/favicon.ico` (16, 32 and 48 px).

## What we learned
- `https://t3.gstatic.com/faviconV2?client=SOCIAL&type=FAVICON&fallback_opts=TYPE,SIZE,URL&url=<site>&size=64`
  shows whether Google has fetched a site's icon, whatever its search results show.
- plugins.maktaba.tv deploys only on a `store-v*` tag; maktaba.tv and app.maktaba.tv deploy on
  a push to main.
