# Story 54.16 — Automated checks and human review

> Epic 54 · Phase 2 · Depends on: 54.03, 54.12, 54.15, 54.39 · Needed by: —

## Why

The sandbox makes a malicious plugin harmless to the network and the disk, but it can still
write wrong data, waste the server, mislead its users, or squat a name. Every version gets the
same automated checks the home runs and more; people review what machines cannot judge: first
submissions, new permissions, and anything flagged. Review must be fast enough that developers
stay (N11, N12).

## Description

### 1. The pipeline of checks

On upload, a check job runs in this order; any **block** stops the version. The checks run in
two places, both inside the store's own Cloudflare account and neither on a VPS (54.15):

- **Static checks (C1–C7 except the ClamAV scan, C9, C11)** run in the `store-checks` Queue
  consumer Worker: the package is streamed from R2, and the format, signature, manifest,
  import and capability audits use `mkp-check`, the SDK's Rust checker compiled to Wasm (the
  same code as `mkp check`, 54.12). YARA rules run through YARA-X compiled to Wasm. Each step
  stays far under the Worker CPU limit; a package too large for that is refused by C1's size
  limit first.
- **The sandbox run (C8), the ClamAV scan (C7) and the reproducible build (C10)** run in an
  **isolated runner**: a **Cloudflare Container** started per check with outbound internet
  off (`enableInternet = false`), no Worker secrets and no bindings except a single-use
  upload URL for its report; the image applies the same `plugins-sandbox` Linux profile
  (namespaces, seccomp, Landlock) as homes do. Containers' maturity, instance limits and
  whether that profile can be applied inside one are checked in a spike before this story is
  built (README §14 item 11).
- **Fallback, if Containers does not fit:** a GitHub Actions job (`store-check-runner.yml`)
  started by the store through `repository_dispatch` with only the submission id. Its first
  step downloads the package and source with single-use URLs; then the runner's egress is
  firewalled off (as `plugins-sandbox` does, §5.4) before any plugin code runs; it has no
  repository or org secrets; its report leaves as a job artifact that a separate job, which
  never runs plugin code, posts back with a single-use URL. The store's dispatch token can
  only start that one workflow.

Either way the runner can reach nothing but the store's own upload URL, and nothing it does can
touch the cloud.

| # | Check | Block when |
|---|---|---|
| C1 | Package format and limits (54.01) | invalid |
| C2 | Developer signature (54.14), key active, id under a verified prefix | invalid |
| C3 | Manifest schema and rules (54.01); `maktaba` upper bound present | invalid |
| C4 | **Import audit** (54.02): imports ⊆ allowed; every gated interface covered by a declared capability | forbidden or undeclared import |
| C5 | **Capability audit**: declared but not imported → warn; `medium` capabilities without a stated reason in the notes → warn | — (warn) |
| C6 | Strings: every key in `en` and `ar`; no URLs, emails or phone numbers in user-visible strings; reserved words (`Maktaba`, «مكتبة», `official`) not in names | missing string or reserved word; URLs → warn |
| C7 | Malware scan of the package and source archive (ClamAV signatures, YARA rules for known Wasm cryptominer patterns) | hit |
| C8 | **Sandbox run**: the plugin's fixtures plus generated events (50 videos, random metadata, the sample media set) through the harness (54.12) within the manifest's limits, recording calls, outputs and resources | any trap on fixtures; p95 memory > 80 % of declared; outputs violating rules |
| C9 | **Diff vs previous version**: new capabilities, new panels, new exports, size jump > 3×, call pattern change > 5× | — (routes to human review) |
| C10 | Source archive present (**required for every version**, kept private to reviewers; decided 2026-11-03; missing → blocked) and builds (`mkp build` in the language's container) to a component whose sha256 matches, when the language toolchain is reproducible (Rust today; TinyGo later): offline and `--locked`, with the Rust release pinned in `mkp new rust`'s `rust-toolchain.toml`, which the report names; otherwise "not reproducible" noted, and a mismatch goes to a person | — (badge only) |
| C11 | Rating (54.08's shared function) | — |
| C12 | **Flow check** (README §4.12, 54.39), with the SDK's TypeScript checker on 54.39's corpus: `flow.toml` present and valid; the package's manifest matches its member entry exactly; the leaf rule (no edge, request or event into a core stage or another plugin's stage); every payload schema valid; every referenced plugin and event exists in the store, or in the same submission, at a compatible version; no cycle in the flow plus everything it depends on; the longest chain within the 16-hop lineage cap | any refusal: the report names the code and the cycle path or the bad edge, in English and Arabic |

Target: report ≤ 30 minutes p95 (N11). The report is shown to the developer and reviewers.

**A check that never reports ends.** A cron sweep every 10 minutes ends a submission that has
been `checking` for over 45 minutes as blocked with `runner_timeout`, and emails the developer.
That fault, and `runner_failed`, are the store's own: the version is freed and may be submitted
again. An upload not finished within 2 hours is withdrawn, and frees its version too. A report
that arrives after the timeout changes nothing.

**Flows are submitted with their plugins.** A developer or a publisher submits a flow
together with the packages of the members that change in it (one upload of several
packages); the members not in the upload must already be in the store at a version the
flow's ranges accept. C1 to C11 run per package, C12 once for the flow, and a flow is
approved or refused as a whole: no member of a refused flow is countersigned. The same check
runs again on each home at install and enable (54.39 §6), because a home can combine flows
the store never saw together, and file installs skip the store.

### 2. When a human reviews

- every **first** version of a plugin;
- any version adding a **capability**, a **panel** (panels are shown to every user of the
  home, viewers included, so a person always reviews them), or a **`plugin-data.read`**;
- any new flow, and any flow version that adds a member, a published event or a
  subscription;
- any version C5, C6, C9 or C10 flagged;
- any version of a plugin with an open malware or data-misuse report;
- a random 5 % sample of the rest.

Other versions are approved automatically and countersigned with review level `automated`.

Maktaba's own plugins, submitted by a release, follow these rules with two exceptions (54.45,
"As built"): they are not in the random sample, and a plain update of one does not wait for
the isolated run, since a native package has no component to run. A changed `[trusted]` table
also goes to a person.

