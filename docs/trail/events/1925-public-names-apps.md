---
schema: 1
kind: pr
pr: 1925
title: "TVs and AirPlay reach a home by its secure name (35.17, 50.37)"
date: 2026-12-16
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
prs: [1922, 1923, 1924]
---

## What happened
- Merge 738c9bd53. The Samsung/LG launcher and the Roku channel open a home that has a secure name and no account. They say "Turn on this home's secure name" when it has none, and "Your router blocks this home's name" when the router refuses the lookup (DNS rebinding protection). AirPlay at home hands the receiver the signed stream URL on the home's secure name when the device reaches the same home there with ordinary certificate checks, so the phone can leave; otherwise it keeps the D7 proxy through the phone. Story 35.17 D7/EC4/EC5 are updated.
