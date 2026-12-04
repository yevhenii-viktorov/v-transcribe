---
worth: yes
added: 2026-12-04
---
# A `yt-transcript URL` command so Claude stops running Python on the Mac

The reason this service exists: when asked for a YouTube transcript, Claude improvises pip installs
and ad-hoc Python on the laptop. The service now runs on media-server, but nothing points Claude at
it yet.

A tiny command on the Mac that runs nothing locally but ssh/curl: submit with
`ssh media-server curl -s -X POST 127.0.0.1:8792/job ...` (submitting isn't reachable from the LAN
on purpose), poll `GET /job/{id}` until `done` or `error`, then print
`http://transcribe.local/t/ID.txt`. Exit non-zero with the job's `error` on failure. Then:

- a line in the global CLAUDE.md, or a claude-toolkit skill so it syncs: "For a YouTube transcript,
  run `yt-transcript <url>`; if it fails, report the error. Never install Python packages for it."
- deny rules in `~/.claude/settings.json` for `pip install`, `pip3 install`, `python3 -m pip` and
  `uv pip`, plus an allow for `yt-transcript`.

Where the command lives (claude-toolkit or this repo) is still to decide.
