# Transcribe from home.local

Goal: paste a YouTube link into a field on home.local. The server transcribes it. When done, a
toast appears on the page (no focus change, stays until dismissed). "Show" opens the transcript in a
new tab, styled like v-transcribe (black and yellow). Everything runs on the media server
(192.168.0.60, i5-10400, 4 vCPU, 15 GB RAM, no GPU). Nothing runs on the Mac.

## Shape

```
home.local field ──POST /act/transcribe──▶ home-dashboard ──POST /job──▶ v-transcribe (Docker, 127.0.0.1:8792)
home.local JS    ──GET /transcribe/{id}──▶ home-dashboard ──GET /job/{id}─┘
toast "Show"     ──new tab──▶ http://transcribe.local/t/{id}  (LAN Caddy ─▶ v-transcribe)
```

- The submit goes through the dashboard's existing Action guard (Host, Origin, JSON, rate limit,
  Event per Action), so v-transcribe is never exposed to the browser for writes and needs no CORS.
- Status polling goes through the dashboard too, so the page still talks to no other host.
- v-transcribe listens on 127.0.0.1 only. Caddy serves it read-only as `transcribe.local`, LAN only.

## v-transcribe (trim, this repo)

Pipeline per job: manual captions → auto captions → whisper.cpp on CPU (model `small`, set by env).

- [x] 1. Rewrite `api/main.go` down to: `POST /job`, `GET /job/{id}`, `GET /t/{id}` (transcript page),
      `GET /t/{id}.txt` (plain text). One worker, bounded queue (reject when full), jobs saved as
      `/data/{id}.json`, one temp dir per job deleted afterwards.
      → verify: unit tests for URL parsing (exact YouTube hosts + video ID, `--` before URL),
      queue full, VTT-to-text dedupe; `go vet` and `go test -race` pass.
- [x] 2. Transcript page `/t/{id}`: server-rendered, black/yellow look from current `frontend/index.html`
      (no Tailwind CDN, inline CSS), title, source link, method used (captions / auto / whisper),
      copy button, `.txt` link. Text escaped, never `innerHTML`.
      → verify: renders a saved fixture; a title with `<script>` shows as text.
- [x] 3. New `docker/Dockerfile.api`: whisper.cpp built from a pinned release tag, yt-dlp standalone
      binary (+ deno for YouTube), ffmpeg, model downloaded once into a volume. yt-dlp self-updates
      before each job. Drop PyTorch/openai-whisper.
      → verify on server: one video with captions (seconds), one without (whisper), timing recorded.
- [x] 4. `docker-compose.yml` replaced by the minimal one (api only, `127.0.0.1:8792`, `/data` volume,
      memory limit sized from step 3). Delete: nginx.conf, frontend/, old media-stack compose files,
      `config/` Plex/Transmission env, `bin/api` (+ gitignore `bin/`), unrelated docs
      (STATUS.md, DATABASE_POLL_WORKER.md, saas/), stale docs; README + CLAUDE.md rewritten short.
- [x] 5. Deploy to `/opt/v-transcribe` on media-server; add `transcribe.local` to the LAN Caddyfile
      and the lan-name service.
      → verify: `curl http://transcribe.local/t/<id>` from the Mac works; from outside LAN aborted.

## home-dashboard (separate repo)

Steps 6-8 (field, Action, toast, Service) moved to that repo's backlog:
`~/dev/personal/home-dashboard/docs/backlog/transcribe-youtube-link-action.md`.

## Optional

- [ ] 9. `yt-transcript URL` for Claude on the Mac: curl to the server, prints the `.txt`. Plus a
      CLAUDE.md line and pip deny rules. Runs nothing locally but curl.

## Notes

- Browser system notifications need HTTPS; home.local is plain HTTP, so the in-page toast and the
  tab title are what can work.
- whisper.cpp `small` on 4 CPU threads: speed is an estimate until step 3 measures it. Captions
  cover most videos in seconds.

## Progress (steps 1-5, 2026-12-04)

- v-transcribe runs on media-server: `/opt/v-transcribe`, container `v-transcribe`, 127.0.0.1:8792.
  `transcribe.local` is published (lan-name@transcribe) and lan-proxy passes only GET/HEAD `/t/*`.
- Verified live: creator captions (TED talk, 9 s), auto captions (Ken Thompson clip, 10 s), page
  on desktop and a 390 px phone, `.txt`, POST and other paths 404 from the LAN, port 8792 closed
  to the LAN.
- Whisper `small`, 3 threads: a 14 min talk took 5 min 41 s (about 2.5x faster than real time),
  ~1 GB RAM, text nearly identical to the human captions. Run by hand in the container with the
  service's exact commands; no caption-less video went through the API yet.
- Changed from the plan: the model is not baked into the image. Hugging Face is slow and uneven
  from the server (0.1 to 3 MB/s), so it was downloaded once with resume into
  `/opt/v-transcribe/models` (sha256 checked) and mounted read-only.
- The old uncommitted work is saved as `stash@{0}` ("WIP before trim for media server").
  Untracked files left alone: docs/STATUS.md, docs/DATABASE_POLL_WORKER.md, docs/saas/,
  docs/CLAUDE.md, config/secrets.env.
- Nothing committed yet.

## Review

- `api/main.go` went from 1,156 lines (jobs, cancel, resume, chunking, fake progress, Python
  Whisper) to one worker with four routes. The pipeline is captions, then auto captions in the
  spoken language, then whisper.cpp. Links are parsed strictly; yt-dlp only gets a rebuilt URL
  after `--`. Job state is copied under the lock (no data races). Tests cover link parsing,
  caption cleanup, track choice, the queue, restart handling and the HTTP routes, all with `-race`.
- The image is Debian with whisper.cpp built on the server, the standalone yt-dlp (updates itself
  before each job), deno and ffmpeg. PyTorch is gone. The model is mounted, not baked in.
- Deleted: the media-server compose files, nginx, the old frontend, scripts, Plex/Transmission
  config, `bin/api`, stale docs.
- Live on media-server with `transcribe.local` serving read-only pages. Steps 6-8 (home.local)
  became a home-dashboard backlog item. Step 9 (`yt-transcript` for Claude) went to this repo's
  backlog, along with an end-to-end check of the Whisper path through the API.
- 2026-12-05: this checkout, `/opt/v-transcribe` on media-server, became the live folder (like the
  other apps in /opt). `make test` runs in a golang container and `make deploy` rebuilds in place.
  The Mac checkout and its T3 project were retired; T3 lists the project under media-server.
