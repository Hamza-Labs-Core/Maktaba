# Story 54.45 — Maktaba's plugins as store packages

> Epic 54 · Phase 5 · Depends on: 54.14, 54.15, 54.16, 54.22, 54.27, 54.44 · Needed by: 54.46 to 54.51 · Partly built

## Why

A plugin Maktaba publishes is a store plugin whose publisher is Maktaba. Today it is not a package at all: its code rides in the pipeline wheel and its manifest in a bundle embedded in the server, so it cannot be installed, removed or updated on its own. This story makes each one a real signed package that the store lists under the verified publisher Maktaba. It reverses the part of README §15.6 that said the store never lists, countersigns or serves a `tv.maktaba.*` package.

## Description

### 1. One package per plugin

- `tools/plugins/build.py` (planned in 54.27 §2, not built) builds one `.mkplugin` per folder of `plugins/first-party/` except core's: manifest, strings, named statements, and the plugin's Python code as its own wheel. The plugin's code leaves the pipeline wheel; `_lib` becomes a wheel the packages depend on.
- The package carries no heavy dependency. ML wheels, models and `yt-dlp` stay Epic 51 assets that the plugin's component `requires`, installed when the plugin is.
- Core's plugin (`tv.maktaba.core-media`) is not packaged for the store: it stays in the server and its wheel.

### 2. The publisher

- The store has one publisher account for Maktaba, marked verified by the store operator. Only it may submit an id under `tv.maktaba.` (the store refuses the prefix to anyone else, as the manifest check already does at install).
- A Maktaba package is signed by Maktaba's developer key and countersigned by the store after the same automated checks as any plugin (54.16), plus the trusted-manifest checks of 54.22.

### 3. What makes `[trusted]` count

Today `[trusted]` counts when the package's `files.json` digest is in the running release's signed checksums and its version equals the server's. With packages delivered apart from the release, it counts when the package is countersigned by the store, its developer key is Maktaba's (pinned in the server's trust root, 54.14), and its named statements are exactly the ones the running server embeds for that plugin. **A Maktaba plugin's database statements change only with a server release** (decided 2026-11-19): there is no signed list of statements per plugin version, and a package whose statements differ from the server's is refused, so a server never runs SQL it did not ship. A package that fails any of these is refused with `plugin_trusted_unsigned`.

### 4. Where packages are published

- In the store catalog, for homes that reach the store.
- On each Maktaba release's download page as files, for offline homes (54.49).

## Decided

- **Statements move with the server** (2026-11-19). A Maktaba plugin's database statements change only with a server release, as README §15.6 has it for the schema they run against. §3 checks a store package's statements against the server's own, rather than a signed list per plugin version with a server range.

## Tests

- A package built from each folder installs through the existing install path in a scratch home and runs its stages with parity (54.26).
- The store refuses a `tv.maktaba.*` id from any account but Maktaba's.
- Every refusal of §3 answers `plugin_trusted_unsigned` and runs nothing.

## As built

- **One package per plugin but core's.** `tools/plugins/build.py` leaves out a plugin whose
  `[trusted]` component is not switchable in the catalog (`tv.maktaba.core-media`, for
  `core.pipeline`): core is not a plugin. The release check (`fp-packages`) refuses a core
  package, so a release carries one package for each other plugin (13 today). Moving the
  plugins' code out of the pipeline wheel waits for 54.47: the runner loads the code from the
  wheel, and taking it out would stop every stage.
- **Signed by Maktaba's key.** `build.py --developer-key <file>` signs each package's
  `files.json` with Maktaba's developer key: the seed in base64, as `mkp keys new` keeps it.
  It uses `shared/plugins/cmd/fp-sign` and `mkplugin -developer-sig`. The signature sits beside
  `files.json` and is not listed in it, so the release's signed checksums are the same either
  way. `release.yml` signs with the `MAKTABA_PLUGIN_SIGNING_KEY` secret. Without it (a fork) it
  warns, builds unsigned and submits nothing.
- **The pin.** `shared/plugins/maktaba-keys.json`, embedded in the signed server binary, lists
  Maktaba's developer key ids. It holds one (2026-12-22); a test derives that id from the
  public key and fails if the list changes without it.
- **The rule, §3** (`shared/plugins/fppackage.CheckStore`). A store package of a Maktaba plugin
  is trusted only when all of these hold:
  - it is a plugin of the server's bundle, with a switch;
  - the store countersigned it (`store.sig` at level automated or reviewed, by a store key the
    home verified);
  - its `developer.sig` is by a pinned key;
  - its manifest, strings and statements are exactly the server's at the server's version
    (`CheckContents`);
  - its wheel is that plugin's code in the server's own pipeline wheel, digest for digest both
    ways. The caller passes that wheel's RECORD (below); without it, nothing is trusted;
  - every file matches the signed `files.json`, read again by the check itself.
  
  As decided, the statements change only with a server release, so a package bringing other
  SQL is refused. Every refusal is `plugin_trusted_unsigned`; another version is
  `plugin_trusted_version`.
- **Where the RECORD comes from (decided 2026-12-22).** From the pipeline the home runs: the
  `RECORD` of the one `maktaba-pipeline` installation in the pipeline's own Python environment
  (`plugins.PipelineRecord`), at the server's version.
  - It is the list the plugin runner already checks its files against before it imports any
    (`maktaba_plugin_runner.trust`). So the code compared with the package is the code that
    runs, and a changed file still stops the runner.
  - It is there on every home and in both variants of a release (54.50): Core leaves out a
    plugin's package, packs and models, and its code stays in the signed pipeline wheel, a few
    source files that nothing imports while the plugin is not installed. Taking the code out
    waits for the update path (54.47). Then only the source of this list changes.
  - Rows for the bytecode an installer writes are left out, as the runner leaves them out. No
    installation, more than one, another version or an editable one is a refusal that says so.
- **One implementation for both checks.** The content and wheel checks moved from
  `api/internal/plugins/firstparty` into `shared/plugins/fppackage`. The release's own check
  and the home's store check now run the same code, and the install path (54.46, in the
  supervisor) can call it.
