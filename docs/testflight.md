# TestFlight: the iPhone, iPad, Mac and Apple TV apps

Every `v*` release tag uploads the native iPhone, iPad and Mac apps and the Apple TV app from
`apps/apple/`
to App Store Connect,
where they appear in TestFlight. The workflow is `.github/workflows/testflight.yml`. It can
also be run by hand from the Actions tab (*TestFlight* → *Run workflow*).

| App | Scheme | Bundle ID |
|---|---|---|
| Maktaba Player (iPhone and iPad) | `Maktaba Player` | `com.hamzalabs.maktaba.player` |
| Maktaba Player for Mac (Mac App Store) | `Maktaba Player Mac` | `com.hamzalabs.maktaba.player.mac` |
| Maktaba Remote (iPhone and iPad) | `Maktaba Remote` | `com.hamzalabs.maktaba.remote` |
| Maktaba TV (Apple TV) | `Maktaba TV` | `com.hamzalabs.maktaba.tv` |

The Player and the Remote are each **one universal app** for iPhone and iPad (App Review
4.3(a): no second bundle ID for the same app). The iPad-only apps they replace, Maktaba Player
for iPad (`com.hamzalabs.maktaba.player.tablet`) and Maktaba Remote iPad
(`com.hamzalabs.maktaba.remote.tablet`), get no new builds. In App Store Connect their records
stay as they are, never submitted for review. Their App IDs can be removed once no tester has a
build of them (a build expires 90 days after its upload).

On an iPad with one of the old apps:

1. Install Maktaba Player or Maktaba Remote from TestFlight, add the home and sign in again.
   **Nothing carries over:** the old app's saved homes and their names, its sign-in, its theme
   and its playback settings stay with it, since one app can't read another's data. There is no
   migration. What the home keeps (progress, lists, profiles) is there after signing in.
2. **Delete the old app.** Both answer `maktaba://` links, and until the old one is gone iOS may
   open a link in it.

Each app is its own job (`fail-fast: false`): if one upload fails, for example because its
App Store Connect record doesn't exist yet, the other apps still upload.

## How it works

1. The tag guard runs first, as in every tag workflow. A hand run skips it, and a re-run of a
   tag that is already published uploads nothing.
2. Each leg runs on GitHub's `xcode-27` runner image (macOS 27 with Xcode 27.0, 27.1 and
   27.2) and switches to the newest released Xcode there (`tools/apple/xcode.py select --min
   27 --sdk <leg's SDK>`). App Store Connect wants every iOS and iPadOS app built with the iOS
   27 SDK or later from April 2027 (ITMS-90725), so a leg that finds no Xcode 27, or no 27 SDK
   for its platform, fails before it builds. After the archive, `xcode.py check-sdk --min 27`
   reads the archived app's `DTSDKName`, `DTPlatformVersion` and `DTXcode` and stops the leg
   before the upload if any is older than 27. The apps need iOS and iPadOS 27 and tvOS 27 (the
   systems CI tests them on); the Mac app keeps macOS 15.
3. Versions: the tag's version is the app version (`v0.3.45` → `0.3.45`; a `-rc.N` suffix is
   dropped). A hand run uses the latest tag. The build number is the UTC time of the run
   (`YYYYMMDD.HHMMSS`), so every upload is new and higher than the last.
4. Each app is archived unsigned. The export then signs it and uploads it in one step
   (`xcodebuild -exportArchive`, ExportOptions `method` `app-store-connect`, `destination`
   `upload`). Signing is Xcode's automatic cloud signing, using the App Store Connect API key
   already in the repository secrets (`APPLE_API_KEY_P8`, `APPLE_API_KEY_ID`,
   `APPLE_API_ISSUER`) and `APPLE_TEAM_ID`. No certificate or provisioning profile is stored
   as a secret: Apple keeps the cloud-managed distribution certificate, and Xcode creates the
   App Store profile when it needs one. The Mac app's export builds the installer package
   (`.pkg`) the Mac App Store takes and signs it with the cloud-managed Mac Installer
   Distribution certificate.
