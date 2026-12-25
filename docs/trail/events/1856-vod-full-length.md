---
schema: 1
kind: pr
pr: 1856
title: "Streaming: a video transcoded on the fly shows its whole length from the first load"
date: 2026-12-01
session: aa4f6da6-177c-478d-81fa-7ab103e7cac3
agent: claude-code
---

## What happened
- Every player (web, bigscreen, Android, Apple, Roku, Cast) showed a VOD transcoded on the fly as
  a live stream: the seek bar covered only what was transcoded so far. The cause was server-side,
  so one fix covers all clients: ffmpeg's `-hls_playlist_type event` playlist grows and has no
  `#EXT-X-ENDLIST` until the transcode ends, and every player reads that as live.
- #1856 (delegated): when the catalogue knows the video's length, a transcode session serves a
  complete VOD playlist from the first load. It lists every 6 s grid segment, with EXTINF taken
  from the frame rate (what ffmpeg writes), and ends with ENDLIST. A segment not written yet is
  waited for when it is near the transcode head. A far seek restarts ffmpeg at that segment in the
  same session, keeping its slot. A stopped transcode answers 410. Every grid timestamp is shifted
  1 s so that runs started at different segments join exactly.
- Clients needed no change: the open answers `start_sec: 0` for these sessions, and each client
  seeks to its own position. DASH, remux and unknown-length videos keep the growing playlist.
- Its integration check failed on an unrelated billing bug that surfaced on 1 December (#1857). The
  PR merged after that fix, with main merged in.

## What we learned
- A player's live-or-VOD view comes from the playlist (PLAYLIST-TYPE, ENDLIST), not from the
  client. Fix a progress-bar complaint that spans every app in the server.
- Forced keyframes on a fixed grid make segment N the same frames whichever ffmpeg run wrote it.
  That is what lets a server list segments that do not exist yet.

## Keep doing
- Delegate a cross-cutting streaming change with the cause, the files and the wanted outcome
  already found, and review the delegate's design summary before merging.