- **The store's publisher, §2.** A store admin sets the one Maktaba publisher account
  (`POST /v1/admin/maktaba-publisher {account}`, passkey confirmed, audited). The account gets
  the prefix `tv.maktaba` of kind `maktaba` (catalog migration `0006`), which is never claimed
  and is held by one account only (`409 maktaba_publisher_taken`). `prefixCovers` gates both
  a submission's start and check C2. Maktaba's own ids (`tv.maktaba.*`, community prefixes
  aside) are covered only by that prefix, and that prefix covers no community id.
- **The store's checks of a native package.** The store reads a Maktaba id's manifest in the
  trusted mode. The Rust validator gained `validate_trusted`, rule for rule with Go's
  `ValidateTrusted`, and every first-party manifest of the repo is valid only in that mode. A
  `native-python` package of one of those ids has no component, so the checks change:
  - C4 checks its shape: exactly the manifest, the two strings files, `statements.json` and its
    wheel named for its version (`package_native_shape`);
  - C3 takes its exact `=<version>` as an upper bound;
  - C5 is skipped, since there are no imports;
  - C7's static rules scan the wheel;
  - C8 and C10 run nothing, as there is no component;
  - C12 is skipped. Its rules are for a third party's stages (after core's, and joined to other
    plugins only by published events), while these are the server's own stage graph, checked
    when a release is built. Until then it refused `repair`, `transcription` and `youtube`
    outright. No Maktaba plugin publishes an event, so no other flow reaches one;
  - the files a manifest's `[trusted]` keys name (the review plugin's action inputs and data
    queries) are not in the package, and the store does not ask for them. They are the server
    bundle's, which the home reads and holds the manifest to.
  
  The home then holds it to its own server (§3).
- **A release submits its own packages, §2.** Every release brings a version of each plugin,
  and a workflow holds no passkey, so the store takes a release's submission by signature
  (`store/web/releases.ts`): `POST /v1/releases/submissions`, `POST …/{id}/uploaded` and
  `GET …/{id}`. Each request is signed with the developer key the Maktaba publisher registered,
  the key that signs the packages, over the store's host, the method, the path, the time, a
  nonce and the body's digest. It is good for 5 minutes and once. There is no bearer secret to
  keep or leak.
  - The key opens nothing else: only ids of the publisher's prefix, only submissions, and
    nothing of the account's keys, prefixes, listings or other plugins.
  - Every rule of a submission holds: the store's switch, the agreement, an active key and the
    size limits. Each start is in the audit log.
  - A release that runs again resumes its own submission. The same version with another package
    is `409 version_exists`.
  - Submissions record how they came (`channel`, catalog migration `0009`).
- **The release's side, §2, §4** (`api/tools/fp-submit`, the `plugin-store` job of
  `release.yml`, after the release is signed).
  - It checks every package before the first request: signed by this run's key, a key this
    release's own servers pin. A version the store refuses can never be submitted again, so a
    package built wrong must not reach it.
  - With each package goes its source archive, made by `git archive` at the release's commit:
    the plugin's folder and what `build.py` needs. A test builds the package again from it,
    byte for byte. The notes name the Maktaba version and link to its release, in English and
    Arabic.
  - It waits for the store's checks, not for a person. A package approved, or waiting for a
    reviewer, passes; a refused one fails the job, since homes on that version cannot install
    that plugin, and so does one whose checks have not finished after the wait (20 minutes).
    Nothing needs the job, so it never holds a release back.
  - Running the job again resumes each submission, and sends again a version whose checks the
    store ended (`runner_timeout`). A pre-release has no package (54.27) and
    submits none. An upload URL is never printed.
