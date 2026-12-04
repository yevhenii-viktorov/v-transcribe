// v-transcribe turns a YouTube link into text: the video's own captions when it has them,
// YouTube's auto captions next, and whisper.cpp on the audio as the last resort.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"html/template"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Job struct {
	ID       string    `json:"id"`
	URL      string    `json:"url"`
	Status   string    `json:"status"` // queued, running, done, error
	Title    string    `json:"title,omitempty"`
	Channel  string    `json:"channel,omitempty"`
	Method   string    `json:"method,omitempty"` // captions, auto-captions, whisper
	Language string    `json:"language,omitempty"`
	Text     string    `json:"text,omitempty"`
	Error    string    `json:"error,omitempty"`
	Created  time.Time `json:"created"`
	Finished time.Time `json:"finished,omitzero"`
}

type app struct {
	mu    sync.Mutex
	jobs  map[string]*Job
	queue chan string

	jobsDir    string
	tmpDir     string
	model      string
	threads    string
	maxWhisper time.Duration
	jobTimeout time.Duration
}

var errQueueFull = errors.New("queue is full, try again later")

func main() {
	dataDir := env("DATA_DIR", "/data")
	maxMinutes, _ := strconv.Atoi(env("MAX_WHISPER_MINUTES", "120"))
	a := &app{
		jobs:       map[string]*Job{},
		queue:      make(chan string, 20),
		jobsDir:    filepath.Join(dataDir, "jobs"),
		tmpDir:     filepath.Join(dataDir, "tmp"),
		model:      env("WHISPER_MODEL", "/models/ggml-small.bin"),
		threads:    env("WHISPER_THREADS", "4"),
		maxWhisper: time.Duration(maxMinutes) * time.Minute,
		jobTimeout: 3 * time.Hour,
	}
	os.RemoveAll(a.tmpDir)
	for _, d := range []string{a.jobsDir, a.tmpDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			log.Fatal(err)
		}
	}
	if err := a.load(); err != nil {
		log.Fatal(err)
	}
	go a.worker()

	listen := env("LISTEN", "127.0.0.1:8792")
	log.Printf("listening on %s", listen)
	log.Fatal(http.ListenAndServe(listen, a.routes()))
}

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /job", a.handleSubmit)
	mux.HandleFunc("GET /job/{id}", a.handleJob)
	mux.HandleFunc("GET /t/{file}", a.handlePage)
	mux.HandleFunc("GET /health", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })
	return mux
}

// Jobs

var videoIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{11}$`)

// videoID accepts only links to a single YouTube video and returns its ID. Everything handed
// to yt-dlp is rebuilt from that ID, so nothing from the request reaches it as an option or URL.
func videoID(raw string) (string, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") {
		return "", false
	}
	var id string
	switch strings.ToLower(u.Hostname()) {
	case "youtu.be":
		id = strings.TrimPrefix(u.Path, "/")
	case "youtube.com", "www.youtube.com", "m.youtube.com", "music.youtube.com":
		if u.Path == "/watch" {
			id = u.Query().Get("v")
		} else if parts := strings.Split(strings.Trim(u.Path, "/"), "/"); len(parts) == 2 {
			switch parts[0] {
			case "shorts", "embed", "live", "v":
				id = parts[1]
			}
		}
	}
	return id, videoIDRe.MatchString(id)
}

func watchURL(id string) string { return "https://www.youtube.com/watch?v=" + id }

// submit queues a video unless it is already queued, running or done. A failed one is retried.
func (a *app) submit(id string) (Job, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if j, ok := a.jobs[id]; ok && j.Status != "error" {
		return *j, nil
	}
	select {
	case a.queue <- id:
	default:
		return Job{}, errQueueFull
	}
	j := &Job{ID: id, URL: watchURL(id), Status: "queued", Created: time.Now().UTC()}
	a.jobs[id] = j
	a.save(j)
	return *j, nil
}

func (a *app) get(id string) (Job, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	j, ok := a.jobs[id]
	if !ok {
		return Job{}, false
	}
	return *j, true
}

func (a *app) update(id string, change func(*Job)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	j := a.jobs[id]
	change(j)
	a.save(j)
}

// save is called with a.mu held.
func (a *app) save(j *Job) {
	data, err := json.MarshalIndent(j, "", "  ")
	if err == nil {
		path := filepath.Join(a.jobsDir, j.ID+".json")
		if err = os.WriteFile(path+".tmp", data, 0o644); err == nil {
			err = os.Rename(path+".tmp", path)
		}
	}
	if err != nil {
		log.Printf("save %s: %v", j.ID, err)
	}
}

// load reads saved jobs. One that was queued or running when the service stopped is marked
// failed, so submitting it again starts it over.
func (a *app) load() error {
	files, err := filepath.Glob(filepath.Join(a.jobsDir, "*.json"))
	if err != nil {
		return err
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		var j Job
		if err := json.Unmarshal(data, &j); err != nil {
			return fmt.Errorf("%s: %w", f, err)
		}
		if j.Status == "queued" || j.Status == "running" {
			j.Status, j.Error = "error", "interrupted by a restart, submit it again"
			a.save(&j)
		}
		a.jobs[j.ID] = &j
	}
	return nil
}

func (a *app) worker() {
	for id := range a.queue {
		a.process(id)
	}
}

func (a *app) process(id string) {
	a.update(id, func(j *Job) { j.Status = "running" })
	log.Printf("%s: started", id)
	method, lang, text, err := a.transcribe(id)
	a.update(id, func(j *Job) {
		j.Finished = time.Now().UTC()
		if err != nil {
			j.Status, j.Error = "error", err.Error()
			return
		}
		j.Status, j.Method, j.Language, j.Text = "done", method, lang, text
	})
	log.Printf("%s: finished (%s) err=%v", id, method, err)
}

// Transcription

type videoInfo struct {
	Title        string                     `json:"title"`
	Channel      string                     `json:"channel"`
	Duration     float64                    `json:"duration"`
	Language     string                     `json:"language"`
	LiveStatus   string                     `json:"live_status"`
	Subtitles    map[string]json.RawMessage `json:"subtitles"`
	AutoCaptions map[string]json.RawMessage `json:"automatic_captions"`
}

func (a *app) transcribe(id string) (method, lang, text string, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), a.jobTimeout)
	defer cancel()
	dir, err := os.MkdirTemp(a.tmpDir, id+"-")
	if err != nil {
		return "", "", "", err
	}
	defer os.RemoveAll(dir)
	src := watchURL(id)

	// yt-dlp breaks whenever YouTube changes; keep it current. A failed update is not fatal.
	upCtx, upCancel := context.WithTimeout(ctx, time.Minute)
	if _, err := run(upCtx, "yt-dlp", "-U"); err != nil {
		log.Printf("%s: yt-dlp update: %v", id, err)
	}
	upCancel()

	out, err := run(ctx, "yt-dlp", "-J", "--skip-download", "--no-warnings", "--", src)
	if err != nil {
		return "", "", "", err
	}
	var info videoInfo
	if err := json.Unmarshal(out, &info); err != nil {
		return "", "", "", fmt.Errorf("reading video info: %w", err)
	}
	a.update(id, func(j *Job) { j.Title, j.Channel = info.Title, info.Channel })
	if info.LiveStatus == "is_live" || info.LiveStatus == "is_upcoming" {
		return "", "", "", errors.New("live streams can't be transcribed until they end")
	}

	if track := pickCaptions(info.Subtitles, info.Language); track != "" {
		if text, err := fetchCaptions(ctx, dir, src, "--write-subs", track); err != nil {
			log.Printf("%s: captions %s: %v", id, track, err)
		} else if text != "" {
			return "captions", track, text, nil
		}
	}
	if track := pickAutoCaptions(info.AutoCaptions, info.Language); track != "" {
		if text, err := fetchCaptions(ctx, dir, src, "--write-auto-subs", track); err != nil {
			log.Printf("%s: auto captions %s: %v", id, track, err)
		} else if text != "" {
			return "auto-captions", strings.TrimSuffix(track, "-orig"), text, nil
		}
	}

	if minutes := info.Duration / 60; minutes > a.maxWhisper.Minutes() {
		return "", "", "", fmt.Errorf("no captions, and at %.0f minutes the video is over the %.0f-minute limit for Whisper",
			minutes, a.maxWhisper.Minutes())
	}
	text, err = a.whisper(ctx, dir, src)
	return "whisper", "", text, err
}

// pickCaptions picks the video's own captions: its language, else English, else the first.
func pickCaptions(tracks map[string]json.RawMessage, lang string) string {
	keys := sortedKeys(tracks)
	for _, want := range []string{lang, "en"} {
		for _, k := range keys {
			if want != "" && (k == want || strings.HasPrefix(k, want+"-")) {
				return k
			}
		}
	}
	if len(keys) > 0 {
		return keys[0]
	}
	return ""
}

// pickAutoCaptions picks YouTube's speech recognition in the spoken language, never one of the
// machine translations it also offers.
func pickAutoCaptions(tracks map[string]json.RawMessage, lang string) string {
	keys := sortedKeys(tracks)
	for _, k := range keys {
		if strings.HasSuffix(k, "-orig") {
			return k
		}
	}
	if _, ok := tracks[lang]; ok && lang != "" {
		return lang
	}
	return ""
}

func sortedKeys(m map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		if k != "live_chat" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	return keys
}

func fetchCaptions(ctx context.Context, dir, src, flag, track string) (string, error) {
	if _, err := run(ctx, "yt-dlp", "--skip-download", "--no-warnings", flag,
		"--sub-langs", "^"+regexp.QuoteMeta(track)+"$", "--sub-format", "vtt",
		"-o", filepath.Join(dir, "captions"), "--", src); err != nil {
		return "", err
	}
	files, _ := filepath.Glob(filepath.Join(dir, "captions*.vtt"))
	if len(files) == 0 {
		return "", errors.New("yt-dlp wrote no captions file")
	}
	data, err := os.ReadFile(files[0])
	if err != nil {
		return "", err
	}
	return paragraphs(vttText(string(data))), nil
}

func (a *app) whisper(ctx context.Context, dir, src string) (string, error) {
	if _, err := run(ctx, "yt-dlp", "--no-warnings", "-f", "bestaudio/best",
		"-o", filepath.Join(dir, "audio.%(ext)s"), "--", src); err != nil {
		return "", err
	}
	files, _ := filepath.Glob(filepath.Join(dir, "audio.*"))
	if len(files) == 0 {
		return "", errors.New("yt-dlp wrote no audio file")
	}
	wav := filepath.Join(dir, "speech.wav")
	if _, err := run(ctx, "ffmpeg", "-nostdin", "-loglevel", "error", "-i", files[0],
		"-vn", "-ac", "1", "-ar", "16000", "-c:a", "pcm_s16le", wav); err != nil {
		return "", err
	}
	os.Remove(files[0])
	outBase := filepath.Join(dir, "transcript")
	if _, err := run(ctx, "whisper-cli", "-m", a.model, "-f", wav, "-l", "auto",
		"-t", a.threads, "-otxt", "-of", outBase, "-np"); err != nil {
		return "", err
	}
	data, err := os.ReadFile(outBase + ".txt")
	if err != nil {
		return "", err
	}
	text := paragraphs(string(data))
	if text == "" {
		return "", errors.New("whisper heard no speech")
	}
	return text, nil
}

// run returns the command's stdout, or an error carrying the last line it printed to stderr.
func run(ctx context.Context, name string, args ...string) ([]byte, error) {
	var stderr bytes.Buffer
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err == nil {
		return out, nil
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%s: timed out", name)
	}
	lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
	last := strings.TrimSpace(lines[len(lines)-1])
	if len(last) > 300 {
		last = last[:300]
	}
	if last == "" {
		last = err.Error()
	}
	return nil, fmt.Errorf("%s: %s", name, last)
}

var vttTag = regexp.MustCompile(`<[^>]*>`)

// vttText keeps only the spoken words of a WebVTT file. YouTube's auto captions repeat each line
// in the next cue, so a line equal to the one before it is dropped.
func vttText(vtt string) string {
	lines := strings.Split(strings.ReplaceAll(vtt, "\r\n", "\n"), "\n")
	var out []string
	last := ""
	for i, line := range lines {
		line = strings.TrimSpace(line)
		nextIsTiming := i+1 < len(lines) && strings.Contains(lines[i+1], "-->")
		if line == "" || nextIsTiming || strings.Contains(line, "-->") || strings.HasPrefix(line, "WEBVTT") ||
			strings.HasPrefix(line, "Kind:") || strings.HasPrefix(line, "Language:") || strings.HasPrefix(line, "NOTE") {
			continue
		}
		text := strings.Join(strings.Fields(html.UnescapeString(vttTag.ReplaceAllString(line, ""))), " ")
		if text == "" || text == last {
			continue
		}
		out = append(out, text)
		last = text
	}
	return strings.Join(out, " ")
}

// paragraphs rewraps text into paragraphs of a few sentences, split by blank lines. Text without
// punctuation (auto captions) is split at word boundaries instead.
func paragraphs(text string) string {
	var paras []string
	var b strings.Builder
	for _, w := range strings.Fields(text) {
		if b.Len() > 0 {
			b.WriteByte(' ')
		}
		b.WriteString(w)
		sentenceEnd := strings.HasSuffix(w, ".") || strings.HasSuffix(w, "?") || strings.HasSuffix(w, "!")
		if (sentenceEnd && b.Len() >= 500) || b.Len() >= 1000 {
			paras = append(paras, b.String())
			b.Reset()
		}
	}
	if b.Len() > 0 {
		paras = append(paras, b.String())
	}
	return strings.Join(paras, "\n\n")
}

// HTTP

func (a *app) handleSubmit(w http.ResponseWriter, r *http.Request) {
	var req struct {
		URL string `json:"url"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&req); err != nil {
		http.Error(w, "expected JSON {\"url\": \"...\"}", http.StatusBadRequest)
		return
	}
	id, ok := videoID(req.URL)
	if !ok {
		http.Error(w, "not a link to a YouTube video", http.StatusBadRequest)
		return
	}
	j, err := a.submit(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
		return
	}
	writeJSON(w, j)
}

