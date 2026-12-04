# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.
1. **First think through the problem, read the codebase for relevant files, and write a plan to `tasks/todo.md`.**

2. **The plan should have a list of todo items that you can check off as you complete them.**

3. **Before you begin working, check in with me and I will verify the plan.**

4. **Then, begin working on the todo items, marking them as complete as you go.**

5. **Please, every step of the way just give me a high‑level explanation of what changes you made.**

6. **Make every task and code change you do as simple as possible.**  
   *We want to avoid making any massive or complex changes. Every change should impact as little code as possible. Everything is about simplicity.*

7. **Finally, add a review section to the `todo.md` file with a summary of the changes you made and any other relevant information.**

8. **DO NOT BE LAZY. NEVER BE LAZY.**  
   *If there is a bug, find the root cause and fix it. No temporary fixes. You are a senior developer—never be lazy.*

9. **MAKE ALL FIXES AND CODE CHANGES AS SIMPLE AS HUMANLY POSSIBLE.**  
   *They should only impact necessary code relevant to the task and nothing else. Your goal is to not introduce any bugs. It’s all about simplicity.*
10. Do not ever write commit messages that contain co-authored by Claude Code.

## What this is

One Go file (`api/main.go`) that turns a YouTube link into text: the video's own captions,
else YouTube's auto captions in the spoken language, else whisper.cpp on the audio. This checkout,
`/opt/v-transcribe` on the media server (192.168.0.60), is the live folder: the container is built
from it. README.md has the API and the deploy details.

## Commands

```bash
make test     # gofmt check, vet, unit tests with -race, in a golang container (no Go on the server)
make deploy   # test, then docker compose up -d --build from this checkout
make logs     # follow the container log
```

## Things to know

- yt-dlp, ffmpeg, whisper-cli and deno exist only in the image, not on the host.
- The job ID is the YouTube video ID; links are parsed strictly and yt-dlp only ever gets a
  rebuilt `https://www.youtube.com/watch?v=ID` after `--`.
- The API listens on 127.0.0.1:8792. lan-proxy (`/opt/lan-proxy/Caddyfile`) exposes only
  `GET /t/*` as `http://transcribe.local`; submitting happens on the server (home-dashboard).
- One worker, queue of 20. A job interrupted by a restart is marked failed; submit it again.
