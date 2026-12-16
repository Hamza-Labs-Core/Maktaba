### Security

- **The Apple apps reach every home over HTTPS.** When you add a home, the Player (iPhone, iPad
  and Mac), the Remote and the Apple TV app show the home's code and ask you to compare it with
  Settings → Account → **This home's code** on the home; from then on they trust only that home's
  own certificates at its addresses, and the cloud's public ones. A home you added before moves to
  `https://` with your sign-in and asks for its code once, on the next connection. A home that
  does not speak HTTPS yet says it needs updating. The apps no longer carry an App Transport
  Security exception. AirPlay at home hands the Apple TV a stream from your device, which
  reaches the home securely (as live channels already did), and the Remote's review clips play
  through the same secure connection as everything else.
