### Added

- **Connect a home to Maktaba Cloud from its own pages.** app.maktaba.tv/homes has **Connect a
  home**, which gives a claim code to copy, and the home's **Manage → System → Cloud status** has
  a form for an admin to enter it with a subdomain and a name. The home restarts, is connected, and
  the page leads on to **Linked accounts**, where each person links their own cloud account. A
  server that cannot be connected from the page shows the steps for its `server.toml`.

### Fixed

- **Cloud status shows that a home is connected.** A connected home could still be shown as not
  configured, with setup steps for settings that do not exist. The page now says **Linked**, and
  the steps are the real ones.
