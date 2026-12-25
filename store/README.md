# The Maktaba plugin store

Epic 54 Phase 2 (`specs/epics/54-plugins/`, stories 54.14–54.18). The store is **its own
service, independent of Maktaba Cloud** (README §6.0): its own accounts, database, deploy and
hostname, all on Cloudflare, no VPS. Nothing here imports `cloud/` or calls `api.maktaba.tv`
(a test and a CI step check it).

| Folder                      | What                                                                                                                                                                                                     |
| --------------------------- | -------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `signing/`                  | The signer and verifier (story 54.14): canonical JSON, Ed25519 on WebCrypto, the chain of trust. The same rules as the home's Go (`shared/plugins/pluginsig`) and the SDK's Rust (`plugind/crates/sig`). |
| `scripts/gen-vectors.ts`    | Writes `shared/plugins/testdata/signatures/`, the vectors all three check (`npm run vectors`; CI runs `--check`).                                                                                           |
| `scripts/drill-rotation.ts` | The online key rotation drill (54.14 §5, T06), run by the `store` CI job against the Go verifier.                                                                                                        |

```sh
npm ci
npm run build    # the WebAssembly (needs rustup's wasm32-unknown-unknown target) and the console
npm test         # vectors current, typecheck, vitest (Node, jsdom, and Miniflare for the Worker)
```

No test calls Cloudflare, DNS, email or a payment provider: Miniflare and fakes only.

Every key the tests and vectors use is a **test key** made from a public label: anyone can
recompute it, and no real build trusts one (`TestTheCommittedRootListsNoTestKey`).

## Going live: what the owner does

Done so far (2026-11-30): step 4's D1 databases, R2 buckets and queues exist and their ids are
in `wrangler.jsonc`. Nothing else below has been done. The code ships dark: the committed root
(`shared/plugins/plugins-root.json`) holds no keys, so no home accepts any store signature, and
every plugin file is Unreviewed until these steps are done.

### 1. The two plugin root keys (offline, once)

The root keys sign only `store-keys.json`, a few times a year. They never touch a network.
`scripts/keys.ts` (Node 20 or newer, `npm ci` done beforehand) makes and uses them.

1. On an offline machine (networking off, ideally booted from a live USB), with two encrypted
   USB sticks mounted:

   ```sh
   npx tsx scripts/keys.ts new /Volumes/KEY-A r1
   npx tsx scripts/keys.ts new /Volumes/KEY-B r2
   npx tsx scripts/keys.ts root --version 1 --key /Volumes/KEY-A/r1.key --key /Volumes/KEY-B/r2.key > plugins-root.json
   ```

2. Keep the two sticks **in two different places** (for example a home safe and a bank deposit
   box). Either key can sign; losing both means a server release with a new root.
