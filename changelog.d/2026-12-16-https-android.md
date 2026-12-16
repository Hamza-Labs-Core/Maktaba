### Security

- **The Android apps and the desktop Player reach every home over HTTPS.** When you add a home,
  the Player, the Remote, the Android TV app and the desktop Player show the home's code and ask
  you to compare it with Settings → Account → **This home's code** on the home; from then on they
  trust only that home's own certificates at its addresses, and the cloud's public ones. A home
  you added before is moved to `https://` with your sign-in and asks for its code once, on the
  next connection. A home that does not speak HTTPS yet is said so, with Update the home; plain
  HTTP is no longer allowed. The Remote's review clips are read over the same secure connection
  as everything else.
