---
schema: 1
kind: incident
title: "Maktaba Cloud is live in production: QA had failed for five days on a missing licence key, and the daily watch failed only because nothing was deployed"
date: 2026-11-30
session: b5c93b0f-4851-47f8-abfb-0ef22dd4c34e
agent: claude-code
prs: [1820]
---

## What happened
- From 2026-11-25, every QA deploy failed (v0.3.162, v0.3.163, and v0.3.164 twice) on the e2e `licence`
  check. The repository had no `MAKTABA_LICENSE_SIGNING_KEY`, so the node signed licences with a key of
  its own, which no released home trusts. The owner added the secret from the operator Keychain.
- With the key set, QA of v0.3.170 passed every check (run 46365933007). Production then deployed the
  same images, deploy files and web bundle (run 46367120622). Its smoke test passed: public
  certificates, firewall, backup and restore, sign-up, claiming a home, the licence, playing through the
  relay, plans, linking a home, and playing through the cloud.
- `cloud-node-watch.yml` had failed every day because it watches prod, and prod had never been
  deployed: the names did not resolve and the node had no backups. The code was fine: run against QA,
  it passed every check. The first run against prod after the deploy passed too.
- `cloud-probe.yml` was skipped on every run (`CLOUD_PROBE` was unset). As written, it probed the HA
  pair's canary home and status page, which the single node doesn't have. #1820 adds
  `CLOUD_PROBE` `single-node`, which probes the relay's and the API's `/readyz`. The variable is now set,
  and the first run passed all 10 rounds.

## What we learned
- A watch that fails from day one reports the target's state, not a fault in the watch. Run it against
  a node that exists before you change its code.
- A probe built for a later setup (the pair) needs a mode for the setup that runs now, or it stays
  off.

## Open
- The owner must create RESEND_WEBHOOK_SECRET, TURNSTILE_SECRET_KEY and TURNSTILE_SITE_KEY in the qa and prod environments.
  Until then the Resend bounce webhook answers 404 and the bot check is off.
- Backups stay on the node (docs/cloud-single-node.md): no copy is kept off the machine.