5. The Mac app is sandboxed (`apps/apple/Player/Player-Mac.entitlements`). An unsigned archive
   carries no entitlements and the export signs with the archived app's, so before the export
   the Mac leg signs those entitlements into the archived app ad hoc (no certificate, the
   team's ID in place of `$(AppIdentifierPrefix)`). The export keeps them and adds the App
   Store profile's. The Mac app also declares its App Store category
   (`LSApplicationCategoryType`, Entertainment), which the Mac App Store requires.

6. Crash symbols (Epic 53 story 53.16): after its upload, each leg turns the archive's dSYMs
   into symbol tables (`cloud/cmd/maktaba-symbols`) and uploads the tables, not the dSYMs, to
   Maktaba Cloud (`POST /v1/symbols`) with the `MAKTABA_SYMBOLS_TOKEN` repository secret. A
   problem report's Apple crash frames then read as function, file and line in the operator
   console. Without the secret the leg logs one line (crash symbols not uploaded) and stays
   green. A failed upload warns and never fails the leg (the app is already in TestFlight):
   the tables are kept for 90 days as the run's `symbols-N` artifact, and
   `MAKTABA_SYMBOLS_TOKEN=… maktaba-symbols upload -version vX.Y.Z *.symbols` sends them later.
   See [Crash symbols](#crash-symbols-owner) for the one step that turns it on.

The Capacitor wrapper's iOS job in `mobile-release.yml` (`apps/mobile`) is a different app.
It still archives unsigned and is not uploaded.

## One-time setup in App Store Connect (owner)

App records can't be created through the API, so the first upload fails until they exist
(`Error Downloading App Information`, `missingApp(bundleId: …)` in the log).

1. In [App Store Connect](https://appstoreconnect.apple.com) → **Apps** → **+** → **New App**,
   create the four apps:

   | Platform | Name | Primary language | Bundle ID | SKU |
   |---|---|---|---|---|
   | iOS | Maktaba Player | English | `com.hamzalabs.maktaba.player` | `maktaba-player-ios` |
   | macOS | Maktaba Player for Mac | English | `com.hamzalabs.maktaba.player.mac` | `maktaba-player-mac` |
   | iOS | Maktaba Remote | English | `com.hamzalabs.maktaba.remote` | `maktaba-remote-ios` |
   | tvOS | Maktaba TV | English | `com.hamzalabs.maktaba.tv` | `maktaba-tv-tvos` |

   For the Mac app pick the **macOS** platform, and for the Apple TV app **tvOS**, in the
   New App form. The Mac and Apple TV apps each have their own bundle ID, so each needs its
   own record; the iPhone and iPad share the Player's record and the Remote's. If the name
   "Maktaba TV" is taken, pick another that starts with Maktaba.

   If a bundle ID isn't in the list, register it first: Certificates, Identifiers & Profiles →
   Identifiers → **+** → App IDs. Opening the target once in Xcode with automatic signing
   also registers it. App names must be unique across the App Store; if one is taken, pick
   another name. The name can be changed until the app is first released.
   Instead of the web form, you can let Xcode create the record: Product → Archive, then
   **Distribute App** → **App Store Connect** in the Organizer.
2. The API key in the secrets needs the **Admin** role, or **App Manager** with access to
   certificates, so cloud signing can make the distribution certificate (Users and Access →
   Integrations → App Store Connect API).
3. TestFlight → **Internal Testing** → **+**: create a group (e.g. "Owner"), turn on
   automatic distribution, and add yourself. Internal testers must be users of the team.

Then run the workflow by hand, or push the next tag.

## Age rating and parental controls (owner, Epic 57)

With the release that carries Epic 57 (parental controls), in App Store Connect for **Maktaba
Player** (the app that reads Apple's signals, on iPhone and iPad), by hand:

- [ ] **Keep the current age rating.** An age-rating change counts as a significant change
      under the Texas law's tools (`AppStore.ageRatingCode`, PermissionKit's
      `SignificantAppUpdateTopic`), so the rating must not change with this release.
- [ ] In the age-rating questionnaire's **In-App Controls**, answer **Parental Controls: Yes**
      and **Age Assurance: Yes** (the Player reads Declared Age Range).
- [ ] **Declared Age Range capability.** The Player asks Apple for the age range only once the
      App ID `com.hamzalabs.maktaba.player` has the
      **Declared Age Range** capability (Certificates, Identifiers & Profiles → Identifiers; no
      approval form) and the targets carry `com.apple.developer.declared-age-range` in an
      entitlements file (`apps/apple/project.yml`). Until then the system answers "not
      available", nothing is asked or sent, and the app builds and runs the same.
- [ ] **Family Controls is not used** in this release. Story 57.16 (the home's time rules
      through Screen Time) needs `com.apple.developer.family-controls`, which Apple approves
      per app and per extension; the owner files that request.
- **No Screen Time framework at all without that entitlement.** App Review's automated check
      rejected Maktaba Player 0.3.196 (2026-12-27) for linking ManagedSettings, which the app
      used only to read the film and TV limits. The reading was removed from the Player and
      the Apple TV app; `tools/ci/tests/test_apple_screen_time.py` keeps it out.
- **The Mac app's `com.apple.security.network.server`.** The same check rejected Player for
      Mac 0.3.196, seeing no use for it. The app does need it: `StreamProxy` listens on
      127.0.0.1 so the system player can reach the home's streams. The answer goes to App
      Review and into the App Review Information notes.
- [ ] **Screen Time check** on the same device (story 57.09 T04): set Downtime to start in a
      minute, watch a video, and see that the shield comes up, the position is saved and
      Resume works after downtime.
- [ ] The Player sells nothing, so Ask to Buy covers only installing the free app. If the app
      ever sells anything, it must handle StoreKit's `Product.PurchaseResult.pending` and
      approvals arriving on `Transaction.updates`.

### Deviations from story 57.07 (Family on iPhone and iPad)

Built as the story says: the children, Requests (with the poster of a video the guardian may
see), the parent PIN, Make an account restricted and Add a guardian for an admin (the accounts
come from `GET /api/admin/library-acl`), rules for a library, collection, series, channel,
YouTube source, plugin or video, and Rate libraries with each library's stored tier. Not built
in this release:

- **Notifications.** The story's Notifications screen registers push categories
  (`parental_request`, `parental_pin_locked`). The Apple apps have no push capability (no APNs
  entitlement, no device registry), so there is no such screen; a guardian sees a waiting
  request the next time Family is opened or refreshed. The `family.notifications*` strings
  stay in the catalog unused.
- **The iPad split view.** Family on iPad is the same pushed list as on iPhone, in a sheet;
  the story's split view (children on the left, the child's page beside) is not built.
- **The unrated count per library.** Rate libraries shows each library's default tier, not
  how many of its videos have no rating: the home has no route that says that number
  (`GET /api/libraries/manage` carries `age_tier` only). `family.rateLibraries.unrated` stays
  in the catalog unused.

## CI's simulators under Xcode 27

`.github/workflows/_apple-apps.yml` makes a throwaway simulator for each UI-test job. Every
Apple job now runs on the `xcode-27` image, whose simulators are iOS 27.0, 27.1 (the iPhone
Duo's alone) and 27.2, and tvOS 27.0 and 27.2, the apps' own minimums (iOS 27, tvOS 27). The
pick by "newest runtime, newest device type" alone is refused under Xcode 27 (found on a Mac
with **Xcode 27.1**, build 27A9275, on 2026-11-12), so `tools/apple/xcode.py simulator` tries
pairs in order (below).

What the jobs picked before Xcode 27:

- **Apple TV** (`tv-ui-tests`): the newest tvOS runtime, and the lexically last identifier
  among the device types whose name starts with "Apple TV 4K". That is
  `com.apple.CoreSimulator.SimDeviceType.Apple-TV-4K-4K`, the first-generation Apple TV 4K
  (`…-4K-4K` sorts after `…-4K-3rd-generation-4K`), not the newest one.
- **The Players and the Remote** (`player-ui-tests-iphone`, `player-ui-tests-ipad`, `remote-ui-tests`): the newest iOS
  runtime, with the highest-numbered "iPhone N" (iPhone 17) or the highest "iPad Pro 11-inch
  (MN)" (M5).

What Xcode 27.1 answers:

```
$ xcrun simctl create probe com.apple.CoreSimulator.SimDeviceType.Apple-TV-4K-4K com.apple.CoreSimulator.SimRuntime.tvOS-27-0
An error was encountered processing the command (domain=com.apple.CoreSimulator.SimError, code=403):
Incompatible device
Unable to create a device for device type: Apple TV 4K (com.apple.CoreSimulator.SimDeviceType.Apple-TV-4K-4K), runtime: tvOS 27.0 (27.0 - 24J360) - com.apple.CoreSimulator.SimRuntime.tvOS-27-0

$ xcrun simctl create probe com.apple.CoreSimulator.SimDeviceType.iPhone-17 com.apple.CoreSimulator.SimRuntime.iOS-27-1
An error was encountered processing the command (domain=com.apple.CoreSimulator.SimError, code=403):
Incompatible device
Unable to create a device for device type: iPhone 17 (com.apple.CoreSimulator.SimDeviceType.iPhone-17), runtime: iOS 27.1 (27.1 - 24A94425) - com.apple.CoreSimulator.SimRuntime.iOS-27-1
```

Both exit 147 and create nothing. The iPad pick fails the same way
(`iPad-Pro-11-inch-M5-12GB` with `iOS-27-1`: "Incompatible device").

What that Mac accepts, and where the UI tests ran:

| Job | Device type | Runtime |
| --- | --- | --- |
| Apple TV | `Apple-TV-4K-3rd-generation-4K` (Apple TV 4K (3rd generation)) | `tvOS-27-0` (tvOS 27.0) |
| iPhone | `iPhone-17` (iPhone 17) | `iOS-27-0` (iOS 27.0) |
| iPad | `iPad-Pro-11-inch-M5-12GB` (iPad Pro 11-inch (M5)) | `iOS-27-0` (iOS 27.0) |

So the first-generation Apple TV 4K has no tvOS 27, and iOS 27.1 (the runtime of the iPhone
Duo) does not take the iPhone 17 or the iPad Pro (M5).

The fallback `tools/apple/xcode.py simulator` makes: runtimes newest first, each with the
device types it lists as supported (`simctl list runtimes -j`, `supportedDeviceTypes`) of the
job's kind, newest first, keeping the first pair `simctl create` accepts (it exits non-zero
and creates nothing when it refuses, so trying costs nothing). Apple TV: the "Apple TV 4K"
device types, newest generation first, never their 1080p forms; iPhone: the highest "iPhone
N"; iPad: the highest "iPad Pro 11-inch (MN)". A job that finds no pair fails with the list it
tried. The tests do not depend on which pair it is: they need a 4K Apple TV, a plain iPhone,
an 11-inch iPad. On that Mac it picks the table's pairs.

A runner can also lose a runtime under a booted simulator: once CoreSimulator let go of tvOS
27.2 ten minutes into the job, before a test had run (job 162690312400). The TV UI job asks
`tools/apple/xcode.py usable UDID` while it prepares its simulator and right before the tests;
when that says the simulator or its runtime is gone it prints the runtimes and the disks, and
the job makes one more, on the newest runtime still there.

## Crash symbols (owner)

One step turns symbol uploads on at both ends: add a repository secret **`MAKTABA_SYMBOLS_TOKEN`**
(GitHub → Settings → Secrets and variables → Actions → New repository secret), a long random
value, for example the output of `openssl rand -hex 32`. Keep it nowhere else.

- The next cloud deploy (`relay.yml`, the Phase 1 pair) writes it to `/etc/maktaba/symbols.token`
  on both nodes and names it in `/etc/maktaba/cloud.env` (`MAKTABA_CLOUD_SYMBOLS_TOKEN_FILE`);
  the api reads it when the deploy restarts it. Until then `POST /v1/symbols` answers
  `503 symbols_off`.
- The next tag's TestFlight legs upload their tables with it. The operator console's Crash
  symbols page (admin.maktaba.tv/symbols) lists what arrived.

To rotate it, replace the secret and run a cloud deploy; uploads made with the old one are
refused from then on (401).

## Installing on the iPhone (iPad, Mac, Apple TV)

1. Install **TestFlight** from the App Store.
2. Open it with the Apple ID that is an internal tester. Maktaba Player and Maktaba Remote
   show up there, on the iPhone and on the iPad (one app each for both), the Mac app in
   TestFlight for Mac,
   Maktaba TV in the TestFlight app on the Apple TV) once App Store Connect has processed a
   build (usually 5–30 minutes after the upload). The apps declare that they use only standard encryption
   (`ITSAppUsesNonExemptEncryption` is `NO`), so App Store Connect doesn't ask the
   export-compliance question.
3. Tap **Install**. Each new tag's build arrives as an update in TestFlight.

No release submits the apps for App Store review or adds external testers.

## Sending a version to App Review

The **App Store Connect** workflow (`asc-status.yml`), run by hand, prints each app's versions,
review submissions, sale state and newest builds (`tools/apple/asc-status.py`; it reads only).
Given a version it also says what it would send to App Review, and with **Really send it** it
does (`tools/apple/asc-submit.py`): the rejected version, or the one still waiting (taken back
from the queue first), gets that version's processed build and goes to App Review. An app Apple
is reviewing at that moment is left alone. Messages to App Review are written in App Store
Connect.

## When Install fails though the build is listed

Open as of 2026-11-14, from about 0.3.100: TestFlight lists the new build for an internal
tester, and Install or Update answers

> Could not install Maktaba Player. The requested app is not available or doesn't exist.

What is known:

- It is not the build. The uploads were all green, and nothing in what is built or uploaded
  changed around when it began (the same Xcode, export and app settings before and after).
- Apple's developer forums have many threads with this exact message and no answer from Apple.
  The one cause posters name is the app record's sale state: an app listed as "Removed from
  Sale", after which no build installs
  ([778597](https://developer.apple.com/forums/thread/778597),
  [837048](https://developer.apple.com/forums/thread/837048),
  [826537](https://developer.apple.com/forums/thread/826537)).
- A Stack Overflow question on this message
  ([66172052](https://stackoverflow.com/questions/66172052/how-to-fix-the-requested-app-is-not-available-or-doesnt-exist-in-testflight))
  has the same cause in every answer: the app record is "Removed from Sale" (not on sale).
  What its posters did, none of it tried here yet:
  - released the app on the App Store again, and TestFlight came back (the accepted answer);
  - with a version approved and waiting for developer release: released it for sale for a few
    minutes, then removed it from sale again;
  - were told by Apple to submit a new build for review;
  - pressed "Notify testers" on a build shown as approved with a yellow mark;
  - gave up on the record and made a new app.
  The asker's began after renewing the developer programme membership.
- So the first thing to read is each app's status on its App Store page in App Store Connect.
  Putting an app on sale for a few minutes needs a version Apple has approved; an app never
  submitted has none.

App Store Connect is the owner's: the record's sale state, the workaround and a report to
Apple (Feedback Assistant, or a Developer Support case) are done there, by hand. When it is
settled, write here what the record's state was and what cleared it.
