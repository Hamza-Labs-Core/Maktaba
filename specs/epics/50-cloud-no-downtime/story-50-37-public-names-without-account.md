# Story 50.37 — A public name and certificate for every home, with no account

> Epic 50 · Phase 1b · Depends on: 50.15 (the names, the responder, issuing), Epic 35 story
> 35.17 (HTTPS to the home) · Needed by: 35.17 D7, EC4 and EC5 (AirPlay and the TV launchers
> on a home with no cloud account)

## Why

Since story 35.17 the home refuses plain HTTP on the LAN, and the apps pin the home's own CA
after a code check. Some devices can't pin anything: AirPlay receivers, the Samsung and LG web
launcher (`apps/tv/web`) and the Roku channel (`apps/tv/roku`) trust only the system's roots.
Today they reach a home only through a Maktaba Cloud address: the relay, or the direct name of
story 50.15, which a home gets only over the cloud tunnel, so only when it is linked to an
account and has direct remote access on.

A home's LAN name (`192-168-1-20.<home id>.<direct domain>`) needs none of that. The responder
computes the address from the name, and the wildcard certificate proves only that home. So
every home gets its name and certificate, linked or not, on every plan. The setting is on by
default, and the home's admin can turn it off.

## Description

### 1. The home's identity is its key

- The home already keeps its key in the direct-access folder (`key.pem`, ECDSA P-256, made on
  first use, never sent; story 50.15 §3). That key is also the home's identity here: no
  account, no server id and no secret shared with the cloud.
- The home's ID is the first 32 hex characters of
  `SHA-256("direct-key-v1" ‖ SubjectPublicKeyInfo DER)` of its public key. Anyone can compute
  it from a CSR, and only the holder of the key can sign one. (A linked home that got its name
  over the tunnel before this story keeps it: `SHA-256("direct-v1" ‖ server_id)`, §5.)
- **Every request that changes anything carries a CSR signed by the key.** The CSR's signature
  is the proof of possession, so there is no login, token or timestamp. A replayed request can
  only repeat what the key's holder already asked, and the limits in §3 bound that.

### 2. The cloud's API for names (the api role, `api.maktaba.tv`)

All three answer JSON. An error is `{"error": "<code>", "message": "..."}`.

| Request | Body | Answer |
|---|---|---|
| `POST /v1/direct/names` | `{"csr": "<base64 DER>"}`: any subject (the home sends `CN=maktaba-name-request`) | `200 {"home_id", "domain", "name": "*.<home id>.<domain>"}`. The first call assigns the domain, with the picker of 50.15 §4. Every later call gives the same answer. |
| `POST /v1/direct/certificates` | `{"csr": "<base64 DER>"}` for exactly `*.<home id>.<domain>`, where the home ID is the CSR key's | `202 {"state": "pending"}`: queued for the worker. `409 direct_not_due`: a certificate with more than a third of its life left, or a CSR already waiting. `400 direct_bad_csr`: a bad signature, another name, or an unknown home. |
| `GET /v1/direct/certificates/{home_id}` | none | `200 {"state": "none" \| "pending" \| "issued" \| "failed", "chain": "<PEM>", "not_after", "error"}`. The chain is public: it is in the CT logs anyway. `404 direct_unknown` for a home ID the cloud doesn't know. |

- **Off switch in the cloud.** `direct.anonymous = false` makes all three answer
  `404 direct_off`. So does a cloud with no `direct.domains`, or with `direct.enabled = false`.
  The tunnel's frames of 50.15 are unaffected.
- The worker issues these CSRs exactly as it issues a linked home's (50.15 §3–4): ACME DNS-01,
  the challenge answered by the responder, Let's Encrypt within each domain's weekly budget,
  then ZeroSSL, then Google Trust Services. A failed order drops the CSR and keeps the error,
  which `GET` returns as `failed`; the home sends a new CSR after its wait.

### 3. Abuse, limits and the Let's Encrypt budget

- **Per source**, counted in each api process's memory (a /24 for IPv4, a /56 for IPv6):
  - at most **5 new home IDs a day**: a home asks for its name once in its life, and a
    household rarely runs more than one;
  - at most **120 requests an hour** to `/v1/direct/*` (a home polls once a minute only while a certificate is pending).

  Past either limit the answer is `429 direct_busy` with `Retry-After`. The prefix is held in
  memory for the window only and never written down.
