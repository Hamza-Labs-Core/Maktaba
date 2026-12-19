---
schema: 1
kind: pr
pr: 1919
title: "Apple: every home over HTTPS, its CA pinned on first contact (story 35.17)"
date: 2026-12-16
session: c60b56fc-5a7a-429d-98c4-bbe2d9a26682
agent: claude-code
prs: [1917, 1918]
---

## What happened
- Merge b7eacb526, after #1917. The Apple Player, Remote and Apple TV pin the home's CA the same way as Android, and every App Transport Security exception is gone. The player's stream proxy on 127.0.0.1 is outside ATS. The Remote's review clips, which played with `AVPlayer(url:)` outside the trusted connection, now go through it, and AirPlay of at-home videos plays through the device's own LAN proxy.
