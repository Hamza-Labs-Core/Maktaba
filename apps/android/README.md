# `apps/android/`: the native Android apps (Epic 42.3)

Jetpack Compose apps that talk to a home's REST API, like the Apple apps in `apps/apple`.

| Module | Application ID (phone, foldable and tablet) | What it is |
|---|---|---|
| `player` | `com.hamzalabs.maktaba.player` | **Maktaba Player**: browse and watch |
| `remote` | `com.hamzalabs.maktaba.remote` | **Maktaba Remote**: run a home (its admins only) |
| `client` | (a JVM library) | the API client, sign-in, token sealing, the home picker's rules, the stream's authorization: plain Kotlin, shared with the desktop Player (`apps/desktop-player`) |
| `core` | (an Android library, on `client`) | Android's side: the Keystore and preferences, NSD discovery, the Ink & Brass theme, the fold-aware layout, the home picker and sign-in screens |

Each app is one package for phones, foldables and tablets: one Google Play listing, as Play
treats each package as its own app. The layout comes from the window (`core/layout/Panes.kt`),
and the device the home is told (`X-Maktaba-Client`) comes from the screen at start
(`ClientHeader.deviceFor`: a hinge sensor is a foldable, a smallest width of 600 dp a tablet).
Until 2026-11-01 each app had `phone`, `foldable` and `tablet` flavours that differed only in
their package; they were removed. Release bundles for Google Play: `docs/google-play.md`.
Testers get the apps from Google Play's internal testing track: every release tag uploads them
there, and the owner adds each tester's Google account in Play Console. The user guide's
`/help/android-apps#get-the-app` says the same for testers.

## Build and test

JDK 17 and the Android SDK (platform 37) are needed; `local.properties` names the SDK
(`sdk.dir=/Users/<you>/Library/Android/sdk`), or set `ANDROID_HOME`.

```bash
cd apps/android
./gradlew :client:test                 # the portable client's tests (JVM)
./gradlew :core:testDebugUnitTest      # the core's unit tests (JVM, no device)
./gradlew :player:testDebugUnitTest :remote:testDebugUnitTest   # the apps' tests (JVM, Robolectric)
./gradlew :player:verifyRoborazziDebug # the Player's screenshots against the references
./gradlew assembleDebug                # both apps (one APK each, every form factor)
./gradlew :player:installDebug         # onto a running emulator or device
./gradlew :player:bundleRelease        # the Play bundle (R8; unsigned without the upload key)
```

CI runs the tests, lint, the debug builds and an unsigned release bundle of each app (R8 on,
`.github/workflows/_android-apps.yml`) when `apps/android/` changes.

## An emulator

```bash
sdkmanager "emulator" "system-images;android-35;google_apis;arm64-v8a" "platforms;android-37.0"
avdmanager create avd -n Maktaba_Fold -k "system-images;android-35;google_apis;arm64-v8a" -d pixel_9_pro_fold
emulator -avd Maktaba_Fold
```

The Pixel 9 Pro Fold profile has the fold postures: the emulator's Extended controls → Virtual
sensors → Posture (closed, half open, open), or `adb emu fold` / `adb emu unfold`. An emulator
reaches a home on the Mac's network by its address (`192.0.2.20:8088`).

## How it works

- **Watch a broadcast (story 50.27):** a home's published channels watched as a guest, with no
  home and no account, in the Player (the home picker, Profile, or a `maktaba://watch/i/<invite>`
  link). The client's `core/guest` package (`GuestClient`, `GuestPassStore`, `GuestInput`,
  `GuestWatch`, `GuestPairingRun`) talks to `watch.maktaba.tv` and is shared with the TV app; the
  core's `Guests` seals passes with a Keystore key (`<app>.guest`) and `GuestPlayer` plays the
  channel through a data source that puts the newest viewer token in each request's path and
  refuses a body cut short (`WholeBodyDataSource`, also on the home players). The states come
  from `shared/broadcast/viewer-states.json`, as on the edge and the Apple apps. Off in this
  build: home broadcasting is off for now, so `GuestBroadcast.BUILT` is false and no app shows the
  entry, opens an invite link or shows saved broadcasts; tests turn it on with
  `GuestBroadcast.override`.
