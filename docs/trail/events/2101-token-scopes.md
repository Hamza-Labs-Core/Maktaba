---
schema: 1
kind: pr
pr: 2101
title: An API token is held to its scopes
date: 2026-12-29
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened

- A personal access token's `read` and `write` scopes were stored and shown, and nothing read them. They are enforced now (story 11.13): a token without `admin` is never an admin, and a `read` token gets 403 `insufficient-scope` on every route that may change something.
- The principal carries `TokenScope`. The home sends it to joined machines with its answer about a token, and GraphQL mutations are refused by the router each field runs through.
- A limited token mints no credential (`MintsNoCredential`), or it could make itself an unlimited one.
- The website check failed once: a new problem type is also two pages of maktaba.tv, listed in `web/packages/website/dist-manifest.json`.

## What we learned

- A gate in `router.New` covers the home, the joined machines and GraphQL together. `chi.Walk` over `everyMount` with a read token proves it for every changing route, new ones included.
- The models endpoint takes only admins, so a `read` or `write` token no longer works there. Its guide had said any person's token would do.
- A review that says it did not look for bypasses is a partial one. The bypass check (owner's database role, minting routes, GETs that write, WebSockets) was then done by the author.

## Keep doing

- After adding an entry to `shared/api/problems.json`, run `npm ci && npm run build` in `web/packages/website` and commit the manifest.
