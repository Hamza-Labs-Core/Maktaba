### Added

- **Live TV in the Windows and Linux Player plays with libmpv too.** A channel plays with the same
  engine as the videos: the next or previous channel starts in the same player, its last picture
  held until the new channel's first, Pause pauses it, and Back to live goes back to the live
  edge. A channel whose stream ends says so; one that fails, or stops moving for 15 seconds,
  offers Try again. If the Player's libmpv cannot load, channels play as before.
