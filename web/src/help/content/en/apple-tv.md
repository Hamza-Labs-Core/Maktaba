# The Apple TV app

Maktaba on Apple TV: your home's libraries on the television, driven with the Siri Remote. How to find your home, sign in with a code, and why it asks for no permissions.

## What it is {#what-it-is}

**Maktaba** for Apple TV (tvOS 27) has **Home** (your home's rails, continue watching first), **Libraries**, **Live TV**, **Search** and **Settings**. It plays videos with the system player: scrubbing, **Back 10 seconds** and **Forward 10 seconds**, audio and subtitle choices. **Live TV** has **Now** (every channel you may watch, with what is on and its progress) and **Guide**; choose a channel to watch it live, or a later programme for its details, with **Open video** and **Open series** when you may open them. Settings shows who is signed in and to which home, the theme, and signing out.

## How to use it {#how-to-use}

### Get the app {#get-the-app}

The app is in testing, so it comes from **TestFlight**, not the App Store yet. Ask the home's owner to add your Apple ID to the app's testers group in TestFlight (App Store Connect). Then install **TestFlight** from the Apple TV's App Store, sign in with that Apple ID, and install **Maktaba TV**. Each new release arrives there as an update.

### Connect and sign in {#connect}

1. Open **Maktaba** on the Apple TV. **Choose your home** shows:
   - **Recent homes**: the homes this Apple TV used, the last one first. Hold the select button on one to **Rename** it (on this TV only; leave the name empty to use the home's own) or **Remove** it (and its sign-in).
   - **On this network**: the homes that announce themselves on this network, one row per home. A machine that only works for a home is not listed.
   - **By address**: type the address you open Maktaba at in a browser (like `192.168.1.20:8088`) and choose **Connect**. A `maktaba://connect` link the home shared works too. The TV first checks that a Maktaba home answers there.
2. Sign in. The TV shows **Sign in to** your home, a code in large letters and a QR code. On a phone or computer signed in to Maktaba, scan the QR code, or open **Approve a TV or device** and enter the code (in Maktaba Remote at the top of every screen; in Maktaba Player under **Profile**; on an older app **Approve a sign-in** under the person icon; see [Approve a TV](/help/apple-apps#approve)), or open the page under **Or open this page there:**. Check what asks, then **Approve**. The TV is signed in as you, with your own role. **A new code in 9:55** counts down; a code that runs out is replaced by itself. When a phone has found the code, the TV says **Your phone found this device — tap Approve on it.**
3. Or choose **Username & password** and type them with the Siri Remote. **Sign in with a code** goes back to the code. A home that signs in with a password only shows the password straight away.
4. **Choose another home** goes back to the list. Browse with the Siri Remote. On a video's page, **Resume** starts where you stopped.

### A link to a home {#link}

When something opens a `maktaba://connect` link on the Apple TV, the app asks **Connect to this home?** with the home's name and addresses, before it contacts anything. **Cancel** has the focus; choose **Connect** only if you trust where the link came from. You sign in there yourself.

### AI mode {#ai-mode}

**Search** has two tabs at the top: **Results** and **AI mode**. Type a question with the keyboard, move down to **AI mode** and press select: the home's language model answers from the passages of your libraries. The sources come first, as a row of cards, then the answer sentence by sentence; under each sentence, its citations. Select a card or a citation to play the video from that moment, and Menu to come back to the answer. To ask a follow-up, type it in **Ask a follow-up** under the answer and choose **Ask**, or type it in the search field and choose **Ask as a follow-up**; **Ask “…”** under the keyboard starts a new question, and **New question** clears the answer. While other questions are answered first, the place in line shows. When the home has no language model, or an admin turned AI mode off, the tab says so (see [AI mode's help](/help/search#ai-mode)).

### Subtitle font {#subtitles}

**Settings → Playback → Subtitle font → With vowel marks (automatic)** adds vowel marks to Arabic subtitles: they are guessed, so some are wrong, and word endings get none. Quran verses your home recognises are left without added marks. It counts from the next video you open, needs a home new enough to set the verses apart, and leaves a file that plays as it is, with the subtitles inside it, in the standard font.

### Permissions {#permissions}

The Apple TV app asks for **no permissions**. tvOS has no Local Network permission (unlike iPhone, iPad and the Mac), so the TV can find and reach your home on the network without asking, and there is nothing to allow or turn on in Settings. It uses no camera, microphone, location or notifications.

There is no permissions walkthrough on Apple TV for the same reason: the app opens straight on **Choose your home**.

If a later version needs a permission, the app shows **Before you start** on its first run, with each permission, why it is needed and a button for it, as on the [iPhone, iPad and Mac apps](/help/apple-apps#permissions).

## What the states and messages mean {#states}

- **Looking for homes on this network…**: the TV is listening for homes that announce themselves on the network. A home appears within a few seconds; if none does, type its address.
- **Connecting…**: the TV is checking that a Maktaba home answers at the address.
- **Could not reach the home: …**: nothing answered at that address (off, another network, a wrong port).
- **Something answered at that address, but it is not a Maktaba home.**: check the address and port.
- **That is not a home's address.**: what was typed is not an address.
- **Waiting for approval…**: the code is shown and the TV is waiting for someone to approve it on a phone or computer. Once approved, it signs in.
- **This home signs in with a username and password only.**: an older home, or one without sign-in by code.
- **Resume from 12:34**: you watched part of this video; it starts there.

## FAQ {#faq}

**Do I need to allow anything in the Apple TV's Settings?** No. There is no permission to grant.

**Why does my iPhone ask about the local network and the Apple TV doesn't?** iPhone, iPad and the Mac ask before an app may talk to devices on your network; Apple TV doesn't have that question.

**Can I sign in without typing a password?** Yes: use the code, and approve it from a phone or computer that is signed in.

## When something goes wrong {#troubleshooting}

- **My home isn't listed under On this network:** check the Apple TV and the home are on the same network (not a guest Wi-Fi). Some routers block the announcements between Wi-Fi and Ethernet; type the address under **By address** instead.
- **Typing the address fails:** open the same address in a browser on another device on the network; the web app should load. Check the port (usually `8088`).
- **The code never gets approved:** approve it while signed in on the home itself, not through Maktaba Cloud. A code that expires is replaced by a new one on the TV by itself.