3. Commit `plugins-root.json` (public keys only) as `shared/plugins/plugins-root.json` in a pull
   request; it ships in the next server release (a test refuses a root that lists one of the
   vectors' test keys). **Never commit, paste or upload a `.key` file.**

### 2. The store's online key S (yearly)

1. On the same offline machine, make S on a third encrypted stick (its offline copy) and sign
   the key list with either root key:

   ```sh
   npx tsx scripts/keys.ts new /Volumes/KEY-S s-2027
   npx tsx scripts/keys.ts store-keys --version 1 --root /Volumes/KEY-A/r1.key \
       --store /Volumes/KEY-S/s-2027.pub --months 13 > store-keys.json
   ```

   For paid plugins (story 54.19), make the entitlement key E the same way on its own stick
   (`npx tsx scripts/keys.ts new /Volumes/KEY-E e-2027`) and add `--entitlement
   /Volumes/KEY-E/e-2027.pub`: the list then names it with `use: "entitlement"`, and a home
   accepts an entitlement only from a key listed so.

2. Set S's seed (the one line in `s-2027.key`) as the Worker secret **`STORE_SIGNING_KEY`** of
   the store's Workers (story 54.15): `wrangler secret put STORE_SIGNING_KEY`, typed or pasted
   by the owner at the prompt, never in a file, a shell history or a log. The entitlement key E's
   seed is a separate secret, **`STORE_ENTITLEMENT_KEY`** (`wrangler secret put
   STORE_ENTITLEMENT_KEY`); without it a home's entitlements route answers
   `entitlements_unavailable` and no paid plugin can be used. Paid packages' download URLs
   are signed with a third, **`PAID_URL_KEY`** (`openssl rand -base64 32`, then `wrangler
   secret put PAID_URL_KEY`); without it a paid plugin cannot be downloaded
   (`paid_downloads_unavailable`).
3. Upload `store-keys.json` to the CDN bucket (story 54.15). From then on each release
   embeds the current `store-keys.json` and `revoked.json` by itself (`release.yml`'s
   `plugin-lists` job, #755), verified by the committed root: **the CDN must be up when a
   release runs**, or the release fails until it is (it never ships stale lists). The copies
   committed in `shared/plugins/` are only the floor a release refuses to go below.
4. **Each year**: make the next S, sign a store-keys.json (version + 1) listing both while
   the store re-signs every live package with the new key, then one more without the old key.

### 3. If a key is compromised

- **S:** sign a new `store-keys.json` without it (R1 or R2), upload it, and run the store's
  re-sign job with the new S. CI runs this drill on every change (`store` job).
- **R1 or R2:** the other root key signs `plugins-root.json` version N+1 without it; ship it in
  a server release.

### 4. Cloudflare: the account and the resources

All on the owner's Cloudflare account (Workers Paid, $5 a month, shared with any other Worker
on it). Create, then put each id in `store/wrangler.jsonc` in a pull request:

| Resource            | Name                                                                                                 | Notes                                                                                                                       |
| ------------------- | ---------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------------- |
| D1 database         | `store-accounts`, `store-catalog`, `store-installs`, `store-commerce` (paid plugins, 54.19)                                               | `wrangler d1 create <name>`; their ids replace the `00000000-…` placeholders (the deploy refuses to run with a placeholder) |
| R2 bucket           | `maktaba-plugins`                                                                                    | public, through the custom domain below; turn on object versioning                                                          |
| R2 bucket           | `maktaba-plugins-private`                                                                            | never public; lifecycle rules deleting `exports/` and `report-logs/` after 90 days                                          |
| Queues              | `store-checks`, `store-catalog`, `store-mail`                                                        | `wrangler queues create <name>`                                                                                             |
| Durable Objects     | `AccountGuard`, `IpBucket`, `PairingCode`, `CatalogWriter`                                           | made by the first deploy (the `migrations` block)                                                                           |
| R2 API token        | read and write on `maktaba-plugins-private` only                                                     | for the presigned upload URLs (secrets below)                                                                               |
| API token for CI    | Workers Scripts, D1, R2, Queues, Durable Objects edit, on this account only; **no** DNS or zone edit | the org secret `CLOUDFLARE_API_TOKEN`, with `CLOUDFLARE_ACCOUNT_ID`                                                         |
| WAF rate-limit rule | on `plugins.maktaba.tv/admin*` and `/v1/admin*`                                                      | 60 requests a minute per IP (54.15 §7)                                                                                      |

**Uploads from the console.** The submit page sends both files from the browser to
`maktaba-plugins-private` by presigned URL, which takes two settings:

- the bucket's CORS rule: origin `https://plugins.maktaba.tv`, method `PUT`, header
  `content-type`. The page sends no other header.
- `R2_ACCOUNT_ID` (step 7), the 32-hex account id: the Worker adds
  `https://<R2_ACCOUNT_ID>.r2.cloudflarestorage.com` to the console pages' `connect-src`
  (`consoleCSP` in `web/http.ts`). With any other value the browser refuses the upload.

### 5. DNS

`maktaba.tv` is on Cloudflare. Both names are proxied (orange cloud); neither points at a
server of ours:

- **`plugins.maktaba.tv`**: the Worker `store-web`'s custom domain (`routes` in
  `wrangler.jsonc`; the first deploy creates the record).
- **`plugins-cdn.maktaba.tv`**: the R2 bucket `maktaba-plugins`'s custom domain (R2, the bucket,
  Settings, Custom Domains). Cache everything; the store sets `Cache-Control` on each object
  (signed lists 60 s, packages a year, immutable).
  Paid plugins' packages are not in that bucket: `store-web` serves
  `plugins-cdn.maktaba.tv/paid/*` itself, through the second entry of `routes` in
  `wrangler.jsonc` (a zone route on `maktaba.tv`, made by the deploy), from the private bucket
  and only by a URL it signed for a home that bought the plugin (story 54.19 §6).
- Optional: a zone API token with Cache Purge only, as the Worker secrets `CF_ZONE_ID` and
  `CF_PURGE_TOKEN`, so a new revocation list is purged from the edge at once (otherwise homes
  see it within the 60 s cache).

### 6. Email