- **Finding a home:** a home announces itself over mDNS as `_maktaba._tcp`
  (`cmd/maktaba-server/internal/mdns`). The home picker lists every `role=home` announcement
  (a cluster's worker machines say `role=node` and are left out) at its web port (`web=` in
  the TXT record; the service's own port is the API's). Saved homes come next, and typing an
  address is the fallback. Before sign-in a home shows the name its machine announces; once
  signed in, it shows the home's own name from `GET /api/auth/me`.
- **Home picker (story 42.2):** Your homes (every home this app knows: rename on this device,
  remove), On this network (NSD; `tls=1` means https, `path=` a web base path; one row per
  home by its id, else host and port), Add a home: by address (checked to be a Maktaba home by
  `GET /api/discovery/home`, or `GET /api/system/version` on an older home; a typed path is
  tried, then the root) or by scanning a QR (CameraX and ZXing, no Play services). A
  `maktaba://connect?id=…&n=…&u=…[&u=…]` link (QR or intent) tries its addresses in order and
  keeps the first that answers as the home it names; one opened from outside always asks
  first. **Security:** a home's id is self-reported; tokens are bound to the exact address
  (`SealedTokenStore` per URL) and never move to another address with the same id: that is a
  new entry and a fresh sign-in. `SameOriginCredentials` drops `Authorization` on any redirect
  that leaves the origin.