- **The store's own fault refuses no version.** When the store's key list is missing or lapsed,
  the checks stop and run again. They used to block the version, which could then never be
  submitted again. After the queue's retries, the 10-minute sweep queues them again
  (`requeueStalled`), whatever the checks had done before they stopped:
  - after 15 minutes, and again after 15 more. Checks still not finished at 45 minutes are
    54.16's timeout's (`expireChecks`), which frees the version. No submission is due for both;
  - a member that waits for its flow is queued again only when nothing is left to wait for: every
    member is in, or one was refused. A flow taken by a run that died is given back first
    (`flow_submissions.claimed_at`, catalog migration `0010`);
  - a submission whose isolated runner is at work is left to its report or the timeout. Checks
    that end after the timeout took their submission publish nothing.
- **What is approved without a person (decided 2026-12-22).** A home installs a Maktaba package
  only at its own server's version, so a version waiting for a person is one its homes cannot
  install. The rule of 54.16 §2 is kept where a person can judge something:
  - the first version of every plugin goes to a person;
  - so does a version with a new capability, panel or stage, a changed `[trusted]` table (the
    tables, files, programs and hosts it may use), any check's warning, or an open malware or
    data-misuse report on the plugin;
  - any other version submitted by a release is approved with level `automated`. Two parts of
    54.16 §2 do not apply to it: the 5 % random sample, and the wait for the isolated run,
    which has no component to run. C6's warning about a link in the strings is kept in the
    report and does not send it to a person: the review plugin's credit names the Quran text's
    site, as its licence asks.
  - The same version submitted from the console goes to a person.
  
  This loosens nothing on a home. §3 lets a home run a package only when every file of it is
  its own signed server's, so an approval lists a package and vouches for no code.
- **An approval is told only once it is published.** The checks' automatic approval is recorded
  in the same database batch as the version it publishes, after the signed package is on the
  CDN. When that fails, the submission stays `checking` and its checks run again; a flow whose
  decision fails part way is taken up again, each member keeping what was decided for it. A
  version the store frees after a fault of its own starts again at the release's next run.
- **The publisher may review its own first versions** when it is a `store_admin` (audited
  `self_approved`). An account that is only a reviewer may not.
- **The package checked is the package signed.** An upload URL lives an hour, longer than the
  checks. The checks and the countersignature now both hold the stored package to the digest
  that was submitted (`package_changed`), for every developer.
- **Installed with parity.** The install path is 54.46's. The plugin's code runs from the
  pipeline either way, so a plugin from the store and the bundled one are the same.
- **Tests.**
  - `shared/plugins/fppackage/store_test.go`: the trusted case at both levels, and every
    refusal. These cover no store signature, no store keys, another developer's key, an empty
    pin, other statements or a wider manifest signed by both keys, a `files.json` changed after
    signing, core's plugin, another version, a third-party id and an unknown one. Each rule was
    seen failing its test when removed.
  - `api/internal/plugins/firstparty/release_test.go`: a package built with `--developer-key`
    and countersigned is trusted by `CheckStore`, its `files.json` and the release's check
    unchanged. Core is never packaged, and a core package in a release is refused.
  - `fp-sign`'s and `mkplugin -developer-sig`'s own tests, and `test_build_packages.py`.
  - `store/test/workers/maktaba.test.ts` covers the publisher and the submissions:
    - only a store admin with a passkey sets the publisher, only for an active developer and
      only once, and `tv.maktaba` cannot be claimed;
    - `prefixCovers`'s cases;
    - another account's `tv.maktaba.*` submission is refused at its start;
    - the publisher's native package passes C2 to C4, skips C5 and C8, and goes to a person;
    - a file more is blocked at C4;
    - the publisher cannot enter a community prefix.
  - `store/test/workers/releases.test.ts` covers the release's path: every way a signed request
    is refused, that the key opens nothing else, a release that runs again, which versions go to
    a person, and a publication that fails. `first-party.test.ts` builds the real packages (`build.py`, a test key) and
    takes each through every check, so a manifest the store would refuse fails CI and not a
    release.
  - `api/tools/fp-submit/main_test.go`, against a store that checks each signature: every
    package submitted once, a second run, a refused package beside approved ones, checks that do
    not finish, bad packages
    and keys sending nothing, faults of the line, and no upload URL in an error. The store and
    the tool are held to one signed request, `shared/plugins/testdata/developer-request.json`.
    `tools/ci/tests/test_release_plugin_store.py` holds the workflow's job to its rules.
  - The Rust tests: every first-party manifest is valid only trusted, the trusted mode is no
    wider than Go's, and a native package is read trusted, its shape checked.

