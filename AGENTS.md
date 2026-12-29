# Maktaba: notes for coding agents

These notes are for any coding agent working here: Codex, Cursor, Claude Code and others.
[`CLAUDE.md`](CLAUDE.md) holds the repository's rules, and they apply to every agent:
- never write secrets;
- never quote the owner's words in repo text;
- fix a clear bug as soon as it is found, without asking first (rule 10);
- a spec change ships its Arabic;
- a changelog entry is a pair of files in [`changelog.d/`](changelog.d/README.md), English and
  Arabic, never a line in `CHANGELOG.md` (the lint job refuses it);
  `python3 tools/dev/changelog_fragment.py convert` moves a branch's lines there.

**Decisions for the owner (every agent, every provider):** never ask the owner to decide anything
in chat, in a pull request or on a page of your own. File it with
`~/.maktaba/decisions/bin/ask request.json`, write `DECISION NEEDED: <id> — <title>` in your
report, and read the answer with `~/.maktaba/decisions/bin/answer <id>`. The full rules are in
[`docs/decisions.md`](docs/decisions.md) and [`CLAUDE.md`](CLAUDE.md) rule 9.

The trail below is written by [agent-trail](https://github.com/Hamza-Labs-Core/agent-trail)
(`trail init --agent agents`). Edit outside its markers.

**This repository's rule overrides the generated text below:** a pull request's trail event goes
in its own trail-only pull request (no CI, no tests), never inside the code pull request. Where
the block below says to write the event "in that pull request", read it as "in a trail-only pull
request opened alongside it and merged after". See [`CLAUDE.md`](CLAUDE.md) rule 2.

<!-- agent-trail:begin (written by `trail init --agent`; edit outside the markers) -->

## The agent trail

This repository keeps what coding-agent sessions learned in its trail, so the next session
starts from it (https://github.com/Hamza-Labs-Core/agent-trail). The settings are in `.trail.toml`.

**At the start of a session, and whenever the work moves into a new area**, ask the trail
what it knows instead of reading `docs/trail/current.md` whole (on a large trail that costs tens of
thousands of tokens):

```bash
trail recall                              # what the lessons cover
trail recall "<a few words about the task>"   # the lessons that bear on it, best first
trail recall --all "<words>"              # every event, not only the summary
```

It ranks the newest snapshot's lessons and the events since it, and prints only the best
matches with their citations (`#634` is `docs/trail/events/0634-*.md`). Run it on a
branch that's up to date with `origin/main`, and try a second phrasing: it matches words,
not meaning.

`docs/claude-trail.md` is a frozen trail from before the events: search it with `grep -n` when a topic needs history; don't read it whole.

**For each pull request you merge, write its event** in that pull request, before it merges:
`docs/trail/events/NNNN-slug.md`, named for the PR's number (zero-padded). Write what only this
session knows, not what the diff shows:

```markdown
---
schema: 1
kind: pr                # pr | incident | decision | correction | release | migration
pr: 634
title: One line on what changed
date: 2026-11-04
session: <this session's id>
agent: <the agent: claude-code, codex, cursor, ...>
---

## What happened
The change, the root cause, the numbers (required).

## What we learned
The gotcha, the wrong first guess and why, what a tool or the code really does.

## Keep doing
## Stop doing
## Open
What is left, with its issue number.
```

Leave out a section with nothing in it. Something learned after the merge goes in a second
event (`NNNN-after-merge.md`) in a trail-only pull request; work with no pull request is named
`iNNNN-slug.md` (an issue) or `dYYYYMMDD-slug.md` (a day). Events are
append-only: a later fix is a `kind: correction` event with `corrects:`. Use real PR, issue and
sha numbers only; never write secrets; state decisions neutrally, without quoting anyone.

**Check before you push:** `trail check`. **Before you finish:** `trail remind` lists merged
pull requests with no event and tags with no snapshot.

**After a `vX.Y.Z` tag** (a scheduled release session pushes each tag, no workflow does:
`docs/updates.md`, "How a release is made"), a session builds its snapshot:
`trail skeleton --tag vX.Y.Z > docs/trail/snapshots/vX.Y.Z.md`. Fold each new
event the skeleton lists into Keep doing, Stop doing, What we learned and Open, citing it
(`#634`, `i649`, `d20261104-slug`; `issue #649` names an issue without
citing it); leave `Missing events` and `Index` as printed; copy it to `docs/trail/current.md`; run
`trail check`; merge it as a trail-only pull request.

**Keep the snapshot compressed.** Its four lesson sections must fit `snapshots.budget`
(default 40000 characters); `trail check` fails while the newest snapshot is over it, and
`trail size <file>` shows each section. To compress, aim for about three quarters of the
budget:
- start with the groups `trail dupes <file>` prints and merge them;
- merge items that say the same thing, keeping a citation or two;
- generalize several specific items into the rule and its best example;
- cut each item to one or two concrete sentences;
- drop what a newer event made untrue and Open items that are done.

The events keep everything, so a dropped lesson is still found by `trail recall --all`. Work
one section at a time: `trail section <file> "<name>" > part.md`, rewrite `part.md`, then
`trail section <file> "<name>" --set part.md`. If you can run subagents, give each one a
section (or a chunk of a large one, or a batch of about 30 events for a rebuild), and give
each a character target and its own output file.

`trail` is the agent-trail CLI: `uv tool install git+https://github.com/Hamza-Labs-Core/agent-trail@v0` (or
`uvx --from git+https://github.com/Hamza-Labs-Core/agent-trail@v0 trail ...`). If `trail recall` is an unknown
command, the installed copy is too old: `uv tool install --force git+https://github.com/Hamza-Labs-Core/agent-trail@v0`.

<!-- agent-trail:end -->