Every message is sent in English and Arabic from the `store-mail` queue. The default is
Resend's HTTP API (`MAIL_PROVIDER = "resend"` in `wrangler.jsonc`), sending as
`no-reply@maktaba.tv` (`MAIL_FROM`), the domain Maktaba Cloud already verified in Resend; its API
key is `MAIL_API_KEY`. Postmark (`MAIL_PROVIDER = "postmark"`, with its server token as `MAIL_API_KEY`)
is also supported in `web/mail.ts`. Until a live provider is set up, `MAIL_PROVIDER = "outbox"`
keeps messages in the private bucket and sends nothing.

### 7. Worker secrets

Each typed by the owner at `npx wrangler secret put <NAME>` in `store/`. None is ever in a
file, a log, a commit or a chat.

| Secret                                                      | What                                                                                                                                                                                                                                        |
| ----------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `STORE_SIGNING_KEY`                                         | the online key S's seed (step 2)                                                                                                                                                                                                            |
| `STORE_ENTITLEMENT_KEY`                                     | the entitlement key E's seed (step 2), for paid plugins; payment providers' own secrets are in `payments/README.md`                                                                                                                       |
| `PAID_URL_KEY`                                              | the key of paid packages' download URLs (story 54.19 §6): 32 random bytes, `openssl rand -base64 32`; without it a paid plugin cannot be downloaded                                                                                       |
| `MFA_ENC_KEY`                                               | 32 random bytes, base64 (`openssl rand -base64 32`): encrypts TOTP secrets at rest                                                                                                                                                          |
| `BOOTSTRAP_ADMIN_TOKEN`                                     | a long random string, used once (step 8), then deleted (`wrangler secret delete`)                                                                                                                                                           |
| `MAIL_API_KEY`                                              | the email provider's token                                                                                                                                                                                                                  |
| `R2_ACCESS_KEY_ID`, `R2_SECRET_ACCESS_KEY`, `R2_ACCOUNT_ID` | the R2 token of step 4 (presigned uploads)                                                                                                                                                                                                  |
| `EXPORT_PUBLIC_KEY`                                         | the public half (SPKI, base64) of an RSA-3072 key the owner keeps offline: `openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:3072 -out export-private.pem` then `openssl pkey -in export-private.pem -pubout -outform DER \| base64` |
| `CF_ZONE_ID`, `CF_PURGE_TOKEN`                              | optional, step 5                                                                                                                                                                                                                            |
| `RUNNER_DISPATCH_TOKEN`                                     | a fine-grained GitHub token on this repository only, Actions read and write, nothing else: it starts `store-check-runner.yml` (the isolated runner) for each submission                                                                     |

### 8. Opening

The store deploys dark: `SIGNUP_OPEN` and `SUBMISSIONS_OPEN` are `"false"` and the catalog is
empty. To open it:

1. Push a tag `store-v0.1.0` on main: `store-deploy.yml` runs the store's CI, applies the D1
   migrations and moves traffic to the new version gradually.
2. Upload `store-keys.json` (step 2) to `maktaba-plugins`.
3. Set `SIGNUP_OPEN = "true"` (a pull request to `wrangler.jsonc`), sign up, verify the email,
   add a passkey, and call `POST /v1/admin/bootstrap {token}` once with `BOOTSTRAP_ADMIN_TOKEN`:
   that account is the first `store_admin`. Delete the secret afterwards.
4. Grant `store_reviewer` to the reviewers (each with a passkey), then set
   `SUBMISSIONS_OPEN = "true"`. The isolated runner starts as the GitHub Actions fallback
   (`RUNNER = "github"`, with `RUNNER_DISPATCH_TOKEN`).
5. Set the Maktaba first-party publisher account (story 54.45 §2): call
   `POST /v1/admin/maktaba-publisher {account}` with a passkey-confirmed `store_admin` session
   for an active developer account to assign the `tv.maktaba` prefix. If that publisher account
   must later be replaced (for example after loss or compromise), call
   `POST /v1/admin/maktaba-publisher/move {account, reason?}` (passkey-confirmed `store_admin`,
   audited as `maktaba_publisher.move`): it atomically moves `tv.maktaba` and existing
   non-community `tv.maktaba.*` plugin rows to the new active developer account. Pending
   first-party submissions uploaded by the previous account are refused at approval time
   (`409 maktaba_publisher_changed`), while already-approved historical versions remain
   re-signable during store signing-key rotation as long as their original developer key stays
   active.
