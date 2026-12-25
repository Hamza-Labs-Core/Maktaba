# Story 35.17 — HTTPS to the home: every app pins the home's own CA

## Description

*As a person using Maktaba at home, I want every connection from my apps to my home encrypted, on
my own network too and whether or not the home is linked to Maktaba Cloud, so that nobody else on
the network can read my sign-in, my library or what I watch.*

Every home already has its own cluster CA (story 35.16 AC1), whose public certificate is served at
`GET /api/cluster/ca.crt`, and the CA already signs a web certificate for the optional browser
HTTPS of AC15. This story makes that certificate permanent and puts TLS on the web port the apps
already use, then has each app pin the home's CA the first time the home is added (trust on first
use), after the person confirms a short code that the home's own Settings page also shows. Cloud
paths (relay, direct names, secure LAN names, `local_ip`; Epic 50 story 50.15) keep their public
certificates and are unchanged.

Design: [design.md](design.md) §18 (the CA, the machine certificates). Related: story 35.16 AC4
(the API port sniffs TLS on the first byte) and AC15 (browser HTTPS on 8443); Epic 50 story 50.15
(direct names, `tls_name`).

## Decisions

| # | Decision | Why |
|---|---|---|
| D1 | **TLS on the web port** (8088, or the port `web_listen` moved to): each connection's first byte decides between TLS and plain HTTP, as the API port does since story 35.16. 8443 keeps serving the same pages over HTTPS (bookmarks made under AC15). | The address and port the apps found by mDNS or a person typed stay valid; no new port, no firewall or router change; one origin for the pages, `/api` and `/stream/`. |
| D2 | **Every machine keeps a web certificate**, whatever `cluster.tls.web_https` says: the home issues its own, a node asks for its own over the link (`cert.web`). | The web port can only speak TLS with a certificate in hand. |
| D3 | **Plain HTTP on the web port is kept only where it is needed**: from loopback (the desktop app and the machine's own processes; that traffic never leaves the machine), behind a TLS-terminating proxy (`X-Forwarded-Proto: https`), and for public files that carry no sign-in and no person's data (AC4). Everything else an app asks over plain HTTP from the LAN (`/api/*`, `/stream/*`, `/ws`) answers `426` `https_required`, apps released before this story included: there is no overlap and no rule to keep it. The streaming port (8081) stays plain HTTP: HDHomeRun clients (Plex) speak no TLS, and the apps never use it. | Removes plain HTTP for everything that carries sign-ins or media, without breaking the desktop app or a reverse proxy. An older app's sign-in in the clear is what the story exists to stop, so it is refused rather than served for a release. |
| D4 | **A browser on the LAN is redirected**: a plain-HTTP page request gets `307` to the same host, port, path and query over `https://`, with no page of its own. The home's code stays in Settings → Account (AC3) for whoever installs the CA in a browser. `307`, not a permanent redirect, so a browser keeps nothing that would outlive a change of the home. | The browser's own certificate warning is the one step a person meets; a page before it adds a step without adding trust. |
| D5 | **The home's code** is the first 16 characters of the RFC 4648 base32 (`A`–`Z`, `2`–`7`, no padding) of the SHA-256 of the CA certificate's DER, shown as four groups of four: `K3F9-MZ7P-Q2XA-T6RD` (80 bits). Apps compute it themselves from the CA they downloaded; they never take the home's word for it. | Short enough to read aloud and compare, long enough that nobody can make a CA that matches a given code. Base32 without `0`, `1`, `8`, `9` avoids look-alike characters. |
| D6 | **Pins are per home** (the CA's SHA-256 beside the home's saved address), and a pin makes a certificate acceptable only for that home's addresses; a certificate chained to a public root is accepted as before (cloud paths). The `local_ip` pins of story 50.15 §3 keep their own name check. | One home's CA must never vouch for another home's address (the lesson of the per-home `local_ip` pins). |
| D7 | **No media over plain HTTP from the home**: a cast receiver that cannot pin the home's CA is never handed the home's local address. A Cast receiver reaches the home by its public HTTPS names only (the sender already keeps only those, with its grant); an AirPlay receiver at home gets the session's signed URL on the home's secure LAN name (Epic 50 story 50.37, a public certificate) when the sending device reaches the home there with the public roots alone, and otherwise reads the stream from the sending app's own proxy on the device's LAN address (as live channels already do, story 48.24), which reaches the home over the pinned connection; away, it gets the session's signed URL on a public name. | Every receiver keeps playing with nothing at the home served in the clear; the device's proxy serves one stream under a random path, and only while that stream plays. |

## Acceptance criteria

- **AC1** The home serves its web port over TLS with a certificate from its cluster CA, whose SANs
  are its host names, `<host>.local` (its mDNS name), `localhost`, every IPv4 and IPv6 address of
  its interfaces (link-local excepted) and the addresses its machines reach it at; it is issued
  again within a minute when they change and 30 days before it ends. Plain HTTP and TLS share the
  port (D1).
- **AC2** A node keeps its own web certificate from the home (`cert.web`), whose SANs are the
  address the home sees it at, `<name>.local` and its web address' host; the link's hello tells it
  that address, and it asks again when its certificate does not cover it.
- **AC3** `GET /api/cluster/ca.json` (public) answers `{sha256, code, url}`: the CA's SHA-256 (hex),
  its code (D5) and `/api/cluster/ca.crt`. Settings → Account shows *This home's code* to every
  signed-in person, and the Machines page shows it beside the fingerprint.
- **AC4** Plain HTTP on the web port (D3): loopback and `X-Forwarded-Proto: https` are served as
  before; from elsewhere, only these public files are served: `/api/cluster/ca.crt` and
  `/api/cluster/ca.json` (a person installs the CA after checking its code),
  `/api/discovery/home` (the TV launchers scan the LAN over plain HTTP for it and move to the
  HTTPS name it lists; an older app reads it before signing in, so what it meets next is the
  refusal below), `/status.json`, `/xmltv.xml` and `/lineup.m3u` (Plex, monitors). Every other
  `/api/*`, `/stream/*` (signed or not) and `/ws` answers `426`
  `{"code":"https_required","title":"Update this app","https":"https://<host>/"}`, and every
  other path answers `307` to the same address over HTTPS (D4). An app released before this
  story says *Update this app* for a `426` at sign-in and on restore.
- **AC5** Adding a home (typed, found on the network, scanned): the app goes to
  `https://<address>`, reads the certificate the home presents and the CA from `ca.crt`, checks
  that the one chains to the other and is valid for the address, shows the code (D5) and asks the
  person to compare it with the home's Settings, in English and Arabic. *It matches* stores the
  pin with the home; *Cancel* adds nothing. A home whose certificate chains to a public root needs
  no pin and no question.
- **AC6** Every connection to a pinned home's addresses (the API, images, the player's streams,
  downloads) accepts a certificate only when it chains to that home's CA and is valid for the
  address or name dialled, or chains to a public root. Anything else fails the connection; the
  app never falls back to plain HTTP.
