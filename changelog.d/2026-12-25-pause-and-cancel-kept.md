### Fixed

- **A job you paused stays paused, and one you cancelled stays cancelled.** Moving a stage to its
  plugin, moving the home to another machine, or a job waiting for memory no longer takes over a
  pause of yours. A job cancelled just before its worker died now ends cancelled, where it used to
  run again.