- **Sign-in by code (story 42.6):** the sign-in screen has Password and With a code. With a
  code: `POST /api/pairing/device` (this device's name as `device_label`), the code shown
  large with a QR of `verify_url` (else the home's `verify_path`), polling
  `/api/pairing/device/token` until approved, a new code when one runs out (`DeviceSignIn`).
  **Approve a TV or device** is in sight: a TV-with-check button on every Remote place's top
  bar (before the account menu, which keeps the item too) and the first row of the Player's
  Profile. While a device waits (`GET /api/pairing/pending`, asked every 12 s while the app is
  in front; never the code), both apps show a banner at the top ("A TV is asking to sign in:
  … Enter code") and a notification on the "Sign-in requests" channel when notifications are
  allowed (the app never asks for them just for this). Approving: type or scan the code,
  `GET /api/pairing/device/{code}` shows what is asking (app, platform, device, its name), then
  an explicit Approve (`POST /api/pairing/approve`). An older home without the lookup is
  approved only after a warning to check the code on one's own device.
- **Through Maktaba Cloud (story 42.7):** the picker's Through Maktaba Cloud signs in to the
  cloud (the client's `CloudSession`: `POST /v1/auth/login`, its token in memory only, no
  redirect followed with it), lists the account's homes (`GET /v1/homes`) and opens a linked one
  at its own address, else the relay, signing in with a one-use assertion
  (`POST /v1/homes/{id}/assertion`, then the home's `POST /api/auth/cloud`). A home keeps every
  address it or the cloud gave (`Home.addresses`) and moves to another when the one in use does
  not answer and the same home id answers there; a cloud sign-in is sent only to an address the
  cloud gave (`Home.cloudAddresses`).
- **Camera permission:** asked when the person taps Scan (optional; typing always works), with
  the walkthrough's rules (Android's dialog while it will, else Settings).
- **Local network permission:** on Android 17 (API 37) and later, reaching a home on the
  local network, by mDNS or by address, needs `ACCESS_LOCAL_NETWORK`, a runtime permission
  (Android shows it as «Nearby devices»). Without it, only an internet address works.
- **Permissions walkthrough** (`core/permissions`): the walkthrough's only permission is the
  local network one (the camera is asked for at Scan, above; notifications are never asked for, only used
  for sign-in requests when already allowed; NSD needs no Wi-Fi permission). The Player's playback service (`media.PlaybackService`, a
  `mediaPlayback` foreground service) keeps a video's sound with the screen off (story 48.33)
  and needs no runtime permission. `PermissionsGate` shows the walkthrough over the
  app on the first run and again whenever a required permission is missing, read again on
  every resume; «Not now» puts it away until the app next comes back to the foreground. Each
  row asks (`RequestPermission`) while Android still will, else opens the app's settings
  page. On an Android with none of the permissions (before 17) it never shows. The home
  picker keeps an Allow button for the same permission. Help: `/help/android-apps#permissions`.
  `./gradlew :core:connectedDebugAndroidTest` runs its Compose UI tests on a device.
- **Start screens:** Ink & Brass with the logo and the web's library art. Text is set in IBM
  Plex Sans Arabic and headings in Amiri, as on the web. They are in English and Arabic (the
  web's terms, `web/src/i18n`), and Android's per-app language setting lists both. The
  screens after sign-in are still English only.
- **Signing in** as a native client (`X-Maktaba-Client: native`): the home answers with an
  access token (RS256, 15 minutes) and a refresh token in the body. On a 401 the client
  refreshes once and retries; requests that 401 together share one refresh (`ApiClient.refreshAfter`).
  A refresh the home refuses signs out; a home that cannot be reached does not.
- **Token storage:** sealed with AES-GCM under a key in the Android Keystore that never leaves
  it (`KeystoreSecretBox`), one entry per app and home; no backup or device transfer.
- **Playback:** a stream session (`POST /api/stream/sessions`), played by Media3 ExoPlayer. The
  home's web port serves `/stream/` only to a signed-in caller, so ExoPlayer reads through
  OkHttp with `StreamAuthInterceptor`. Each playlist, segment and range request carries the
  access token as it is now, refreshed before it ends, and only this home's `/stream/` gets it.
  The Apple apps need a loopback proxy for this; ExoPlayer does not. A transcode's first
  rendition playlist answers 404 until it is written, so the player waits for it first
  (`ApiClient.waitUntilPlayable`). Progress goes out every 10 s and the session closes when the
  player stops.
- **Parental controls (Epic 57; the home enforces every rule, the apps only say what it
  answered):** `client/api/Parental.kt` reads the sign-in's limit (`GET /api/me/parental`) and,
  for a restricted account, its time (`GET /api/me/parental/time`, asked while Home or the
  player shows it; the app keeps no count of its own). The Player shows the time left on Home
  and, once 15 minutes or fewer remain, in the player, with a warning five minutes and one
  minute before the end (`parental/TimeView.kt`). The progress post is also the stream's
  heartbeat (at least every 60 s for an account with time rules): it goes out every 10 s while
  playing and at once on pause and resume, and `ApiClient.reportProgress` returns what the home
  said. A session open, a renewal or a progress post that answers 403 `parental-time` stops the
  video and shows the time's-up screen (why, when watching opens again, the saved place);
  nothing asks again until the person taps Check again. A 404 on a progress post is the
  stream's end; a 503 is "can't check your watching time right now". From the time's-up screen
  a child asks for 15, 30 or 60 more minutes (`POST /api/me/parental/requests`) or a parent
  types their PIN there (`GET /api/me/parental/guardians`, `POST /api/me/parental/unlock`; the
  PIN is sent and never kept). A video the home does not show a limited sign-in is "This isn't
  available", with no title or picture, Ask a parent and Enter parent PIN; when the home
  answers that request with 404 (a hidden item is a missing one) nothing more is offered. Live
  TV asks `POST /api/channels/{id}/play` for a limited sign-in: a programme above the limit is
  the "Not available right now" slate until the home's `retry_at`, and the guide shows such a
  programme as "Not available". The same on Android TV (`apps/tv/android`, its screens in
  `ui/screens/Parental.kt`). Guardians answer requests and set rules in the iPhone Player or on
  the web (Settings > Users > the user > Time); the Android apps have no guardian screens.
- **Layouts** (`core/layout/Panes.kt`, from Jetpack WindowManager's fold through Material's
  adaptive info):
  - one pane: a phone, a foldable folded;
  - the list beside the page: 600 dp and wider (a tablet, a foldable open flat);
  - half folded: split at the hinge. Tabletop puts the upright half on top; book puts the
    halves side by side. The video (or a video's page, or the libraries) goes on the first
    half and the list on the second, as the iPhone Duo Player does. Right to left, the book's
    first half is the right one, cut at the hinge all the same (`bookCut`; the instrumented
    `HingeSplitTest` checks both directions with the hinge off centre).

  The activity handles folding and turning itself, so a playing video keeps playing.
- **Theme:** Ink & Brass from `web/src/styles/tokens.css`: light, dark or the system's (per
  device), and dark while a video plays.
- **Remote:** opens on Needs attention (Retry, Retry all), then Queue (pause and resume a
  stage or everything), Libraries (scan) and Machines (drain). A user who is not the home's
  admin is told the app is for admins. The home enforces every rule; the app's checks are not
  the rule.
- **Remote diagnostics (Epic 53):** **Diagnostics** in the account menu opens the home's
  Errors (new and seen by default, a group's chart and lines, Mark seen, Resolve, Mute for 24
  hours, 7 days or until resolved), Logs (words, level and time; a reference from an error
  screen or a request id opens Follow a request, its lines in time order with gaps marked),
  Dashboards (Overview and Storage, read only, 1 hour to 90 days, time left to right in
  Arabic too) and Problem reports (the inbox: a report's device, text and one timeline of the
  app's and the home's lines; status and reply), through the web's routes
  (`remote/DiagnosticsScreens.kt`, `client/api/Diagnostics.kt`).
- **Crash reports and Report a problem (Epic 53, every Android app):** after signing in to a
  home the app asks once, with two equal buttons, whether to send crash reports there
  (`core/ui/Diagnostics.kt`); the answer is kept per home (`CrashConsent`) and changed from the
  account menu (Account on the TV). At start, `CrashLog`'s `last-crash.txt` and, on Android 11
  and later, the ANRs (with their trace, ≤ 256 KB), native crashes and low-memory kills since
  the last start become kept crashes (`files/crashes/`, the newest five,
  `core/diagnostics/CrashReports.kt`). When the switch is on they go to
  `POST /api/diagnostics/envelope` as Sentry envelopes with the consent in the header and the
  app's log (≤ 512 KB, ≤ 1 MB in all), scrubbed with the shared rules; a 429 keeps one for at
  most three retries over seven days (`client/crash/CrashOutbox.kt`). Off, nothing leaves the
  device. **Report a problem** (the account menu, Account on the TV, and **Report this** on
  error screens) shows what it will send first: the log of the last 30 minutes, already
  scrubbed, the last requests, the kept crashes (a tick box) and a screenshot only when ticked
  and seen; **My reports** shows the admin's reply.

## Icons

`core/src/main/res/mipmap-*` hold the adaptive icon's layers, written by
`tools/icons/make-icons.py`. The foreground is the icon's art (`tools/icons/source/maktaba-art.png`,
a brass arch over an open book on navy) inside the 66 dp safe circle, its edges fading into the
background colour, `#020E1F`, the art's own ground. The monochrome (themed) layer,
`ic_launcher_monochrome`, is the flat mark (`tools/icons/source/maktaba-icon.png`): a themed icon
is a single silhouette, which the art's light and thin lines are not. The Remote's own
`remote/src/main/res/mipmap-*` foreground and monochrome layers add its remote-control badge and
win over core's. The script also writes the logo (`drawable-nodpi/maktaba_logo.png`, a rounded tile
of the art, 512 px); the library art is `web/public/art/library/`.