- **AC7** An already-added home (an `http://` address, no pin): on next contact the app moves its
  address to `https://` on the same host and port, asks for the same confirmation once (*This home
  now connects securely: check its code*), and stores the pin. Until it is confirmed the app does
  not use that address; the home's cloud addresses keep working. A home that does not speak TLS on
  its port yet is shown as *Update this home to connect securely*.
- **AC8** No cleartext in the apps: Android drops `usesCleartextTraffic` (Player, Remote, TV), the
  Apple apps drop `NSAllowsLocalNetworking` and `NSAllowsArbitraryLoads`, and no app builds an
  `http://` address for a home (a typed address without a scheme becomes `https://`; an `http://`
  one, a link's or a home list's, is moved to `https://` on the same host and port). A channel logo
  given as a plain-HTTP URL elsewhere is not loaded (the home's own logo still is).
- **AC9** If a pinned home's CA changes (a new home at the same address, a home rebuilt without
  its backup), connections fail and the app says the home's identity changed, with *Check the code
  again*; it never replaces a pin silently.
- **AC10** Media a person plays never leaves the pinned connection for the home's own address:
  the Remote's review clips play through the stream proxy (Apple) or are read through the
  pinned client (Android) rather than handed to the platform player as a URL; an AirPlay
  receiver at home plays from the home's secure LAN name, or from the device's LAN proxy
  when that name doesn't answer (D7).

## Test cases

- **TC1** Go: `TestHomeCodeIsBase32OfTheCASHA256` (the code of a fixed certificate, the same value
  the Android and Apple tests hold), `TestCAJSONIsPublic`.
- **TC2** Go: `TestWebPortSpeaksTLSAndHTTP` (one port; TLS with the web certificate, plain HTTP
  from loopback), `TestPlainHTTPFromTheLAN` (a page redirected with its path and query, the public
  files served, `/api`, `/ws` and streams, signed or not, answering `426`, `X-Forwarded-Proto:
  https` served), `TestPlainRedirectStaysOnTheHost`, `TestWebCertKeptWithoutTheRule`.