### 3. The review queue

`plugins.maktaba.tv/admin/queue`, the store's own admin pages (54.15 §7; reviewers sign in
with a store account, passkey required): oldest first, first submissions before
updates, flagged ones marked. A reviewer sees the manifest, capabilities and their stated
reasons, the check report, the call trace (which API calls with which arguments, summarised),
outputs on the sample set, the diff, the source (browsable), and the flow drawn as a chart
(54.41) with the submitted plugin highlighted and its members' versions. Decisions: **approve**
(countersign `reviewed`), **reject** (reasons from a fixed list: misleading, does not work,
asks for more than it needs, harmful outputs, malware, policy, strings; plus notes), **ask**
(question to the developer; the clock pauses).

### 4. Guidelines

`docs/plugins/guidelines.md` (maktaba.dev/plugins/guidelines, en + ar), the checklist reviewers
use: ask only for what you use; do what the listing says; no tracking or fingerprinting of the
library for later exfiltration (moot without network, but no hidden data stores either); no
content that is illegal or hateful; names and icons not imitating Maktaba or others; Arabic
strings may be machine translated but must be labelled so in the notes, and the listing
then shows "Arabic machine translated" / «ترجمة آلية» (decided 2026-11-03). A listing
without both English and Arabic is refused (C6).

### 5. SLAs and staffing

Published on maktaba.dev: first response ≤ 5 business days for new plugins, ≤ 2 for updates
needing review (N12); malware and data-misuse reports triaged ≤ 24 h (54.18). A dashboard
shows queue age; a queue older than the SLA alerts the store on-call through the store's own
alert (a Cron Trigger checks queue age and sends `store_review_backlog` by email to the
`store_admin`s; no cloud monitoring is used).

## Acceptance criteria

- **Given** a package importing `wasi:http/outgoing-handler`,
  **when** submitted,
  **then** C4 blocks it within minutes with `plugin_forbidden_import`.
- **Given** an update that adds `transcript.read`,
  **when** checks pass,
  **then** it goes to human review, not auto-approval.
- **Given** an update that only changes code, with no flags,
  **when** checks pass,
  **then** it is approved automatically with level `automated` (unless sampled).
- **Given** a plugin whose name contains «مكتبة»,
  **when** checked,
  **then** C6 blocks it.
- **Given** a plugin that traps on its own fixtures,
  **when** C8 runs,
  **then** it is blocked with the trap's backtrace in the report.
- **Given** a reviewer approving,
  **when** the decision is saved,
  **then** `store.sig` is made with level `reviewed`, the catalog regenerates, and the audit
  row names the reviewer.
