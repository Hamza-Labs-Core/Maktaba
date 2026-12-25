---
schema: 1
kind: pr
pr: 1833
title: "plugins.maktaba.tv in maktaba.tv's look, and the store's first gradual deploy fixed"
date: 2026-11-30
session: 7b6230e0-0b8c-4adc-b9e0-cdec7573b4eb
agent: claude-code
prs: [1836]
---

## What happened
- #1833 gave the plugin store's public pages (`/`, `/ar`, `/p/<id>`) and its console (sign-in,
  account, developers, link, admin review) maktaba.tv's look. Until then they used a generic
  palette (system-ui, a green accent).
  - `store/brand/build.ts` builds `/brand/brand.css` at the console's vite build from
    `web/packages/website/design`: site-tokens.css, fonts.css and shell.css, plus a store layer.
    Nothing in `web/` is moved.
  - It publishes the self-hosted fonts, the icon and the social cards beside the console.
  - The pages have the site's header (wordmark to maktaba.tv, Plugins, Help, Download, language
    switch) and the site's footer. They are dark by default, light from the system, and RTL in
    Arabic.
  - While the catalogue is empty, the front page explains what a plugin is and says the
    catalogue opens soon, in English and Arabic.
  - The listing CSP adds only `'self'` for style, font and img. The page HTML is about 10 KB and
    the stylesheet 7.2 KB gzipped. 280 store tests pass, including new brand and shell tests.
- **store-v0.1.2 (merge 5bdcf5478, run 46388930961) failed at its 10 % step.** It was the
  store's first gradual deploy: v0.1.0 and v0.1.1 took the first-deploy path.
  - `wrangler versions deploy <new>@10` is refused because the percentages must add up to 100.
  - The rollback step then failed too: a bare `wrangler rollback` found no stable version.
  - Production was not affected: store-v0.1.1's version kept 100 %.
- #1836 fixed the workflow (`.github/workflows/store-deploy.yml`):
  - It records the version serving 100 % with `wrangler deployments status --json`, and fails
    closed when no single version holds 100 %.
  - It deploys `<new>@10 <current>@90`, then rolls back to `<current>` by id.
- store-v0.1.3 (merge a0e42e15e, run 46391882376) deployed through 10 %, the 30-minute watch
  and 100 %. plugins.maktaba.tv serves the new design, and its fonts load under the CSP.

## What we learned
- `wrangler versions deploy` needs every version's share and refuses a sum below 100. A gradual
  step must name the version it shares traffic with.
- A `workflow_dispatch` on a tag runs the workflow as it was at that tag. A fix to the deploy
  workflow ships only with a new tag, not by re-running the failed one.
- A bare `wrangler rollback` can find nothing to return to. Record the live version id before
  uploading, as `tools/cloudflare/website-deploy.mjs` already did.
- Cloudflare injects its Web Analytics beacon into HTML responses. The listing pages' CSP
  (`default-src 'none'`) blocks it, and it was blocked before #1833 too. It only shows as an error
  in the browser console.

## Keep doing
- Build a sub-site's look from the website's design sources at build time instead of copying
  tokens: one source, and the brand stays in step.

## Open
- The server-rendered `/buy/` pages keep their plain look until paid plugins open.
- Owner: whether to turn Cloudflare Web Analytics off for plugins.maktaba.tv, or allow its
  beacon in the listing CSP.
