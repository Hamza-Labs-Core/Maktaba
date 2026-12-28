# The iPhone, iPad and Mac apps

Maktaba Player and Maktaba Remote on iPhone, iPad and the Mac: what each one does, how to connect it to your home, and the one permission they ask for.

## What it is {#what-it-is}

There are two apps, each talking to your Maktaba home over its address:

- **Maktaba Player** (iPhone, iPad and Mac): watch your home. It has **Home**, **Libraries**, **Live TV** (only when you may watch a channel), **Search** and **Profile**: a tab bar on iPhone, a sidebar on iPad and the Mac. Videos and live TV play with AirPlay, Picture in Picture and the lock screen's controls. On iPhone and iPad its name under the icon is **Maktaba**; on the Mac it is **Maktaba Player**.
- **Maktaba Remote** (iPhone and iPad): run your home from your phone. It opens on what needs attention and can retry failed work. Only the home's admins can use it; anyone else is told to use Maktaba Player.

Both keep your sign-in for each home in the device's Keychain and remember the homes you have used.

## How to use it {#how-to-use}

### Get the app {#get-the-app}

The apps are in testing, so they come from **TestFlight**, not the App Store yet.

1. Ask the home's owner to add your Apple ID to the apps' testers group in TestFlight (App Store Connect). You get an email invitation.
2. Install **TestFlight** from the App Store, on the device you want the app on.
3. Open the invitation, or TestFlight, and tap **Install** next to the app. iPhone and iPad: **Maktaba Player** and **Maktaba Remote** (one app each, for both). Mac: **Maktaba Player for Mac**, in TestFlight for Mac.

Each new Maktaba release arrives in TestFlight as an update.

### Connect and sign in {#connect}

