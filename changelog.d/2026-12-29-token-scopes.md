### Security

- **An API token does only what its scopes say.** The **Read**, **Write** and **Admin** choices of
  a token were kept but never checked, so every token could do all its owner could. A read token
  now sees and searches only, and a write token never does an admin's work. Neither can make
  another token or sign in a device: they are answered 403 `insufficient-scope`. A token with
  **Admin**, or with nothing ticked, works as before. A script whose token lacks a scope it needs
  stops: create a token with the right one. A token made through the API
  with only unknown scopes is no longer accepted (401).