- **Given** a reviewer whose last passkey check was 6 minutes ago,
  **when** they approve,
  **then** `401 reauth_required` («أكّد أنّك أنت»), and nothing is signed.
- **Given** a flow of three plugins where A's event starts B, B's starts C and C's starts A,
  **when** it is submitted,
  **then** C12 refuses the whole flow with `flow_cycle` and the path through all three, in
  English and Arabic, and no member is countersigned.
- **Given** a flow whose member subscribes to an event of a plugin that is not in the store,
  **when** checked,
  **then** C12 refuses it with `flow_missing_plugin` naming the plugin and the range.
- **Given** a submission whose runner never reports,
  **when** it has been `checking` for over 45 minutes and the sweep runs,
  **then** it is rejected with `runner_timeout`, the developer is emailed in English and
  Arabic, and the same version can be submitted again.
- **Given** a plugin whose C8 run tries to open a socket or resolve a name,
  **when** the isolated runner runs it,
  **then** the attempt fails inside the sandbox and the report records it; the runner's
  egress log shows no connection.

## Test cases

| ID | Type | Setup | Action | Expected |
|---|---|---|---|---|
| T01 | integration (go + rust) | corpus of bad packages, one per block | check | blocked at the right check |
| T02 | integration | good package; update adding a capability; plain update | check | approve path per §2 |
| T03 | unit (go) | string checker | URLs, reserved words in en/ar | warn / block |
| T04 | integration | C8 with a memory-hungry plugin | run | flagged at 80 % |
| T05 | integration | C10 reproducible Rust build | build | sha matches → badge |
| T06 | role test (ts) | review routes | no one / buyer / developer / reviewer (TOTP only) / reviewer (passkey) / store admin | 401 / 403 / 403 / 403 / 200 / 200 |
| T08 | integration | isolated runner image (Container or the CI fallback) with an escape-probe plugin | run C8 | every probe fails; zero connections at the canary; no secret in the environment |
| T07 | CI (`store`) | timing | full pipeline on the corpus | p95 ≤ 30 min (scaled) |
| T09 | integration (ts, Miniflare) | a three-plugin flow with a cycle, submitted as one upload | check | refused at C12 with `flow_cycle` and the three-plugin path; nothing countersigned |
| T11 | integration (ts, Miniflare) | a submission `checking` for 46 minutes; one for 44 | the sweep | the first ends with `runner_timeout` and an email, its version free again; the second still waits |
| T10 | integration (ts) | 54.39's flow corpus through C12 | check | the same code and path as the Go checker for every case |

## Edge cases

- **A plugin whose fixtures are empty**: C8 uses only generated events; the report says so.
- **The isolated runner is unavailable** (Containers capacity, or the CI fallback queued):
  submissions wait in `checking` for up to 45 minutes, then end with `runner_timeout` (§1); the
  SLA clock starts at report time, not upload.
- **A developer resubmits the same version**: refused (`version_exists`); bump the version. A
  version the store itself failed to check, or whose upload never finished, may be sent again.

## Build plan

### Files to touch

| File | Change |
|---|---|
| `store/checks/` (new) | C1–C11 orchestration in the `store-checks` Queue consumer; `mkp-check` (Wasm) and YARA-X (Wasm). |
| `store/check-runner/` (new) | Container image for C7 (ClamAV), C8 and C10, with the `plugins-sandbox` profile. |
| `.github/workflows/store-check-runner.yml` (new) | The CI fallback runner (no secrets, egress firewalled). |
| `store/review/` (new) | Queue, decisions, countersigning call. |
| `store/web/` admin pages | Review pages at `/admin`, en + ar. |
| `docs/plugins/guidelines.md` (new) | Guidelines, en + ar. |
| `store/checks/testdata/` | Bad-package corpus. |
| `store/checks/flow.ts` (new) | C12 on the SDK's `flow.ts` (54.39), with the store's catalog as the source of dependencies. |

### Tests

- Integration T01, T02, T04, T05, T08, T09, T10; unit T03; role T06; CI T07.

### Rollout

With 54.15, dark. Reviewers named by the owner before opening submissions; the Containers
spike (or the choice of the CI fallback) done first.

### Rollback

Disable submissions (store admin switch); existing approved versions stay listed. The
runner can switch between Containers and the CI fallback by configuration.

### Dependencies

54.03 (sandbox profile reused by the check runner), 54.12 (harness), 54.15 (store), 54.39
(the flow format, the TypeScript checker and its corpus).