6. Let the releases submit Maktaba's plugins (story 54.45 §2). The publisher account of step 5:
   1. accepts the developer agreement and has a second factor;
   2. registers the public half of Maktaba's developer key on the console (Signing keys), or
      with `POST /v1/developers/keys {id, public}`. The private seed is only in the repository
      secret the release workflow reads, and the key's id is in
      `shared/plugins/maktaba-keys.json`, which every server embeds.
   
   The repository secret is `MAKTABA_PLUGIN_SIGNING_KEY` (the 32-byte seed in base64, as
   `mkp keys new` keeps it). The workflow's requests are signed with that key
   (`web/releases.ts`), so the store holds no secret for them. Revoking the key on the console
   stops them at once.

   The `plugin-store` job of `release.yml` submits each release's packages and prints where each
   one is. It fails when a version is refused, or when its checks have not finished in 20
   minutes. Fix what it says and use "Re-run failed jobs" within 7 days (the packages are that
   run's artifact). It resumes the submissions the store has, and sends again a version whose
   checks the store ended (`runner_timeout`). A version the store rejected for its own content
   stays rejected: the next release brings the next one.
7. Review each Maktaba plugin's first version. A `store_admin` may approve its own submission
   (audited `self_approved`), so the publisher account can do this itself when it is one; an
   account that is only a `store_reviewer` cannot approve its own. After that, a release's plain
   updates are approved automatically, and only a version that asks for more waits in the queue.
8. Once the root keys are in a server release (step 1), homes accept the store's signatures.

### The isolated runner

`check-runner/run.sh` runs C7's ClamAV scan, C8 (the sandbox run) and C10 (the rebuild from
source, `rebuild.py`). On GitHub Actions (`store-check-runner.yml`), `setup.sh` prepares the
machine while it still has a network; then `isolate.sh` runs the checks as the user
`store-check`, in new namespaces with no network, no capabilities and an empty environment, and
refuses to start if it finds a network. `selftest.sh` proves both in CI.

- **The Rust release** C10 builds with is written once, in
  `plugind/crates/mkp/template/rust/rust-toolchain.toml` (`check-runner/rust-version.sh` reads
  it). The Actions job, the container image and each project from `mkp new rust` all use it. When you
  raise it, developers must build with the new one to match; the report names the release.
- **Checks that stop on the store's side** (R2, D1 or its key list out of reach) refuse nothing.
  After the queue's retries the 10-minute sweep queues them again (`requeueStalled`), 15
  minutes after they were last queued, until the timeout below. The queue consumer's log says why they
  stopped.
- **A runner that never reports.** Every 10 minutes the sweep (`expireChecks` in
  `web/checks.ts`) ends submissions that have been `checking` for over 45 minutes with
  `runner_timeout`, emails the developer and frees the version. Uploads not finished within 2
  hours are withdrawn. Many timeouts at once mean the runner is broken: look at the
  `store-check-runner.yml` runs and `RUNNER_DISPATCH_TOKEN`.

### The isolated runner on Cloudflare Containers (optional, #756)

The checks' runner (C7's ClamAV scan, C8 the sandbox run, C10 the reproducible build) can run
on Cloudflare Containers instead of GitHub Actions: one container per submission, its
outbound internet off, no secret and no binding, handed the package and source by the
`CheckRunner` Durable Object (`objects/check-runner.ts`, `check-runner/serve.py`). To turn it
on:

1. Turn on Containers for the Cloudflare account (Workers Paid includes it; billed by use: one
   `standard-2` instance per submission while its checks run, at most 4 at once).
2. Give the CI token `CLOUDFLARE_API_TOKEN` the **Containers: Edit** permission on this account
   (the deploy builds `check-runner/Dockerfile` and pushes it to Cloudflare's registry). No new
   secret.
3. Set the repository variable **`STORE_RUNNER`** to `containers`. The next `store-v*` deploy
   uses `scripts/containers-config.mjs`'s config (the committed one, plus the container and
   `RUNNER = "containers"`).
4. Check one submission end to end on the admin pages (its report shows C7, C8 and C10 from
   the container). Then `RUNNER_DISPATCH_TOKEN` can be deleted.

To go back, set `STORE_RUNNER` to anything else and deploy again: the CI fallback runs.

### Rollback

`npx wrangler rollback` returns to the previous Worker version (migrations are additive);
D1 Time Travel restores data (`docs/runbooks/store-restore.md`). Delisting everything empties
the catalog; homes keep their installed plugins.
