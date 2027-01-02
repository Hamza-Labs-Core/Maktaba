---
schema: 1
kind: pr
pr: 2140
title: Improve Maktaba Cloud transactional email deliverability and inbox rendering
date: 2027-01-02
session: c9608b0a-6764-4bd7-84eb-1bfe023a95c3
agent: antigravity
---

## What happened
Removed `Auto-Submitted: auto-generated` from outbound Resend requests (`cloud/internal/mail/resend.go`), changed the default sender from `Maktaba <no-reply@maktaba.tv>` to `Maktaba Cloud <account@maktaba.tv>` across `deploy/cloud-relay/cloud.toml.template`, `cloud/configs/cloud.example.toml`, `docs/cloud-mail.md`, and tests (`tools/ci/tests/test_cloud_deploy.py`, `cloud/internal/config/mail_test.go`), softened `AlreadyRegistered` English and Arabic subject/body copy, rendered its forgot-password URL as a clickable HTML link, and added hidden preheader text to all account mail templates.

## What we learned
- `deploy/cloud-relay/cloud.toml.template` sender changes must stay synchronized with `tools/ci/tests/test_cloud_deploy.py` and `cloud/internal/config/mail_test.go`.
- `maktaba.tv` already had valid Resend DKIM (`resend._domainkey.maktaba.tv`), Return-Path SPF (`send.maktaba.tv`), and `rsend.maktaba.tv` CNAME records, while `_dmarc.maktaba.tv` uses `p=quarantine` without `rua=` reporting.
- Full visual email template redesign (table-based layout + dark-mode support) remains pending Juice MCP connection; `store/wrangler.jsonc` (`Maktaba Plugins <no-reply@maktaba.tv>`) is a separate service left unchanged here.