func (a *app) handleJob(w http.ResponseWriter, r *http.Request) {
	j, ok := a.get(r.PathValue("id"))
	if !ok {
		http.NotFound(w, r)
		return
	}
	writeJSON(w, j)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

func (a *app) handlePage(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	id, plain := strings.CutSuffix(file, ".txt")
	j, ok := a.get(id)
	if !ok {
		http.NotFound(w, r)
		return
	}
	if plain {
		if j.Status != "done" {
			http.Error(w, "not ready: "+j.Status+" "+j.Error, http.StatusConflict)
			return
		}
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		fmt.Fprintln(w, j.Text)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := pageTmpl.Execute(w, pageData{Job: j, Paragraphs: strings.Split(j.Text, "\n\n")}); err != nil {
		log.Printf("page %s: %v", id, err)
	}
}

type pageData struct {
	Job
	Paragraphs []string
}

var pageTmpl = template.Must(template.New("page").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
{{if ne .Status "done"}}{{if ne .Status "error"}}<meta http-equiv="refresh" content="5">{{end}}{{end}}
<title>{{if .Title}}{{.Title}}{{else}}{{.ID}}{{end}} · transcript</title>
<style>
  :root { color-scheme: dark; }
  * { box-sizing: border-box; }
  body { margin: 0; min-height: 100vh; padding: 32px 16px; color: #fef9c3;
         font: 17px/1.7 system-ui, -apple-system, "Segoe UI", sans-serif;
         background: radial-gradient(ellipse at center, #1a1a1a 0%, #0f0f0f 40%, #000 100%) fixed; }
  main { max-width: 760px; margin: 0 auto; padding: 32px; background: rgba(0,0,0,.9);
         border: 1px solid rgba(202,138,4,.3); border-radius: 16px;
         box-shadow: 0 0 0 1px rgba(202,138,4,.5), 0 25px 50px -12px rgba(0,0,0,.8); }
  .brand { margin: 0 0 12px; color: #ca8a04; font-size: 13px; letter-spacing: .08em; text-transform: uppercase; }
  h1 { margin: 0 0 8px; color: #facc15; font-size: 26px; line-height: 1.3; }
  .meta { margin: 0 0 24px; color: #a3a3a3; font-size: 14px; }
  .meta a { color: #eab308; }
  .actions { display: flex; gap: 12px; margin-bottom: 28px; }
  button, .actions a { font: 600 14px system-ui, sans-serif; padding: 9px 18px; border-radius: 6px;
         cursor: pointer; text-decoration: none; }
  button { background: #ca8a04; color: #000; border: 1px solid #eab308; }
  button:hover { background: #eab308; }
  .actions a { background: #000; color: #facc15; border: 1px solid rgba(202,138,4,.5); }
  #text p { margin: 0 0 1.1em; }
  .status { color: #facc15; }
  .error { color: #fca5a5; }
  @media (max-width: 600px) { main { padding: 20px; } h1 { font-size: 22px; } }
</style>
</head>
<body>
<main>
  <p class="brand">v-transcribe</p>
  <h1>{{if .Title}}{{.Title}}{{else}}{{.ID}}{{end}}</h1>
  <p class="meta">{{if .Channel}}{{.Channel}} · {{end}}{{if .Method}}{{.Method}}{{if .Language}} ({{.Language}}){{end}} · {{end}}<a href="{{.URL}}" target="_blank" rel="noopener">Open on YouTube</a></p>
  {{if eq .Status "done"}}
  <div class="actions"><button id="copy" type="button">Copy</button><a href="/t/{{.ID}}.txt">Plain text</a></div>
  <article id="text">{{range .Paragraphs}}<p>{{.}}</p>{{end}}</article>
  <script>
    document.getElementById('copy').onclick = function () {
      var range = document.createRange();
      range.selectNodeContents(document.getElementById('text'));
      var sel = getSelection();
      sel.removeAllRanges();
      sel.addRange(range);
      document.execCommand('copy');
      sel.removeAllRanges();
      this.textContent = 'Copied';
    };
  </script>
  {{else if eq .Status "error"}}
  <p class="error">Failed: {{.Error}}</p>
  {{else}}
  <p class="status">{{if eq .Status "queued"}}Waiting in the queue…{{else}}Transcribing…{{end}} This page refreshes on its own.</p>
  {{end}}
</main>
</body>
</html>
`))
