---
schema: 1
kind: pr
pr: 2059
title: "App Review rejected the Player for linking ManagedSettings without the Family Controls entitlement, so the apps no longer read Screen Time's limits"
date: 2026-12-27
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened
- App Review rejected Maktaba Player 0.3.196 for iPhone and iPad: it uses the Screen Time APIs
  without `com.apple.developer.family-controls`. The TV app had the same code and was still
  waiting for review.
- `DeviceAgeSignal` and `TVAgeSignal` no longer import ManagedSettings. The home still accepts
  `movie_ceiling` and `tv_ceiling`; no Apple app sends them (d1366bd93).
- `tools/ci/tests/test_apple_screen_time.py` fails when an Apple app imports a Screen Time
  framework without the entitlement.

## What we learned
- **Reading the effective rating limits works at run time without the entitlement, but App Review
  refuses the build.** The event for #979 recorded only the first half.
- **The entitlement's request form has no place to explain.** It is one button that confirms the
  app's primary purpose is supervising children's device use, or managing one's own device.
  Maktaba is a video player, so the request was not sent.

## Open
- v0.3.202 was tagged before this merged: its builds would be rejected the same way. Send a later
  version to App Review.
