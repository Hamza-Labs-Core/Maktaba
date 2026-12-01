---
schema: 1
kind: pr
pr: 1857
title: "Billing: a usage report is dated inside the month it bills"
date: 2026-12-01
session: aa4f6da6-177c-478d-81fa-7ab103e7cac3
agent: claude-code
---

## What happened
- `TestUsageReports` (cloud integration) started failing on every PR at 03:59 UTC on 1 December.
  The test's clock is fixed in November, but `Reporter.Send` dated each pay-as-you-go report by
  its outbox row's `created_at`, the database's real clock.
- That was a real bug: the last hours of a month are queued on the 1st of the next, so they went
  out dated in the new month. The provider would bill them a month late, and that month's
  reconciliation would flag them as missing. `BroadcastReporter.Send` already clamped its reports
  into their month; #1857 adds `UsageAt`, which does the same for usage reports, with a unit test
  and a check in the integration test.

## What we learned
- A test that fails for the first time on the 1st of a month points at a mix of an injected clock
  and a real one (here, a database `now()` default).

## Keep doing
- Look at the failing test's own code before re-running: this was not unreliable, and a re-run
  would have failed for the whole month.
