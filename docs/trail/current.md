---
schema: 1
tag: v0.3.212
up_to_commit: 96bdd1a5d
built_from: v0.3.211
---

# Trail snapshot: v0.3.212



## Keep doing

**Working**
- Verify every claim before acting: search `origin/main` (not the stale checkout) and the code, not the spec, before saying something is missing, unfixed or undecided. (#1158, #1228)
- Prove each guard and new test by removing the fix or restoring the old behaviour and watching it fail; pair every refusal test or gate with a positive control. An assertion that depends only on a value the test itself sets proves nothing. (#1810, #679, #1639)
- Test roles, updates and restores against real homes, released binaries and old dumps. (#1591, #1609, #1605)
- Run the PR flow to the merge; ask only for real product decisions, filed in the decisions inbox. (d20261031-standing-rules, #1610)
- Merge only the reviewed head after reading each required rollup as green; stop watchers before reruns and check PR state after a failed merge call. (d20261107-watcher-check-name, #893, #1080)
- After each push, confirm the PR is MERGEABLE and the run is for the pushed sha. (#1120, #1049)
- Bring main in with `tools/dev/merge-main.sh`, check for markers, compile and re-run the suite. Read an old branch against what main gained since, not only for conflicts. (#826, #1240, #1994)
- Stack PRs touching the same files and merge in order; retarget each to `main` and push before merge because CI runs only on PRs to `main`. (#835, #1505, #1878)
- Use closing keywords before `#N` only to close it on purpose. (d20261107-closing-keyword-closed-a-pr)
- Put each event in its own trail-only PR and check it exists after the code PR merges. (#655, d20261110-epic59-stranded-trail-events)
- Independently review large or secret-handling changes and every fix round; check builds against merged schema and live-scale data. (#1243, #1878)
- Audit a story against main before building; a story with nothing to build says so. (#1322, #1342)
- Measure before naming a cause or calling a failure a flake; benchmark a processor before limiting threads. (#1319, #1419, #2086)
- Test media tools with hostile paths, and ensure cancellation reaches child processes; cleanup errors can hide the first failure. (#2096)
- Keep worktrees under `.claude/worktrees/` and remove merged ones. (d20261102-worktree-cleanup)
- Start a session and each new area with `trail recall "<words>"`, not by reading `current.md` whole. (#1869)
- One owner per branch; read a child's report as a claim and check the PR's state. (#1390, #1237)
- Map new API errors through the web app's existing `error.<code>` keys. (#873)

**Releases and live**
- Nothing touching update, restore or migration ships unless `update-rehearsal` passed on that exact commit. (d20261031-standing-rules)
- Every migration has a Down that undoes its Up; seed with `ON CONFLICT DO UPDATE`. (d20261107-rollback-down-scripts, #1497)
- Read live state read-only and reproduce on scratch before fixing; never stop live processes during an update watch. (d20261123-cic-lock-timeout)
- Tags come from `next_tag.py --green` only. (#730)
- Keep secrets out of output; optional-service release steps warn, not fail. (#78, #957)
- Upload release assets one per call, verify each is `uploaded`, and bound each call: retries do not end a hung request; asset timestamps show which upload stalled. (d20261130-release-upload-504-then-422, #2093)
- Prove deploy rollback by comparing the whole node before and after each injected failure, on a real VM for decisive cases. (d20261124-cloud-deploy-goes-back)
- A failed update holds for a person instead of auto-restoring a dump. (#1601)
- Prove a signing setup with a small manual workflow on main before a tag depends on it. Dry-run release scripts on PRs with the release's exact call forms and several files, and sign for real in PR CI with a throwaway certificate (`tools/release/win-sign/test-cert.ps1`). (#1930, #1935, #1938)

**Tests and CI**
- A code change ships with its tests in the same push. Run the affected-tests gate before every push; it maps from main's coverage, so add tests to a mapped file in the same package or name new ones in a `No-Test-Change` trailer. (#516, #1110, #1237)
- Run CI's own checks for what changed before pushing (gofmt, golangci-lint per module, `make lint-py`, `npm run typecheck`, `pytest tools/ci/tests`). (#825, #1497)
- Fix flaky tests at the root: a flaky-looking test is often a real bug. Read the log and failing step first; a second failure for the same reason is a defect, not a rerun. (d20261031-standing-rules, #1228)
- An unrelated flake gets one rerun, then its own small fix PR off main the same day; run the failing check on origin/main first. (#1243, #856)
- Read every failed job's log and group failures by message before fixing one: twelve UI failures were two causes. (#1027, #1550)
- Reproduce a race by forcing the interleaving (hold a transaction, slow one side), never by looping or adding sleeps. (#1383, #1002)
- A timing test proves it waits: make the awaited work slower than the old window, and put the old behaviour back to check it still fails. (#792, #1144)
- Before touching a UI wait, read the xcresult hierarchy, the ` t = ` lines and the recording. A UI retry keys on a deterministic signal and never repeats a tap that may have landed. (#1309, d20261122-xcode27-ui-failures)
- Inspect every new image at full size in both languages; pixel, size and count checks can miss black frames, clipped subtitles or wrong fonts. Pin noon and render with CI's image; retake whole sets when stale references pass tolerance. (#1307, #1565, #1593, #1630)
- Performance gates compare median process CPU across rounds on one runner; check main's runner spread before changing thresholds. (#690, #1059, #1144)
- Build perf and relevance fixtures with production shape, document length included; `EXPLAIN ANALYZE` before tuning. (d20261122-bm25-score-from-scan)
- Profile a slow test before trimming it, and meet budgets at the cause, never by raising caps. (#996, #1467)
- The unit tier's hard cap is 1.2 s a test: an exhaustive scan starts behind the `integration` build tag. (#2072)
- `ScratchDB` tests skip without `MAKTABA_TEST_PG_URL`, so a local pass without it proves nothing. Run pipeline suites on a fresh `initdb -E UTF8` cluster. (#858, #847)
- Re-check main's (and open PRs') newest migration slot right before push and merge; run `make compat-prev`. A stage version bump ships its goldens, seed migration and floors together. (#998, #750, #1497)
- NAS cells: read each cell's `report.json` before trusting a green, set `[schedule] quiet_hours = ""` in harnesses, and include a large library. (#1091, #1104, #1138)
- Run whole-stack rehearsal before pushing; set state through app routes and give every assertion a message. (#705, #953, #1922)
- Match fake servers and SDKs to real shapes, ranges and failures; check method/path and use distinct values. Test AI retrieval against a real model. (#864, #1354, #1511, #1994)
- Wait for the asserted state, never a fixed delay or "not busy"; bound async waits and wait for everything a screenshot shows. CI is slower than the Mac. (#1119, #1914, #1593, #1630)
- Pin clock-sensitive fixtures and reproduce time windows by moving the clock or `TZ=`, not by waiting. (#1772, #1265, #1560)
- Read `tools/ci/tests` before changing a workflow: they record why each choice was made. (#1862)
- Fetch pinned assets through `tools/release/fetch-pinned.sh`; a job holding secrets never runs the repository's code. (#1003, #1118)
- A merge watcher waits for a new matrix job by name and starts a couple of minutes after the push. (#961, #1007)
- Ship Arabic with English on every platform, and update maktaba.dev, in the same PR. (#454, #703)
- Regenerate generated files when their inputs change, and commit before `make catalog-check`. (#1675, #742)
- Check a guide's claims against the code that makes them true, not the spec. (#704, #1546)
- One journey test per platform plays a stream end to end; check the report lists the new tests. (#1408)
- Keep state a leader acts on in the database and decide from it at write time. (#659)
- Maktaba replaces Plex (only Live TV stays); a removal takes two releases. (d20261108-remove-plex-sync)
- Upgrade affected modules together without suppressions. Dependabot rejects YAML anchors and may offer vulnerable versions; use pnpm overrides, npm 10 lockfiles and `cve-gate.sh --go-only` for Go. (#1864, #1873, #1943, #1994)
- Start the packaged desktop app in CI so runtime failures cannot pass. (#1568)
- Read the live home's logs before reasoning about updater behaviour from code. (d20261124-stale-catalog-step-down)
- Read a failed rehearsal's full home log (`rehearsal-logs-NN` artifact) before calling it a flake; the job log's tail is too short to show the cause. (#1889)

## Stop doing

- Reading a failed read as an empty answer: pipes hide exit codes, and a watcher that failed open merged PRs early. Never `gh pr merge --auto`. (#705, d20261107-watcher-merged-early, #1237)
- Re-running a failed or flaky CI job, or shipping a CI fix, before reading which assertion failed and why. (#525, #1144, d20261122-xcode27-ui-failures)
- Bare `git stash`, cleanup `git checkout -- .`, `git add -A` or `reset --soft origin/main` in a worktree; commit WIP early and stage named paths. (#698, #707, #1905)
- Plain `git merge origin/main`; use `tools/dev/merge-main.sh` and keep main's CHANGELOG entries. (#1025, #1263)
- Killing processes or deleting temp files by name or pattern; act only on PIDs and paths the session recorded, and keep files in the session's own scratchpad: `/tmp/claude-501` is shared and another session's text reached a PR body. (#1700, #1066, #1593)
- Running heavy servers, UI tests or same-day fix stacks on the live home's Mac; use CI or CPU-limited Docker. (#1754, d20261031-standing-rules, #433)
- Restoring a whole dump because a migration failed part way. (d20261124-dump-instead-of-down)
- Trusting client-set headers, path shape or server-supplied lists for identity. (#1358, #1277)
- Ending a turn, or letting a child end one, on running CI or a background command. (#1207, #1186, d20261110-epic59-stranded-trail-events)

## What we learned

- A clean merge of a refactored function still needs its tests run: context-only merging can move another branch's call without a conflict. (#1810)
- Background job pools need a seed row and graph entry; set time fixtures past limits to avoid boundary flakes. (#2086)
- Derive plugin realtime/background kind from its starts/gives contract and publish the kind per version for older homes. (#2086, #2090)
- Use `Object.hasOwn` for names from a manifest; inherited names such as `constructor` are valid inputs. (#2090)
- A new `ci-paths.yml` path needs matching cases in `tools/ci/tests/test_ci_paths.py`. (#2090)
- A table sync's `COPY` walsender has no timeout of its own; guard it externally and make first copies fit the WAL cap. (#1845)

**Architecture decisions**
- Everything is a queue job pulled by machines from the home; no central scheduler. The cluster channel is a sealed WebSocket; the DB is a cache. (#47, #56, #58)
- Full nodes keep a logical-replication copy of the home DB (`pgoutput` only); a node newer than its home's schema pauses. (#178)
- A machine's directories are a home's in waiting: what a switchover may promote sits where the new home looks, and nothing stale does. (#1459)
- Machines update only after the home commits; backups and TV changes never block an update. (#434, #397, #429)
- Plugins on joined machines verify packages before writing, serve reads locally, and send every write, quota and compute call to the home. (#767)
- Plugins share runner processes, so a process's use is a fact and a plugin's share is not; the usage page names the process a plugin runs in. (#2084)
- A value old homes would refuse (a renamed tier) ships over two releases: alias first, then switch. (#832)
- Pace TV output after slow opens; readrate catch-up covers read stalls only. (#2103)
- "Not found, so allow" is safe only when ids are compared in the form the database compares them. (#937)
- A dependency optional "for tests" that soft-fails to success hides missing production wiring; answer 503 instead. (#1147)
- Decide trust from the authentication method actually used, never headers a client can set; walk `X-Forwarded-For` only over trusted hops. (#918, #1119)
- A gate in front of every route states per route what it needs; routes that must work with the database down read no policy. (#1204)
- Centralize token-scope enforcement across mounted routes and GraphQL; verify every changing route with a read-only token, and prevent limited tokens from minting credentials. (#2101)
- A new route touches six registries (placement, components, parental surfaces, three OpenAPI files, `everyMount`, fixtures); confirm a role finding from the route's mount. (#1261, #1271)
- Reused API handlers keep page filters and file stats; test read-only commands on a large library and refuse joined machines with a different DB role. (#2099)
- New API routes need `shared/api/openapi.json` and `openapi.ar.json`; a new `id=` on a portal page needs the website's `dist-manifest.json` rebuilt, which only CI notices. (#2084)
- Widening a list an API returns breaks clients that treat entries alike: grep every client and widen behind a parameter. (#1243)
- Claim with a database compare-and-set, then act; stamping after the side effect races. (#1383)

**CI and releases**
- A `GITHUB_TOKEN` push starts no workflow; `gh workflow run` does. Tags come from a session's push, and only `push`-triggered releases pass `releaseverify`. (#725, #739)
- A rehearsal `workflow_run`'s `head_sha` is main's head, not the rehearsed commit; read the sha from the run name. (#737)
- Publish a release only when every file in `checksums.txt` is attached; otherwise keep the draft. (#1447)
- A new outbound host in Go trips `TestOutboundHostsAreListed`: list it in `ports.Outbound` with its off switch, and change a test beside `outbound.go` for the affected-tests gate. (#752, #1878)
- Under `pipefail`, capture output before `grep -q`/`head`; pipelines and `done < <(...)` can hide failures. Write command output to a file and check it. macOS has no `timeout` command. (#658, #1260, #1644, #2088)
- Scripts run in bash 3.2 on macOS: guard empty arrays, no `grep -P`, no `source <(...)`; run push/merge sequences as bash, not zsh. (#739, #1447)
- A `needs` on a skipped job skips unless `!cancelled()`; a cancelled job fails `ci-success` too: re-run or merge main. (#528, #1491)
- Before merging, read the job log to confirm each new test ran; a green step can still print `FAIL` when a pipeline hides the command status. (#2088)
- A guard that reads another part's files must run where those files change. `tools/ci/app_words.py` runs in lint on every PR: a new stage, step or cause needs words in the web and both Remotes, in both languages. (#1593, #1994)
- A check that reads one report from a glob hides the others: check every report, and that each expected one exists. (#1636)
- A checkout can hang without a byte (Git's low-speed limit ends it), an Apple TV simulator can take 19 minutes to boot, and Lighthouse's `image-delivery-insight` can fail on an unchanged page: rerun it before changing the page. (#1994)
- PR workflows do not start while a PR conflicts with main, and a re-run uses the old merge ref: merge main and push. (#166, #1109)
- No `cancel-in-progress` on checks two events can start on one head. (#1207)
- `gh run rerun --job` is refused while the run is still in progress (a single failed job can be re-run once its whole run has finished), and auto-merge is not available on this repository. (#1905, #2084)
- `tools/release/packs/fetch.sh` retries for about 15 s, too short for a dictionary-host outage. (#2084)
- A check that cannot see (empty `git status`, nil reference) must fail closed. (#1209, #1014)
- Run `git ls-files` checks (`ci_paths.py guard` too) after `git add`: they pass an untracked file. (#932, #1593)
- Production cloud config is the repo plus GitHub secrets, deployed by CI: read the template and target env to know what is live, without SSH. (#1922)
- Main's ruleset requires a PR and `ci-success`, with no up-to-date rule. CodeQL runs through GitHub's default setup, with no workflow file. (#1864)
- A new tracked file under `.github/` needs a filter in `.github/ci-paths.yml` or a `NOT_IN_CI` entry, or `lint / repo` fails. (#1864)
- The labeler runs on `pull_request`: GitHub refuses `pull_request_target` on public repos by default. A `startup_failure` gives its reason only on the run's web page. (#1873)
- PRs skip the iPad UI test shards 1-6 but build the iPad app, so an iPad-only break first fails on main. Measure Actions minutes with the jobs and org billing APIs; a public repo's run timing reports 0. (#1862)
- Windows releases are signed through Certum SimplySign (`.github/actions/certum-sign`), only on tag runs and `sign-check.yml`. A failed sign-in prints nothing: look for the certificate in `CurrentUser\My`. (#1930, #1935)
- tauri-bundler puts the unsigned build back in `target/release`: verify files unpacked from the installer and sign the portable `.exe` after the build. jpackage's launcher is read-only, so make it writable before signing. (#1938)
- `uv run --with ...` in a worktree root writes a `uv.lock` that the ci-paths guard rejects; check `git status` before committing. (#1930)
- The snapshot's lessons have a 40,000-character budget: fold each new event into an existing item instead of appending. (#1869, #1876)
- `trail init --agent agents` rewrites everything between the AGENTS.md markers. A PR changing `.trail.toml` is not trail-only and needs its own event. An event covering several PRs lists the others in `prs:`. (#1869, #1876)

**Database and migrations**
- Number a migration slot only when merging main, and assign slots up front for parallel agents. Rebuild `cluster_copy_excluded()` from main's newest definition and raise all three `SchemaRev` constants together. (#1336, #925, #1878)
- A statement timeout aborts the whole Postgres transaction: a lookup that tolerates a timeout runs in its own savepoint, or the next statement fails with 25P02. (#1878)
- A build can pass CI and still do nothing: SQL that did not match the merged migration, settings nothing read, and finished features with unit tests but no caller (the integrity check, the scan interval, device push). Look for the caller, and test against the real migrations and 53M-row scale. (#1878, #1994)
- A new table must be decided for the node copy; run `go test ./internal/cluster/` with `MAKTABA_TEST_PG_URL` before pushing. (#693, #1078)
- Build indexes `CONCURRENTLY` in NO TRANSACTION files, and build growing tables' indexes after start, not in a migration. (#731, #1478)
- After a cancelled `CREATE INDEX CONCURRENTLY`, drop the INVALID index before rerunning; end what a migration waits on via `pg_blocking_pids`. (d20261123-cic-lock-timeout)
- PostgreSQL 17+ builds indexes with `search_path` = `pg_catalog`: schema-qualify calls in index-expression functions. (#1476)
- Restores commit only after whole-COPY and row-count checks; `pg_restore` can succeed on a truncated table. (#1670, #1698)
- Make limits and caps with `RETURNING` or a lock between check and insert, never a read then write. (#1587, #1239)
- Sum every pool maximum against `max_connections`; idle cleanup needs a timer, not the next request. (#627, #1424)
- Postgres's processes cannot be summed: 93 summed to about 80 GB where `/usr/bin/footprint` over all together (shared pages once) said 17.8 GB. `hostinfo.GroupMemory` does this (`Pss` on Linux); an idle ML runner holds about 30 MB, while the database cache and language model are nearly all the server's memory. (#2084)
- Test search on production-shaped Arabic data in a `--locale=C` database (the bundled locale, which breaks pg_trgm on Arabic), and keyword search on PostgreSQL 18 with `pg_textsearch`. (#1801, d20261122-0098-arabic-title-trgm, #1813)
- Read a column's CHECK constraint before matching on its values: spec, code and fixtures all agreed on a subtitle source (`auto`) the database never writes. (#1644)
- A handler that skips rows on a scan error hides SQLite/Postgres type mismatches. (d20261122-search-state-kept)

**Platforms**
- Windows: services cannot see mapped drives, `os.Rename` cannot cross drives, `psql` rows end in `\r\n`, and a venv `python.exe` is a launcher (start the base interpreter, hold its handle). (#175, #1445, #986)
- Windows' own `tar.exe` is bsdtar and reads zip files (runner images can drop `unzip`); Git Bash's GNU `tar` does not. (#1905)
- On Windows an atomic replace can still fail an open: readers retry. A file shim must cover every lookup path or a refusal reads as absence. (#684, #997)
- macOS: use the system mDNS responder; Seatbelt rules name real paths (`/private/tmp`). "Operation not permitted" listing a mounted share is that app's privacy control, not the NAS. (#520, #842, #1904)
- Every home's port 8088 speaks HTTPS with its cluster-CA certificate; plain HTTP from the LAN gets 426 `https_required` (loopback, `X-Forwarded-Proto: https` and 8081 excepted). Apps pin the CA per address once the person confirms the home's code; an address two homes pin is pinned to neither. (#903, #1917, #1919)
- When an app cannot reach a home, check the home's version first: homes speak HTTPS on 8088 only from v0.3.186. Every sign-in path must ask to confirm the home's CA, and a network error is not "does not speak HTTPS". (#1978)
- App icons (full art, lightened small crops, the flat mark at 16-24 px) all come from `tools/icons/make-icons.py`. (#1915)
- Send `Content-Length` on media: URLSession accepts a cut chunked body. (#1407)
- Roku draws no Arabic shaping or bidi: shape at build time, mirror layouts by hand, and guard wording with exact string tests. (#1288, #1347)
- TV emulators cannot run in CI; Playwright shims stand in, playing VP9. (#1290)
- Google Play listings live in `apps/play-store`; `play-listing.yml` writes only what differs. Play takes no alpha and nothing over 2:1. Re-run `render.sh` after a demo shot or art change. macOS `sips --cropOffset` is silently ignored: crop with ffmpeg. (#1912)

**Apps and UI tests**
- Read OkHttp bodies (including non-2xx) on OkHttp's thread, never main. Under Robolectric use settling waits and v2 Compose rules. (#1743, #1738, #508)
- The portable Kotlin client compiles against the desktop JDK, so a newer JDK method passes JVM tests then fails on old Android. Only the emulator catches it. (#1531, #745)
- Stream clients: Apple reads SSE byte by byte (`lines` drops empty lines). Kotlin reads in a `channelFlow` child and cancels the `Call` in `finally`. (#1529, #1531)
- Xcode's `OS_ACTIVITY_DT_MODE` blocks on stderr and times out XCTest queries. Debug builds send fd 2 to /dev/null behind `-maktaba-console-off`. (#1550)
- AppKit does not mirror an Arabic app by itself: set `AppleTextDirection` before any window opens. A view's `.locale` does not reach words a package reads, so take Arabic pictures in a host started in Arabic. (#1632)
- SwiftUI layout: a filled picture in a `ZStack` sizes the stack (use `.background`), a `NavigationSplitView` nested in another's detail is inset twice, and replacing `TabView` loses the state its hidden tabs kept. (#1593, #1632)
- Cancellation: a Swift task group waits for a child that ignores it, so race a timer outside one. Kotlin's `withContext(NonCancellable)` throws on return if the caller was cancelled, so show or dispose inside the block. (#1632, #1636)
- Take a store shot through the app that draws it (the TV launcher, not `/tv/` in a browser), with a condition on pixels. GitHub's macOS runner is 1×: `tools/apple/hidpi-display.m` makes a 2× display. tvOS shows no subtitle until one is chosen; brs-engine draws no video. (#1593)
- The Cast receiver says `MEDIA_FINISHED` of a stopped or replaced item too: read `endedReason`. (#1994)
- The web app's `setLocale` saves the choice; a link's `?lang=` must pass `{ keep: false }`. (#1639)
- Subtitle fonts: Firefox has no `::cue(.class)`; AVPlayer's text style rules accept a registered WOFF2; Media3 drops an unknown WebVTT class but keeps voices; libmpv drops the class; Android reads no WOFF2 and unpacks an asset named `.gz`; Roku draws one glyph per letter. (#2064, #2067, #2068, #2070, #2071)
- Mark the cues that may have the vowel-marking font, not the ones that may not, and carry a text and its permission as one value. A WebVTT reader of our own fails closed: it stops at `-->`, and an unclosed tag counts as the Quran. (#2068, #2070)
- Subtitle ids repeat across videos: number each request and drop an old one's answer. (#2071)
- Quran text in subtitles: match letters exactly and never guess. A word two verses vowel differently stays as it was said, and so does a short verse with no quotation around it. A cue's end cuts a verse anywhere, so its edge words need the cue before or after. Scan the whole text rather than review by example. (#2072)
- On tvOS 27 a `Picker` in a Form opens an empty page; give the choice its own page. The player's controls hide by their own clock while a UI test asks for the focus. (#2067, #2073)
- AVPlayer keeps its rate across `replaceCurrentItem`: a reopen must not call `play()`. A cancelled request reaches the caller as a transport error, so check `Task.isCancelled` before showing one. A looping demo stream needs timestamps that go on. (#2057)
- An effect that depends on a prop whose default is a function in the parameter list runs at every draw, and can ask the server without end. Keep the default outside the component, and test with it: tests that pass their own value miss it. (#2058)
- App Review refuses a build that links a Screen Time framework without the Family Controls entitlement, though it works at run time; the entitlement is for apps whose main purpose is supervising children. (#2059)
- Do not remember redirect-only pages; mark ETags fetched after success and queue a follow-up for events arriving during requests. (#2107)
- Full plugin string tables hide API omissions; assert each screen gets words for all values and unknown fallbacks. (#2109)
- The App Store Connect API cannot read or answer App Review's messages: a rejection's reason and the reply are only on the website. `asc-status.yml` reads versions and builds and sends a version to review; its logs are public, so it prints no tester or reviewer sign-in. (#2060)
- A subtitle URL belongs to its session (`/stream/{session}/subs/…`, signed with `stream_sig`): build it when used, and again at each reopen. (#1644)
- XCUITest: read one `snapshot()` when an element can vanish between queries. Let go of focus before replacing the form holding it. (#1550, #1419)
- Log state at each step of a UI failure instead of guessing. Export the `.xcresult` recording and diagnostics to see focus and timing. (d20261122-xcode27-ui-failures, #1515, #1309)
- Raise timer-hidden UI and act on it with no query in between. (#1278, #1402)
- Isolate paths, URLs, codes and each `formatBytes` value in Arabic text (U+2066/U+2069, `bidiIsolate`), or "412.0 GB" reorders. `String(localized:)` adds isolates, so tests strip or expect them. (#1120, #1515, #1630)
- Apps call the product «مكتبة» and the home الجهاز الرئيسي. App vocabulary wins over a story's table. (#1089, #1244)
- Edit `.xcstrings` and Arabic JSON in place. A JSON round trip re-sorts the whole file. (#824, #959)
- A read started before a write must not overwrite it on screen (`ReadOrder`). A `@State` built in `init` is a snapshot, so rebuild when the store loads. (#613, #1309)
- SwiftUI: a `Label` can read as its symbol name, so use `Text` for tested words. Empty lazy items still take spacing on every platform. (#970, #1204, #541)
- SwiftUI's `.keyboard` toolbar spans the form's width and takes taps meant for the row under it; use a trailing `safeAreaInset`. (#1978)
- The Apple UI tests' mock home is plain HTTP on loopback, where no CA is asked about: test certificate behaviour in MaktabaKit with `TLSStub`. (#1978)
- Windows `os.path.exists` and friends return False on any error, and `glob` swallows `OSError`. Wrap them so refusals reach the fallback. (#976, #988)
- Web: StrictMode runs cleanup right after setup, which tests without it miss. Under load, run a failing file alone first. (#1533, #746)
- Downloads from github.com fail for long stretches. Fall back to the API asset route and retry every network call. (#1003, #1007, #1420)
- New `PlayerMacTests` suites run only once listed in `_apple-apps.yml`. (#1310)
- "0 failures" with exit 65 means a relaunch: search the log for "Restarting after unexpected exit". (#1001)
- A client omitting `client_profile` silently gets `generic`. Check each client's body when playback is slow. (#1521)
- A full disk corrupts Gradle test results: check `df -h /` and delete the module's `build`. (#1517)

**Desktop app and Player (story 13)**
- Build a Tauri window hidden, off the main thread and never in the tray's event handler (Windows can deadlock), with a "being made" flag so a second request does not build twice. Show it when its page asks for its words, with a timeout and the system's box as fallback. It first waits for `webcache::wait_cleared`. (#1588, #1630, #1648, #1994)
- Tauri 2's global `listen` hears events sent to any window, `emit_to` included: listen with `getCurrentWebviewWindow().listen` and let the page ask for data by command. (#1588, #1630)
- Each shell window has its own capability file, checked by `tests/commands_contract.rs`; one with a fixed size goes on the window-state plugin's denylist. Set focus in `useLayoutEffect`, only on open. (#1588, #1648)
- Tray icon rectangles are physical pixels. On Windows the press blurs the panel first, so a click just after a blur is a close. Without a tray, closing the main window must quit the app. (#1588, #1630)
- Compose empties jpackage's resource folder, so the Player's `.msi` is themed after the build (`theme_msi.py`). tauri skips the `.dmg` layout when `CI=true`. Mount a `.dmg` at its real path (`pwd -P`), or its alias points outside the volume. (#1634)
- Compile-check the NSIS template on the Mac with `nsis_template.py --makensis`; a comment ending in a backslash swallows the next line. A tauri CLI update needs the template taken again. (#1634)
- An installer unpacks into `%TEMP%` first and a custom NSIS page checks no disk space: the app checks the room before stopping its server, counting the old payload as room. (#1634)
- A reused mpv handle still hears the replaced stream: read `playlist/0/id` after each `loadfile` and count only that entry's events. mpv draws a black frame before the picture, so wait for `playback-restart`. (#1636)
- mpv without a sound card ends a file with `AO_INIT_FAILED`: set `audio-fallback-to-null=yes`. Its `bgr0` leaves the fourth byte undefined (use an opaque format), and `sub-add` blocks unless asynchronous. Its `log-file` explains CI-only failures fastest. (#1636, #1644)
- A status line must not load what its setting avoids: naming the engine loaded libmpv for people who chose the older one. (#1639)

**NAS (Epic 59)**
- Only a fresh empty volume shows first-run bugs: stale guards, missing folders, steps only an import queued. NAS cells start empty. (#1095, #1098)
- Clear a stale Postgres lock when `postmaster.pid` names no live postgres. Container restarts reuse PIDs. (#1094)
- A loopback caller is one anonymous client to a pre-auth rate limiter. Internal callers get a bucket keyed by the local token. (#1148)
- A port set by a `MAKTABA_*_PORT` variable is never moved; setup stops and names the holder. Only web, API and live TV ports fall back. (#1224, #1546)
- NFS: a non-root worker mounts with `-o rw,nolocks`. An empty mount point is a dropped mount: ignore `.DS_Store` and `.maktaba-*.tmp` when judging it. (#1904)
- A behaviour change updates the static guides too. Install pages must name the real platform (`qts`). (#1546, #1548)

**maktaba.tv (Epic 60)**
- Every problem type must be in `shared/api/problems.json`. An unregistered type fails the unit job. (#1158, #1185)
- Wrangler `versions deploy` never applies routes; use `triggers deploy`. Roll back to a recorded live version. (#1158, #1161)
- The link check reads every tracked file: run `links.mjs` before merging. Green PRs broke main together. (#1169)
- Site faces are `font-display: optional` with metric twins, which stops layout shifts; a composed picture needs `block`, or a late face is never used. (#1192, #1204, #1593)
- Playwright's `route.fallback()` goes to earlier-registered routes, so another case's `route.abort` must be conditional. When two PRs change the privacy page, the second retakes its references from its own CI and recomputes `appsSource` (`legal.mjs`). (#1186, #1917, #1923)
- app.maktaba.tv is served by the node's Caddy, not the `maktaba-cloud-web` Worker: it changes only with a hand-run "Cloud deploy" of a release, QA then production. (#1908)
- plugins.maktaba.tv deploys only on a `store-v*` tag, maktaba.tv on a push to main. The store's gradual deploy can serve the old version just after its run passes: check again. (#1908)
- Summaries that repeat details go stale; link instead. A version written twice needs a test holding it to its source. (#1549, #1994)
- A 8 MiB release-list cap froze update catalogs. Paginate and gate on a fresh catalog. (d20261124-stale-catalog-step-down)
- A migration changing a table's ACL while a machine logs in fails with `tuple concurrently updated`: take `LOCK TABLE cluster_nodes IN EXCLUSIVE MODE` first (lint rule `acl-lock`). (#1889)
- Merged is not released: check `git tag --contains` before treating a migration as frozen. (#1889)
- A new pipeline stage needs help entries and `queue.stage.*` strings in both languages, and a rebuilt website `dist-manifest.json`. Every Down must tolerate missing objects. (#1889)
- First-party plugins may have trusted screens and host operations that third-party ones may not. Removing a plugin never deletes its data; deleting is optional and lists exactly what goes. (#1889)

## Open

- Find why Windows stopped reading seven table `COPY`s at once from per-worker wait events. (#1845)
- Re-queue jobs failed during NFS loss and validate remount folders in the API; new connect/reconnect paths still lack real NFS tests. (#1796, #1904)
- Vector inserts still miss about 300 pages a row; start the live Mac's PostgreSQL with 20.6 GB shared buffers. (#1804, #1826)
- Verify the `EINTR` panics stop after deployment; Linux and Windows payloads keep the unpatched server. (#1825, d20261130-postgres-eintr-panic)
- After this release reaches the home, check no table keeps FULL replica identity and `second_listen` jobs drain. (d20261124-replica-identity-default)
- Cloud production lacks off-node backups, mail webhooks, applied-set readiness, privacy retention and DKIM/DMARC checks. (d20261130-cloud-prod-live, #1716)
- Failure healing covers only video stages; scan healing has no retry cap. (#1761)
- Plugin store go-live still waits on root keys, Worker secrets, CDN, bucket versioning and WAF setup. (#1833, d20261130-cloud-web-and-store-first-deploys)
- Removing the in-process stage path waits on converting the remaining `GRAPH` stages and a release with no fallbacks. (#1078)
- Epic 50 pools and the Broadcaster tier are built but not deployed; owner actions are in each story's README. (#1260)
- TV stores (Epic 58), NAS (Epic 59) and maktaba.tv (Epic 60) still need owner actions and real-device checks. (#1347, #1548, #1219)
- Unverified on real hardware: Apple TV playback and live freeze, Cast, the desktop Player. (#1319, #667)
- Verify Quran subtitle text and font on a real phone and TV. (#2067, #2068, #2070, #2071, #2072)
- Xcode 27 UI failures remain: lost Search presses, clipped-text audits, `WalkthroughModel` timing. (#1550, #1710)
- Search relevance tuning is partial, title `ILIKE` misses harakat, and apps do not restore recent filters. (#1505, d20261122-4915-arabic-titles, #1517)
- No test classifies every non-GET route as open or refused. (#1454)
- Plex removal's cleanup migration is due a release or more later. (d20261108-remove-plex-sync)
- A real transcode queue is missing; full homes answer 503, and the ladder is H.264 only. (#1269)
- Arabic stemming of words ending in ة is inconsistent; fixing it means rebuilding `stem_text`. (#1803)
- Search translation beyond Arabic and English needs more model pairs and real language detection. (#1810)
- Cloud QA needs a full pass with broadcasting and licensing. (#1708, #1754)
- Restore follow-ups: `--abandon` needs the running server; pgvector can block an unprivileged restore from recreating `public`. (#1727, #1749)
- A release between a kept schema and its owner can still refuse the record as `db_ahead`. (#1732)
- Security: an unread library answers 403, not 404; cast grants on a cluster node are untested. (#1342, #1354)
- ml runners in a backlog hold two copies of the same models (9-10 GB each). (#1191)
- Parental controls: no Apple app sends Screen Time's rating limits any more (App Review refused it); no real child-device checks yet. (#2059, #1204)
- NAS browser, direct and TV slot ports are still fixed. (#1224)
- No CI job runs actionlint. (#1233)
- Dependabot does not cover Dockerfile base images, the Xcode project's Swift packages or workflow service images; bump them by hand. (#1864)
- tar 8 declares Node >=22 while `web/.nvmrc` is 20: if a mobile release fails on `cap add`, look there first. (#1873)
- Move the release-session note in AGENTS.md outside the agent-trail markers. (#1869)
- Epic 61: live embedder activation is unbuilt; Find Similar's GIN fallback and dedupe preload are unbounded. Confirm Cohere and Gemini terms before training. (#1878)
- OpenAPI omits 374 older routes. (#1142)
- CI flakes remain in `TestReplaceSelf`, StreamProxy cut-body, CHN-13, Windows `TestRealMajorUpgrade`, and iPhone facet search. (#1278, #1407, #1588, #1630, #2057)
- Epic 62: the Playwright screens walk does not run in CI, and a statement action's audit write is outside its transaction. (#1889)
- Play's public review needs `review.maktaba.tv` deployed and a reviewer admin account for the Remote. (#1912)
- HTTPS homes: Cast, AirPlay and TV launchers cannot confirm a home's code; proxies omitting `X-Forwarded-Proto: https` get 426. (#1917, #1925)
- Desktop setup, status, hidden-start windows and packaged Player remain untried on real machines; JavaFX removal awaits 30 days of releases and 14 days of green libmpv runs. (#1630, #1636, #1639)
- Desktop Player Live TV: a 404 mid-stream reads as the channel ended, and a 503 while a channel warms up is not retried. (#1636)
- Mac Player: Search's tab, scroll positions and the open Profile sub-page are lost on a section switch. (#1632)
- Store galleries: retake LG's code screen before an upload (it shows a version, which no package lint checks); Roku's focus ring and Arabic row start are in issue #1709. (#1593)
- Direct-name domains are not bought; one domain on the Public Suffix List, plus a spare, is recommended. (#1922)
- `cloud/installers/windows/build.ps1` is built by no workflow and lacks `installer.wxs`. (#1930)
- Resource use: helpers that start and end between two samples are not counted; CUDA unloading was tested only with stand-ins, and the page has not been looked at in the real app. (#2084)
- Conversions, duplicate checks and YouTube work requested while the same job runs may still wait for a quiet home. (#2086)
- `loadtest.yml` and `relay.yml` still pipe to `tee` without `pipefail`; missing output makes their following checks fail. (#2088)

- Confirm thumbnail sheets process each affected video once on a network share. (#2096)
- Under heavy disk load, the first search still takes 3–28 s on a real home. (#2099)
- Generated silence can hide a short TV source; a stuck muxer can grow its byte queue without bound. (#2103)
- Try TV recovery and navigation on a live home; `media-e2e` is near its time limit. (#2105, #2107)

## Missing events

| PR | Merged | Title |
| --- | --- | --- |
| #784 | 2026-11-07 | fix(update): a busy pipeline no longer rolls an update back |
| #812 | 2026-11-07 | fix(restore): the vector index is built alone, with memory of its own |
| #946 | 2026-11-07 | fix(backups): old backups go on their own |
| #969 | 2026-11-08 | feat: remove Plex sync and dizqueTV; Plex Live TV stays |
| #973 | 2026-11-08 | fix(supervisor): plugin runners wait for the venv like the pipeline |
| #1232 | 2026-11-13 | fix(postgres): a half-answered look no longer restarts the database |
| #1318 | 2026-11-14 | docs(testflight): the install failure though the build is listed (open) |
| #1409 | 2026-11-15 | fix(apple): Watch a broadcast fails closed under parental limits |
| #1439 | 2026-11-19 | docs(wiki): every epic's status, story by story |
| #1451 | 2026-11-19 | search: retire Chroma, semantic search on pgvector only (story 43.5) |
| #1471 | 2026-11-19 | docs(wiki): derive epic-status.md's counts from its story rows |
| #1486 | 2026-11-22 | ci(apple): Xcode 27 and the 27 SDKs for every Apple build; the apps need iOS and tvOS 27 |
| #1748 | 2026-11-25 | fix(cloud): the newest migration is recorded last, so an older release is ready on a kept schema |
| #1752 | 2026-11-25 | test(cloud-relay): the single node's rehearsal starts from the last release too |
| #1831 | 2026-11-30 | feat(cloud-web): maktaba.tv's brand and a front page for app.maktaba.tv |
| #1832 | 2026-11-30 | feat(cloud/mail): the account mails in maktaba.tv's brand |
| #1859 | 2026-12-01 | fix(web): react-router 7.18.5 for two high-severity advisories |
| #1861 | 2026-12-01 | ci(mobile): build the iOS archive for iOS 15, which Xcode 27 needs |
| #1937 | 2026-12-19 | test(desktop): each crashes test gets a folder of its own |
| #1949 | 2026-12-22 | chore(deps): bump transformers from 5.17.0 to 5.25.0 in /pipeline |
| #1959 | 2026-12-22 | feat(store): releases submit Maktaba's plugins by signed request (story 54.45) |
| #1960 | 2026-12-22 | feat(plugins): install Maktaba's plugins from the store (stories 54.45, 54.46) |
| #1961 | 2026-12-22 | feat(release): each release submits Maktaba's plugins to the store (story 54.45) |
| #1963 | 2026-12-22 | feat(store): a developer can submit the first plugin, end to end |
| #1964 | 2026-12-24 | chore(deps-dev): bump postcss-selector-parser from 7.1.6 to 7.2.1 in /web/wiki-app |
| #1966 | 2026-12-23 | feat(store): admin console — Approve on the queue row, bulk approve, section nav |
| #1968 | 2026-12-23 | feat(store): review queue names each developer; filters and sorts on the admin pages |
| #1969 | 2026-12-23 | feat(store): a developer portal: a section nav, an overview, lists to filter and sort, checks in plain words |
| #1970 | 2026-12-23 | feat(store): admin pages link back to the developer portal |
| #1971 | 2026-12-23 | fix(store): a newer version past its checks replaces an older one that waits; the queue shows each plugin once |
| #1972 | 2026-12-23 | feat(store): branded bilingual HTML emails for the plugin store |
| #1973 | 2026-12-23 | fix(store): a staff decision says why it asks for the passkey and how long it lasts; approve selected is one request |
| #1975 | 2026-12-23 | fix(release): a draft the read-only token cannot see is a draft, not a failed release |
| #1982 | 2026-12-24 | ci(e2e): the compose stack publishes Caddy on high ports |
| #1996 | 2026-12-25 | chore(deps): Bump pytest from 9.0.3 to 9.2.0 in /apps/tv/roku/tools in the minor-and-patch group |
| #1998 | 2026-12-25 | chore(deps): Bump the minor-and-patch group in /pipeline with 22 updates |
| #1999 | 2026-12-25 | chore(deps): Bump the major group across 2 directories with 12 updates |
| #2000 | 2026-12-25 | chore(deps): Bump the major group in /pipeline with 3 updates |
| #2001 | 2026-12-25 | chore(deps): Bump types-pyyaml from 6.0.12.20260510 to 6.0.12.20261220 in /pipeline |
| #2002 | 2026-12-25 | chore(deps): Bump the minor-and-patch group across 13 directories with 35 updates |
| #2007 | 2026-12-25 | chore(deps-dev): Bump canvas from 4.0.0-rc3 to 4.0.0-rc5 in /apps/tv/roku |
| #2008 | 2026-12-25 | fix(streaming): a full conversion queue answers busy for every video |
| #2011 | 2026-12-25 | chore(deps): Bump types-psutil from 7.2.2.20260906 to 7.2.2.20261217 in /pipeline |
| #2013 | 2026-12-25 | chore(deps): Bump the minor-and-patch group across 2 directories with 20 updates |
| #2016 | 2026-12-25 | fix(website): the image check counts the phone's pixel ratio in every Lighthouse run |
| #2023 | 2026-12-25 | chore(deps): Bump the minor-and-patch group across 10 directories with 28 updates |
| #2025 | 2026-12-25 | chore(deps): Bump sigstore/cosign-installer from 3.10.0 to 3.10.1 in the minor-and-patch group |
| #2026 | 2026-12-25 | fix(cast): Stop on the TV is not the video's end; small points from reviews; CI drops a stalled checkout |
| #2029 | 2026-12-25 | chore(deps): Bump actions/upload-artifact from 7.0.1 to 7.0.2 in the minor-and-patch group across 1 directory |
| #2030 | 2026-12-25 | chore(deps): hold sigstore's Go libraries from the first version that needs Go 1.27 |
| #2031 | 2026-12-25 | chore(deps): Bump the minor-and-patch group across 4 directories with 5 updates |
| #2032 | 2026-12-25 | chore(deps): Bump actions/checkout from 6.0.2 to 7.0.1 in the major group |
| #2033 | 2026-12-25 | chore(deps-dev): Bump the minor-and-patch group across 5 directories with 1 update |
| #2034 | 2026-12-25 | fix: a cast's ended item stays ended; a scan sees a cancel while it waits; small points from reviews |
| #2035 | 2026-12-25 | fix: Windows setup waits for its look; a cast's renewal ends with its item; CI drops stuck downloads |
| #2036 | 2026-12-25 | fix: Windows setup waits for the app's answer; two test fixes; the test hook names a stuck animation |
| #2037 | 2026-12-25 | fix(apple): a sign-in code shows on a device whose clock is ahead |
| #2038 | 2026-12-25 | fix(jobs): an operator's pause and cancel are kept; the Android release check survives a full emulator |
| #2039 | 2026-12-25 | fix(apple): a sign-in never goes to another home at a saved address; the TV's code asks for the home's code |
| #2040 | 2026-12-25 | fix(mobile): the lockfile has its overrides and its patch again |
| #2041 | 2026-12-25 | fix: a cancel left on a paused job is done; CI jobs outlive a connection that is never made |
| #2042 | 2026-12-25 | feat(library): an open library page follows its library by itself (HLB-261) |
| #2043 | 2026-12-25 | fix: a stopped job ends its file's read, and small leftovers (#1979) |
| #2044 | 2026-12-25 | docs(privacy): say what the opt-in usage data is (#1731) |
| #2045 | 2026-12-25 | Rehearse 16 to 18 from an old release, and show the Mac app in Arabic |
| #2046 | 2026-12-25 | Small app leftovers: Mac search focus, TV subtitle placement, desktop update records |
| #2047 | 2026-12-25 | test(dbsafe): close fake psql stdin before signaling to remove 20ms sleep race |
| #2050 | 2026-12-26 | Small leftovers from #1686 and #1709: iPad queue contrast, Player logs, desktop contract tests |
| #2051 | 2026-12-26 | chore(web): bump hls.js from 1.5.20 to 1.7.5 |
| #2052 | 2026-12-26 | chore(web): bump lightningcss from 1.29.3 to 1.33.0 |
| #2053 | 2026-12-26 | chore(web): bump prettier from 3.4.2 to 3.10.3 and reformat |
| #2055 | 2026-12-26 | chore(web): bump es-check from 8.0.2 to 9.9.2 |
| #2111 | 2026-12-29 | fix(apps): the messages name the home's pages where its menu has them |
| #2112 | 2026-12-30 | feat(web): Connect an app shows the home's code to everyone |
| #2113 | 2026-12-30 | fix(tests): the six unreliable failures that kept main red on 29 and 30 December |

## Index

| Event | Date | Kind | Title |
| --- | --- | --- | --- |
| d20261014-pc-dizquetv-origin-and-rules | 2026-10-14 | decision | dizqueTV on the PC led to mediaintel, Maktaba's queues and Maktaba TV; the first working rules |
| 0047-arch-queue-engine | 2026-10-17 | decision | Change-driven multi-level queue engine |
| 0054-arch-whole-library-transcription | 2026-10-18 | decision | Whole library transcribed on the queue engine |
| 0056-arch-cluster-phase1 | 2026-10-18 | decision | Cluster phase 1 - one home, machines pull jobs |
| 0058-arch-cluster-channel | 2026-10-19 | decision | Cluster phase 2 - the cluster channel |
| 0061-arch-plex-hdhomerun | 2026-10-19 | decision | Plex sees Maktaba as an emulated HDHomeRun tuner |
| 0075-pc-node-storage-unknown-size | 2026-10-19 | pr | Storage check accepts files of unknown size, so the joined PC takes jobs |
| 0078-pc-plex-through-the-home | 2026-10-19 | decision | Nodes reach Plex through the home and never hold its token |
| 0081-pc-canonical-smb-paths | 2026-10-19 | decision | Paths are canonical smb:// share paths |
| 0097-arch-tv-blue-green-slots | 2026-10-19 | decision | Two TV slots, blue and green, with staging and switchover |
| 0113-arch-cohere-second-listen | 2026-10-19 | decision | Transcription model - turbo plus a Cohere Arabic second listen |
| 0127-pc-tests-loopback-no-binaries | 2026-10-19 | pr | Drop the committed api.exe; tests bind 127.0.0.1 |
| 0128-pc-stub-audit-gaps | 2026-10-19 | pr | Stub audit fixes after the no-placeholder rule |
| d20261019-pc-windows-joins-the-mac | 2026-10-19 | decision | Windows joins the Mac's home as a node, not the other way around |
| 0138-pc-release-v0-2-0 | 2026-10-20 | release | v0.2.0 tagged; four of five release workflows failed |
| 0139-pc-plex-hdhr-discovery | 2026-10-20 | pr | Plex can discover the emulated HDHomeRun tuner |
| 0141-pc-classifier-needs-review | 2026-10-20 | pr | Test race fixes that held v0.2.0 until a human review |
| 0142-pc-release-blockers | 2026-10-20 | pr | Release workflow blockers after v0.2.0 |
| 0143-pc-full-node-reaches-home-db | 2026-10-20 | pr | A full node's API and pipeline reach the home's database |
| 0178-pc-node-database-copy | 2026-10-20 | pr | Every full node keeps a live copy of the home's database (Epic 37) |
| d20261020-pc-coordinator-merge-rules | 2026-10-20 | decision | The PC's coordinating session and its review, merge and tag rules |
| 0165-arch-windows-linux-one-install | 2026-10-21 | decision | Windows and Linux get the one-installation app |
| 0165-pc-windows-one-app-epic | 2026-10-21 | pr | Epic 38, one Windows app that runs everything |
| 0166-pc-linux-one-app-epic | 2026-10-21 | decision | Epic 39, one Linux app; AppImage first, no apt or dnf repo |
| 0167-arch-tv-open-change | 2026-10-21 | decision | TV updates join one open change until approved |
| 0175-pc-windows-signin-task | 2026-10-21 | decision | The Windows server runs from a sign-in task, not a service |
| 0177-arch-queue-health | 2026-10-21 | decision | Queue health - failure classes, parking, failing items |
| 0196-pc-pinned-postgres | 2026-10-21 | pr | Pinned Postgres per platform, Postgres on Windows |
| 0197-tooling-hung-share-timeout | 2026-10-21 | pr | A listing on a hung NAS share times out |
| 0198-pc-windows-installer | 2026-10-21 | decision | One per-user Windows installer, no admin, every download pinned |
| 0201-pc-transcription-on-mac | 2026-10-21 | decision | Transcription stays the Mac's by default |
| 0204-pc-windows-postgres | 2026-10-21 | pr | The Windows app runs its own Postgres |
| 0205-pc-windows-ctrl-break | 2026-10-21 | pr | Every role stops cleanly on Windows |
| 0211-ciquirk-docs-only-skip | 2026-10-21 | pr | Docs-only PRs skip the heavy gates |
| 0211-pc-docs-only-filter | 2026-10-21 | pr | The docs-only CI filter never fired |
| 0212-pc-vc-runtime-merge-guard | 2026-10-21 | pr | Visual C++ runtime pin; merged while a check was still running |
| 0216-pc-curl-retry-521 | 2026-10-21 | pr | Linux payload downloads retry a host that is down |
| 0218-pc-one-version-order | 2026-10-21 | pr | One version order everywhere |
| 0223-pc-shutdown-flake | 2026-10-21 | pr | Streaming shutdown flake fixed, 0 failures in 600 runs |
| 0229-pc-linux-distro-ffmpeg | 2026-10-21 | decision | Linux uses the distribution's ffmpeg |
| 0178-arch-full-node-db-copy | 2026-10-22 | decision | Full nodes keep a live copy of the home's DB |
| 0200-pc-adopt-existing-install | 2026-10-22 | decision | The Windows app adopts the Maktaba a PC already runs |
| 0232-pc-vod-nvidia-hwaccel | 2026-10-22 | pr | VOD on NVIDIA used a nonexistent hwaccel |
| 0241-flaky-unit-cap-rerun | 2026-10-22 | pr | A test past the unit tier's hard cap is re-run alone |
| 0243-pc-node-json-writes | 2026-10-22 | pr | node.json writes get a lock, user-only ACLs and safe encodings |
| 0250-arch-islamic-theme | 2026-10-22 | decision | The Islamic library theme |
| 0258-pc-rpm-version-dash | 2026-10-22 | pr | Linux app bundles for a pre-release tag |
| 0148-arch-mac-app-bundled-postgres | 2026-10-23 | decision | Live install is Maktaba.app with bundled Postgres |
| 0271-arch-cluster-self-update | 2026-10-23 | decision | The cluster updates itself |
| 0271-pc-cluster-self-update | 2026-10-23 | pr | The cluster updates itself (Epic 35) |
| 0276-pc-update-failure-reasons | 2026-10-25 | pr | Every update failure says why; Mac app builds again |
| 0287-pc-update-spec-parallel | 2026-10-25 | pr | The rest of the update spec, built by ten parallel agents |
| 0288-arch-live-update-path | 2026-10-25 | decision | Updating live means a tagged, signed CI build |
| 0295-tooling-lc-uuid-local-network | 2026-10-25 | pr | Local Network grants need LC_UUID in the binaries |
| 0305-arch-product-shape | 2026-10-25 | decision | Product shape - Player, Remote, Server and the service admin |
| 0306-arch-native-apps | 2026-10-25 | decision | Apps are native, not web wrappers |
| 0307-pc-node-db-access-back | 2026-10-25 | pr | A machine gets its database access back by itself |
| 0309-arch-linked-accounts | 2026-10-25 | decision | Linked accounts for remote play through Maktaba Cloud |
| 0314-ciquirk-empty-checks-merged | 2026-10-25 | incident | A red PR merged on an empty check list |
| d20261025-pc-windows-app-node | 2026-10-25 | decision | The PC's node moves from a hand-built copy to the installed Windows app |
| 0319-arch-pgvector-search | 2026-10-26 | decision | Search moved from Chroma to Postgres pgvector |
| 0320-pc-update-live-fixes | 2026-10-26 | pr | Live update fixes, no cluster sign-in, tray at sign-in, no blank window |
| 0329-flaky-crashloop-race | 2026-10-26 | pr | TestCrashLoopBacksOffThenFails was a real race |
| 0334-arch-licensing | 2026-10-26 | decision | Licensing end to end |
| 0344-arch-analytics-every-way | 2026-10-26 | decision | Analytics counts every way of watching TV |
| 0346-ciquirk-apt-cache | 2026-10-26 | pr | apt stalls were a slow Azure mirror |
| 0348-arch-usage-data-anonymous | 2026-10-26 | decision | Usage data is anonymous and per admin or per app |
| 0349-pc-client-certificates | 2026-10-26 | pr | Client certificates on the home's database broke the node's pipeline |
| 0350-arch-data-on-big-disk | 2026-10-27 | decision | Data and backups live on the big disk |
| 0362-pc-libpq-passfile-windows | 2026-10-27 | pr | A Windows node's API and copy read the passfile |
| 0364-flaky-switch-the-home | 2026-10-27 | pr | TestSwitchTheHome was a real bug |
| 0366-pc-node-plays-local-video | 2026-10-27 | pr | A full node plays videos it can read |
| 0373-tooling-nas-unicode-forms | 2026-10-27 | pr | NAS file names may be NFC or NFD |
| 0375-arch-recently-added-first | 2026-10-27 | decision | Lists open recently added first |
| 0389-arch-no-click-updates | 2026-10-27 | decision | D1 - no click in the desktop app for updates |
| 0395-outage-v0336-rollback | 2026-10-27 | incident | Outage - the v0.3.36 rollback |
| 0397-arch-backups-never-block | 2026-10-28 | decision | Backups never block an update |
| 0404-arch-tv-preview-keeps-release | 2026-10-28 | decision | A failed TV preview keeps the release |
| 0411-arch-loading-placeholders | 2026-10-28 | decision | Loading placeholders wait 0.4 s; returns are instant |
| 0412-arch-epic47-queue-order | 2026-10-28 | decision | Epic 47 - convert to MP4, dedup, YouTube refresh, in order |
| 0429-arch-tv-never-blocks-updates | 2026-10-28 | decision | Only manual TV changes need approval |
| 0433-outage-v0342-restore | 2026-10-28 | incident | Outage - the v0.3.42 update and failed restore |
| d20261028-pc-update-orders-stuck | 2026-10-28 | incident | Update orders waited on a click; the rollback stalled the PC's copy |
| 0434-arch-machines-follow-home | 2026-10-31 | decision | Machines update only after the home commits |
| 0435-arch-update-rehearsal-gate | 2026-10-31 | decision | The update rehearsal gates every tag |
| 0440-arch-port-registry | 2026-10-31 | decision | One registry of Maktaba's ports |
| 0441-ciquirk-rehearsal-cache-seed | 2026-10-31 | pr | Rehearsal scenarios take their seed from the run |
| 0443-ciquirk-macos15-runners | 2026-10-31 | pr | macos-14 runners retire, moved to macos-15 |
| 0443-outage-tv-release-mismatch | 2026-10-31 | incident | TV held on the old release - release_mismatch |
| 0444-flaky-nodeconfig-race | 2026-10-31 | pr | Flaky - a node config write between two looks |
| 0447-testflight-first-upload | 2026-10-31 | pr | TestFlight upload on tags, and the three fixes it took |
| 0451-flaky-fixed-ports | 2026-10-31 | pr | Flaky - integration servers on fixed ports |
| 0453-log-claude-trail-created | 2026-10-31 | pr | The Claude trail file created |
| 0454-log-apple-arabic-catalogs | 2026-10-31 | pr | Arabic in the Apple Remote, Player and TV |
| 0456-pc-nodecopy-hung-worker | 2026-10-31 | pr | End a copy worker that hangs on the home before a fresh copy |
| 0457-pc-windows-agent-installs | 2026-10-31 | pr | The Windows server agent installs the home's update orders |
| 0458-log-epic48-players-spec | 2026-10-31 | pr | Epic 48 spec, the native Players |
| 0459-log-small-posters | 2026-10-31 | pr | 48.5: small posters for phone grids |
| 0460-log-server-words-as-codes | 2026-10-31 | pr | Server texts for admin screens go out as codes |
| 0461-log-channel-stream-access | 2026-10-31 | pr | 48.3: a channel's stream follows library access |
| 0462-log-design-token-source | 2026-10-31 | pr | 48.2: one design token source |
| 0463-log-kit-live-client | 2026-10-31 | pr | 48.7: MaktabaKit's Live client |
| 0464-log-android-browse-client | 2026-10-31 | pr | 48.8: the Android client's browse calls |
| 0465-log-android-live-client | 2026-10-31 | pr | 48.9: the Android client's Live calls |
| 0466-log-android-player-shell | 2026-10-31 | pr | 48.15: the Android Player shell and test harness |
| 0468-log-subtitle-hls-renditions | 2026-10-31 | pr | 48.4: subtitles as HLS renditions |
| 0469-log-apple-player-shell | 2026-10-31 | pr | 48.13: the Apple Player shell and UI-test harness |
| 0470-log-flaky-tests-root | 2026-10-31 | pr | Three flaky tests fixed at the root |
| d20261031-ciquirk-codeql-notarization | 2026-10-31 | migration | CI quirks - CodeQL default setup and notarization timeouts |
| d20261031-flaky-root-cause-fixes | 2026-10-31 | migration | More flaky tests fixed at their root |
| d20261031-pc-maktaba-link-msix | 2026-10-31 | incident | The PC stuck on v0.3.42 by a maktaba:// link registered only in Claude's MSIX registry |
| d20261031-release-history-to-v0344 | 2026-10-31 | release | Release history up to v0.3.44 |
| d20261031-standing-rules | 2026-10-31 | migration | Standing rules from the old trail |
| d20261031-tooling-local-gotchas | 2026-10-31 | migration | Local tooling gotchas on the owner's Mac |
| d20261031-waiting-on-owner | 2026-10-31 | migration | What waited on the owner on 2026-10-31 |
| 0467-log-kit-browse-client | 2026-11-01 | pr | 48.6: MaktabaKit's browse client |
| 0471-log-rowcache-test-barrier | 2026-11-01 | pr | The row-cache test waits on its own notice marker |
| 0472-log-apt-install-timeouts | 2026-11-01 | pr | CI apt installs fail over a stalled mirror |
| 0473-log-replica-ca-on-connect | 2026-11-01 | pr | The home pushes its database CA when a machine connects |
| 0474-log-signed-stream-urls | 2026-11-01 | pr | 48.12: signed stream URLs pass the web port's gate |
| 0475-log-relay-tunnel-states | 2026-11-01 | pr | The relay records tunnel states in order |
| 0476-log-testflight-findings-spec | 2026-11-01 | pr | Spec of the TestFlight findings for Epic 48 |
| 0477-log-silent-streams-audio | 2026-11-01 | pr | Streams keep their audio when transcribe wrote the track row first |
| 0479-log-android-brand-defaults | 2026-11-01 | pr | 48.11: Android brand defaults |
| 0480-log-apple-brand-defaults | 2026-11-01 | pr | 48.10: the Apple brand, dark by default |
| 0483-log-epic48-batch-trail | 2026-11-01 | decision | Story agents stop editing the trail and changelog |
| 0512-log-airplay-pip-nowplaying | 2026-11-01 | pr | 48.24: AirPlay, Picture in Picture and Now Playing in the Apple Player |
| 0516-log-affected-tests-gate | 2026-11-01 | pr | affected-tests: changed code needs its tests changed |
| 0517-log-play-bundles-tags | 2026-11-01 | pr | Signed Google Play bundles on every tag; one package per Android app |
| 0518-log-mptcp-off-cve | 2026-11-01 | pr | Servers listen without multipath TCP (CVE-2026-98432) |
| 0508-libraries-test-settle-and-logs | 2026-11-02 | pr | LibrariesSectionTest waits settle; tests keep the app's log; Player JVM tests on v2 compose rules |
| 0513-fast-search-series-pages | 2026-11-02 | pr | Fast search and Series tab pages; sign-in submits with Return |
| 0516-affected-tests-gate | 2026-11-02 | pr | affected-tests: changed code needs its tests changed |
| 0519-tv-gradle-wrapper-jar | 2026-11-02 | pr | v0.3.51 had no Play bundles: the TV wrapper jar was not Gradle's |
| 0520-mdns-mac-system-responder | 2026-11-02 | pr | Maktaba renamed the Mac on the network: announce through dns-sd on macOS |
| 0521-browse-sqlite-test-fsync | 2026-11-02 | pr | TestLibraryTabsSQLite over the unit budget: fsync during setup; embed-cache test compared timings |
| 0522-sign-in-next-field | 2026-11-02 | pr | Sign-in forms: Return goes to the next field, the field stays above the keyboard |
| 0523-android-rail-divider-postures | 2026-11-02 | pr | Android Player: collapsible rail, draggable list-detail divider, half-fold layouts |
| 0524-stage-pause-owner-fair-claim | 2026-11-02 | pr | Extract paused by nobody, thumbnail starved: pauses need an owner, pools share fairly |
| 0525-thumbs-subfolder-sidecars | 2026-11-02 | pr | Thumbnails in a channel's .thumbs/ folder were never found |
| 0526-convert-corrupt-fixture | 2026-11-02 | pr | A corrupt-input test got done: random bytes are not always corrupt |
| 0527-extract-skips-on-streaming | 2026-11-02 | pr | Extract writes no WAV on a streaming STT backend |
| 0528-ci-runs-what-changed | 2026-11-02 | pr | CI runs only the jobs a change touches |
| 0529-library-page-stays-at-top | 2026-11-02 | pr | Android Player library page opened scrolled on a slow home |
| 0530-dependabot-sweep | 2026-11-02 | pr | Dependabot Go: chi 5.4.0, klauspost/compress 1.18.7 |
| 0531-dependabot-sweep | 2026-11-02 | pr | Dependabot Rust: zip 9.2.2, tokio 1.54.1 |
| 0532-trail-only-prs-run-nothing | 2026-11-02 | pr | A PR that changes only the trail runs no CI job |
| 0533-release-order-offline | 2026-11-02 | pr | The tag guard downloaded Sigstore to compare version strings |
| 0534-dependabot-sweep | 2026-11-02 | pr | Dependabot Python: certifi, filelock, setuptools |
| 0535-dependabot-sweep | 2026-11-02 | pr | Dependabot npm: vite 6.4.5, glob 14 in mobile |
| 0536-android-book-posture-home-search | 2026-11-02 | pr | Android book posture: Home and Search split at the hinge |
| 0537-convert-rejects-guessed-inputs | 2026-11-02 | pr | Convert rejects inputs ffprobe only guesses at |
| 0538-mdns-avahi-windows-responder | 2026-11-02 | pr | mDNS through the system responder on Linux and Windows |
| 0539-apple-arabic-app-names | 2026-11-02 | pr | Apple app names in Arabic |
| 0539-apple-libraries-audit-warmup | 2026-11-02 | pr | Libraries accessibility audit: warm-up and lazy posters |
| 0539-apple-permissions-gate-state | 2026-11-02 | pr | Permissions walkthrough stayed up after Continue: @State init side effect |
| 0539-apple-routestub-redirect-race | 2026-11-02 | pr | RouteStub redirect race |
| 0539-apple-ui-integration | 2026-11-02 | pr | Apple integration PR: faster Player UI tests and folded fixes |
| 0539-apple-ui-whole-app-log | 2026-11-02 | pr | Apple UI tests keep the app's whole log |
| 0539-apple-watch-tests-close-app | 2026-11-02 | pr | PlayerWatchTests clock stuck: a previous test left the Player playing |
| 0540-worker-undrain-sqlite-durability | 2026-11-02 | pr | Worker agent undrain timeout on Windows: SQLite durability cost in test DBs |
| 0541-connect-restore-unsigned-ci | 2026-11-02 | pr | Saved sign-in restore UI test runs on unsigned CI |
| 0543-extract-only-on-request | 2026-11-02 | pr | Extract only on request; WAVs released and swept |
| 0544-step-code-scan-fast | 2026-11-02 | pr | Step-code scan fast: one literal-prefixed regexp per form |
| 0545-play-internal-upload | 2026-11-02 | pr | Release tags upload to Google Play internal tracks |
| 0546-go-modules-verified-cache | 2026-11-02 | pr | CI Go modules from a verified cache; root-store test on macOS |
| 0547-ci-main-concurrency | 2026-11-02 | pr | CI concurrency: one group for main pushes |
| 0548-updates-sqlite-schema-once | 2026-11-02 | pr | api/internal/updates back under the 30 s budget |
| 0549-capacitor-version-code | 2026-11-02 | pr | Capacitor app versionCode from play-version.sh |
| 0550-series-tab-ipad-tap | 2026-11-02 | pr | Apple Series tab test lost its tap on iPad |
| 0551-mdns-systemd-resolved | 2026-11-02 | pr | mDNS through systemd-resolved; dotted names stay one label |
| 0553-trail-push-runs-no-ci | 2026-11-02 | pr | A trail-only push to main starts no CI or rehearsal run |
| 0555-sign-in-keyboard-real | 2026-11-02 | pr | Sign-in keyboard tests measure the real on-screen keyboard and IME |
| 0556-streaming-backend-audio-track | 2026-11-02 | pr | A streaming STT backend decodes the chosen audio track |
| 0557-play-keyless-upload | 2026-11-02 | pr | Keyless Google Play upload (Workload Identity Federation) |
| 0558-android-restore-failure-race | 2026-11-02 | pr | Android AppSession: a failed restore says Failed before its problem |
| 0559-mac-view-menu-no-tabs | 2026-11-02 | pr | Mac View menu test root-fixed: no window tabs |
| 0560-apple-remote-name | 2026-11-02 | pr | App Store rejected the name Remote: Maktaba Remote |
| 0561-sqlite-reconciler-units | 2026-11-02 | pr | The SQLite reconciler frees the shared connection between units |
| 0562-mdns-resolved-ci | 2026-11-02 | pr | mDNS through systemd-resolved runs for real in CI; three bugs fixed |
| 0563-ci-main-never-cancelled | 2026-11-02 | pr | Never cancel main's running CI or rehearsal run |
| 0564-android-app-names | 2026-11-02 | pr | Android app names carry Maktaba |
| 0565-pipeline-tests-leaked-thread | 2026-11-02 | pr | A leaked model thread ended the pipeline test run with exit 0 |
| 0569-apple-rail-builds-all-cards | 2026-11-02 | pr | Apple Player Home rows could show a title with no cards |
| 0570-postgres-reconciler-units | 2026-11-02 | pr | The Postgres reconciler commits each unit; its leader lock is a session lock |
| 0571-serve-listeners-bound-ports | 2026-11-02 | pr | Integration tests learn the server's bound ports |
| 0572-pipeline-numpy-declared | 2026-11-02 | pr | Pipeline declares numpy; test_paths_per_os off the real /home |
| 0573-desktop-task-stand-in-agent | 2026-11-02 | pr | Windows task tests run a stand-in agent that starts at once |
| 0574-desktop-agent-loop-launcher | 2026-11-02 | pr | Agent-loop tests start the test binary as their launcher, not PowerShell |
| 0576-live-guide-drag-not-flick | 2026-11-02 | pr | Live guide UI tests drag the guide, not flick it |
| 0577-tag-guard-ignores-ios-shards | 2026-11-02 | pr | Tag guard no longer waits on the iPhone/iPad Player UI shards |
| 0578-testflight-apple-tv | 2026-11-02 | pr | Apple TV app goes to TestFlight on every tag |
| 0579-apple-background-audio-mode | 2026-11-02 | pr | The Player's background audio mode never shipped |
| 0580-audits-only-audited-section | 2026-11-02 | pr | Player UI accessibility audits timed out: lay out only the audited section |
| d20261102-coordinator-rules | 2026-11-02 | decision | Coordinator rules: follow-ups start at once, trail in trail-only PRs |
| d20261102-dependabot-dismissals | 2026-11-02 | decision | Two Dependabot alerts dismissed |
| d20261102-v0356-tagged-by-hand | 2026-11-02 | release | v0.3.56 tagged by hand; tags stop waiting on iPhone/iPad shards |
| d20261102-worktree-cleanup | 2026-11-02 | decision | Removed 140 merged worktrees (82 GB) |
| 0582-live-guide-opens-on-guide | 2026-11-03 | pr | Live guide tests open on the guide; settings reset on test launch |
| 0583-testflight-mac-ipad-player | 2026-11-03 | pr | Mac Player and iPad Player join the TestFlight upload |
| 0584-epic50-cloud-no-downtime | 2026-11-03 | decision | Epic 50 spec: Maktaba Cloud with no downtime |
| 0585-epic52-word-review | 2026-11-03 | decision | Epic 52 spec: word-level transcript review |
| 0586-epic53-logs-errors | 2026-11-03 | decision | Epic 53 spec: logs, errors, problem reports, a UI that never goes dark |
| 0587-epic51-components-spec | 2026-11-03 | decision | Epic 51 spec: configurable components |
| 0588-epics-50-53-answers | 2026-11-03 | decision | Answers to Epics 50-53's open questions |
| 0589-epic54-plugins-store | 2026-11-03 | decision | Epic 54 spec: offline plugins and a Maktaba store |
| 0590-android-fold-cover-bar | 2026-11-03 | pr | Android: foldable cover bar, cached pages, readable attention groups |
| 0591-epic54-decisions-no-stripe | 2026-11-03 | decision | Epic 54 decisions: no Stripe; own stages as first-party plugins |
| 0592-attention-words-web-apple | 2026-11-03 | pr | Needs attention titles in English and Arabic on web and Apple Remote |
| 0593-remove-stripe | 2026-11-03 | pr | Stripe removed everywhere; provider-neutral billing |
| 0595-apple-tv-four-fixes | 2026-11-03 | pr | Apple TV: live banner, logo on filler, Home rows, library art |
| 0596-approve-tv-in-sight | 2026-11-03 | pr | Approve a TV in sight: button, waiting banner, notification |
| 0597-readme-user-guide-current | 2026-11-03 | pr | README and user guide brought up to date with main |
| 0598-devportal-maktaba-dev | 2026-11-03 | pr | maktaba.dev developer portal is live |
| 0599-hardware-requirements | 2026-11-03 | pr | docs/hardware.md measured on the live home |
| 0600-epic50-home-broadcasting | 2026-11-03 | decision | Epic 50 spec: home broadcasting and the Broadcaster tier |
| 0601-windows-gpu-transcribe | 2026-11-03 | pr | The Windows NVIDIA node never transcribed: six causes |
| 0602-devportal-guides-only | 2026-11-03 | pr | maktaba.dev cut to developer guides; rolling security.txt; wiki from the repo |
| 0603-trail-no-owner-quotes | 2026-11-03 | pr | Trail: no quotes of the owner's words |
| 0604-no-owner-quotes-repo | 2026-11-03 | pr | Repo text states requirements neutrally, no owner quotes |
| 0605-epic50-cloudflare-front | 2026-11-03 | decision | Epic 50 section 15: Cloudflare in front of the portal and console |
| 0606-plugin-store-independent | 2026-11-03 | decision | Epic 54 plugin store independent of Maktaba Cloud |
| 0607-devportal-arabic-parity | 2026-11-03 | pr | maktaba.dev: every page in English and Arabic, with parity checks |
| 0608-epic51-components | 2026-11-03 | pr | Epic 51: configurable components, all 19 stories |
| 0609-cluster-status-files-pruned | 2026-11-03 | pr | Cluster status and process files removed at stop and pruned |
| 0610-devportal-smoke-markers | 2026-11-03 | pr | devportal deploy smoke check looks for the bilingual markers |
| 0611-second-listen-stage | 2026-11-03 | pr | The second listen is its own stage; an 8 GB card takes turns |
| 0612-stall-test-steps-clock | 2026-11-03 | pr | Writing-encoder stall test steps the watcher's clock itself |
| 0613-android-video-toggle-reload | 2026-11-03 | pr | Android video page: a toggle during a reload is kept |
| 0614-player-home-shelves-tvos-buffering | 2026-11-03 | pr | Player Home on HomeShelves; tvOS buffering banner; stalled players reopen |
| 0615-setup-gradle-cache | 2026-11-03 | pr | Gradle builds cached with setup-gradle; Google repo only for Android groups |
| 0616-read-race-everywhere | 2026-11-03 | pr | A change made while a page is read again is kept, everywhere |
| 0618-cache-main-only-saves | 2026-11-03 | pr | Only main saves the Actions caches |
| 0619-help-epic47-conversion | 2026-11-03 | pr | In-app help: Epic 47 stages shipped, conversion explained, YouTube sources on Manage libraries |
| 0620-wiki-back-bilingual | 2026-11-03 | pr | The epics wiki back on maktaba.dev in English and Arabic |
| 0621-library-dashboard | 2026-11-03 | pr | Library dashboard and a page for each library |
| 0624-read-order-removals | 2026-11-03 | pr | Removals and toggles made while a list is read again are kept: ReadOrder |
| 0625-testflight-ipad-remote | 2026-11-03 | pr | Maktaba Remote iPad joins TestFlight |
| 0622-readme-apps-by-platform | 2026-11-04 | pr | README opens with apps by platform; one Get the apps section |
| 0623-devportal-apps-pages | 2026-11-04 | pr | maktaba.dev Apps pages with screenshots on test data |
| 0626-neutral-test-data | 2026-11-04 | pr | Neutral test data; no raw {percent}; Remote Arabic attention |
| 0627-postgres-connection-slots | 2026-11-04 | pr | Live home hit Postgres 53300: room for every program's pools |
| 0628-queue-read-paths | 2026-11-04 | pr | Library dashboard and queue snapshot stop scanning the job history |
| 0629-youtube-source-switch | 2026-11-04 | pr | A switch on every YouTube source; sources from Tartube |
| 0630-integration-flakes-metrics-port | 2026-11-04 | pr | Integration flakes: agent metrics file and real-Postgres ports |
| 0631-ci-download-retries | 2026-11-04 | pr | CI artifact and Go module downloads retry and name what never arrived |
| 0632-ci-conflicting-branch-head | 2026-11-04 | pr | CI runs on a conflicting pull request's branch head |
| 0634-youtube-sources-from-links | 2026-11-04 | pr | Each library's YouTube sources come from its linked videos |
| 0635-epic51-followups | 2026-11-04 | pr | Epic 51 follow-ups: drawer, off/held health, first boot, Arabic, offline install |
| 0648-epics-build-on-epic51 | 2026-11-04 | decision | Epics 50, 52, 53 and 54 specs build on Epic 51 as built |
| d20261104-filed-issues | 2026-11-04 | decision | Issues filed for problems that did not fail CI |
| d20261104-releases-v0379-v0381 | 2026-11-04 | release | Releases v0.3.79, v0.3.80, v0.3.81 |
| 0651-epic56-tv-library-view | 2026-11-05 | decision | Epic 56 spec: the TV library view |
| 0652-epic55-desktop-player-parity | 2026-11-05 | decision | Epic 55 spec: desktop Player parity |
| 0655-trail-v2 | 2026-11-05 | pr | Trail v2 — per-PR events, per-tag snapshots, a skill and a hook |
| 0656-rehearsal-seeded-prev | 2026-11-06 | pr | The rehearsal airs the TV on a seeded previous release; secrets store system writers as no user |
| 0657-migration-gaps | 2026-11-06 | pr | Unused migration slots listed as permanent gaps, and a lint rule for them |
| 0658-pipefail-early-exit | 2026-11-06 | pr | No step pipes into a reader that leaves early |
| 0659-after-merge | 2026-11-06 | pr | After the merge of #659 — the components conftest clash, and a stale local server binary |
| 0659-catchup-leader-handoff | 2026-11-06 | pr | The worker that opens a component's stages queues its catch-up |
| 0660-pg-url-sslmode | 2026-11-06 | pr | One MAKTABA_TEST_PG_URL works for every Go suite |
| 0661-ui-test-lost-taps | 2026-11-06 | pr | A Player UI test failure after a lost tap says the simulator dropped it |
| 0662-done-subjects-lock-order | 2026-11-06 | pr | processing_done_subjects checks its lock order across a transaction |
| 0663-restart-loops-anywhere | 2026-11-06 | pr | A restart for components whose loops run in another process |
| 0664-epic53-log-schema | 2026-11-06 | pr | Epic 53 story 53.01 — one log line and one redaction list for every part |
| 0665-pack-paths-follow-current | 2026-11-06 | pr | A new dictionary or ffmpeg pack is used without a restart |
| 0666-whole-server-process-scenario | 2026-11-06 | pr | A whole-server components-live scenario for a process component |
| 0667-epic-55-desktop-player | 2026-11-06 | pr | Epic 55, the desktop Player catches up with the Android and Apple Players |
| 0668-offline-switch | 2026-11-06 | pr | One switch that stops every outbound call (serve --offline) |
| 0669-epic-56-tv-library-view | 2026-11-06 | pr | Epic 56: the TV library view (Play all, Shuffle, series, collections, playlists) |
| 0672-epic52-word-review | 2026-11-06 | pr | Epic 52, word review: suspect transcript words go to a home admin, in every language |
| 0673-after-merge | 2026-11-06 | pr | After the merge of #673 — e2e tests that read a role's text log, and a keeper close that did not wait |
| 0673-epic53-keeper-status | 2026-11-06 | pr | Epic 53 stories 53.02 and 53.03 — the log keeper and /status.json |
| 0674-trail-review-fixes | 2026-11-06 | pr | The trail checker sees more secret shapes; the hook reads prs: from git history |
| 0675-pipefail-deploy-and-installer | 2026-11-06 | pr | The pipefail guard covers deploy/ and actions; install.sh resolves latest without SIGPIPE |
| 0676-testpg-pghost-pgsslmode | 2026-11-06 | pr | testpg reads PGHOST for an empty host and leaves PGSSLMODE alone |
| 0677-offline-pipeline | 2026-11-06 | pr | serve --offline reaches the pipeline; the dictionary survives a failed pack switch |
| 0678-import-dry-run-lock | 2026-11-06 | pr | The MediaIntel dry run takes no summary lock; detect is queued after the commit |
| 0679-desktop-player-review-fixes | 2026-11-06 | pr | Seven fixes from the review of the desktop Player's sections |
| 0680-catchup-once | 2026-11-06 | pr | A catch-up is queued once, and a non-leader forgets an off time that is over |
| 0683-plugins-host-sandbox | 2026-11-06 | pr | Plugins part 1, the manifest, the package and the sandboxed plugin host (Epic 54, 54.01-54.03) |
| 0684-after-merge | 2026-11-06 | pr | After the merge of #684 — reading start-failed.json on Windows, and a supervisor test's snapshot |
| 0684-epic53-recovery-safemode | 2026-11-06 | pr | Epic 53 stories 53.04 and 53.05 — recovery page, safe mode, cut-offs |
| 0685-epic53-strip-rehearsal | 2026-11-06 | pr | Epic 53 stories 53.06 and 53.07 — the status strip in every app, fault rehearsal |
| 0686-after-merge | 2026-11-06 | pr | After the merge of #686 — the log index on one host with two machines, and on homes seeded earlier |
| 0686-epic53-index-reqids | 2026-11-06 | pr | Epic 53 stories 53.08 and 53.09 — the log index and request ids |
| 0687-epic53-error-groups | 2026-11-06 | pr | Epic 53 story 53.10 — error groups on the home |
| 0688-epic53-admin-pages | 2026-11-06 | pr | Epic 53 story 53.11 — the Logs, Errors and diagnostics settings pages |
| 0689-epic53-dashboards | 2026-11-06 | pr | Epic 53 story 53.12 — dashboards from this machine's metrics |
| 0690-after-merge | 2026-11-06 | pr | After the merge of #690 — the log bench's calibration on an x86 runner |
| 0690-epic53-perf | 2026-11-06 | pr | Epic 53 story 53.13 — a performance budget for the log path |
| 0691-epic53-reports | 2026-11-06 | pr | Epic 53 stories 53.14 and 53.15 — report a problem, crash reports to the home |
| 0692-restart-requests-guarded | 2026-11-06 | pr | Restart requests are the home's, retried when a read fails, and counted apart |
| 0693-plugins-api-queue | 2026-11-06 | pr | Plugins part 2, the plugin API, media handles and plugin stages in the queue (Epic 54, 54.04-54.06) |
| 0694-plugind-log-flood-bound | 2026-11-06 | pr | The plugin host's log-flood test bounds by elapsed time |
| 0696-launcher-75-bound | 2026-11-06 | pr | The launcher's restart-on-75 test bounds by the backoff it must skip |
| 0698-review-test-effects | 2026-11-06 | pr | The review page's key tests flush the listener's effect before pressing |
| 0699-auto-tag | 2026-11-06 | pr | Releases are automatic: auto-tag.yml tags each green commit of main |
| 0700-cloud-names | 2026-11-06 | pr | Epic 50 starts: the cloud's names, reserved infrastructure slugs, a foreign-domain lint |
| 0701-tunnel-handover | 2026-11-06 | pr | Homes move their relay tunnel without a gap (DRAIN, resume tickets, jitter) |
| 0702-trail-plugin | 2026-11-06 | pr | The trail's tools move to Hamza-Labs-Core/agent-trail (CLI, agent integrations, Action) |
| 0703-devportal-catch-up | 2026-11-06 | pr | maktaba.dev Apps pages catch up with Epics 52, 53, 55 and 56, and the portal-follows rule |
| 0704-devportal-plugin-reference | 2026-11-06 | pr | maktaba.dev's plugin reference, generated from the plugin system's own files |
| 0705-tunnel-directory | 2026-11-06 | pr | Any relay process answers for any home: the tunnel directory, peer forwarding, holding |
| 0706-first-snapshots | 2026-11-06 | pr | The first trail snapshots, v0.3.83 (full) and v0.3.84 |
| 0707-plugins-lifecycle-runtime | 2026-11-06 | pr | Plugins part 3, install, run and manage a plugin (Epic 54, 54.03, 54.07-54.09, 54.37, 54.38) |
| 0714-database-blip | 2026-11-06 | pr | The relay rides out a database blip: home cache, buffered metering, lenient readiness |
| 0715-cloud-rehearsal | 2026-11-06 | pr | The cloud rehearsal: the cloud's cluster in Docker, broken on purpose in CI |
| 0716-live-off-notice-test | 2026-11-06 | pr | The Live TV off notice is looked for before it hides itself |
| 0717-plugins-page-settings-sdk | 2026-11-06 | pr | Plugins part 4, the Plugins page, settings as data and the SDK (Epic 54, 54.10-54.13) |
| 0720-wildcard-certificate | 2026-11-06 | pr | One wildcard certificate on every relay node, by DNS-01, proven against Pebble |
| 0723-devportal-plugins-phase1 | 2026-11-06 | pr | maktaba.dev, installing and managing plugins, and Phase 1 on main (Epic 54) |
| 0725-release-signing-deploy-key | 2026-11-06 | pr | Tags are pushed with a deploy key, so releases are signed as a push |
| 0726-snapshot-v0385 | 2026-11-06 | pr | Trail snapshot v0.3.85 |
| 0730-tag-by-session | 2026-11-06 | pr | Tags are pushed by the release session; auto-tag.yml is removed |
| 0731-plugins-local-compute | 2026-11-06 | pr | Plugins ask the home's own models, local compute (Epic 54, story 54.21) |
| 0732-epic53-apple-native | 2026-11-06 | pr | Epic 53 on the Apple apps — Remote diagnostics, crash reports to the home, Report a problem |
| 0733-plugins-signing-trust | 2026-11-06 | pr | Plugins Phase 2 part 1, signing and the chain of trust (Epic 54, 54.14) |
| 0734-codeql-alerts | 2026-11-06 | pr | The open CodeQL alerts on main, fixed or dismissed |
| 0735-pluggable-payments | 2026-11-06 | pr | Paid plugins through pluggable payment providers, the store side (Epic 54, story 54.19) |
| 0740-log-bench-nightly | 2026-11-06 | pr | Epic 53.13 — the Python logger bench and the nightly Mac log benches |
| 0742-plugin-panels | 2026-11-06 | pr | Plugin panels declared as data, drawn by every app (Epic 54, story 54.20) |
| 0743-home-entitlements | 2026-11-06 | pr | The home checks plugin entitlements offline (Epic 54, story 54.19 §6) |
| 0745-epic53-android-native | 2026-11-06 | pr | Epic 53 on Android — Remote diagnostics, crash reports to the home, Report a problem |
| 0750-first-party-foundation | 2026-11-06 | pr | Maktaba's own stages as first-party plugins, the foundation (Epic 54, 54.22-54.27) |
| 0751-epic54-flows-spec | 2026-11-06 | decision | Epic 54 spec, flows, cross-plugin events, loop checks and joined machines |
| 0753-plugin-store-service | 2026-11-06 | pr | Plugins Phase 2 part 2, the plugin store service, store accounts and linking a home (Epic 54, 54.15) |
| 0759-plugin-flows | 2026-11-06 | pr | Flows, the leaf rule and the cycle check, on the home and for the store (Epic 54, 54.39) |
| d20261106-epic53-ci-flakes | 2026-11-06 | incident | Epic 53's merge series — the CI failures that were not the change |
| 0691-after-merge | 2026-11-07 | pr | After the merge of #691 — a crash envelope's item length |
| 0721-two-nodes | 2026-11-07 | pr | Two nodes, one address: Patroni, etcd and the Floating IP, rehearsed with kill and partition |
| 0722-zero-downtime-deploys | 2026-11-07 | pr | Cloud deploys with no downtime: standby first, expand-only migrations, blue/green by readiness |
| 0724-backups-restore | 2026-11-07 | pr | Backups to two repositories and point-in-time restore, rehearsed by destroying both nodes |
| 0727-monitoring | 2026-11-07 | pr | Monitoring: the canary home, the witness's Prometheus, alerts with unit tests, the outside probe |
| 0737-rehearsal-after-ci | 2026-11-07 | pr | On main the update rehearsal runs after CI passes, on the same commit |
| 0738-plugind-runaway-timing | 2026-11-07 | pr | A runaway plugin job is timed from its start |
| 0739-status-page | 2026-11-07 | pr | The status page, status.maktaba.tv, and its feed from the probes |
| 0739-status-page-ci | 2026-11-07 | pr | What #739's CI taught after its event was written |
| 0746-web-tests-under-load | 2026-11-07 | pr | The web unit suite keeps passing on a loaded machine |
| 0748-rehearsal-loops-v0386 | 2026-11-07 | pr | Scenario 12 reads the previous release's loops and components from the home itself |
| 0752-status-banners | 2026-11-07 | pr | Maktaba Cloud's line in every app's status strip |
| 0752-status-banners-ci | 2026-11-07 | pr | What #752's CI taught after its event was written |
| 0760-wave1-classify | 2026-11-07 | pr | Four classify stages run as Maktaba's built-in plugin (Epic 54 wave 1, 54.28) |
| 0762-plugin-events-lineage | 2026-11-07 | pr | Events between plugins and run-time lineage (Epic 54, 54.40) |
| 0763-plugin-flow-chart | 2026-11-07 | pr | The flow chart, on the plugin page, in the SDK and on maktaba.dev (Epic 54, 54.41) |
| 0765-panels-series-library | 2026-11-07 | pr | Plugin panels on the web's series and library pages (Epic 54, story 54.20) |
| 0767-plugins-on-joined-machines | 2026-11-07 | pr | Third-party plugins on joined machines (Epic 54, 54.42) |
| 0769-fp-selftest-urls | 2026-11-07 | pr | The first-party parity self-test keeps the test URL's sslmode; per-checkout dev API |
| 0770-store-checks-flows-review | 2026-11-07 | pr | Plugins Phase 2 part 3, automated checks, the flow check and human review (Epic 54, 54.16) |
| 0773-wave2-thumbnails-subtitles | 2026-11-07 | pr | Thumbnails and subtitle files run as Maktaba's built-in plugins (Epic 54 wave 2, 54.29) |
| 0774-epic53-desktop-native | 2026-11-07 | pr | Epic 53 on the desktop — crash reports to the home and Report a problem (Maktaba's shell, the desktop Player) |
| 0777-desktop-held-is-off | 2026-11-07 | pr | The Mac app counts a held process as off, not one that keeps stopping |
| 0778-plugin-catalog-kill-switch | 2026-11-07 | pr | Plugins Phase 2 part 4, the store's catalog, updates and the kill switch on the home (Epic 54, 54.17) |
| 0780-incident-handling | 2026-11-07 | pr | Incident handling, runbooks and one-click recovery |
| 0781-entitlement-gate | 2026-11-07 | pr | Paid plugins wait for their entitlement (Epic 54, story 54.19 §5, §6) |
| 0782-epic53-native-followups | 2026-11-07 | pr | Epic 53 native follow-ups — Report this in the desktop Player, the last-crash notice, the phone screenshots |
| 0783-panel-order | 2026-11-07 | pr | The admin orders plugin panels (Epic 54, story 54.20 §1) |
| 0785-lint-bash3-empty-array | 2026-11-07 | pr | cloud-expand-only passes with no new migrations under macOS's bash 3.2 |
| 0786-stage-titles-manifests | 2026-11-07 | pr | Stage titles cover the stages first-party plugin manifests declare (main red since #760) |
| 0787-native-panel-pages | 2026-11-07 | pr | Plugin panels on the native series, library and TV pages (Epic 54, story 54.20) |
| 0788-tv-library-test-race | 2026-11-07 | pr | The Android TV library test's request list is safe to read while the fake server writes |
| 0789-wave3-transcription-search | 2026-11-07 | pr | Transcription and semantic search run as Maktaba's built-in plugins (Epic 54 wave 3, 54.30) |
| 0791-apps-ride-out | 2026-11-07 | pr | The apps ride out a Maktaba Cloud outage |
| 0792-jwks-slow-read | 2026-11-07 | pr | A request that waited for a slow key read uses it instead of reading again |
| 0793-launcher-trap-ready | 2026-11-07 | pr | The launcher test sends the stop once the script's trap is set |
| 0794-components-one-session | 2026-11-07 | pr | Both components test folders collect in one pytest session |
| 0795-plugins-update-pauses | 2026-11-07 | pr | The Updates page names the plugins an update will pause (Epic 54, 54.07 §3) |
| 0797-pts-wrap-muxer | 2026-11-07 | pr | A muxer started just before the PTS wrap keeps the wall clock's timestamps |
| 0798-load-test | 2026-11-07 | pr | Load test and sizing |
| 0799-plugins-data-migrate | 2026-11-07 | pr | A plugin's data migrates before its new version runs (Epic 54, 54.07 §5) |
| 0799-rollback-check | 2026-11-07 | pr | An inline CHECK made 0209 destructive, so the wave rehearsal restored the dump |
| 0800-wave5-convert-dedup | 2026-11-07 | pr | Converting, duplicates and the file trash run as Maktaba's built-in plugins (Epic 54 wave 5, 54.32) |
| 0801-plugins-metrics-report-logs | 2026-11-07 | pr | Plugin job metrics, and problem reports keep plugin logs out (Epic 54, 54.09 §3, §4) |
| 0802-python-logger-cost | 2026-11-07 | pr | A Python log call from 19.5 to 11.5 µs, and the bench's runner factor measured |
| 0803-ipad-waits | 2026-11-07 | pr | iPad Player UI waits count looks as well as seconds, and wait for Home to settle |
| 0806-wave6-youtube-repair | 2026-11-07 | pr | YouTube and the repair of broken downloads run as Maktaba's built-in plugins (Epic 54 wave 6, 54.33) |
| 0808-direct-remote-cloud | 2026-11-07 | pr | Direct remote access, the cloud's side (part 1) |
| 0810-plugins-cli-dev-mkp-run | 2026-11-07 | pr | Plugins from the command line, developer mode and mkp run (Epic 54, 54.10 §4-5, 54.12) |
| 0811-ar-pack-no-analyser | 2026-11-07 | pr | The Arabic pack's "no analyser" test hides CAMeL Tools itself |
| 0813-apple-panel-spacing | 2026-11-07 | pr | Apple pages add From plugins only when they have a panel (Epic 54, story 54.20) |
| 0814-plugin-state-without-pipeline | 2026-11-07 | pr | A plugin's state shows while the pipeline is down (Epic 54, 54.07 §8) |
| 0815-plugin-store-browser | 2026-11-07 | pr | Plugins Phase 2 part 5, the store browser, listing pages, ratings and reports (Epic 54, 54.18) |
| 0818-rehearsal-15-chaos-plugins | 2026-11-07 | pr | Update-rehearsal scenario 15 and plugin stages in components-chaos (Epic 54, 54.07 T09, T10, T14) |
| 0819-release-embeds-plugin-lists | 2026-11-07 | pr | Each release embeds the plugin store's current lists, verified (Epic 54, #755) |
| 0820-store-runner-containers | 2026-11-07 | pr | The plugin store's isolated runner on Cloudflare Containers (Epic 54, #756) |
| 0821-tests-runner-dir-tmp | 2026-11-07 | pr | Plugin runner areas go to /tmp in tests, never the checkout |
| 0822-copy-excluded-keeps | 2026-11-07 | pr | migration-lint: cluster_copy_excluded() keeps every table |
| 0823-wave7-livetv | 2026-11-07 | pr | Live TV's channel planning and TV changes run as Maktaba's built-in plugins (Epic 54 wave 7, 54.34) |
| 0824-reports-to-maktaba | 2026-11-07 | pr | Problem reports to Maktaba, when the home allows it and the sender chooses it |
| 0825-feature-any | 2026-11-07 | pr | feature_any, a feature's groups where any member is enough (story 50.35) |
| 0826-merge-main-changelogs | 2026-11-07 | pr | tools/dev/merge-main.sh keeps both sides of the CHANGELOGs |
| 0828-log-bench-best-of-three | 2026-11-07 | pr | The Python logger bench is judged on the best of three rounds |
| 0832-plans-free-basic-pro | 2026-11-07 | pr | Plans Free, Basic and Pro; relay modes; usage by mode (story 50.19, part 1) |
| 0833-firstparty-import-cycle | 2026-11-07 | pr | The first-party runners start again (no import cycle) |
| 0834-go-bench-rounds | 2026-11-07 | pr | The Go logger bench is judged on the best of three rounds too |
| 0835-browse-draws-flows | 2026-11-07 | pr | The store browser draws a plugin's flow; the store draws with the shared chart (Epic 54, 54.18, 54.41) |
| 0836-listing-open-at-home | 2026-11-07 | pr | Open in my Maktaba without an app, at the home's own address (Epic 54, 54.18, #757) |
| 0837-report-logs | 2026-11-07 | pr | A plugin report can carry the plugin's own logs, for the store's reviewers (Epic 54, 54.18, #758) |
| 0838-log-bench-tail | 2026-11-07 | pr | The log bench's budget follows the runner's tail; the logger's context merge and chain cost less |
| 0839-load-small-same-runner | 2026-11-07 | pr | load-small compares the relay with its base on the same runner |
| 0841-mapstore-concurrent | 2026-11-07 | pr | The Android tests' in-memory store is concurrent |
| 0842-rehearsal-waves | 2026-11-07 | pr | The update rehearsal runs Epic 54's waves across an update (scenarios 16.1-16.3) |
| 0843-runner-socket-realpath | 2026-11-07 | pr | A runner binds its socket through a linked folder (macOS) |
| 0844-wave8-plex-door | 2026-11-07 | pr | Plex runs as Maktaba's built-in plugin, through the home's service door (Epic 54 wave 8, 54.35) |
| 0845-direct-remote-home | 2026-11-07 | pr | Direct remote access, the home's side (story 50.15, part 2) |
| 0846-merge-main-blank-lines | 2026-11-07 | pr | merge-main.sh merges when main adds more entries than the branch |
| 0847-scan-on-the-engine | 2026-11-07 | pr | A folder scan is a queue stage like the others (Epic 54 wave 9, step 1, 54.36 §2) |
| 0848-sdk-python-js-templates | 2026-11-07 | pr | Python and JavaScript plugin templates (mkp new, build, world) |
| 0849-relay-enforces-plans | 2026-11-07 | pr | The relay enforces each plan (story 50.19, part 2) |
| 0850-buy-paid-plugin | 2026-11-07 | pr | Buying a paid plugin (Epic 54, story 54.19 §5) |
| 0851-plugind-go-exempt | 2026-11-07 | pr | The plugind job's Go setup is exempt from the module-download rule |
| 0851-sdk-go-template | 2026-11-07 | pr | The Go plugin template (TinyGo wasm-unknown) |
| 0852-cloud-logs | 2026-11-07 | pr | The cloud's logs, errors and metrics on the home's model, feeding Epic 50 |
| 0854-payg-extra-streams | 2026-11-07 | pr | Pay as you go and extra streams on Pro, usage reports (story 50.19, part 3) |
| 0856-plans-home-side | 2026-11-07 | pr | The home's side of the plans: cap, basic licenses, the apps' words (story 50.19, part 4) |
| 0858-integration-tier-waste | 2026-11-07 | pr | The integration tier's waste cut, and its slowest tests in the log |
| 0859-runners-on-demand | 2026-11-07 | pr | Maktaba's built-in plugin runners start only when they have work (the Core budget) |
| 0860-log-bench-structlog-factor | 2026-11-07 | pr | The Python log bench's factor follows structlog's own p99 |
| 0861-paid-packages-private | 2026-11-07 | pr | Paid plugins' packages by signed URL only (Epic 54, story 54.19 §6) |
| 0863-plugins-windows-relay | 2026-11-07 | pr | The pipeline's relay to the plugin host on Windows (#710, 1 of 2) |
| 0864-fakes-ignore-strays | 2026-11-07 | pr | The api tests' fake servers ignore a stray request |
| 0865-relay-plans-rehearsal | 2026-11-07 | pr | The relay-plans rehearsal (story 50.19 T13) |
| 0866-log-bench-vs-base | 2026-11-07 | pr | The Python log bench is judged beside its base on the same runner |
| 0867-cloudflare-deploys | 2026-11-07 | pr | Cloudflare deploys from CI only (Epic 50, 50.34) |
| 0868-sqlite-thread-at-exit | 2026-11-07 | pr | A closed SQLite database waits for aiosqlite's thread |
| 0870-library-line-wait | 2026-11-07 | pr | The hub's queues/library test waits for the library line |
| 0871-console-own-bundle | 2026-11-07 | pr | The operator console is its own bundle (story 50.32, part 1) |
| 0873-cloudflare-edge-rules | 2026-11-07 | pr | Cloudflare in front of the cloud (Epic 50, 50.30) |
| 0874-pr-closing-refs | 2026-11-07 | pr | A PR body must not close another open pull request |
| 0877-dns-role-deploy | 2026-11-07 | pr | The dns role on nodes A and B (story 50.15, part 3a) |
| 0879-plugins-on-windows | 2026-11-07 | pr | Plugins on Windows (the host in its AppContainer, the relay) |
| 0881-direct-frames-flake | 2026-11-07 | pr | A flake in TestTheAgentCarriesTheDirectFrames (from #845) |
| 0882-worker-double-listen | 2026-11-07 | pr | The cloud worker exited at start since June (two listeners on its control port) |
| 0883-origin-via-edge | 2026-11-07 | pr | The origin only through Cloudflare, and the trusted client IP (Epic 50, 50.31) |
| 0886-purchase-move | 2026-11-07 | pr | A purchase moves to another home, twice a year |
| 0887-buy-on-store-site | 2026-11-07 | pr | Buy on plugins.maktaba.tv, by choosing a linked home |
| 0888-request-id-jobs-playback | 2026-11-07 | pr | Epic 53 story 53.08's leftovers — a request's id on its jobs and its playlists |
| 0890-runner-job-scope | 2026-11-07 | pr | A runner file job moves only its own subject's files (54.32 §2, T02) |
| 0891-server-log-warn | 2026-11-07 | pr | server.log keeps the roles' warnings and errors only (Epic 53 story 53.02's rollout) |
| 0892-direct-remote-rehearsal | 2026-11-07 | pr | The direct-remote rehearsal passes, and the two bugs that kept direct access from ever running |
| 0893-apple-page-snapshots | 2026-11-07 | pr | The Apple Player's pages compared with references |
| 0895-cloud-binary-never-installed | 2026-11-07 | pr | Deploys never installed the binary the api and worker run |
| 0896-queue-processing-series | 2026-11-07 | pr | Epic 53 story 53.12 — the Queue, Processing and Streaming boards get real series, the Overview the API's p95; /metrics serves the plugins' metrics |
| 0897-lan-entries | 2026-11-07 | pr | The home list's LAN entries, by name and by address pinned to the home's name |
| 0899-youtube-hosts-nightly | 2026-11-07 | pr | A nightly run checks the hosts yt-dlp contacts for the YouTube plugin (54.33 T02) |
| 0902-test-run-toy-role | 2026-11-07 | pr | A test passed only when an earlier run had left its Postgres role behind |
| 0903-apps-local-ip | 2026-11-07 | pr | The apps use the home list's local_ip entries, pinned to the home's name |
| 0904-log-bench-compare-flake | 2026-11-07 | pr | The log bench's compare test checks both rounds ran, not their speed |
| 0905-host-metrics | 2026-11-07 | pr | Epic 53 story 53.12 — each machine's memory, disk free and load on the Overview |
| 0906-rebinding-notice | 2026-11-07 | pr | The home's settings say when the router blocks its LAN name |
| 0907-cloud-status-recheck | 2026-11-07 | pr | The apps read the cloud's status at once when the relay fails |
| 0910-page-locale | 2026-11-07 | pr | A page's built strings follow its locale; the page references' bundle trap |
| 0911-specs-admin-urls | 2026-11-07 | pr | Specs 53.16 and 53.17 name the operator console's URLs (admin.maktaba.tv) |
| 0915-joined-machines-dashboards | 2026-11-07 | pr | Epic 53 story 53.12 — the home's dashboards carry every joined machine |
| 0917-symbolication | 2026-11-07 | pr | Epic 53 story 53.16 — Apple crash reports symbolicated on the cloud |
| 0918-remote-recovery | 2026-11-07 | pr | Epic 53 — native recovery screens in the Apple and Android Remotes |
| 0919-probe-on-the-engine | 2026-11-07 | pr | Reading a video's length and audio tracks is a queue stage like the others (Epic 54 wave 9, step 2, 54.36 §2) |
| 0920-thumbnail-on-the-engine | 2026-11-07 | pr | Making a video's poster and sprite is a queue stage like the others (Epic 54 wave 9, step 4, 54.36 §2) |
| 0921-extract-on-the-engine | 2026-11-07 | pr | Pulling a video's audio for transcription is a queue stage like the others (Epic 54 wave 9, step 5, 54.36 §2) |
| 0922-origin-rehearsal | 2026-11-07 | pr | The origin-only-via-edge and origin-aop rehearsals (Epic 50, 50.31, T06 to T08) |
| 0927-aop-deny-first | 2026-11-07 | pr | The fallback origin's deny rule for addresses outside Cloudflare's ranges never ran (50.31) |
| 0928-admin-listener | 2026-11-07 | pr | The operator console on its own listener and name |
| 0929-page-text-references | 2026-11-07 | pr | The Apple page snapshots check the page's words too |
| 0930-witness-token-first | 2026-11-07 | pr | The witness's token check never ran (50.11), and one deny-first check for every Caddyfile |
| 0932-caddy-deny-first-lint | 2026-11-07 | pr | A CI check that keeps every Caddyfile from hiding a deny behind its handle blocks |
| 0934-convert-parity-mtime | 2026-11-07 | pr | The convert parity compared fingerprints that hash when each side ran |
| 0945-cluster-windows-hang-dump | 2026-11-07 | pr | A hung pipeline test prints its stack; the cluster tests' waits are bounded |
| d20261107-852-admin-console-move | 2026-11-07 | migration | 53.17's cloud Logs and Errors moved to the separate operator console when main came in |
| d20261107-closing-keyword-closed-a-pr | 2026-11-07 | incident | A PR body's "resolved" closed another open pull request |
| d20261107-correction-0685-player-sentence | 2026-11-07 | correction | Correction to 0685 — the Apple player already has its own sentence when streaming is down |
| d20261107-orphaned-cpu-load | 2026-11-07 | incident | Sixteen orphaned `yes` processes held the owner's Mac for three days and crashed WindowServer |
| d20261107-paid-plugins-merge-problems | 2026-11-07 | incident | Problems on the way to merging the paid-plugin PRs (#781, #783, #787, #813) |
| d20261107-plugin-stream-takeover | 2026-11-07 | incident | Taking over the plugin stream after the weekly limit |
| d20261107-rehearsal-venv-codeql | 2026-11-07 | incident | CodeQL flagged the rehearsal's venv cache as cache poisoning; dismissed as before |
| d20261107-relay-test-failed-mypy | 2026-11-07 | incident | The relay PR failed lint on mypy errors its push never checked |
| d20261107-restore-vector-index | 2026-11-07 | decision | A restore builds the vector index alone, with memory of its own |
| d20261107-rollback-down-scripts | 2026-11-07 | decision | A rollback runs the release's Down scripts, the dump only as a last resort |
| d20261107-server-log-warn-e2e | 2026-11-07 | incident | server.log at warn+ hid the info lines the e2e harnesses read |
| d20261107-stacked-pr-merged-into-its-base | 2026-11-07 | incident | A stacked PR merged into its base branch, not main |
| d20261107-store-stream-merges | 2026-11-07 | incident | Landing #867, #873 and #883 after main's Core bundle check went green |
| d20261107-test-infra-missteps | 2026-11-07 | incident | The test-infrastructure work's missteps on 2026-11-07, and what each taught |
| d20261107-update-watch-rollback | 2026-11-07 | incident | 0.3.90 rolled back — the update watch timed out on a busy pipeline |
| d20261107-watcher-check-name | 2026-11-07 | incident | Two merge watchers for PR 859 could never merge it: they matched the check's name without its workflow prefix |
| d20261107-watcher-merged-early | 2026-11-07 | incident | A merge-on-green watcher merged four PRs with their checks still running |
| 0925-wave4-classify | 2026-11-08 | pr | Epic 54 wave 4 moves the rest of classify into tv.maktaba.classify, and enrich stays in the worker |
| 0936-panel-snapshots | 2026-11-08 | pr | Plugin panel snapshots on Android TV, Apple TV and the web found four real bugs (54.20 T05) |
| 0937-plugin-scope-canonical-uuid | 2026-11-08 | pr | A plugin could write another library's video by spelling its id differently |
| 0938-rehearsal-16-8-plex | 2026-11-08 | pr | Rehearsal 16.8 turns the Plex extension on as a real home does |
| 0939-fip-retry-leak | 2026-11-08 | pr | The Floating IP retry stops when the node no longer leads; a test leaked it for a day |
| 0941-cloud-web-workers | 2026-11-08 | pr | The app and console Workers on Workers Routes |
| 0942-dizquetv-door | 2026-11-08 | pr | dizqueTV runs as a first-party plugin, with programmes built on the home (Epic 54, issue #827) |
| 0944-pins-per-home | 2026-11-08 | pr | Each home's LAN address pins stay with that home |
| 0948-dizquetv-door-reads-plex | 2026-11-08 | pr | The service door reads dizqueTV programmes' playable fields from Plex itself (issue #827) |
| 0949-migration-lint-goose-annotations | 2026-11-08 | pr | migration-lint refuses goose annotations out of order |
| 0952-android-tombstones | 2026-11-08 | pr | Android native crashes keep the crashed thread's frames (story 53.14) |
| 0953-runner-start-wait | 2026-11-08 | pr | The first jobs after an update ran in the worker beside a runner that was starting |
| 0954-spec-label-caps | 2026-11-08 | pr | Spec 53.12 states the label caps as built |
| 0956-runners-on-windows | 2026-11-08 | pr | First-party plugin runners on Windows, each group in its own AppContainer (story 54.23) |
| 0957-symbols-release-upload | 2026-11-08 | pr | 53.16: the Apple release uploads symbol tables; the cloud deploy provisions their token |
| 0959-remote-restore-diagnostics | 2026-11-08 | pr | The native Remotes restore a backup and download diagnostics |
| 0960-overview-many-machines | 2026-11-08 | pr | 53.12: the Overview dashboard scales with many machines |
| 0961-android-desktop-symbols | 2026-11-08 | pr | 53.16: Android R8 mappings, desktop stacks, and rehearsal T07 |
| 0962-failed-runners-reported | 2026-11-08 | decision | A home reports a failed plugin runner, to admins only, with the stages that run in the worker |
| 0963-snapshot-scrollbar | 2026-11-08 | pr | The Mac page snapshots no longer compare the scroll bar |
| 0966-grants-by-handle | 2026-11-08 | pr | A Windows runner's grant or revoke lands only on the folder that was checked (story 54.23) |
| 0967-android-native-symbols | 2026-11-08 | pr | 53.16: Android native crash frames symbolicated |
| 0968-share-broker | 2026-11-08 | pr | A Windows runner's library on an SMB share through its launcher's handle broker (story 54.23) |
| 0970-overview-offline-first | 2026-11-08 | pr | 53.12: an offline machine ranks first on the Overview |
| 0971-testboards-budget | 2026-11-08 | pr | TestBoards outgrew the unit test-time budget |
| 0974-share-tools | 2026-11-08 | pr | A Windows runner's ffmpeg and ffprobe read one share file through a brokered handle (story 54.23) |
| 0976-windows-stages-in-worker | 2026-11-08 | pr | First-party stages stayed in the worker on Windows until tools started through anonymous pipes (story 54.23) |
| 0977-runner-tool-pipes | 2026-11-08 | pr | A Windows runner starts its tools through anonymous pipes (story 54.23) |
| 0978-iphone-recovery-shots | 2026-11-08 | pr | maktaba.dev shows the iPhone Remote's recovery screen |
| 0979-epic57-parental-controls | 2026-11-08 | decision | Epic 57 spec: parental controls on iPhone and iPad, on Apple's Screen Time |
| 0983-overview-machine-names | 2026-11-08 | pr | 53.12: the Overview names machines; lighter 60-machine tests |
| 0986-runner-stages-windows-e2e | 2026-11-08 | pr | First-party stages end to end in their Windows runners; the venv launcher was the share miss (story 54.23) |
| 0988-share-refusal-not-missing | 2026-11-08 | pr | A share file a runner's sandbox refuses runs in the worker, never as missing (story 54.23) |
| 0990-share-media-in-worker | 2026-11-08 | pr | Share media stays in the worker on Windows; v0.3.105's misses run again (story 54.23) |
| 0992-record-prepared-statements | 2026-11-08 | pr | 53.12: Record prepares its upserts once per scrape; TestOverviewManyMachines under its soft cap |
| 0993-android-lenient-overview | 2026-11-08 | pr | 53.12: the Android Remote decodes the Overview's optional fields leniently |
| 0994-symbols-table-type | 2026-11-08 | pr | 53.16: the Crash symbols page names each table's type and key |
| 0996-classify-parity-fast | 2026-11-08 | pr | Classify's parity proof ran past the soft cap and failed unrelated pull requests |
| 0997-fingerprint-refusal-answered | 2026-11-08 | pr | A fingerprint a Windows runner refuses is answered, and the worker takes it (story 54.23) |
| 0998-wave9f-core-media | 2026-11-08 | pr | Wave 9f moves the core stages into tv.maktaba.core-media |
| 1000-remote-ui-still-row | 2026-11-08 | pr | The Remote's diagnostics UI tests tap a Home row once it stands still |
| 1001-player-ui-warmup-audits | 2026-11-08 | pr | Player UI warm-up audits until the process is warm |
| 1002-shared-step-report-order | 2026-11-08 | pr | A process waiting on the venv showed the waiting text over the install's progress |
| 1003-pinned-downloads-api-first | 2026-11-08 | pr | Pinned downloads by the GitHub API first, retried and cached |
| 1005-write-scope-every-id | 2026-11-08 | pr | Every first-party write checks each id that binds its rows (README §15.12) |
| 1007-resilient-runtime-downloads | 2026-11-08 | pr | A home's Postgres download survives github.com's download door failing |
| 1010-single-vps-symbols-token | 2026-11-08 | pr | The single VPS's deploy writes the symbol uploaders' token |
| 1014-ci-downloads-survive-504 | 2026-11-08 | pr | CI's remaining downloads survive github.com's 504s (golangci-lint, archives, caches, e2e, Gradle, WiX) |
| 1018-runner-identity | 2026-11-08 | pr | A Windows runner is the process its launcher created, or it does not serve (story 54.23) |
| 1019-share-runners | 2026-11-08 | pr | Thumbnails, chapter frames and subtitles run in their runner on a Windows share; the broker serves full-write shares read-only (story 54.23) |
| 1020-trail-events-own-prs | 2026-11-08 | pr | Trail events go in their own trail-only pull requests (CLAUDE.md rule 2, AGENTS.md) |
| 1021-publish-rules | 2026-11-08 | pr | The worker checks each event a plugin's runner asks it to publish |
| 1023-rehearsal-16-7-wave7 | 2026-11-08 | pr | Update rehearsal scenario 16.7: wave 7's TV change across an update |
| 1025-read-scope-every-id | 2026-11-08 | pr | Every plugin-API read by id is checked against the job (README §15.12) |
| 1032-rehearsal-12-retired | 2026-11-08 | pr | Update rehearsal scenario 12 expects a retired component to have no row |
| 1034-appimage-runtime-pin | 2026-11-08 | pr | The AppImage runtime pinned and handed to appimagetool; linuxdeploy's and appimagetool's output in the log |
| 1036-cache-budget | 2026-11-08 | pr | One Go cache entry per runner and Go version, free cache cuts, and a prune of stale entries |
| 1038-epic58-smart-tv-platforms | 2026-11-08 | decision | Epic 58 spec: apps for the TVs Maktaba does not reach yet (Fire TV, Google Cast, Samsung, LG, Roku) |
| 1041-rehearsal-16-9-core-stages | 2026-11-08 | pr | Rehearsal 16.9 takes wave 9's core stages through a rollback and an update |
| 1042-open-gate-render-phase | 2026-11-08 | pr | An open screen keeps its feature gate in the render that sees the first answer |
| 1047-restore-tests-disk-room | 2026-11-08 | pr | The restore's tests no longer depend on the disk's free space |
| 1048-emit-refusal-log | 2026-11-08 | pr | Every refused plugin event emit is logged with its plugin, kind, size and reason |
| 1049-dev-api-per-session | 2026-11-08 | pr | Each test session builds and runs its own plugin-API dev server |
| 1050-compute-metrics-lanes | 2026-11-08 | pr | compute_metrics runs 4 to 7 times faster with exactly the same outputs |
| 1053-rehearsal-rows-every-stage | 2026-11-08 | pr | Every 16.x rehearsal row has a job of each of its stages in every round |
| 1057-ci-paths-firstparty-imports | 2026-11-08 | pr | The first-party proofs run for the pipeline code their stages import |
| 1059-n16-per-call-cost | 2026-11-08 | pr | N16 states the plugin path's per-call cost and judges CPU and paired wall time |
| d20261108-android-native-symbols-path | 2026-11-08 | decision | The Play workflow's native-symbols path is right on AGP 9.4; nothing to change |
| d20261108-backups-tidy | 2026-11-08 | incident | Old backups were pruned only at an update, and a lone failed dump stayed for good |
| d20261108-ci-cache-eviction-linuxdeploy | 2026-11-08 | incident | After #1014, a pinned tool's cache was evicted within an hour, and the aarch64 AppImage bundle failed once in linuxdeploy |
| d20261108-codeql-bundle-504 | 2026-11-08 | incident | CodeQL's bundle download failed with HTTP 504 and held every PR for about an hour |
| d20261108-login-item-relaunch | 2026-11-08 | incident | The Mac update to 0.3.96 left the server stopped behind a login item macOS would not re-register |
| d20261108-rehearsal-matrix-skew | 2026-11-08 | incident | A rehearsal of an older commit ran a scenario that commit does not have |
| d20261108-remove-plex-sync | 2026-11-08 | decision | Plex sync and dizqueTV removed; Plex Live TV stays |
| d20261108-runners-wait-venv | 2026-11-08 | incident | The 0.3.96 plugin runners started before the venv and crash-looped |
| d20261108-snapshot-fixture-clock | 2026-11-08 | incident | The Mac page snapshots took their fixture dates from the clock |
| 1027-staff-signin-unstalled | 2026-11-09 | pr | Staff sign-in for the operator console, unstalled and merged |
| 1062-moved-stages-path-map | 2026-11-09 | pr | Moved stages open the file through the job's path map |
| 1066-n16-report-per-test | 2026-11-09 | pr | Each N16 report belongs to one test; classify's wave 4 writes its own |
| 1067-staff-passkeys | 2026-11-09 | pr | Staff passkeys for the operator console (story 50.33, part 2) |
| 1068-core-media-parity-cap | 2026-11-09 | pr | core-media's parity fits its soft cap; every parity test starts faster |
| 1074-impl-pin-update-flip | 2026-11-09 | pr | A stage's impl asked while unchanged is kept through the update's flip (rehearsal 16.7) |
| 1077-customer-auth-lazy-timing-hash | 2026-11-09 | pr | The customer sign-in timing hash is made at the first sign-in |
| 1078-54-36-preconditions | 2026-11-09 | pr | Story 54.36 §4 waits for its real preconditions; story 54.43 counts the in-process fallbacks |
| 1080-fallback-counts | 2026-11-09 | pr | The in-process fallbacks are counted per machine and shown to admins (story 54.43) |
| 1087-epic59-nas | 2026-11-10 | decision | Epic 59 spec: Maktaba on a NAS (Synology, TrueNAS, Unraid and plain Docker) |
| 1089-epic59-hardware-tiers | 2026-11-10 | pr | Epic 59 story 59.04: hardware detection and tiers, Settings → This machine |
| 1090-image-any-user | 2026-11-10 | pr | Story 59.01: the server image runs as any uid:gid, never root, first start offline |
| 1091-epic59-nas-shapes | 2026-11-10 | pr | nas-shapes: the server image in NAS shapes on CI (story 59.15, phase 1) |
| 1092-epic59-media-permissions | 2026-11-10 | pr | Story 59.03: media permissions, read-only libraries, subtitles stored in the database |
| 1094-pg-stale-socket-lock | 2026-11-10 | incident | Bundled Postgres crash-looped after a kill: the socket's stale lock with a reused PID |
| 1095-first-scan-grant | 2026-11-10 | incident | The first scan of a new library walked nothing: the runner had no grant for its root yet |
| 1096-epic59-data-and-database | 2026-11-10 | pr | Epic 59 story 59.02: the data folder and the database on a NAS, quiet hours |
| 1097-epic59-runner-cache-grant | 2026-11-10 | pr | The worker makes its own data folders before it grants them to the runners |
| 1098-epic59-poster-queue | 2026-11-10 | pr | A scanned video's first probe asks for its identity; probe saves the length |
| 1100-epic59-nas-cells-on | 2026-11-10 | pr | nas-shapes: the 59.01 cells and restart-after-kill run (story 59.15) |
| 1103-epic59-nas-5902-cells | 2026-11-10 | pr | nas-shapes: 59.02's cells (Postgres PSS, the quiet-hours hold) and first_scan |
| 1104-nas-quiet-hours-red-main | 2026-11-10 | pr | nas-shapes: no quiet hours in the cells; main red since #1096 |
| 1109-epic59-plugins-container | 2026-11-10 | pr | 59.07: plugin isolation levels, the container-only hold, and plugind's --sandbox-check |
| 1110-epic59-vaapi | 2026-11-10 | pr | VA-API on NAS chips, the tier's transcode limits, Settings' video line (story 59.05) |
| 1111-apps-transcode-busy | 2026-11-10 | pr | The native players wait for a busy home's transcode slot (story 59.05) |
| 1112-epic59-stt-nas | 2026-11-10 | pr | Epic 59 story 59.06: speech to text on NAS CPUs: arm64, the model by tier, a measured speed |
| 1117-epic59-other-nas | 2026-11-10 | pr | The plain compose as the NAS base, the Unraid template, maktaba.tv's install page (story 59.11) |
| 1118-epic59-truenas | 2026-11-10 | pr | The TrueNAS app, its Custom App YAML and the catalog's own CI (story 59.10) |
| 1124-pin-cosign-installer | 2026-11-10 | pr | ci(packages): cosign-installer pinned to its commit in the release-privileged jobs |
| 1134-tv-transcode-busy-retry | 2026-11-10 | pr | fix(tv): Android TV asks again while every transcoder is busy (59.05) |
| 1135-components-degraded-reason | 2026-11-10 | pr | fix(components): the list says why a component is degraded |
| 1144-plugind-slot-wait-flake | 2026-11-10 | pr | test(plugind): the slot-wait test holds the slots itself, so a loaded runner cannot flake it |
| d20261110-epic59-stranded-trail-events | 2026-11-10 | incident | Epic 59 trail events written but never opened as pull requests |
| 1119-epic59-08-networking | 2026-11-11 | pr | Epic 59 story 59.08: networking on a NAS (mDNS beside the NAS's own, bridge, trusted proxies) |
| 1120-epic59-synology | 2026-11-11 | pr | Maktaba on a Synology NAS: the Container Manager project and maktaba.tv/install/synology (story 59.09) |
| 1121-epic59-08-clientip-hardening | 2026-11-11 | pr | Epic 59 story 59.08 follow-up: which forwarded client addresses the home believes |
| 1125-title-without-extension | 2026-11-11 | pr | fix(titles): a video with no title shows its file name without the extension |
| 1137-epic59-strings-guides | 2026-11-11 | pr | Epic 59.14: NAS guides on maktaba.tv (en+ar), the strings pass, the Arabic build check |
| 1138-epic59-12-updates | 2026-11-11 | pr | Updates on a NAS: the image beside its runtime, and the update rehearsal's container legs (story 59.12) |
| 1140-epic59-13-nas-cluster | 2026-11-11 | pr | A NAS as the home of a cluster: its shares, nodes that join it, and its own paths converted (story 59.13) |
| 1142-epic59-openapi-roles | 2026-11-11 | pr | Epic 59 story 59.16: the admin routes in OpenAPI (en, ar), a role table and a route walk |
| 1147-video-process-noop | 2026-11-11 | pr | fix(api): video process and reprocess queue real jobs, never a silent success |
| 1148-internal-callers-rate-limit | 2026-11-11 | pr | fix(api): the home's own callers get their own rate budget, keyed by the local token |
| 1158-epic60-website | 2026-11-11 | decision | Epic 60 spec: maktaba.tv, the website households find Maktaba on |
| 1160-link-integrity | 2026-11-11 | pr | feat(ci): maktaba.tv link check, public-image check, Reference images rule (60.08, 60.04) |
| 1161-website-hosting | 2026-11-11 | pr | Epic 60 story 60.03: maktaba.tv's package, Worker, build, CI and a deploy gated on its own token and WEBSITE_LIVE |
| 1162-problem-registry | 2026-11-11 | pr | Story 60.06, registry half: the problem-type registry the API sends from |
| 1164-epic59-nas-guides-e2e | 2026-11-11 | pr | Epic 59: the NAS guides followed on Docker; setup's race, the reserved admin name, the data folder, Unraid's appdata |
| 1169-links-after-registry | 2026-11-11 | pr | The maktaba.tv link check after the registry and the site |
| 1171-website-quality-gates | 2026-11-11 | pr | website: the quality bar in CI (Epic 60 story 60.04) |
| 1175-website-legal-install | 2026-11-11 | pr | website: legal pages (data and logic), the install chooser, guides without placeholder figures (Epic 60 stories 60.07, 60.05) |
| 1176-epic60-owner-decisions | 2026-11-11 | pr | Epic 60: the owner questions Q1–Q9 recorded as decided |
| 1177-lint-repo-timeout | 2026-11-11 | pr | CI: lint / repo gets 20 minutes |
| 1180-website-problem-pages | 2026-11-11 | pr | website: the problem pages and index, and an empty link baseline (Epic 60 story 60.06) |
| 1185-problems-arabic-plural | 2026-11-11 | pr | problems: Arabic texts address the household in the plural (60.06) |
| 1163-website-design-shell | 2026-11-12 | pr | Epic 60 stories 60.01 part A and 60.02 part A: maktaba.tv's design shell and voice guide, approved |
| 1183-website-shared-token | 2026-11-12 | pr | maktaba.tv deploys with the shared Cloudflare token; WEBSITE_LIVE is the only switch; the token check runs before go-live |
| 1184-epic60-a1-image-public | 2026-11-12 | pr | Epic 60: owner action A1 done, the server image is public |
| 1186-product-shots | 2026-11-12 | pr | maktaba.tv product screenshots of every app on an openly licensed demo library (60.09) |
| 1187-website-part-b | 2026-11-12 | pr | Epic 60 stories 60.01 part B and 60.02 part B: the full design direction, approved, with the chosen tagline |
| 1188-lighthouse-runtime-retry | 2026-11-12 | pr | maktaba.tv's Lighthouse gate measures again a run Lighthouse could not finish, never a low score |
| 1190-ci-cpu-torch | 2026-11-12 | pr | ci: install the pipeline without torch's CUDA tree, and keep its wheels cached |
| 1191-ml-runner-memory | 2026-11-12 | pr | ml runners let idle models go and keep MLX's cache capped |
| 1192-website-shell | 2026-11-12 | pr | maktaba.tv: the part A shell on every page the site builds |
| 1200-website-token-no-dns | 2026-11-12 | correction | maktaba.tv's token check no longer requires DNS Write: Cloudflare creates a custom domain's record itself |
| 1204-epic-57-parental-controls | 2026-11-12 | pr | Epic 57: parental controls, built from the reworked spec as one pull request |
| 1207-front-door-tagline | 2026-11-12 | pr | maktaba.tv's front door takes the chosen tagline |
| 1208-website-home-page | 2026-11-12 | pr | Epic 60 story 60.10: maktaba.tv's home page |
| 1209-website-download-page | 2026-11-12 | pr | Epic 60 story 60.11: maktaba.tv's download page, and the CI gaps its references found |
| 1211-reference-images-no-cancel | 2026-11-12 | pr | CI: the reference-images check never cancels a run |
| 1215-website-home-followups | 2026-11-12 | pr | maktaba.tv: the phone frame shows the web app, screenshots checked per language, the tagline in three lines |
| 1217-website-review-signoff | 2026-11-12 | pr | maktaba.tv: the lead signs the Phase 1 and Phase 2 design reviews |
| 1219-download-part-b-shell | 2026-11-12 | pr | maktaba.tv's download page in part B's shell |
| 1224-nas-custom-ports | 2026-11-12 | pr | Each port chosen in the container, published ports on a bridge (story 59.08) |
| 1223-website-phase3-part-b | 2026-11-13 | pr | maktaba.tv Phase 3: the problem, legal, chooser and 404 pages in part B's shell |
| 1225-website-help-pages | 2026-11-13 | pr | Help on maktaba.tv, published from the app's own topics (60.12) |
| 1228-leave-big-screen | 2026-11-13 | pr | Big screen: a visible way out, in the top row and in the View menu |
| 1233-tv-ci-groundwork | 2026-11-14 | pr | ci(tv): TV catalog check, shared app-log upload, TV path groups, store checklists (58.15, 58.16 phase 1) |
| 1234-big-screen-library | 2026-11-14 | pr | Epic 58 story 58.08, part 1: the Epic 56 screens on the big screen |
| 1235-compat-contract | 2026-11-14 | pr | The compatibility contract: API levels, the client floor and the level check (58.01, home side) |
| 1236-api-pool | 2026-11-14 | pr | Epic 50 story 50.17: a stateless api pool |
| 1237-stalled-workers | 2026-11-14 | pr | A slow spell no longer restarts Postgres or stalls the queues, and admins can see and fix a stall |
| 1238-broadcaster-tier | 2026-11-14 | pr | Epic 50 story 50.20: the Broadcaster tier and guest sharing |
| 1239-device-playback-caps | 2026-11-14 | pr | Epic 58 story 58.02: playback that fits each TV (device caps, TV profiles, remux) |
| 1240-cloud-tv-code | 2026-11-14 | pr | A TV signs in from anywhere with a code through Maktaba Cloud (58.03, the API) |
| 1241-relay-pool | 2026-11-14 | pr | Epic 50 story 50.16: a pool of relays |
| 1242-broadcast-edge | 2026-11-14 | pr | The broadcast edge (story 50.21) |
| 1243-one-plugins-page | 2026-11-14 | pr | One Plugins page for every plugin; Maktaba's own are store plugins, core is not a plugin |
| 1244-compat-apps | 2026-11-14 | pr | The apps say when they and the home need an update (58.01, app side) |
| 1247-tv-build | 2026-11-14 | pr | Epic 58 story 58.08, part 2: the big screen's TV build at /tv/ |
| 1249-apple-ui-switch-taps | 2026-11-14 | pr | Apple UI tests: switch taps re-checked, Remote sign-in by Return, crash answers and PIN lock fixed |
| 1250-cloud-tv-code-approve | 2026-11-14 | pr | A TV's Maktaba Cloud code is approved in the home apps and on maktaba.tv (58.03) |
| 1251-broadcast-analytics | 2026-11-14 | pr | Viewer analytics and broadcast monitoring (story 50.28) |
| 1252-load-small-heap | 2026-11-14 | pr | load-small gates the relay's memory on its Go live heap |
| 1257-edge-cloud-contract | 2026-11-14 | pr | The broadcast edge's v1 cloud contract; one publisher key |
| 1260-db-nodes | 2026-11-14 | pr | The cloud database on its own nodes, behind PgBouncer (story 50.18) |
| 1261-cast-grant | 2026-11-14 | pr | Epic 58 story 58.07, part 1: the cast grant |
| 1262-testport-real-pg | 2026-11-14 | pr | Real-Postgres tests take their ports from testport |
| 1263-home-broadcaster | 2026-11-14 | pr | The home's broadcaster and Broadcast page (story 50.22) |
| 1265-live-time-day-line | 2026-11-14 | pr | The live TV time test holds in the hour before the home day line |
| 1266-broadcast-viewer-access | 2026-11-14 | pr | Viewer access: invites, open channels, limits and tokens (story 50.26) |
| 1268-fire-tv | 2026-11-14 | pr | Epic 58 story 58.05: Fire TV as the Amazon build of the Android TV app |
| 1269-hevc-names-hdr | 2026-11-14 | pr | The older playback profiles read ffprobe's codec names and weigh HDR |
| 1270-broadcast-kill-switch | 2026-11-14 | pr | The broadcast kill switch (story 50.25) |
| 1271-queue-pulse-admin-comments | 2026-11-14 | pr | The queue pulse's comments say it is admin-only |
| 1274-publishable-sources | 2026-11-14 | pr | Publishable sources and geo rules (story 50.23) |
| 1276-pairing-test-log-copy | 2026-11-14 | pr | The pairing sign-in test reads a copy of the request log |
| 1277-tv-launcher | 2026-11-14 | pr | Epic 58 story 58.09, part 1: the Samsung and LG launcher |
| 1278-packs-runner-race | 2026-11-14 | pr | TestRunnerRules waits for the pack's try before waitIdle |
| 1279-broadcast-guest-watch | 2026-11-14 | pr | Guest viewers on watch.maktaba.tv: watch pages, guide and TV pairing (story 50.27) |
| 1280-relay-pool-kill-harness | 2026-11-14 | pr | A killed pool relay drops every connection (T04 flake) |
| 1283-cast-gate-fail-closed | 2026-11-14 | pr | The cast-grant gate refuses a body it cannot read |
| 1284-broadcast-takedowns | 2026-11-14 | pr | Copyright notices, reports and takedowns for broadcast channels (story 50.24) |
| 1286-cast-web-sender | 2026-11-14 | pr | Epic 58 story 58.06, part 1: the shared Cast sender contract and the web sender |
| 1288-roku-shaping | 2026-11-14 | pr | Epic 58 story 58.15 (Roku part): Arabic visual text, layout direction and catalogs |
| 1290-lg-webos | 2026-11-14 | pr | Epic 58 story 58.11: the LG webOS app, the .ipk, native playback and subtitles |
| 1291-samsung-tizen | 2026-11-14 | pr | Epic 58 story 58.10: Maktaba for Samsung TVs (AVPlay, the .wgt, the Samsung store) |
| 1292-cast-android-sender | 2026-11-14 | pr | The Android Player casts to Maktaba's receiver with a grant (story 58.06) |
| 1293-review-home | 2026-11-14 | pr | Epic 58 story 58.04: a home for TV store reviewers at review.maktaba.tv |
| 1294-action-pins | 2026-11-14 | pr | pnpm/action-setup and cosign-installer are pinned to commits, not tags |
| 1295-integration-tier-time | 2026-11-14 | pr | Integration tier budget 6m30s; SQLite datetime warnings gone |
| 1296-docker-typecheck-inputs | 2026-11-14 | pr | tools/ci/tests fails when an image misses a file the web typecheck reads |
| 1300-stale-generated-after-1243 | 2026-11-14 | pr | Main's wiki database and help mockups regenerated after #1243 |
| 1302-pairing-test-cow-log | 2026-11-14 | pr | PairingTest keeps its request log in a copy-on-write list |
| 1303-integration-pytest-time | 2026-11-14 | pr | The integration tier's pytest time measured; a session time line |
| 1304-maktabakit-ready-clock | 2026-11-14 | pr | MaktabaKit stream-ready waits keep their deadline on an injected clock |
| 1307-roku-channel | 2026-11-14 | pr | Epic 58 story 58.12: the Roku SceneGraph channel |
| 1309-apple-long-press-and-limit | 2026-11-14 | pr | Apple: a long press taken as a tap, dropped taps and split double taps get one more try; blocked pages read the limit |
| 1310-home-card-voiceover-actions | 2026-11-14 | pr | VoiceOver reaches a Home card's menu items as custom actions |
| 1312-profile-row-tap-cancelled | 2026-11-14 | pr | A Profile page's row tap gets one retry when the system cancelled it (#639) |
| 1313-roku-player | 2026-11-14 | pr | Epic 58 story 58.13: the Roku player, certification and release |
| 1317-apple-ui-ran-no-tests | 2026-11-14 | pr | CI fails an Apple UI job whose result bundle ran none, or not all, of its tests |
| 1319-stream-proxy-and-tv-back | 2026-11-14 | pr | The apps' stream proxy copies in chunks and bounds what it keeps; Back always leaves the Apple TV live player |
| 1321-parental-tv-bypass | 2026-11-14 | pr | The new TVs cannot route around parental controls: bypass rows A23–A27 (58.14, the API half) |
| 1322-tv-58-15-16-gaps | 2026-11-14 | pr | TV: close the 58.15 and 58.16 gaps (one reading order, Roku theme from tokens, checklist guard on every page) |
| 1324-db-nodes-migrate-wait | 2026-11-14 | pr | The database-node move waits for each node to serve after a change |
| 1326-integration-split | 2026-11-14 | pr | The integration tier runs on three runners |
| 1331-parental-tv-screens | 2026-11-14 | pr | Parental screens on the new TVs: blocked page, Ask a parent, managed line (58.14) |
| 1332-supervisor-shutdown-slot-exit | 2026-11-14 | pr | The supervisor's own shutdown no longer fails the TV over |
| 1335-roku-qr | 2026-11-14 | pr | Epic 58 story 58.12: the Roku code screen's QR, drawn on the device |
| 1336-tvcode-link-recheck | 2026-11-14 | pr | A cloud TV code sign-in re-checks the cloud link (story 58.03) |
| 1338-broadcast-rehearsal | 2026-11-14 | pr | The broadcast rehearsal and fan-out load test in CI (story 50.29) |
| 1340-roku-arabic-in-english | 2026-11-14 | pr | Roku: shape Arabic inside English lines (Account's language row) |
| 1341-load-small-heap-levels | 2026-11-14 | pr | load-small's live heap no longer counts goose's start-up buffers |
| 1342-tv-clients-rehearsal | 2026-11-14 | pr | Epic 58's role table, the cast grant's router walk and the tv-clients rehearsal (58.17) |
| 1344-epic58-spec-fixups | 2026-11-14 | pr | Epic 58's spec says what shipped |
| 1347-roku-visualtext-speed | 2026-11-14 | pr | Roku: shape Arabic text in less time; T04 enforced in CI (story 58.15) |
| 1348-samsung-lg-cloud-code | 2026-11-14 | pr | The cloud code on Samsung and LG (58.09 part 2) |
| 1350-roku-player-parental | 2026-11-14 | pr | Roku player: time's up and a title hidden mid-play (58.14) |
| 1351-roku-t04-alone | 2026-11-14 | pr | Roku: run T04 alone against a like-for-like reference loop (story 58.15) |
| 1353-tv-clients-list-collision | 2026-11-14 | pr | List the link-recheck test in the tv-clients rehearsal (main was red) |
| 1354-roku-cloud-home-by-address | 2026-11-14 | pr | Roku knows the approving home by its address, not by the cloud's id |
| 1356-androidtv-cloud-code | 2026-11-14 | pr | The cloud code on Android TV and Fire TV (58.03's TV side, 58.05) |
| 1357-roku-time-left | 2026-11-14 | pr | Roku: the time left, its warnings, and an earlier day's no (57.15, 58.14) |
| 1358-broadcast-analytics-security | 2026-11-14 | pr | Private metrics on their own listener; analytics fold per hour (50.28 security) |
| 1360-roku-grant-proven-names | 2026-11-14 | pr | Roku sends the cloud code's grant only to an address the certificate proves |
| 1370-streamproxy-slots | 2026-11-14 | pr | Apple stream proxy: a connection takes a place only after its secret checks (security) |
| 1373-broadcast-on-demand | 2026-11-14 | pr | On-demand broadcast channels: the edge sends wake, sleep and limits |
| 1374-home-broadcast-viewers | 2026-11-14 | pr | Broadcast viewers on the home's own Broadcast panel |
| 1376-release-broadcast-gate | 2026-11-14 | pr | Release gate: tag only commits whose nightly broadcast rehearsal passed |
| 1380-seaweed-bucket-flake | 2026-11-14 | pr | Cloud rehearsal: recover a SeaweedFS bucket cached as missing |
| 1381-broadcast-rehearsal-scenarios | 2026-11-14 | pr | The six remaining broadcast rehearsal scenarios (story 50.29 follow-up) |
| 1382-segment-start-time | 2026-11-14 | pr | Broadcast: send each segment's start time, not ffmpeg's late date |
| 1267-cast-receiver | 2026-11-15 | pr | Maktaba's Cast receiver at cast.maktaba.tv (story 58.07) |
| 1287-cast-apple-sender | 2026-11-15 | pr | The Apple Player casts to Maktaba's receiver (story 58.06) |
| 1368-cast-release-first-deploy | 2026-11-15 | pr | The Cast receiver's first release works before cast.maktaba.tv exists |
| 1379-tv-clients-list-coverage | 2026-11-15 | pr | The tv-clients list check also requires every p58 router test |
| 1383-tv-rollback-claim | 2026-11-15 | pr | A TV rollback's reverse commit is enqueued once, by whoever claims it first |
| 1385-broadcast-fanout-1000 | 2026-11-15 | pr | Broadcast: one PUT per segment and one R2 read per location at 1,000 viewers |
| 1389-watch-report-sri | 2026-11-15 | pr | Broadcast watch page: a Report button and a pinned, hash-checked hls.js |
| 1390-broadcast-observe | 2026-11-15 | pr | Broadcast rehearsal: alerts, canary probe and status page proven against the real edge |
| 1393-guest-sharing-plan-end | 2026-11-15 | pr | Broadcast: guest sharing ends with the plan; machine hosts keep the publishable limit |
| 1397-plan-change-races | 2026-11-15 | pr | Broadcast: invites and open access can't outlive a plan change; staging watch reports |
| 1399-beat-writes | 2026-11-15 | pr | Broadcast edge: a heartbeat writes its viewer, not the whole channel state |
| 1400-watch-apple | 2026-11-15 | pr | Watch a broadcast on Apple TV, iPhone, iPad and the Mac (50.27 T03, T05) |
| 1402-tv-banner-timing | 2026-11-15 | pr | TV UI test: Menu with the banner up, without racing the banner's 6 s |
| 1405-streamproxy-cancel | 2026-11-15 | pr | StreamProxy: a cancelled request ends without waiting for its session |
| 1407-truncated-segments | 2026-11-15 | pr | Streaming: a segment cut short is an error, never a whole segment |
| 1408-watch-android | 2026-11-15 | pr | Watch a broadcast on Android, Android TV and Fire TV (50.27 T04, T06) |
| 1412-apple-leave-player | 2026-11-15 | pr | Apple UI tests: leaving the player and choosing a segment get one more try; the demo player waits out a stall |
| 1417-proxy-forward-latency | 2026-11-15 | pr | The Apple stream proxy passes a request on at once: user-initiated priority, the token held now |
| 1419-signin-idle | 2026-11-15 | pr | The sign-in screens go idle: the keyboard let go of before Connect, no endless spinner by the code |
| 1420-release-calls-retry | 2026-11-15 | pr | Every GitHub release call goes through gh-retry.sh, not only the uploads |
| 1424-plugin-relay-pool | 2026-11-15 | pr | Plugins can no longer starve the API's database pool: a pool of their own, a timer reaper, a Postgres backstop |
| 1425-search-idle | 2026-11-15 | pr | The search field lets go of the keyboard before the results swap in, and the other forms let go before they change the screen |
| 1426-logs-index-idle | 2026-11-15 | pr | The log index sits idle: closed hours are read once, one writer, metrics count against the cap |
| 1430-slow-tests-do-their-work | 2026-11-15 | pr | Two slow unit tests do only the work they check |
| 1432-search-result-letgo | 2026-11-15 | pr | A search result opens only after the search field lets go of the keyboard |
| 1440-first-party-packages | 2026-11-19 | pr | Story 54.27: each first-party plugin is built as its own .mkplugin release package |
| 1441-pg18-bundles | 2026-11-19 | pr | Every payload carries PostgreSQL 18 with pg_textsearch, beside the 16 the server runs |
| 1443-process-cpu | 2026-11-19 | pr | Story 54.52: the supervisor measures each process's processor use, and the Plugins page shows it |
| 1444-coordinated-disclosure | 2026-11-19 | pr | SECURITY.md and the advisories that affect this version in Settings → About (story 23.8) |
| 1445-pg-major-upgrade | 2026-11-19 | pr | A home's database upgrades from PostgreSQL 16 to 18 at the start, into a cluster of its own |
| 1446-msvc-runtime-either | 2026-11-19 | pr | The Windows payload takes either Visual C++ runtime of the runner images rolling out |
| 1447-publish-every-checksummed-asset | 2026-11-19 | pr | A release is published only when every file its checksums.txt names is attached |
| 1449-image-size-gate | 2026-11-19 | pr | The four compose images held to their size budgets in CI, on both release platforms |
| 1450-maktaba-store-packages | 2026-11-19 | pr | Story 54.45: Maktaba's plugins as store packages (partial) |
| 1452-maktaba-plugin-lifecycle | 2026-11-19 | pr | Story 54.46: remove a Maktaba plugin, and install it again (partial) |
| 1454-seats-read-only | 2026-11-19 | pr | Past the seats, the newest non-admin accounts are read-only (story 16.4) |
| 1459-cluster-pg18 | 2026-11-19 | pr | Machines follow a home on PostgreSQL 18, and move their copy to 18 with their own update |
| 1460-drop-core-idle-memory | 2026-11-19 | pr | The Core home's idle memory is recorded, no longer held to a budget (N8 removed) |
| 1467-flaky-main-tests | 2026-11-19 | pr | Main's two flaky unit tests, fixed at their causes |
| 1476-arabic-normalisation | 2026-11-19 | pr | Arabic normalisation and word forms for search, on Postgres and SQLite |
| 1478-video-search-docs | 2026-11-19 | pr | video_search_docs and its BM25 indexes, with pg_textsearch in its own schema |
| 1482-keyword-index | 2026-11-19 | pr | The keyword_index stage and its backfill; BM25 indexes built after the start |
| 1491-bm25-query | 2026-11-22 | pr | Keyword search ranks videos by BM25: phrase boost, passages by spelling and form, hybrid |
| 1497-search-help | 2026-11-22 | pr | Search suggestions, did-you-mean, facets and sort (story 49.8): seven CI fixes after review |
| 1505-merged-after-its-event | 2026-11-22 | correction | Story 49.9's code merged after its event; four Epic 49 pull requests were stacked to stop conflicting |
| 1511-web-search-page | 2026-11-22 | pr | The web search page: suggestions, did-you-mean, facets and sort (story 49.10) |
| 1515-apple-search-help | 2026-11-22 | pr | Search help on the Apple Player and Apple TV (49.11, Apple part) |
| 1517-kotlin-search-help | 2026-11-22 | pr | Story 49.11 on the Kotlin clients: search help on Android, Android TV and the desktop Player |
| 1521-android-startup-length | 2026-11-22 | pr | The Android Player plays files as they are, and shows a transcode's real length |
| 1525-ai-mode-api | 2026-11-22 | pr | AI mode's API: every sentence cited; a real question found nothing until its content words were searched |
| 1527-ai-missing-filter | 2026-11-22 | pr | The parental rehearsal proves it catches a missing filter on AI mode |
| 1529-apple-ai-mode | 2026-11-22 | pr | AI mode's tab in the Apple Player and on Apple TV (49.14, Apple part) |
| 1531-kotlin-ai-mode | 2026-11-22 | pr | Story 49.14 on the Kotlin clients: AI mode's tab on Android, Android TV and the desktop Player |
| 1533-web-ai-mode | 2026-11-22 | pr | AI mode's tab in the web app, the big screen and /tv/ (story 49.14, web part) |
| 1535-roku-ai-mode | 2026-11-22 | pr | Story 49.14 on Roku: Search's AI mode tab, the answer read once the home has written it |
| d20261122-0098-arabic-title-trgm | 2026-11-22 | incident | Title similarity ranks no Arabic title on the bundled server (migration 0098, C locale) |
| d20261122-4915-arabic-titles | 2026-11-22 | incident | Story 49.15 opened: Arabic title matches ranked by similarity on a C-locale database |
| d20261122-498-suggestions-review | 2026-11-22 | incident | Story 49.8's first suggestions scanned every title and speaker; the perf fixture had none |
| d20261122-499-relevance-found | 2026-11-22 | incident | Story 49.9's relevance check found two ranking gaps before any home ran it |
| d20261122-bigscreen-roku-search | 2026-11-22 | decision | Story 49.11 on the big screen, /tv/ and Roku: search help reused from the web, Roku on POST /api/search |
| d20261122-bm25-score-from-scan | 2026-11-22 | incident | Keyword search scored each result again from its whole transcript: 180 ms on the home's long documents |
| d20261122-ipad-search-tab-role | 2026-11-22 | incident | iPadOS 27.2: the search-role tab resets on focus, and a submitted search's field never takes the keyboard again |
| d20261122-list-alloc-test-tier | 2026-11-22 | incident | A memory test at the unit tier's time cap (TestListAllocatesLessThanTheList) |
| d20261122-main-unit-budget | 2026-11-22 | incident | Main red on the unit tier's per-test cap (TestMachineRoutesAdminOnly) |
| d20261122-search-state-kept | 2026-11-22 | incident | Recent and saved searches lost their order and filters; the web's Save had never worked |
| d20261122-trail-check-git-reads | 2026-11-22 | incident | trail check took minutes because it ran a git show per event per snapshot |
| d20261122-xcode27-ui-failures | 2026-11-22 | incident | Xcode 27 (#1486): the Remote's second confirmation lost, and UI jobs that could not say why an app ended |
| 1540-ai-mode-tab-done | 2026-11-23 | pr | Story 49.14 done: AI mode's tab in every client, built as four parallel PRs |
| 1542-keyword-index-sqlite-follow-ups | 2026-11-23 | pr | 49.6 follow-ups: SQLite's FTS5 rows by key, no search_index loop on SQLite, a portable speakers hook |
| 1546-nas-guides-refresh | 2026-11-23 | pr | The NAS guides caught up with ports (59.08), failed updates (#1538) and cluster roles (59.13) |
| 1548-nas-platform-guides | 2026-11-23 | pr | A full guide for each NAS the code supports, each model routed to its guide, and QNAP's platform written |
| 1549-short-readme | 2026-11-23 | pr | The root README is short again: 516 lines to 127, its detail moved to the docs that own it |
| 1550-ci-xcode27-flakes | 2026-11-23 | pr | Main's red CI after Xcode 27: the app's stderr blocked XCTest's queries, a PIN read raced the sheet, Roku's grid wrapped |
| 1554-otel-websocket-cves | 2026-11-23 | incident | Two Go advisories published on 2026-11-23 turned main's CVE gate red; fixed by upgrading otel and gorilla/websocket |
| 1556-desktop-design | 2026-11-23 | pr | Story 13.9: the desktop apps' audit and design, mockups in both languages, approved with libmpv for the Player (13.18) |
| d20261123-cic-lock-timeout | 2026-11-23 | incident | The live home's updates to v0.3.140 and v0.3.158 failed on CREATE INDEX CONCURRENTLY behind a machine's copy; each put the whole dump back |
| 1558-readme-live-install-links | 2026-11-24 | pr | The README's install guides link to maktaba.tv, not to the guides' HTML source |
| 1560-main-clock-tests | 2026-11-24 | pr | Two tests that failed main on time: the watch pages after 23:30 UTC, and the 75 restart judged by the wall clock |
| 1561-ui-test-cap-search-logging | 2026-11-24 | pr | Search changes the screen once the keyboard has hidden; a failure in tearDown no longer hangs XCTest; a hung test is cut at 10 minutes |
| 1564-download-single-page | 2026-11-24 | pr | One page to get Maktaba: /download/ lists every setup guide, /install/ redirects to it |
| 1565-demo-library-documentaries | 2026-11-24 | pr | The demo library behind every maktaba.tv screenshot is now documentaries and animal animation, with no woman or girl in any picture |
| 1566-store-gallery-design | 2026-11-24 | pr | Store gallery images (60.14 part 1): the style, the beats and a size manifest, as mockups for review |
| 1568-desktop-frame | 2026-11-24 | pr | Story 13.10: the Maktaba app draws its own window frame (title bar, caption buttons, the title bar's menu), with CI's first desktop visual references |
| 1571-broadcast-ctl-test-cleanup | 2026-11-24 | pr | Broadcast's Ctl tests wait for Run to stop before their temp dir is removed |
| 1575-app-checks-free-ports | 2026-11-24 | pr | The app checks' scratch Postgres servers take free ports below the ephemeral range |
| 1577-demo-shots-no-plex-no-old-library | 2026-11-24 | pr | No Plex in the Remote's attention fixture; maktaba.dev drops two old-library Fire TV shots |
| 1578-plugind-compile-filler | 2026-11-24 | pr | plugind: a compile is not the job's time, with filler that grows until the compile is the longer |
| 1579-store-gallery-pipeline | 2026-11-24 | pr | Store galleries (60.14 part 2): the composer and the workflow |
| 1580-review-home-no-women | 2026-11-24 | pr | The store reviewers' home carries the demo library's films, with no woman or girl in any picture |
| 1582-devportal-no-women | 2026-11-24 | pr | maktaba.dev's screenshots, and the test data behind every app's screens, show no woman or girl |
| 1583-player-chrome | 2026-11-24 | pr | Story 13.15: the Windows and Linux Player draws its own title bar and dialogs, on a pinned JetBrains Runtime, with colours from the token build |
| 1587-ratelimit-take | 2026-11-24 | pr | The cloud's shared rate limit decides from the token it took, not the time it wrote |
| 1588-tray-panel | 2026-11-24 | pr | Story 13.12: the Maktaba app's tray panel on a left click (Windows and the Mac), the native menu kept on a right click |
| 1591-player-libmpv | 2026-11-24 | pr | Story 13.18: the Windows and Linux Player plays with libmpv (LGPL, built in CI), and asks the home for desktop-mpv |
| 1593-store-gallery-captures | 2026-11-24 | pr | Store galleries (60.14 part 2): every screen captured on the demo library, and the full set composed |
| 1593-store-gallery-defects | 2026-11-24 | pr | Store galleries: the defects the first full set showed, fixed at their source before the owner's review |
| 1597-release-list-real-size | 2026-11-24 | pr | Why no test caught the frozen release catalog: CI now reads GitHub's real release list as a home does, and a failing check is reported, not only logged |
| 1599-signed-release-feed | 2026-11-24 | pr | Homes find releases in Maktaba's own signed release feed on maktaba.tv, not in GitHub's list of every release |
| 1601-update-process-research | 2026-11-24 | pr | Research: a separate update process, every updater issue, and how other software updates |
| 1605-no-automatic-restore | 2026-11-24 | pr | A failed update never puts the backup back by itself: it stops and asks (held) |
| 1607-updater-small-bugs | 2026-11-24 | pr | A command-line switch confirms itself, the guard's deadline has a cap, and an app that never answers ends the order |
| 1608-hold-installs-stale-catalog | 2026-11-24 | pr | Automatic installs wait while the list of releases is stale (catalog_stale) |
| 1609-migrations-replication-gate | 2026-11-24 | pr | Before migrating: wait out the machines' table syncs, pause their copies, build indexes plainly |
| 1610-decisions-inbox | 2026-11-24 | pr | Decisions for the owner go through one inbox, for every agent |
| 1613-invite-only-broadcasting-spec | 2026-11-24 | pr | spec(epic-50): broadcasting is invite-only; 50.36 closes the open links |
| 1615-no-collection-source-badges | 2026-11-24 | pr | No YouTube channel or Plex collection badge on a collection, and no Plex collection kind |
| 1616-apple-universal-apps | 2026-11-24 | pr | One universal Maktaba Player and one universal Maktaba Remote for iPhone and iPad |
| 1621-apple-cast-real-sdk | 2026-11-24 | pr | The real Google Cast SDK runs in CI; how Cast goes on for App Store review |
| 1624-broadcast-off-no-copyright | 2026-11-24 | pr | Broadcasting stays off, and no copyright surface anywhere |
| 1629-player-followup-specs | 2026-11-24 | pr | Specs 13.19-13.22: the desktop Player's libmpv follow-ups (device_caps, subtitles, engine setting, Live TV and JavaFX's removal) |
| 1630-setup-status-windows | 2026-11-24 | pr | Story 13.13: setup and the server's status as their own windows, restyled to the desktop design |
| 1632-mac-player-sidebar | 2026-11-24 | pr | Story 13.16: the Mac Player's brass sidebar, Profile rows, and the sidebar on the right in Arabic |
| 1633-player-device-caps | 2026-11-24 | pr | Story 13.19: the Windows and Linux Player reports what the machine plays (device_caps) |
| 1634-installers | 2026-11-24 | pr | Story 13.14: the branded two-page NSIS installer, the Player's themed .msi with an Arabic transform, the laid-out .dmg |
| 1636-player-live-mpv | 2026-11-24 | pr | Story 13.22, part one: Live TV in the Windows and Linux Player plays with libmpv, with the same fallback |
| 1639-player-engine-choice | 2026-11-24 | pr | Story 13.21: the Windows and Linux Player's video engine as a setting in Profile |
| 1644-player-mpv-subtitles | 2026-11-24 | pr | Story 13.20: subtitles in the Windows and Linux Player drawn by mpv, a file's own tracks, size and colour |
| 1648-shell-dialog | 2026-11-24 | pr | Story 13.11: Maktaba's own dialog for the shell's errors, the system's box kept only as the fallback |
| 1653-hide-broadcast-help | 2026-11-24 | pr | Nothing about broadcasting in the help or the settings while it is off |
| 1655-no-held-runners | 2026-11-24 | pr | A Player UI shard is queued after its device's build; no Mac or Windows runner waits for another job |
| 1657-broadcast-off-server | 2026-11-24 | pr | Broadcast and moderation routes answer nothing while broadcasting is off (cloud and home API) |
| 1663-kept-schema-down | 2026-11-24 | pr | A rollback's Down scripts never undo a schema an earlier rollback kept |
| 1669-changelog-fragments | 2026-11-24 | pr | A changelog entry is a pair of files in changelog.d/ |
| 1675-help-mockups | 2026-11-24 | pr | The website's help mockups list the topics there are: main's unit job was red |
| 1679-launcher-e2e-storage | 2026-11-24 | pr | The TV launcher's e2e lost its saved home to its own init script, which touched a file:// page's localStorage too early |
| 1683-search-ai-tab-sid | 2026-11-24 | pr | SRC-60's flake was a product race: the URL is rendered in a transition, after the results it names |
| 1684-late-terminate | 2026-11-24 | pr | XCTest's \"Failed to terminate\": xcodebuild was late with the SIGTERM, held up by screenshot attachments |
| 1690-ct2-load-failure | 2026-11-24 | pr | test_ct2's flake was a product race: a failed model load stood its thread down without the lock |
| 1691-private-start-shm-wait | 2026-11-24 | pr | Every private Postgres start waits out a killed postmaster's shared memory, on Windows too |
| 1694-help-mockups-paths | 2026-11-24 | pr | What the help mockups are drawn from runs their check |
| 1697-flake-follow-ups | 2026-11-24 | pr | Search knows a URL Back left before it rendered; a failed model load tells every file |
| 1700-last-flake-follow-ups | 2026-11-24 | pr | An import asks again in the answered order; a file whose loop is closed ends no transcription thread |
| 1701-collection-badges-followup | 2026-11-24 | pr | #1615's review: a leftover Plex collection reads as curated everywhere |
| 1710-simulator-stall | 2026-11-24 | pr | The Player UI tests' stall is the simulator drawing its wallpapers; the hangs are XCTest's async hooks |
| 1711-relay-drain-cut | 2026-11-24 | pr | TestDrainDeadlineForcesTheClose: the relay missed the cuts the home made first |
| d20261124-cloud-claim-races | 2026-11-24 | incident | A home's claim raced its owner's plan change, and a suspended owner's home kept its tunnel: both from the review of #1627 |
| d20261124-cloud-deploy-goes-back | 2026-11-24 | decision | The single cloud node's deploy can always go back, and its first rehearsal found two ways it could not |
| d20261124-cloud-deploy-without-its-runner | 2026-11-24 | incident | A rollback died with its SSH session, a kept migration hid a contract one, and a green rehearsal noticed neither |
| d20261124-cloud-single-node-qa | 2026-11-24 | incident | Deploying Maktaba Cloud to its QA node found four latent bugs in the single-VPS deploy, a claim that ignored the owner's plan, and two launch blockers (mail, the licence key) |
| d20261124-dump-instead-of-down | 2026-11-24 | incident | A failed update put the whole 34 GB dump back twice, though its migrations' Down scripts could undo it: the database step had no Down path |
| d20261124-home-161-by-order | 2026-11-24 | incident | The live home's 0.3.157 restore was stopped before it could drop the real database, and v0.3.161 was installed through the app's own order: schema 236 in 17 s, no dump put back |
| d20261124-replica-identity-default | 2026-11-24 | incident | Every table with a primary key gets it back as its replica identity (slot 0238), after the home's FULL tables broke second_listen on PostgreSQL 18 |
| d20261124-second-listen-replica-identity | 2026-11-24 | incident | From the PostgreSQL 18 upgrade on 2026-11-20, every second_listen job failed to store: a FULL replica identity held an unpublished generated column |
| d20261124-stale-catalog-step-down | 2026-11-24 | incident | The live home installed v0.3.157 below its rolled-back v0.3.158 from a catalog frozen by GitHub's 8 MiB release list, and rolled back again |
| 1670-restore-ways-out | 2026-11-25 | pr | A restore that cannot finish always has a safe way out |
| 1698-restore-killed-commits-nothing | 2026-11-25 | pr | A killed or damaged restore on an own Postgres commits nothing |
| 1708-cloud-rollout-minors | 2026-11-25 | pr | The first QA runs from main, and a power cut that leaves Docker a container it cannot remove |
| 1710-first-run | 2026-11-25 | pr | With PosterBoard and apsd off: the first run, and two corrections |
| 1713-mac-full-screen-menu-bar | 2026-11-25 | pr | The Mac full-screen test waited for a menu bar macOS sometimes does not slide down |
| 1716-cloud-resend-mail | 2026-11-25 | pr | Maktaba Cloud sends its account mails through Resend, from an outbox |
| 1717-relay-drain-follow-ups | 2026-11-25 | pr | The relay's own deadline close is tested again, and Shutdown counts a cut once |
| 1721-specs-ipad-names | 2026-11-25 | pr | Two specs name the universal Player, not the removed iPad app |
| 1724-permissions-browse-order | 2026-11-25 | pr | The permissions browse timed out with the answer behind a tick: a race fixed twice in part |
| 1727-restore-follow-ups | 2026-11-25 | pr | An own PostgreSQL 18 with pg_textsearch can put a backup back, and the restore's smaller follow-ups |
| 1729-tv-keyboard-daemon | 2026-11-25 | pr | TV testGuide's \"could not focus\" was the keyboard daemon starting 15 s late |
| 1732-restore-inside-public | 2026-11-25 | pr | A backup is put back inside public when the database's user may not make it again |
| 1737-cloud-readiness-late-slot | 2026-11-25 | pr | v0.3.163 was never ready on a database v0.3.162 had migrated: readiness asked goose for the migration applied last |
| 1738-desktop-tests-v2 | 2026-11-25 | pr | The desktop screen tests ran effects on OkHttp's thread, and a screen could lose a change |
| 1743-ai-refusal-main-thread | 2026-11-25 | pr | Android: AI mode's refusal was read on the main thread, and a swallowed exception chose the reason |
| 1745-rehearsal-previous | 2026-11-25 | pr | Update now goes on past a machine's copy; the update rehearsal's old-release scenarios are pinned to v0.3.162 |
| 1749-updates-see-the-copy | 2026-11-25 | pr | An update sees a machine's running copy, and waits for it before its restart |
| 1754-updates-copy-words | 2026-11-25 | pr | A refused machine action says its own reason; going past a copy is audited when it happens |
| 1759-second-listen-missing-words | 2026-11-25 | pr | One sentence without words left a whole transcript out of its second listen (#1756) |
| 1761-failures-come-back | 2026-11-25 | pr | Failures whose cause has passed come back by themselves |
| d20261125-cloud-first-deploy-stays-down | 2026-11-25 | incident | A failed first deploy started again at the next boot, and only a machine that really reboots shows what a boot does |
| 1767-api-retry-payload-and-problems | 2026-11-26 | pr | Preserve retry job payloads and align API problem statuses |
| 1768-pipeline-reliability-followups | 2026-11-26 | pr | Pipeline reliability follow-ups for failure healing, word timings, and database restarts |
| 1769-cloud-readiness-hardening | 2026-11-26 | pr | Cloud readiness hardening — Resend webhooks, daily node watch, broadcast-off, and single-node rollout minors |
| 1770-updates-reliability-followups | 2026-11-26 | pr | Updates reliability follow-ups — feed freshness, schema_release, copies_paused keepalives, and copy-wait fixes |
| 1772-ci-clock-and-maintenance-tooling | 2026-11-26 | pr | CI clock fixtures and maintenance tooling follow-ups |
| 1773-plugin-lifecycle-and-store-hardening | 2026-11-26 | pr | First-party plugin lifecycle and Store package hardening |
| 1775-external-restore-and-postgres-recovery | 2026-11-26 | pr | External restore preflight and PostgreSQL recovery |
| 1776-cloud-security-retention-and-backfill-rollback | 2026-11-26 | pr | Cloud security retention and additive backfill rollback |
| 1778-chroma-copy-followups | 2026-11-26 | pr | Resuming and verifying the Chroma copy |
| 1779-apple-ci-and-test-followups | 2026-11-26 | pr | Xcode 27 CI and Apple UI test follow-ups |
| 1780-sbom-and-nightly-cve-gate | 2026-11-26 | pr | Shipped SBOMs and nightly CVE gating |
| 1781-search-accent-folding-and-fallbacks | 2026-11-26 | pr | Latin accent folding and search passage fallbacks |
| 1784-postgres-upgrade-retry-and-storage | 2026-11-26 | pr | PostgreSQL upgrade retries and set-aside storage |
| 1785-western-digits-in-arabic | 2026-11-26 | pr | Western digits in Arabic across clients |
| 1786-web-font-tokens-and-help-mockups | 2026-11-26 | pr | Shared web font tokens and help mockup counts |
| 1788-security-alerts | 2026-11-26 | pr | Development dependency alerts and TV login redirect validation |
| 1791-tiered-backup-retention | 2026-11-27 | pr | Weekly PostgreSQL backups with tiered retention and archival compression |
| 1795-queue-claim-scope-errors | 2026-11-29 | pr | keyword_index plans waited behind a 900 backlog, and youtube_sync's refusals said nothing |
| 1796-storage-health-remount | 2026-11-29 | pr | Unreadable library storage on System health, parked jobs and a Remount button |
| 1799-plugin-database-fair-share | 2026-11-29 | pr | One busy plugin can't take every statement connection (a per-plugin share of the relay's 12) |
| 1801-search-match-counts | 2026-11-29 | pr | Search said 0 matches for every video found through its transcript |
| 1803-search-stop-words | 2026-11-29 | pr | Keyword search ranked videos on stop words like how and to |
| 1804-index-writes-memory | 2026-11-29 | pr | Vector writes get the memory, keyword counts are one statement, /metrics says where (#1799's follow-up) |
| 1807-arabic-stem-clitics | 2026-11-29 | pr | An Arabic word stemmed one way with ال and another way with its other clitics |
| 1809-rustsec-2026-0620 | 2026-11-29 | pr | A Rust advisory in plugin signatures held every release |
| 1810-translate-search-queries | 2026-11-29 | pr | Keyword search translates the query once, on the home, and searches both languages |
| 1813-also-searched-tv-roku-desktop | 2026-11-30 | pr | Android TV, Roku and the Desktop Player show what else a search searched |
| 1814-search-titles-stop-words | 2026-11-30 | pr | The title list still matched a query's stop words |
| 1825-postgres-open-eintr | 2026-11-30 | pr | The Mac app's PostgreSQL 18 retries open() on EINTR instead of PANICking |
| 1826-disk-space-memory-beside | 2026-11-30 | pr | System health warns on low disks; Strong's Postgres memory counts the ML services first |
| 1830-messages-under-help | 2026-11-30 | pr | maktaba.tv: the Messages catalogue sits under Help |
| 1833-store-in-maktaba-look | 2026-11-30 | pr | plugins.maktaba.tv in maktaba.tv's look, and the store's first gradual deploy fixed |
| 1840-image-delivery-median | 2026-11-30 | pr | maktaba.tv's image-delivery bar judges the median of its runs: a run that lost the emulated DPR no longer fails the home page |
| 1842-landing-title-wait | 2026-11-30 | pr | Cloud web: the front page's title test waits for the title |
| 1844-rehearse-pgpass | 2026-11-30 | pr | dbsafe: a rehearsal removes its passfile; the start sweeps the ones left |
| 1845-copy-crash-recovery | 2026-11-30 | pr | After the home's Postgres crashed, its machine's copy rebuilt the whole 134 GB database, and its table copies stalled mid-COPY for hours |
| 1850-machine-path | 2026-11-30 | pr | Machines: a machine that reaches the home through another device is shown |
| d20261130-cloud-prod-live | 2026-11-30 | incident | Maktaba Cloud is live in production: QA had failed for five days on a missing licence key, and the daily watch failed only because nothing was deployed |
| d20261130-cloud-web-and-store-first-deploys | 2026-11-30 | release | The cloud web Workers and the plugin store deployed: three build breaks only a real deploy showed, and a smoke check that passed on the origin |
| d20261130-postgres-eintr-panic | 2026-11-30 | incident | The live home's PostgreSQL 18 PANICked twice when macOS interrupted WAL segment opens (EINTR), with the vnode table at its cap and the startup disk full |
| d20261130-release-upload-504-then-422 | 2026-11-30 | incident | v0.3.176's release stopped when GitHub kept an upload it had answered with a 504, and the next try was refused as already there |
| 1856-vod-full-length | 2026-12-01 | pr | Streaming: a video transcoded on the fly shows its whole length from the first load |
| 1857-usage-report-month | 2026-12-01 | pr | Billing: a usage report is dated inside the month it bills |
| 1862-ci-minutes | 2026-12-02 | pr | CI: the iPad Player UI test shards run on main only; timeouts and artifact retention |
| 1864-dependabot | 2026-12-02 | pr | Dependabot for every package manager; main's ruleset enforced with ci-success required |
| 1869-agent-trail-0-3 | 2026-12-02 | pr | agent-trail 0.3.0: trail recall instead of reading the snapshot; budget = 0 until it is compressed |
| 1873-labeler-and-dependency-alerts | 2026-12-03 | pr | The labeler on pull_request; Dependabot's fixes and pnpm overrides clear every open alert |
| 1876-snapshot-compressed | 2026-12-03 | pr | The v0.3.180 snapshot compressed under the 40,000 budget; budget = 0 removed |
| 1878-epic-61-training-pipeline | 2026-12-04 | pr | Epic 61: tools to correct transcripts, build datasets and train speech and search models on Colab |
| d20261204-1873-event-covers | 2026-12-04 | correction | The #1873 event also covers #1872 and Dependabot's #1865-#1868 |
| 1889-epic-62-review-plugin | 2026-12-08 | pr | Epic 62: Review & correct, Maktaba's own review plugin |
| 1904-nas-connect | 2026-12-13 | pr | A NAS share is connected and reconnected from the folder picker |
| 1905-go-1-26-12-and-no-unzip | 2026-12-13 | pr | Go 1.26.12 and x/net v0.64.0; the Windows build needs no unzip |
| 1908-after-deploy | 2026-12-13 | correction | app.maktaba.tv is served by the cloud node, not by its Worker |
| 1908-favicons | 2026-12-13 | pr | A 48 px favicon.ico on maktaba.tv, and one on app and plugins.maktaba.tv |
| 1912-play-store-listing | 2026-12-16 | pr | The Android apps' Google Play listings, kept in the repository |
| 1914-remote-demo-shots | 2026-12-16 | pr | Maktaba Remote's demo screenshots, as its Google Play phone shots |
| 1917-https-home-server | 2026-12-16 | pr | Every machine's web port speaks HTTPS with its cluster-CA certificate (story 35.17, server) |
| 1918-https-android | 2026-12-16 | pr | Android: every home over HTTPS, its CA pinned on first contact (story 35.17) |
| 1919-https-apple | 2026-12-16 | pr | Apple: every home over HTTPS, its CA pinned on first contact (story 35.17) |
| 1922-direct-names-single-node | 2026-12-16 | pr | The single node can run the direct-name domains' name server |
| 1923-public-names-cloud | 2026-12-16 | pr | A secure name for every home, with no account: the cloud (50.37) |
| 1924-public-names-home | 2026-12-16 | pr | A secure name for every home, with no account: the home (50.37) |
| 1925-public-names-apps | 2026-12-16 | pr | TVs and AirPlay reach a home by its secure name (35.17, 50.37) |
| 1930-windows-authenticode | 2026-12-19 | pr | Windows builds Authenticode-signed with Certum SimplySign |
| 1935-windows-signing-fix | 2026-12-19 | pr | Windows signing after v0.3.188: each file its own argument; the Player's .msi packs the signed image |
| 1938-windows-signing-ci-proof | 2026-12-19 | pr | Windows signing proven in PR CI with a throwaway certificate; v0.3.189's two failures fixed |
| 1943-dependency-alerts | 2026-12-20 | pr | Dependabot alerts closed across npm, pnpm and uv lockfiles |
| 1915-realistic-app-icon | 2026-12-21 | pr | Maktaba’s realistic brass arch and book across app icons |
| 1978-apple-signin-and-release-tests | 2026-12-24 | pr | Apple apps: signing in confirms the home's code, arrows between fields, Release tests in CI |
| 1994-december-backlog | 2026-12-25 | pr | The December backlog: damaged files, scans by themselves, pausing a transcription, sites search engines can read |
| 2057-tv-player-back-forward | 2026-12-27 | pr | The TV player got Back and Forward 10 seconds, and a video left for another page starts again |
| 2058-web-current-queue-loop | 2026-12-27 | pr | Home asked for the current queue without end, because a default prop was a new function at every draw |
| 2059-apple-no-screen-time-api | 2026-12-27 | pr | App Review rejected the Player for linking ManagedSettings without the Family Controls entitlement, so the apps no longer read Screen Time's limits |
| 2060-app-review-from-a-workflow | 2026-12-27 | pr | A workflow run by hand says what App Store Connect has, and sends a version to App Review again |
| 2064-web-subtitle-font | 2026-12-27 | pr | The web player and the big screen got a subtitle font that adds vowel marks, never to the Quran's lines |
| 2067-apple-subtitle-font | 2026-12-27 | pr | The Apple apps got the subtitle font with vowel marks, and a subtitle size that works |
| 2068-android-subtitle-font | 2026-12-27 | pr | The Android Player and TV apps got the subtitle font with vowel marks |
| 2070-desktop-subtitle-font | 2026-12-27 | pr | The Windows and Linux Player got the subtitle font with vowel marks |
| 2071-smarttv-subtitle-font | 2026-12-27 | pr | The Samsung and LG apps got the subtitle font with vowel marks |
| 2073-tv-ui-press-in-time | 2026-12-27 | pr | A TV UI test presses the player's buttons before the controls hide |
| 2072-quran-real-text | 2026-12-28 | pr | Quran verses in subtitles are shown in the Quran's own text |
| 2084-resource-use | 2026-12-28 | pr | What every plugin uses, and unloading what is idle (story 54.53) |
| 2086-when-background-work-runs | 2026-12-28 | pr | When background work runs (story 54.54) |
| 2088-tee-hid-two-dead-tests | 2026-12-28 | pr | A second source for pack files, and two tests that never ran |
| 2090-store-kind | 2026-12-28 | pr | The store says whether someone waits on a plugin (story 54.54) |
| 2093-hung-upload | 2026-12-28 | pr | A release upload that hangs is tried again |
| 2096-thumbnail-timeout-loop | 2026-12-29 | pr | Thumbnails that ran out of time ran again for hours |
| 2099-library-commands | 2026-12-29 | pr | The library from the command line and an AI app, with no token |
| 2101-token-scopes | 2026-12-29 | pr | An API token is held to its scopes |
| 2103-tv-late-start | 2026-12-29 | pr | A TV channel that starts late catches up with the clock |
| 2105-tv-rejoins-the-clock | 2026-12-29 | pr | A TV channel far behind the clock rejoins the schedule |
| 2107-server-navigation | 2026-12-29 | pr | The web app's menu is split into Watch and Manage |
| 2109-review-value-words | 2026-12-30 | pr | Every value on the review screens has words in English and Arabic |

