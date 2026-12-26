# The apps' privacy answers (App Store and Google Play)

What Maktaba's apps answer in App Store Connect's **App Privacy** and Google Play's **Data
safety** forms, kept with the code that makes them true (Epic 53 story 53.14 §3). A change to
what an app collects or sends changes this file in the same pull request.

## What the apps send, and where

- **To the home** (the person's own server, run by its admin; not Maktaba):
  - **Crash reports**, only when the person turned on **Send crash reports to {home}**. The
    switch is off on a fresh install and on an update from a release before it. The app asks
    once after signing in to a home, with two equal buttons, **Send crash reports** and
    **Not now**; afterwards it is in the app's settings (Profile on the Player, the Home tab
    on the Remote, Settings on the TV apps). A report holds the crash (its exception, the
    crashed thread's frames as binary and offset, the binaries' UUIDs), the app's version,
    the platform and system version, the device model, a random install id, and the app's own
    log lines, scrubbed with the shared redaction rules (`shared/redact/rules.json`: tokens,
    emails, home folders, card numbers and IP addresses are masked). It holds no videos,
    messages or file contents. The home refuses a report whose envelope does not carry the
    person's consent.
  - **Problem reports**, only when the person sends one from **Report a problem**. The form
    shows everything it will send first: the app and device, the app's log for the last 30
    minutes (readable in the preview, already scrubbed), the last request ids, the kept
    crashes (a tick box) and a screenshot only when the person ticks it and sees it.
- **To Maktaba**, from the apps directly, only for Maktaba Cloud, and no diagnostic data:
  - the email and password a person types to sign in to a Maktaba Cloud account, and, signed in,
    the calls that list and reach their homes;
  - a TV app that shows a sign-in code asks the cloud for it, with the platform and the app's
    version, and no account. The cloud keeps the code for 10 minutes and its row an hour more.

  A problem report also goes to Maktaba, through the home, only when both of these hold (Epic 53
  story 53.16):
  - the home's admin turned on **Let people send problem reports to Maktaba** (Settings →
    Privacy, off by default, needing the home linked to Maktaba Cloud);
  - the person ticked **Also send to Maktaba** on the form (unticked by default), or an admin
    sent the report after seeing exactly what leaves the home.

  Before it leaves the home, names, video titles, file names, library folders and network
  addresses are removed, and the person shows as `user-1`. At Maktaba it names the home and
  the cloud account that linked it, so Maktaba can answer, and never the person who sent it.
  Maktaba keeps it for 90 days, and the home's admin can delete every report of the home there
  (**Delete what Maktaba has**).
- **Anonymous usage data, to Maktaba through the home** (Epic 16 story 16.5), only from the web
  app (Maktaba in a browser, and the Mac, Windows and Linux home app that shows it), and only
  after its user pressed **Share**; the apps in the stores neither ask nor send any. The home's
  admin has a switch of their own for the server's (Settings → Privacy, off by default). What
  it holds, and how long it is kept: `cloud/docs/usage-data.md`. The website's privacy page
  says it to people (`#usage`).