- **TC3** Go: `TestNodeAsksAgainWhenItsAddressMoved` (the hello's address outside the certificate).
- **TC4** Android (client, JVM): `HomeTrustTest`: a pinned home's certificate is accepted by
  address and by name, another CA's is refused, an unpinned address falls back to the system's
  roots; the code of the fixed certificate; `Home.normalize` gives `https://` for a local address.
- **TC5** Android: the first-contact probe over real TLS on 127.0.0.1 (the presented chain and
  `ca.crt` agree; a CA that does not sign the presented certificate is refused).
- **TC6** Apple (MaktabaKit): `HomeTrustTests`, the same cases as TC4 and TC5 over `URLSession`.
- **TC7** Web: `HomeCodeSection` shows the code from `ca.json`, in both languages.
- **TC8** Apple (MaktabaKit): `AirPlayRoutes` (a video at the pinned home goes to the LAN proxy on
  a receiver, a cloud path's signed URL does not; the video's proxy scope; a home with a secure
  name hands the receiver the signed URL on that name when the home answers there, and the proxy
  when nothing does, another home does, or it has no name), `Proxy` (a review clip
  through `ClipProxy`). Android (client): `ReviewApiTest` (the clip read through the app's
  client).
- **TC9** TV launchers (EC5): the web launcher's `app.test.ts` (a home with no HTTPS name shows
  *Turn on this home's secure name* in English and Arabic and loads no frame; a home with no
  account loads by its secure name, whose second label is the discovery `name_id`; a name that
  doesn't answer shows *Your router blocks this home's name*; a saved direct name that stops
  answering does not fall back to plain HTTP) and `support.test.ts` (`directNameOf` with the
  name id); Roku's `channel_test.brs` (`426` `https_required` against `client_too_old`, on
  refresh and on a call; `NetReachVerdict` with and without a name) and `screens.test.mjs` (a
  home found on the network with no HTTPS name opens the secure-name screen).

## Edge cases

- **EC1** The home's address moves (DHCP): its certificate is issued again within a minute (AC1);
  the app's pin is the CA, not the certificate, so nothing is asked again.
- **EC2** Two homes on the same private address (each on its own LAN): pins are per address, and
  the address holds the CA of each home the person confirmed there. A certificate from a CA no one
  confirmed at that address is refused, and a CA that replaces the only one pinned there asks
  again ("This home's identity changed").
- **EC3** A home behind a reverse proxy with a public certificate: no pin is asked (AC5), and the
  proxy's plain HTTP to the home is served (`X-Forwarded-Proto: https`).
- **EC4** Cast and AirPlay receivers fetch media themselves and cannot pin the home's CA (D7).
  Cast reaches a home by its public HTTPS names only, so casting from an unlinked home is outside
  this story (as it was). AirPlay at home plays from the home's secure LAN name (Epic 50 story
  50.37) when the device finds the same home there (its `/api/discovery/home` answering with the
  home's id, checked with the public roots alone), so the receiver reads the stream from the
  home itself; otherwise (no name yet, the setting off, a router that refuses names answering
  with a private address) it plays from the device's LAN proxy, and the device keeps the stream
  going while the receiver plays. A device with no LAN address and no answering name cannot hand
  it over, and the player says the receiver failed. A browser's own AirPlay or Cast of a page opened at
  the home's LAN address is not covered.
- **EC5** *Decided 2026-12-16.* The Samsung and LG launcher (`apps/tv/web`) and the Roku
  channel (`apps/tv/roku`) work only with a home that has an HTTPS name with a public
  certificate: its secure LAN name (Epic 50 story 50.37, on by default and needing no Maktaba
  Cloud account), its direct name (story 50.15) or the relay. They find a home by
  `/api/discovery/home` over plain HTTP (still served, AC4) and then move to a name it lists
  for the address it answered from whose second label is its `id` (story 50.15) or its
  `name_id` (story 50.37), and which answers there as the same home; or they reach it through
  the cloud code. Tizen and webOS web apps trust only the system's roots and cannot pin the
  home's CA, and the channel and the launcher never fall back to the home's API over plain
  HTTP, which this story refuses. A home that lists no such name (the setting off, or no name
  yet), and a `426` `https_required` from it, shows *Turn on this home's secure name*: turn on
  *A secure name for this home* in the home's Settings, or play from Maktaba on the phone with
  AirPlay where the TV supports it. A home that lists a name that doesn't answer (a router that
  refuses names answering with a private address, DNS rebinding protection) shows *Your router
  blocks this home's name*: allow the name in the router, or use AirPlay. Cast still reaches
  only a linked home (EC4). A `426` with another code (`client_too_old`, story
  58.01) still says *Update this app*. Roku pinning the home's CA after the same code check is
  Epic 58 story 58.19.
- **EC6** A restore from backup brings the CA key back (story 35.16 EC6), so every pin keeps
  working.
- **EC7** An app released before this story, at the home's LAN address: adding the home finds it
  (`/api/discovery/home`), and signing in or a kept sign-in meets `426`, said as *Update this
  app*. At the home's cloud addresses it keeps working as before.
- **EC8** A home with no cluster component (the core bundle, or the component switched off): its
  web certificate is kept all the same, by a loop of `core.api` (`api:home_web_cert`) that no
  bundle leaves out, issued at the API's start and checked every 30 seconds. Without it the web
  port would refuse its apps over plain HTTP and have no certificate for HTTPS.

## Dependencies

Story 35.16 (the cluster CA, the link's `cert.web`, the API port's TLS sniffing); Epic 50 story
50.15 (cloud paths, `tls_name`); Epic 42 story 42.2 (adding a home by mDNS, link or address).
