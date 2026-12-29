---
schema: 1
kind: pr
pr: 2099
title: The library from the command line and an AI app, with no token
date: 2026-12-29
session: dab4f444-533f-4316-9a47-aa696e3b2162
agent: claude-code
---

## What happened

- `maktaba-server videos` and `maktaba-server mcp` read the videos and their timed subtitles on the home (story 7.23). They run the API's own handlers in their process, on database connections opened read only, so there is no token and no new route.
- `GET /api/videos/{id}/segments` had documented a `next` page it never gave. It pages now.
- On a home of 148,591 videos, keyword search's check for missing search documents took 1 to 2 s against a 2 s limit. When it was late, search read every transcript line too. It now keeps what was known and asks again in the background.

## What we learned

- A handler reused outside the web app brings its page's habits: `hide_items` leaves a collection's videos out of the list, the search answers the Search page's size, and a video's detail stats its file, which can hang on a share.
- A joined machine's roles get the home's database settings, so a command that reads them must refuse to run there.
- Personal access tokens store scopes that nothing checks: a token can do all its owner can.
- `sql.Open` with lib/pq does not bound a connection's start by the context. `pgdsn.BoundedConnector` does.
- `$?` after a `$(…)` in the same `echo` is the substitution's status. Three failing shards printed `rc=0`.
- `TestP57LiveTVPG` needs a Postgres in UTC. A local cluster in another time zone fails it.

## Keep doing

- Try a read-only command on a real, large library early. The slow search showed only there.

## Open

- Personal access token scopes are not enforced.
- Under heavy disk load a first search still takes 3 to 28 s, reading the search index from disk.
