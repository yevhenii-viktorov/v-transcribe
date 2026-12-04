---
worth: yes
where: api/main.go:289
added: 2026-12-04
---
# The Whisper fallback hasn't run through the API yet

On 2026-12-04 the captions and auto-captions paths were verified live through `POST /job`, but no
caption-less video was at hand, so the Whisper path (`app.whisper`) was only checked by running its
exact commands by hand inside the container: a 14-minute talk took 5 min 41 s with `ggml-small` on
3 threads, about 1 GB RAM. Submit a video with no captions at all (or captions only in a language
yt-dlp can't fetch) and confirm the job ends `done` with `method: whisper`, and that
`data/tmp/` is empty afterwards.
