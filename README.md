# v-transcribe

Turns a YouTube link into text, on the media server. It tries, in order:

1. the video's own captions (its language, else English, else the first),
2. YouTube's auto captions in the spoken language (never a machine translation),
3. whisper.cpp (`ggml-small`, CPU) on the audio, for videos up to 120 minutes.

Transcripts are pages at `http://transcribe.local/t/VIDEO_ID` (black and yellow, with a Copy
button) and plain text at `http://transcribe.local/t/VIDEO_ID.txt`.

## API

Listens on `127.0.0.1:8792` on the server. Only `GET /t/*` is reachable from the LAN.

| Request | Answer |
| --- | --- |
| `POST /job` `{"url": "https://youtu.be/..."}` | the job as JSON. The same video again returns the existing job; a failed one starts over. 400 for anything but a single-video YouTube link, 503 when 20 are already queued. |
| `GET /job/{id}` | the job: `status` is `queued`, `running`, `done` or `error`, plus `title`, `channel`, `method` (`captions`, `auto-captions`, `whisper`), `text`, `error` |
| `GET /t/{id}` | the transcript page (refreshes itself while the job runs) |
| `GET /t/{id}.txt` | the text, 409 until it's done |
| `GET /health` | `ok` |

The job ID is the YouTube video ID. On the server:

```bash
curl -s -X POST 127.0.0.1:8792/job -H 'Content-Type: application/json' \
  -d '{"url":"https://www.youtube.com/watch?v=dQw4w9WgXcQ"}'
curl -s 127.0.0.1:8792/job/dQw4w9WgXcQ
```

One job runs at a time. A job still queued or running when the service restarts is marked failed.
yt-dlp updates itself before every job, since it breaks whenever YouTube changes.

## Deploy

This checkout, `/opt/v-transcribe` on the media server, is the live folder.

```bash
make test     # gofmt, vet, unit tests (-race) in a golang container
make deploy   # test, then docker compose up -d --build from this checkout
make logs
```

The image builds whisper.cpp from source on the server (so it uses its CPU's AVX2). The model is
not in the image: download it once into `/opt/v-transcribe/models/` (the connection to Hugging Face
is slow and uneven, so resume with `-C -`):

```bash
cd /opt/v-transcribe/models && curl -fL -C - -o ggml-small.bin \
  https://huggingface.co/ggerganov/whisper.cpp/resolve/main/ggml-small.bin
```

Settings are environment variables in `docker-compose.yml`: `WHISPER_THREADS` (3 of the VM's
4 vCPUs), `MAX_WHISPER_MINUTES` (120), `WHISPER_MODEL`, `LISTEN`, `DATA_DIR`. Jobs are JSON files in
`/opt/v-transcribe/data/jobs/`.

`transcribe.local` is the `lan-name@transcribe` avahi service plus a site in
`/opt/lan-proxy/Caddyfile` that passes only `GET`/`HEAD` on `/t/*`, LAN only.