- **In all, a cap on new names:** at most `direct.anonymous_daily_new` (default **500**) new
  home IDs a day across the cloud. Past it, `429 direct_busy` until midnight UTC. The cap
  bounds what a botnet with many addresses can spend. Linked homes asking over the tunnel are
  not counted.
- **Per home:** a CSR is accepted only when one is due (no certificate yet, or two thirds of its
  life gone), none is already waiting, and the last one was at least 6 hours ago. Each home
  then orders about one certificate every 60 days, well inside Let's Encrypt's 5 duplicate
  certificates a week for one name.
- **The weekly budget is shared.** A new home is assigned a domain by 50.15 §4's picker
  whatever way it asked: 45 new certificates a domain a week from Let's Encrypt, then the
  overflow CAs, which have no such limit. Renewals don't count. With N domains, Let's Encrypt
  covers about 45 × N new homes a week, and the overflow covers the rest. The admin fleet page
  and the `direct_overflow` alert (50.15 §4) say when to add a domain.
- **Lapsed homes are forgotten.** A home with no account that hasn't asked anything for 120
  days (`last_seen_at`) is deleted by the worker: its row and its chain. Its name stops being
  renewed, and its certificate has run out by then. If it comes back, it is a new home with a
  new name.
- **The responder is unchanged:** it answers only the configured domains, with no recursion and
  a per-source rate limit. It doesn't log the names it is asked.

### 4. The home

