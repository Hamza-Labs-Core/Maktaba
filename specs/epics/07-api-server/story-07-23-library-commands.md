# Story 7.23 — The library from the command line and an AI app

`maktaba-server videos …` and `maktaba-server mcp` give the videos' information and their timed
subtitles on the server's own machine, with no token to make or keep.

**AC-1 — No token, no new door.**
- **Given** the user who runs Maktaba on the server's machine,
- **When** they run either command,
- **Then** it reads the server's own database settings, as `components` and `plugins` do, asks for
  no credential, and listens on no port. A machine joined to a home refuses both: it holds the
  home's database settings for its roles only.

**AC-2 — Read only.**
- **Given** either command,
- **When** it reads the library,
- **Then** its database connections are opened read only, and it never opens a video's file.

**AC-3 — The same answers as the web app.**
- **Given** the list, a video, its transcript or a search,
- **When** a command reads it,
- **Then** the API's own handlers answer, in the command's process. A search is kept in nobody's
  history.

**AC-4 — The command line.**
- `libraries`, `list`, `show`, `subtitles` (text, SRT, WebVTT, JSON) and `search` print one
  answer; `export` writes every video picked with its timed subtitles, a line of JSON each, or a
  subtitle file each, whatever the library's collection mode. A file that is there stays unless
  `--force`, and until the new one is whole. Exit codes: 0, 1 (refused or
  failed), 3 (the server is not running).

**AC-5 — An AI app.**
- **Given** an app that speaks the Model Context Protocol,
- **When** it starts `maktaba-server mcp`,
- **Then** it gets `list_libraries`, `list_videos`, `get_video`, `get_subtitles` and
  `search_transcripts` over stdin and stdout, each marked read only, in pages. While the server is
  stopped a tool says so, and works once it runs.

**AC-6 — A transcript is read to its end.**
- **Given** a transcript longer than a page,
- **When** `GET /api/videos/{id}/segments` is asked,
- **Then** `next` leads to the rest (story 7.6 AC-2), each line once, from the transcript the first
  page read.

**Test cases:**
- Integration: each command and each tool on a migrated Postgres, with a 1,203-line transcript, a
  short one and a video with none.
- Integration: a write on the commands' connection is refused.
- Unit: the subtitle formats; the segments' cursor while a video is transcribed again.
- Unit: a search whose check for missing search documents is late keeps to the index, and a
  missing document is still found.

**Edge cases:**
- A video's file on a share that is out of reach: `show` answers all the same.
- Two videos with one title: each subtitle file's name holds the video's id.
