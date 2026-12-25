### Added

- **The video engine is a setting in the Windows and Linux Player.** **Profile → Playback** has
  **Video engine**: **Automatic** (libmpv, and the older engine only when libmpv cannot start)
  or the **Older engine**, for a computer where videos do not play well; it applies to the next
  video opened. **Learn more** opens the home's help page for the Player at its video engine
  section, in the Player's language (help pages follow `?lang=`). When
  `MAKTABA_PLAYER_ENGINE=javafx` chooses the older engine, or libmpv cannot start, the row is
  greyed out with the reason. The notice that libmpv could not start is shown once per version
  and reason instead of at every start, with **Learn more**, and Report a problem's log names
  the engine each video played with and why.
