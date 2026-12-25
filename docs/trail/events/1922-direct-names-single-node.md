---
schema: 1
kind: pr
pr: 1922
title: "The single node can run the direct-name domains' name server"
date: 2026-12-16
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
prs: [1923, 1924, 1925]
---

## What happened
- Merge 321bee35e. Production is the single-node deploy (`deploy/cloud-relay`, `.github/workflows/relay.yml`), which had no `[direct]` config and no `dns` role, so story 50.15's per-home names were not live. It now runs the `dns` role (port 53 on the node's own address only, under compose profile `direct`), writes `[direct]` and the ACME account keys from `DIRECT_DOMAINS` in the target env, and stays off while that is empty. The owner's steps (buy the domains, NS and glue at a registrar that allows custom name servers, the EAB secrets, `DIRECT_DOMAINS` in `prod.env`) are in `docs/cloud-single-node.md` § Direct names.

## What we learned
- Production config is entirely the repo plus GitHub secrets, deployed by CI: reading the template and the target env answers "is it on in production" without SSH.
- The rehearsal case "direct names on, then off" failed every time with an empty detail: a bare `assert "[direct]" not in toml` matched the template's own comment. Every assert in a rehearsal case needs a message; the runner now reports the line of one without.
- The `dns` role binding 53 on the node's address does not collide with systemd-resolved's stub on 127.0.0.53:53, so the single node leaves the stub alone (the HA deploy frees it).
- "Port 443 already in use" hit the first deploy of several rehearsal jobs on #1922–#1924 while main's re-run passed; the failing runners had a different Docker daemon `dns` setting. The rehearsal now logs and stops whatever holds 80/443 before its first case. An Ubuntu mirror mid-sync and `TestRestoreAtomicCommitWriteFailureSaysNothingChanged` (dbsafe) also failed once each and passed on re-run.

## Open
- The direct-name domains are not bought yet; recommended: one domain (e.g. maktaba.direct) submitted to the Public Suffix List, so Let's Encrypt's weekly limit counts each home separately, plus one spare until it lands.