- **To a Cast or AirPlay receiver** the person chose (their own TV), only while they cast: the
  stream of what they play, which is not app data the forms ask about. A receiver can't check
  the home's own certificate (Epic 35 story 35.17), so it is never handed the home's local
  address: a Cast receiver reaches the home only by its public HTTPS names (the cloud's
  certificate), with a grant that lets it play and nothing else, for at most 6 hours; an
  AirPlay receiver at home gets the session's signed URL on the home's secure name (Epic 50
  story 50.37: a public certificate, for the home's local address) when the device reaches the
  home there, and otherwise reads the stream from the app's own proxy on the device's local
  address, which serves that one stream under a random path and reaches the home over the
  pinned HTTPS connection; away from home it gets the session's signed URL on a public HTTPS
  name.
  The home itself never serves the stream over plain HTTP to another device.
- **No third party** receives crash or diagnostic data: no analytics or crash-reporting
  service is built in. The Apple TV app uses PLCrashReporter (MIT), a library that runs on the
  TV and sends nothing itself.

When the switch is off, nothing leaves the device: crashes are still kept on it (the Apple
apps keep the last 5; the Android apps keep `last-crash.txt` and, from Android 11, the last
5 ANRs, native crashes and low-memory kills with an ANR's trace, under `files/crashes/`), so
a person who later sends a problem report can choose to attach them, seeing them first.

Which apps do this today: the Apple apps (Player for iPhone, iPad and Mac, Remote, Apple TV),
the Android apps (Player, Remote, Android TV), the desktop apps and the web app. The desktop
Player (Windows, Linux) keeps the last 5 crashes in its settings folder; Maktaba's desktop
app keeps its own panics under its logs folder's `crashes/` and sends them through the web app
in its window, only when the switch there is on. An Android crash report holds the
exception's class and its frames, never its message (it can name a path or a person).

## What the home sends for its secure name

Not an app, but the home itself: so that TVs and AirPlay receivers can reach it on the LAN with
a certificate they trust, every home asks `api.maktaba.tv` for a public name and certificate,
with or without an account (Epic 50 story 50.37). It is on by default, and the home's admin
turns it off on **Settings → Storage & discovery**; off, the home sends nothing for it.

- **Sent:** the home's public key and a CSR signed with it (for `*.<home id>.<domain>`); on a
  home linked to an account, a CSR naming its server ID, over its tunnel. No account, email,
  library, title, LAN address or device name. The connection's source address is counted in
  memory for the rate limits, never stored.
- **Kept by Maktaba:** the home ID (a hash of its public key), the public key, the domain, the
  CA, the CSR until it is issued, the chain, and the times of issuing, renewing and the last
  request, until 120 days after the last request.
- **Third parties:** the CA (Let's Encrypt, ZeroSSL or Google Trust Services) gets the CSR, and
  public Certificate Transparency logs list the name. A device resolving the LAN name asks
  Maktaba's name server, which answers from the name alone and logs no names.

None of it is app data, so the App Store and Google Play answers below don't change.

## App Store Connect: App Privacy

| Data type | Collected | Linked to the user | Used for tracking | Purpose |
|---|---|---|---|---|
| Contact Info → **Email Address** | Yes, optional (Player and Remote Cloud sign-in) | Yes | No | App Functionality |
| Identifiers → **User ID** | Yes, optional (Player and Remote Cloud account) | Yes | No | App Functionality |
| User Content → **Customer Support** | Yes, optional (a problem report the person sends) | No | No | App Functionality |
| Diagnostics → **Crash Data** | Yes, optional (off until the person turns it on) | No | No | App Functionality |
| Diagnostics → **Other Diagnostic Data** | Yes, optional (a problem report the person sends) | No | No | App Functionality |
| Everything else | No | | | |

Player on iPhone, iPad and Mac and Remote on iPhone and iPad offer Maktaba Cloud sign-in.
Apple TV signs in to the person's home with a code or home credentials. It collects only
the support and diagnostic data above. Reports forwarded to Maktaba identify the home
and the account that linked it, without identifying the person who sent the report.

## Google Play: Data safety

| Data type | Collected | Shared | Optional | Purpose |
|---|---|---|---|---|
| App info and performance → **Crash logs** | Yes | No | Yes (off until the person opts in) | App functionality |
| App info and performance → **Diagnostics** | Yes | No | Yes (only in a report the person sends) | App functionality |
| Personal info → **Email address** | Yes | No | Yes (only to sign in to Maktaba Cloud) | Account management |

The email is the one a person types to sign in to a Maktaba Cloud account; the apps reach
their homes without one.

**Is all of the user data collected by your app encrypted in transit?** Yes. The apps reach
every home over HTTPS (Epic 35 story 35.17): the cloud's paths with their public certificates,
and a home on the local network with the certificate of its own CA, which the app pins when
the person adds the home after comparing its code. The apps never speak plain HTTP to a home;
the one exception is this device itself (`localhost`), whose traffic never leaves it. The
person can turn crash reports off at any time; **My reports** shows what they sent and
the admin's reply.
