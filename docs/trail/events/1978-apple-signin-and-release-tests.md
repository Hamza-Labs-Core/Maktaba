---
schema: 1
kind: pr
pr: 1978
title: "Apple apps: signing in confirms the home's code, arrows between fields, Release tests in CI"
date: 2026-12-24
session: c9608b0a-6764-4bd7-84eb-1bfe023a95c3
prs: [1976, 1977]
---

## What happened
- Player and Remote 0.3.194 on an iPhone could not sign in to a home on 0.3.182: "Your home
  didn't answer." A home speaks HTTPS on its web port only from v0.3.186, and the apps use
  nothing else. The home then updated itself to 0.3.194 and the sign-in still failed.
- The second cause was in the apps. Only picking a home, or restoring a kept sign-in, asked the
  person to confirm the home's CA. Signing in on a home already open had its certificate refused
  and said "didn't answer" each time. #1978 makes the sign-in by password and by code ask too.
- #1976 runs the apps' tests in Release in CI and opens every shipped app. #1977 adds arrows
  between the sign-in fields on iPhone and iPad.

## What we learned
- A home's version and how it answers on 8088 come first when an app cannot reach it: check them
  before installing a newer app on a phone.
- SwiftUI's `.keyboard` toolbar covers the form across its full width and takes the taps meant
  for the row under it. A trailing `safeAreaInset` does not.
- The UI tests' mock home is plain HTTP on loopback, where no CA is asked about: what depends on
  a home's certificate needs a MaktabaKit test (`TLSStub`).
- `HomeTrust.firstContact` once read every network error as "does not speak HTTPS": a home that
  was off or restarting was told to update.

## Open
- The reviews' minor points for the three pull requests are in issue #1979.
