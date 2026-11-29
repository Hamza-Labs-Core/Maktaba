### Fixed

- **Keyword search's library plans no longer wait behind the language model's backlog.** The
  plan that finds each library's videos whose keyword search document is missing or stale ran at
  the same priority as the content screen's backlog, and jobs of one priority run oldest first:
  on a home with tens of thousands of content questions waiting, a library's plan waited days.
  It now has its own priority, and the documents it plans take turns with that backlog instead
  of waiting behind all of it. Plans already waiting move up by themselves within half an hour.
- **YouTube listing no longer fails for a library whose playlists include another library's
  videos.** A channel's playlist that lists a video of a channel another library follows made
  every listing of the first library fail for good with `plugin_scope`. The listing now keeps the
  playlist's entry and leaves that video's details to the library that owns it.
- **A plugin call the API refuses says why.** A refused call now carries the reason (which
  statement or call, and the id outside the job's scope) to the plugin and into the job's error,
  instead of an empty `plugin_scope: `.
