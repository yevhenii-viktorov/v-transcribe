---
worth: yes
where: api/main.go:290
added: 2026-12-06
---
# Whisper jobs leave `language` empty, and ran slower than real time on Hindi

First Whisper job through the API (2026-12-05, `Echl4FE_mjs`, a 3 min 18 s Hindi NDTV interview sent
from the home dashboard's Action): it ended `done`, `method: whisper`, and `data/tmp/` was empty, so the
path works. Two things came out of it.

**Language.** `transcribe` returns `"whisper", ""` for the language, so the job's `language` is empty and
the transcript page shows no "(hi)". whisper-cli runs with `-l auto -np`, so the language it detects is
neither saved nor logged. Fix: take it from whisper-cli (drop `-np` and parse "auto-detected language: hi",
or `-oj` JSON output), or fall back to yt-dlp's `info.Language` when that is set.

**Speed.** That job took 7 min 22 s (21:57:08Z to 22:04:30Z), about 2.2x slower than real time. The
2026-12-04 hand run of a 14-minute English talk did 2.5x faster than real time. Not measured yet: load
average was 4.6 on 4 vCPUs right after (with `WHISPER_THREADS=3`), and Devanagari needs many more tokens
than English, but the logs only show "started" and "finished (whisper)", so audio download, ffmpeg,
language detection and decoding can't be told apart. Logging each step's duration would settle it, and
says whether the 120-minute Whisper limit needs to shrink for non-English videos.
