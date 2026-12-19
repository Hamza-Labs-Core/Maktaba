### Security

- **Windows releases are code-signed.** The desktop app's installer and `Maktaba.exe`, the
  Player's `.msi` and its launcher, and the programs in the server's Windows archive now carry
  an Authenticode signature from Maktaba's Certum Open Source Code Signing certificate, with a
  timestamp, so Windows names Maktaba as their publisher. The updater's signatures are made from
  the signed files.
