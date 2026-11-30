---
schema: 1
kind: pr
pr: 1850
title: "Machines: a machine that reaches the home through another device is shown"
date: 2026-11-30
session: aa4f6da6-177c-478d-81fa-7ab103e7cac3
agent: claude-code
---

## What happened
- The live home's Windows node (`windows-pc`, the PC at 192.168.50.24) reached the home's
  Postgres from 192.168.50.94, the Synology NAS: the NAS is a Tailscale subnet router for
  192.168.50.0/24, Tailscale on Windows accepts subnet routes by default and prefers them over the
  LAN, so the PC's LAN traffic to the Mac went through the NAS's WireGuard and out with the NAS's
  address. The 134 GB copy and its 30 pooled connections took that detour. The owner turned off
  Use Tailscale subnets on the PC; new connections then came from .24 directly.
- #1850: each machine reports its addresses, the home address it dials and the route source; the
  home compares them with the addresses `pg_stat_activity` shows for the machine's own and copy
  logins. A machine is flagged indirect (no guess at the cause) or, when it sends LAN traffic from a
  100.64.0.0/10 address, as the Tailscale case with the setting to change. Machines card, a
  System health "Way to the home" item, a Help topic, English and Arabic, admin-only.
- CI asked for more than the delegate shipped, one check at a time: tests for the wiring files
  (affected-tests), a staticcheck De Morgan, the website's dist-manifest, the Help hub's visual
  references, the Help mockups (`design/mockups/make.mjs`), and `machine_path` in `NAMED` so the
  check's own line is named in Arabic. A NAS cell (port-taken) and an integration fetch flaked once.

## What we learned
- A new Help topic touches four website artefacts: dist-manifest.json (`npm run build`), the hub's
  visual references, the hub mockups (`node design/mockups/make.mjs`) and the cards. Do all four
  in the first push.
- A System health item with a fixed id (`base("id", ...)`) must be in `NAMED`, whatever its kind.
- A machine's `remote_addr` that is not one of its own addresses is worth a look before blaming
  the machine for a slow copy.

## Keep doing
- Check one CI render before committing a batch of them as references.
