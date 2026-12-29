# The library from the command line and an AI app

`maktaba-server videos` and `maktaba-server mcp` read a home's videos and their timed subtitles.
Both only read, both run on the server's own machine as the user who runs Maktaba, and neither
needs a token. A machine joined to a home refuses both: run them on the home.

The program is inside the installation. On a Mac:

```sh
alias maktaba-server=/Applications/Maktaba.app/Contents/Resources/server/bin/maktaba-server
```

## From the command line

```sh
maktaba-server videos libraries
maktaba-server videos list --library "Lessons" --limit 20
maktaba-server videos show <id>
maktaba-server videos subtitles <id> --format srt
maktaba-server videos search patience
maktaba-server videos export --library "Lessons" --out lessons.jsonl
maktaba-server videos export --library "Lessons" --format srt --out lessons/
```

- `--json` gives JSON for `libraries`, `list`, `show`, `subtitles` and `search`.
- `--query`, `--library` (a name or an id) and `--language` pick the videos of `list` and `export`.
- `subtitles` takes `--from` and `--to` in seconds, and `--words` for each word's own times.
- `export` writes a line of JSON per video, or a subtitle file per video that has a transcript. It
  never writes over a file without `--force`, which keeps the old file until the new one is whole. A large library takes hours: export it a library at
  a time.
- The exit code is 0, 1 for a refusal or an error, and 3 when the server is not running.

A line of a JSON export:

```json
{"id": "…", "title": "…", "library_id": "…", "language": "ar", "duration_sec": 606.7,
 "subtitles": [{"start": 0, "end": 1.68, "text": "…"}]}
```

## From an AI app

`maktaba-server mcp` speaks the [Model Context Protocol](https://modelcontextprotocol.io) over
stdin and stdout. The app starts it; nothing listens on the network. For Claude Code on a Mac:

```sh
claude mcp add --scope user maktaba -- \
  /Applications/Maktaba.app/Contents/Resources/server/bin/maktaba-server mcp
```

For an app with a JSON file of servers:

```json
{"mcpServers": {"maktaba": {
  "command": "/Applications/Maktaba.app/Contents/Resources/server/bin/maktaba-server",
  "args": ["mcp"]}}}
```

| Tool | What it answers |
|---|---|
| `list_libraries` | The libraries |
| `list_videos` | Videos, by title, library or language |
| `get_video` | One video's information, subtitle files and chapters |
| `get_subtitles` | A video's timed subtitles, or a part of them |
| `search_transcripts` | Where the words are said, with their times |

Lists and subtitles come in pages: pass `next` back as `cursor`. From another machine, run the
command over SSH: `ssh <server> <path of maktaba-server> mcp`.

What the AI app reads goes to that app's model, which may be in the cloud. Every library is
readable, whatever an account may see in the apps: only the person who runs the server can run
the command.