1. Open the app. The first time, it shows **Before you start**: the permission it needs and why (see [Permissions](#permissions)). Read it, tap **Allow access**, then **Continue**.
2. Pick your home. **On this network** lists the homes the app finds by itself. You can also type the home's address, like `192.168.1.20:8088` or `mac.local:8088` (the address you open the web app at), or, on iPhone and iPad, tap **Scan a QR code** and point the camera at the code on the home's **Connect an app** page (account menu in the web app). On the Mac, paste the link from that page.
3. Sign in with your Maktaba user name and password, or choose **With a code**: the app shows a short code and a QR code. On a device that is already signed in, open the QR (or the web app's **Sign in a device** page, or **Approve a TV or device** in an app, see [Approve a TV or another device](#approve)), check which device is asking, and tap **Approve**. The new device gets your account, never more.
4. Next time the app opens on that home. **Recent homes** lists every home you have added; rename one or swipe it to forget it. A sign-in belongs to the address it was made at: the same home at a new address asks you to sign in again.

A `maktaba://connect` link opened from elsewhere always asks before it adds or switches a home.

### Approve a TV or another device {#approve}

A TV, or a phone that signs in **With a code**, shows a code like `ABCD-1234` and a QR code. Approve it from an app you are already signed in to:

- **Maktaba Remote**: tap **Approve a TV or device** at the top of any screen. It is also in the person icon's menu (**Account**). While a TV or device waits, a banner at the top says so, for example **A TV is asking to sign in: Living room. Approve it by typing the code it shows.** **Enter code** opens the approval; **Dismiss** hides the banner until another device asks.
- **Maktaba Player** on iPhone and iPad: open **Profile** and tap **Approve a TV or device**.
- **Maktaba Player** on the Mac: the **Account** menu → **Approve a TV or device**.

An app from before this change calls it **Approve a sign-in**, under the person icon.

Type the code and tap **Continue**, or tap **Scan its QR code** and point the camera at it. Check which device is asking, then tap **Approve**. The device is signed in as you, with your own role. The web app's **Sign in a device** page does the same.

### Through Maktaba Cloud {#through-cloud}

Away from home, or for a home on another network, open it through Maktaba Cloud. Your account on the home must be linked to your Maktaba Cloud account first, from the home's web page (see [Linked accounts](/help/account#linked-accounts)).

1. In the home picker, tap **Through Maktaba Cloud**.
2. Sign in with your Maktaba Cloud **Email** and **Password**. (**Advanced** sets another **Maktaba Cloud address**, for a test or your own Maktaba Cloud; leave it empty for the usual one.)
3. **Your homes** lists the homes linked to your cloud account, **Online** or **Offline**. A home marked **Not linked to your account** cannot be opened: link it on that home first. Owning a home in Maktaba Cloud is not an account in it.
4. Tap a home. The app reaches it at its own address when you are on its network, otherwise through Maktaba Cloud, and signs you in there without your password.

The home decides what you can do: you are your own account there, and through the cloud only watching, unless you are an admin of the home who allowed managing for your own link. The app keeps both of the home's addresses and uses whichever answers. A sign-in belongs to the address it was made at, so at the other address the app signs in again, through the cloud when the cloud gave that address and you are signed in to it, otherwise with your password or a code. The cloud sign-in lasts until the app quits; **Sign out of Maktaba Cloud** ends it sooner. Signing out of the cloud does not sign you out of your homes.

### AI mode {#ai-mode}

In Maktaba Player, **Search** has two tabs: **Results** and **AI mode**. AI mode asks only when you open it or ask from it; Results never waits for it. Type a question in the search field and open **AI mode** (or, already there, press Return). The home's own language model answers from the passages of your libraries:

- the **Sources** show first, each opening the player at its passage;
- then the answer, sentence by sentence; the numbers under each sentence are its citations, and each plays the video from the cited moment;
- while other questions are answered first, the question's place in line shows.

Under the answer, **Ask a follow-up** asks in the same conversation, and **New question** starts again. When the passages do not answer the question, the tab says so and keeps them shown. When the home has no language model, the tab says so; an admin sees where to set one up and a link to [AI mode's help](/help/search#ai-mode). Leaving the tab stops the answer; **Ask again** asks it again.

### Subtitles {#subtitles}

**Profile → Playback** in Maktaba Player sets how subtitles start and look: on by default or not, their language, **Subtitle size**, and **Subtitle font**. **With vowel marks (automatic)** adds vowel marks to Arabic subtitles: they are guessed, so some are wrong, and word endings get none. Quran verses your home recognises are left without added marks. A change counts from the next video you open.

The font needs a home new enough to set the verses apart. A file that plays as it is, with the subtitles inside it, keeps the standard font, and its subtitles may keep their own size too.

### Permissions {#permissions}

The apps ask for Local Network, and on iPhone and iPad the camera only when you scan a QR code. They ask for no microphone, location, photos, contacts or notifications.

**Local Network (required)**

- **What it is:** permission to talk to devices on your Wi-Fi or Ethernet. iOS and iPadOS (since 14) and macOS (since 15) block it until you allow it, app by app.
- **Why the apps need it:** your home is usually on the same network as your phone or Mac, at an address like `192.168.1.20:8088` or a `.local` name. The apps also look for homes that announce themselves on the network (Bonjour, `_maktaba._tcp`), which is how they check whether access is allowed.
- **How to grant it:** on the first run, **Before you start** shows **Local Network** as **Not asked yet**. Tap **Allow access**: the system asks once, and you choose **Allow**. The card then shows **Allowed**.
- **Without it:** the app can't reach a home on your own network: connecting fails or waits. A home you reach over the internet (an `https://` address outside your network) still works.
- **If you said no:** the card shows **Not allowed** and a button that opens the right place. You can also go there yourself:

  - **iPhone and iPad:** Settings → Privacy & Security → Local Network, then turn on **Maktaba** (Player) or **Maktaba Remote**. The same switch is on the app's own page: Settings → Apps → Maktaba → Local Network. **Open Settings** in the app opens that page.
  - **Mac:** System Settings → Privacy & Security → Local Network, then turn on **Maktaba Player**. **Open System Settings** in the app opens that pane.

**Camera (optional, iPhone and iPad)**

- **Why:** to scan a home's QR code or a sign-in code's QR. Nothing else; no picture is kept or sent.
- **When it is asked:** the first time you tap **Scan a QR code**, not at the first start.
- **Without it:** type the address or the code instead; everything else works.
- **To change it:** Settings → Apps → Maktaba (or Maktaba Remote) → Camera.

  Come back to the app: it checks again by itself and shows **Allowed**.

Playing sound with the screen locked (iPhone and iPad) is part of the Player and needs no permission.

### Parental controls on iPhone and iPad {#parental-controls}

Screen Time sets how long and when. Maktaba sets what. Use both for a child's iPhone or iPad:

1. **Make your child's account restricted in Maktaba.** In Maktaba Player on your own phone, open **Profile → Family** and choose the child's content limit (All ages, 9+, 13+, 16+ or 18+). Family shows for the home's admins and for guardians; if you don't see it, ask an admin to name you as the child's guardian. Your home then hides everything above the limit on every device the child signs in to, and everything with no rating unless you say otherwise.
2. **Set Screen Time on the child's device.** In **Settings → Family** (or **Settings → Screen Time** on the child's device): set **Downtime** and **App Limits** for Maktaba, and under **Content & Privacy Restrictions**, set **TV Shows** and **Movies** for your region.
3. **Choose the content limit in Maktaba too.** Maktaba does not read the limits set in Screen Time, or your child's age range: the account's limit is what hides content. If an earlier version of the app read a stricter limit from the device, your home still applies it; you see it under **Profile → Family →** the child **→ Devices**.
4. **Set Screen Time on your Apple TV too**, if your child uses one. A video sent to an Apple TV with AirPlay keeps playing there for up to 15 minutes after Screen Time stops the iPhone or iPad.

**When your child sees "This isn't available":** they can tap **Ask a parent**, and you answer under **Profile → Family → Requests** (for today, this week, or always). Or type your **parent PIN** on their device to open that one item until 04:00. Set the PIN under **Profile → Family → Parent PIN**; it is checked by your home and never kept on a device. Five wrong tries lock it for 15 minutes.

**Time limits:** under **Profile → Family →** the child **→ Time** you can set watching hours and a daily limit. Your home counts the time on every device, not only Apple's, and the Player shows the time left in the last 15 minutes. When Screen Time or your home stops a video, the place is saved and the video resumes from there next time; it does not start again by itself.

A guardian with no iPhone or iPad can do the same on the web, under **Family** on your home's web page.

**Activity:** **Profile → Family →** the child **→ Activity** lists what was watched, blocked and asked for. It is kept on your home for 90 days and never leaves it.

Maktaba does not see the picture of a video. Ratings come from what an admin sets, from the ratings a video already has, and from what your home reads in a video's transcript and title; check what your child may watch if that matters to you.

**When Screen Time stops the app**, Maktaba saves the place in the video and pauses. It does not start again by itself: open the app and tap **Resume**.

**Maktaba's own time rules and Screen Time are separate.** The time rules you set in Maktaba ([Time limits](/help/users#time-limits)) are kept by your home and hold on every device: phone, TV, web. Maktaba does not write them into Screen Time, so Downtime and App Limits are set by hand in Settings. You can use either or both; each is enforced on its own, so the stricter one wins.

## What the states and messages mean {#states}

The **Before you start** sheet shows each permission's state:

- **Allowed**: the app may use the local network.
- **Not allowed**: you turned it off, or answered **Don't Allow**. The sheet comes back each time the app starts until it is allowed; tap **Not now** to close it for now.
- **Not asked yet**: the app has not asked. Tap **Allow access**.
- **Can't tell**: the check got no answer (no Wi-Fi, or it took too long). Join your home's network and tap **Check again**.
- **Checking…**: the app is checking right now.
- **Required**: the app can't reach a home on your network without it.

**For the home's admins** (Maktaba Remote): you signed in as a user who is not an admin. Use Maktaba Player instead, or sign out and sign in as an admin.

## FAQ {#faq}

**Why does the app need my local network?** Your home is a computer on your network. Without this permission the system blocks the app from reaching it.

**Can I change my answer later?** Yes, at any time, in the Settings paths under [Permissions](#permissions). The app notices when you come back to it.

**Does the Apple TV app ask for the same?** No. Apple TV has no Local Network permission, so the TV app asks for nothing.

**I closed the sheet. How do I see it again?** It shows by itself whenever Local Network is not allowed, on the next start. When everything is allowed, there is nothing to show.

## When something goes wrong {#troubleshooting}

- **"Connect" spins or fails with a home on my network:** check Local Network is on (see [Permissions](#permissions)). Then check the address: open it in Safari on the same device; the web app should load.
- **The switch for the app is not in Settings → Privacy & Security → Local Network:** the list only has apps that have asked. Open the app and tap **Allow access** once, then look again.
- **It says Allowed but I still can't connect:** the phone may be on mobile data or a guest Wi-Fi that keeps devices apart. Join the same network as your home.
- **On the Mac, Maktaba Player is listed twice in Local Network:** you have two copies installed (for example an old build). Turn it on for both, or delete the copy you don't use.
- **Can't tell keeps showing:** you are probably not on a Wi-Fi or Ethernet network. Join one and tap **Check again**.
