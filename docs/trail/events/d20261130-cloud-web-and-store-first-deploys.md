---
schema: 1
kind: release
title: "The cloud web Workers and the plugin store deployed: three build breaks only a real deploy showed, and a smoke check that passed on the origin"
date: 2026-11-30
session: 163ebd16-ace3-4ff9-bdde-5856c938a33b
agent: claude-code
prs: [1817, 1818, 1823, 1824, 1828]
---

## What happened
- #1817 made cloud-web-deploy build both Worker bundles (maktaba-cloud-web for app.maktaba.tv,
  maktaba-admin-web for admin.maktaba.tv) from the web/ pnpm workspace and test them; #1818
  created the store's Cloudflare resources (4 D1, 2 R2, 3 queues) and tagged `store-v0.1.0`.
  The first agent stopped when the disk filled.
- **Store deploy 46368791685 failed at the first deploy**: wrangler's build could not resolve
  `smol-toml`. The importer is `tools/plugin-sdk/js/src/manifest.ts`, outside `store/`, so esbuild
  never looks in `store/node_modules`. vitest.config.ts and both tsconfigs already aliased it;
  wrangler.jsonc did not. #1823 adds the `alias`, a test that every package the SDK imports has one,
  and a `wrangler deploy --dry-run` step in store CI. `store-v0.1.1` deployed: plugins.maktaba.tv
  answers (`/` and `/ar` the page, `/admin` 302 to sign-in, unknown `/v1` paths the Worker's JSON
  404), dark with an empty catalog while its secrets are unset.
- **Cloud web deploy 46368889832 failed in both legs before wrangler ran**: wrangler-action runs
  `npm i wrangler` in the package folder; cloud-web and admin-web have no package.json, so npm walked
  up into web/'s pnpm-built node_modules and died with `Cannot read properties of null (reading
  'matches')`. #1824 runs `npx --yes wrangler@4.154.0` instead (npx's own cache), and the web unit
  tier bundles both Workers with that command. Its first CI run failed: the unit job is on Node 20
  (web/.nvmrc) and wrangler 4.154 needs 22, so the step runs last, after its own setup-node.
- Run 46376665717 deployed both Workers. **Its smoke check passed on app.maktaba.tv, but the answer
  was the cloud server's Caddy**: the name is a DNS-only record, and the origin serves the same
  bundle and CSP. #1828 makes the app and admin checks need CF-Ray and warns `not proxied` until the
  record is proxied.

## What we learned
- Code imported from outside a package's folder resolves its packages from where it lives. Every
  bundler that builds it needs the alias: vitest, tsc and wrangler each have their own.
- A dry-run deploy in CI catches what tests can't: a bundle that doesn't resolve, or the wrong Node.
- wrangler-action installs wrangler with `npm i` in its working directory: a folder with no
  package.json inside a pnpm tree breaks it. `npx --yes wrangler@<pin>` avoids the tree.
- A smoke check that only looks for the page's content passes on any server with the same bundle.
  When a Worker fronts an origin that serves the same files, check for something only the edge adds
  (CF-Ray).

## Keep doing
- Prove a deploy fix locally with the deploy's own command (`wrangler deploy --dry-run`) and the
  failure reproduced first.

## Open
- Owner: the Cloudflare zone token (Zone WAF Edit, Tunnel Edit, DNS Edit on maktaba.tv) so the
  `Cloudflare zone` workflow writes proxied app/admin/api records; until then app.maktaba.tv
  answers from the origin and admin.maktaba.tv has no record.
- Owner: the store's go-live steps (store/README.md, Going live): root keys and key S, the Worker
  secrets, plugins-cdn.maktaba.tv and bucket versioning, the WAF rate limit, SIGNUP_OPEN and the
  first admin.
