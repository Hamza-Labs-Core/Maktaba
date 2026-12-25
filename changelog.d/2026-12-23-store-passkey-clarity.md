### Changed

- **Store staff see why a decision asks for their passkey, and how long it lasts.** When the
  store needs a fresh passkey for a decision (approve, reject, ask, revocations, roles, suspend,
  a second-factor reset, the Maktaba publisher), a dialog first says what is being confirmed and
  why, naming the version or how many, before the browser's passkey sheet opens. A cancelled,
  timed-out, missing or wrong passkey, or a store error, is explained in plain words, says that
  nothing changed, keeps what was selected and offers to try again or to use another device. The
  side panel counts down the 5 minutes in which decisions do not ask again. Approve selected is
  one request to the store: one passkey confirmation, each version's own result, and the catalog
  regenerated once.