- **The setting:** `rules.public_name` (`enabled`), a section of `core.api`, so it is in every
  bundle. It is **on by default** and off offline (#640). It is on **Settings → Storage &
  discovery** as *A secure name for this home*, with the words below and what it sends (§6). Turning it off stops every request to the cloud for it. The home then
  presents only its own CA's certificate, takes the name out of `/api/discovery/home`, and
  keeps the key and the last chain on disk, so turning it back on needs no new name.
- **The loop** `api:public_name` belongs to `core.api`, beside `api:home_web_cert` (35.17 EC8),
  so it runs in every bundle with no cloud link. Every 30 seconds it reads the setting:
  - with no name yet, it asks for one (`POST /v1/direct/names`);
  - when the certificate is due, it sends a CSR;
  - while one is pending, it reads the certificate each minute, and every 6 hours otherwise;
  - it keeps a chain only when the chain is for its key and its name;
  - on `429` it waits for `Retry-After`; on any other failure it waits 5 minutes, then doubles
    the wait, up to 6 hours.

  The cloud's address is `MAKTABA_CLOUD_API_URL`, default `https://api.maktaba.tv`.
- **The web port presents it by name.** The web port's TLS (35.17 D1) picks the certificate by
  SNI: a name under `.<home id>.<domain>` gets the public chain, and anything else gets the
  home's own web certificate as before. The LAN name is
  `https://<ip label>.<home id>.<domain>:<web port>` (8088 by default) for each private IPv4
  address of the home. The direct listener of 50.15 (`:8444`) presents the same chain.
- **Discovery lists it.** `GET /api/discovery/home` adds each LAN name to `urls` while the
  certificate is valid for at least another day, and says the name's home ID as `name_id`
  (the instance `id` is another ID). The launchers move to a name in `urls` whose first label
  is the address they found the home at and whose second is `id` or `name_id`, once that name
  answers with the same `id` (35.17 EC5).
- **Settings shows it:** `GET /api/public-name` (admins):
  `{"enabled", "state": "off" | "asking" | "pending" | "ok" | "failed" | "busy", "name",
  "not_after", "error", "lan_urls"}`. It exists with or without the cloud link. The settings page tries the LAN names from the browser and
  explains the router option (50.15 §3) when the name fails but the address works.

### 5. A home that is also linked

- **One name.** A linked home whose name came from §4 tells the cloud which key is its own.
  It adds `key_csr` to its `META_ENDPOINTS` report (50.15 §1): a CSR from its key whose
  subject is `CN=bind:<server_id>`. The tunnel proves the server ID, and the CSR proves the
  key. The cloud then attaches that home's certificate row to the server. That serves the
  outside check, the `direct` entry of the home list, and its `local` and `local_ip` entries.
  A row already attached to another server is never moved.
- Once the public name has its certificate, the direct-access loop (`api:direct_cert`) no
  longer asks for a name or sends CSRs over the tunnel, and the direct listener presents the
  public chain. The name comes from §4, and the tunnel carries only the endpoints, the binding
  and the checks. With the public name off, or before its first certificate, it works as
  before, over the tunnel.

### 6. Privacy: what the home sends, without an account

Each request goes from the home to `api.maktaba.tv` over HTTPS:

- **the home's public key and its ID**, inside each CSR;
- **the CSR**: the public key, and either `maktaba-name-request`, `*.<home id>.<domain>` or
  `bind:<server_id>` (the last only on a linked home, over its tunnel);
- **the request's own source address**, which every connection shows. It is used in memory for
  the rate limits and isn't stored.

Nothing else is sent: no account, email, server ID (except the binding above), library,
title, LAN address or device name. The cloud keeps the home ID, its domain, its CA, the CSR
until the certificate is issued, the public chain, and the times of issuing, renewing and the
last request, until 120 days after the home's last request.

Two third parties see the name:

- **the certificate authority** (Let's Encrypt, ZeroSSL or Google Trust Services) gets the CSR;
- **public Certificate Transparency logs** list `*.<home id>.<domain>`, a random-looking label
  that names no person, slug or address (50.15 edge cases).

When an app or TV on the home's network resolves the LAN name, its DNS resolver asks Maktaba's
name server for `<lan address label>.<home id>.<domain>`. The name server answers from the
name alone and keeps no log of the names asked.

The privacy pages say this: `docs/app-privacy.md`, and the website's privacy page
(`web/packages/website/copy/legal/privacy.*.md`, *A secure name for your home*).

## Acceptance criteria

- **Given** a fresh home with no account, **when** it starts with the setting at its default,
  **then** within 5 minutes (Pebble in CI) it has `*.<home id>.<domain>`, where the home ID is
  its key's, and `https://<ip label>.<home id>.<domain>:8088` serves its pages with a
  certificate the system trusts.
- **Given** the setting turned off, **when** the loop runs, **then** no request goes to the
  cloud, discovery lists no name, and the web port presents only the home's own certificate.
- **Given** a CSR for another home's name, or one with a bad signature, **when** it is posted,
  **then** `400 direct_bad_csr`, and nothing is queued.
- **Given** a home whose certificate has 80 days left, **when** it posts a CSR, **then**
  `409 direct_not_due`.
- **Given** 5 new names from one source today, **when** a sixth key asks, **then**
  `429 direct_busy` with `Retry-After`, and a known home from that source still gets its
  answer.
- **Given** `direct.anonymous = false`, **when** any of the three is asked, **then**
  `404 direct_off`, and linked homes still get names over the tunnel.
- **Given** a linked home with a public name, **when** it reports its endpoints with
  `key_csr`, **then** its home list has `local` entries on that name, and its outside check
  uses it.
- **Given** a home with no account and no request for 120 days, **when** the worker runs,
  **then** its row is gone.
- **Given** a Samsung, LG or Roku TV and a home with a public name and no account, **when**
  the TV finds the home on the LAN, **then** it moves to the name and signs in (35.17 EC5).

## Test cases

| ID | Type | What |
|---|---|---|
| T01 | unit (cloud) | `direct.KeyHomeID`: a fixed key's ID; the same in the home's Go (`directaccess.KeyHomeID`). |
| T02 | integration (cloud) | `/v1/direct/names`: assigns once, the same answer again; a bad CSR refused; `direct_off`. |
| T03 | integration (cloud) | `/v1/direct/certificates`: the name checked, not due, waiting, 6 hours; the worker issues; `GET` returns the chain. |
| T04 | unit (cloud) | the limits: 5 new names per source, 120 requests an hour, the daily cap; a known home past the new-name limit. |
| T05 | integration (cloud) | the binding: `key_csr` with the tunnel's server ID attaches; another server's row is not moved; a CSR for another server ID refused. |
| T06 | integration (cloud) | the purge at 120 days; a linked row is never purged. |
| T07 | unit (home) | the loop against a fake cloud: name, CSR, pending, chain kept, `429` waits, the setting off sends nothing. |
| T08 | unit (home) | the web port's SNI: the name gets the public chain, an address the home's own. |
| T09 | unit (home) | discovery lists the names only while the setting is on and the chain is valid. |
| T10 | web | the settings section, in English and Arabic. |

## Edge cases

- **The router blocks the name** (DNS rebinding): the name doesn't resolve on that LAN. The
  apps that pin keep the raw address. AirPlay falls back to the device's LAN proxy (35.17 D7).
  The launchers keep explaining the router option (35.17 EC5).
- **No internet:** the home keeps its last chain. With the chain run out, discovery lists no
  name and the TVs say so (35.17 EC5).
- **The key is lost** (a home rebuilt without its backup): a new key is a new home ID and a
  new name. The old name lapses, and the TVs find the new one on the LAN.
- **Two homes on one network:** each has its own key, ID and name.
- **The cloud is down:** the home keeps its chain, renews at two thirds of its life and has a
  month of margin.

## User-facing strings

| Key | EN | AR |
|---|---|---|
| `direct.publicName.title` | A secure name for this home | اسم آمن لهذا الجهاز الرئيسي |
| `direct.publicName.toggle` | Get a secure name for this home from Maktaba, so TVs and AirPlay can reach it on your network | احصل من مكتبة على اسم آمن لهذا الجهاز الرئيسي، لتصل إليه أجهزة التلفاز وAirPlay على شبكتك |
| `direct.publicName.what` | The home sends Maktaba its public key and a certificate request, with no account. Maktaba never sees your library or your addresses. | يرسل الجهاز الرئيسي إلى مكتبة مفتاحه العام وطلب شهادة، دون حساب. لا ترى مكتبة مكتبتك ولا عناوينك. |
| `direct.publicName.ok` | Secure name ready until {date}. | الاسم الآمن جاهز حتى {date}. |
| `direct.publicName.pending` | Getting a secure name… | جارٍ الحصول على اسم آمن… |
| `direct.publicName.failed` | Couldn't get a secure name. The home will try again. | تعذّر الحصول على اسم آمن. سيحاول الجهاز الرئيسي مرة أخرى. |
| `direct.publicName.busy` | Maktaba is busy. The home will try again later. | مكتبة مشغولة. سيحاول الجهاز الرئيسي لاحقًا. |
| `direct.publicName.off` | Off. TVs that can't check this home's code won't reach it on your network. | متوقف. لن تصل إليه على شبكتك أجهزة التلفاز التي لا تستطيع التحقق من رمز هذا الجهاز الرئيسي. |

## Build plan

| Where | Change |
|---|---|
| `cloud/migrations/` | `direct_homes` (new): keyed by `home_id`; `public_key` and `server_id` (nullable) unique; the CSR, the chain, `last_seen_at`. `direct_certs` of 50.15 is unchanged; a bound `direct_homes` row is preferred over it. |
| `cloud/internal/direct/` | `KeyHomeID`, CSR checks for the name request and the binding. |
| `cloud/internal/handlers/directnames/` (new) | The three routes, their limits, `direct_off`. |
| `cloud/internal/stores/` | `direct_homes.go`: the assign, the CSR, the binding, the purge; `direct.go` reads bound rows first and counts both tables in the picker. |
| `cloud/internal/relay/direct.go` | `EndpointsPayload.KeyCSR` and the binding. |
| `cloud/internal/directjobs/` | Issue by home ID; the purge. |
| `cloud/internal/config/` | `direct.anonymous` (default true), `direct.anonymous_daily_new` (default 500). |
| `api/internal/directaccess/` | `KeyHomeID`; the public-name loop; `Status.PublicName`; the binding in the endpoints. |
| `cmd/maktaba-server/` | The web port's SNI (`serve_https.go`); the key's directory for the home's API with or without the relay agent. |
| `api/` (`discovery_home.go`, `direct.go`), `shared/components/catalog.toml`, `pipeline/…/public_name_settings.py` | The names and `name_id` in discovery; `api:public_name` and `rules.public_name` in `core.api`; `GET /api/public-name`. |
| `web/src/` settings, `en.json`, `ar.json` | The section and its strings. |
| `docs/app-privacy.md`, the website's privacy page | §6. |

## Rollout

1. Cloud: deploy with `direct.anonymous = true`, once the domains are delegated
   (`docs/cloud-single-node.md`, *Direct names*). Until then the routes answer `direct_off`, and
   homes wait, asking again every 6 hours.
2. Home: ships with the setting on. Nothing happens until the cloud answers.

## Rollback

- Cloud: `direct.anonymous = false`. Homes keep their chains until they run out, then the TVs
  say so.
- Home: the setting off.
