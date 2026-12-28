# The Android TV app

Maktaba for Android TV and Google TV: your home's libraries on the big screen, driven with the remote.

## What it is {#what-it-is}

Maktaba for Android TV is a ten-foot app for Android TV and Google TV (Android 9 or later). It has **Home**, **Libraries**, **Search**, **Live TV** (only when you may watch a channel) and **Account**, all driven with the remote's arrows and its centre button. **Live TV** has **On now** (every channel with what is on) and **Guide**; choose a channel to watch it live. It shows on the TV's home row as **Maktaba**.

In **Search**, **AI mode** is a second tab beside **Results**: it answers a question from your library's passages. The passages it read come first, as a row; then each sentence of the answer, with a row of the passages it cites. Press the centre button on one to play the video from that moment. Ask a follow-up from the field under the answer. When the home has no language model, the tab says so and gives the address of the help page (see [AI mode](/help/search#ai-mode)).

## How to use it {#how-to-use}

### Get the app {#get-the-app}

The app is in testing. Two ways to get it:

- **Google Play's internal testing:** ask the home's owner to add your Google account to the app's testers list in Play Console, open the opt-in link they send, then install **Maktaba** on the TV from Google Play. Updates come through Google Play.
- **By hand (sideload):** when the [latest release](https://github.com/Hamza-Labs-Core/Maktaba/releases/latest) lists `maktaba-tv-<version>.apk`, download it and install it on the TV, for example with a file manager app or `adb install`. A new version is installed the same way. Only signed builds are attached; when the release has no `.apk`, use Google Play.

### Connect and sign in {#connect}

1. Open **Maktaba** from the TV's home screen. On Android 17 and later, the first time, it shows **Before you start** (see [Permissions](/help/android-tv#permissions)).
2. **Choose your home** lists **Your homes** (the homes this TV used) and the homes **On this network** that announce themselves, one row per home (a machine that only works for a home is not listed). Press and hold the centre button on one of **Your homes** to rename it on this TV (**Name on this device**, then **Save**; empty uses the home's own name) or **Remove** it with its sign-in.
3. If yours is not listed, use **Enter an address**: type it, like `192.168.1.20:8088`, and choose **Connect**. A `maktaba://connect` link the home shared works too. The TV first checks that a Maktaba home answers there (**Connecting…**).
4. **Sign in to** your home with a code: the TV shows a code and a QR code. On your phone or computer, signed in to Maktaba, open the address the TV shows (or scan the QR code, or open **Approve a TV or device**: in Maktaba Remote at the top of every screen, in Maktaba Player under **Profile**, on an older app **Approve a sign-in** under the person icon; see [Approve a TV](/help/android-apps#approve)), check that the **Code** and the device shown are the TV, and press **Approve**. The TV signs in by itself. **Runs out in** shows the time left, and **Get a new code** asks for another at once. A code that runs out is replaced: **A new code. The last one ran out.** When a phone has found the code, the TV says **Your phone found this TV — tap “Approve a TV or device” on it.**
   Or choose **Sign in with a password** and type your Maktaba username and password with the remote. A home that cannot sign a TV in with a code yet asks for the password. **Choose another home** goes back to the list.
5. Move with the arrows; the item in focus has a gold ring. Press the centre button to open it, and **Back** to go back.

### A link to a home {#link}

When the TV opens a `maktaba://connect` link, it asks **Connect to** the home, with its addresses, before it contacts anything. **Cancel** has the focus; choose **Connect** only if you trust where the link came from. You sign in there yourself.

### Subtitle font {#subtitles}

**Subtitle font** on the account page changes between **Standard** and **With vowel marks (automatic)**, which adds vowel marks to Arabic subtitles: they are guessed, so some are wrong, and word endings get none. Quran verses your home recognises are left without added marks. It needs a home new enough to set the verses apart, and leaves a file that plays as it is, with the subtitles inside it, in the standard font.

### Permissions {#permissions}

The TV app asks Android for one permission, and only on Android 17 and later. On Android 16 and earlier it needs none, and **Before you start** never shows.

The first time you open the app, **Before you start** lists the permission with why the app needs it, whether it is **Required** or **Optional**, and where it stands. The button to press already has the focus: press the centre button. It comes back every time you return to the app while a required permission is missing. **Not now** (or **Back**) puts it away until the next time you return.

#### Local network (Nearby devices) {#permission-local-network}

- **What it is:** Android 17 asks before an app reaches devices on your local network. Android's dialog asks whether to allow Maktaba "to find, connect to, and determine the relative position of nearby devices", and Settings lists it as **Nearby devices**. Maktaba only uses it to reach your home.
- **Why:** your home is on your local network. The TV reaches it there to list your libraries and play.
- **Required.**
- **How to allow it:** with **Allow** in focus, press the centre button, then choose **Allow** in Android's dialog.
- **Without it:** the TV cannot reach a home's local address. Only a home's internet address works.
- **If you refused it:** Android asks twice at most. After the second **Don't allow**, the row says **Not allowed, and Android will not ask again** and the button is **Open settings**. It opens Maktaba's page in the TV's settings: choose **Permissions**, then **Nearby devices**, then **Allow**. (To get there by hand: Settings → Apps, sometimes under **See all apps**, → Maktaba → Permissions.) Press **Back** to return to Maktaba; it checks again by itself.

The TV app asks for nothing else. It posts no notifications, plays nothing in the background and does not use the microphone or your location.

## What the states and messages mean {#states}

In **Choose your home** and signing in:

- **Looking for homes…**: the TV is listening for homes on this network.
- **The homes on this network are in Your homes.**: every home it found is already in your list.
- **No Maktaba home answered at …**: nothing at that address answered as a Maktaba home. Check the address and port.
- **That is not a home's address.**: what was typed is not an address.
- **Waiting for you to approve this TV…**: the code is shown; approve it on a phone or computer.
- **Could not reach …**: the home did not answer. **Try again**.

In **Before you start**:

- **Allowed**: the app has the permission. **Continue** has the focus.
- **Not asked yet**: the app has not asked. Press **Allow**.
- **Not allowed**: you refused it; Android can still ask. Press **Allow**.
- **Not allowed, and Android will not ask again**: only Settings can turn it on. Press **Open settings**.
- **Not needed on this Android version**: this Android has no such permission.
- **Required** / **Optional**: whether the app works without it. While a required one is missing, **Before you start** comes back each time you return to the app.
- **Without it, only a home's internet address works.**: the permission was refused.

## FAQ {#faq}

### Why does a TV app ask about nearby devices? {#faq-nearby-devices}

On Android 17, reaching a device on your local network falls under the **Nearby devices** permission. Your home is such a device. Maktaba does not look for, or connect to, anything else.

### Can I use the TV app without the permission? {#faq-without-permission}

Yes, with your home's internet address. **Before you start** comes back each time you return to the app until you allow it.

## When something goes wrong {#troubleshooting}

### The TV cannot reach my home {#cannot-reach-home}

- Check that the TV and the home are on the same network.
- On Android 17 and later, check that **Local network** is **Allowed** (see [Permissions](/help/android-tv#permissions)).
- Check the address: the home's address and port, like `192.168.1.20:8088`.
- If your home is not listed in **Choose your home**, the TV and the home may be on different networks, or Local network may be refused: use **Enter an address**.

### Allow does nothing {#allow-does-nothing}

Android stops showing its dialog after you refuse a permission twice. The row then says **Not allowed, and Android will not ask again**: press **Open settings**, then choose **Permissions**, **Nearby devices**, **Allow**.

### I allowed it in Settings but the app still says Not allowed {#still-not-allowed}

Press **Back** until you are in Maktaba again: it checks when it comes back. If it still says **Not allowed**, open Settings → Apps → Maktaba → Permissions and check that **Nearby devices** is allowed.
