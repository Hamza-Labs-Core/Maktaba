### Fixed

- **One busy plugin can no longer leave the others without database connections.** On a home
  rebuilding its search index, the semantic search plugin's vector writes held 11 of the 12
  connections the plugins share, for up to 100 seconds each, and other stages (thumbnails,
  transcription) failed with "all 12 plugin database connections are busy". One plugin now holds
  at most 8 of them, a freed one goes to the waiting plugin that holds the fewest, and a busy
  plugin's extra calls wait for its own connections instead of failing.
