package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestVideoID(t *testing.T) {
	const id = "dQw4w9WgXcQ"
	ok := []string{
		"https://www.youtube.com/watch?v=" + id,
		"https://www.youtube.com/watch?v=" + id + "&t=42s&list=PL123",
		"  https://youtube.com/watch?v=" + id + "\n",
		"http://m.youtube.com/watch?v=" + id,
		"https://music.youtube.com/watch?v=" + id,
		"https://youtu.be/" + id,
		"https://youtu.be/" + id + "?si=abc",
		"https://www.youtube.com/shorts/" + id,
		"https://www.youtube.com/embed/" + id,
		"https://www.youtube.com/live/" + id,
		"https://WWW.YouTube.com/watch?v=" + id,
	}
	for _, u := range ok {
		if got, valid := videoID(u); !valid || got != id {
			t.Errorf("videoID(%q) = %q, %v; want %q", u, got, valid, id)
		}
	}
	bad := []string{
		"",
		"not a url",
		id,
		"-o /etc/passwd",
		"ftp://youtube.com/watch?v=" + id,
		"https://youtube.com.evil.example/watch?v=" + id,
		"https://notyoutube.com/watch?v=" + id,
		"https://evil.example/?u=youtube.com/watch?v=" + id,
		"https://www.youtube.com/watch?v=short",
		"https://www.youtube.com/watch?v=" + id + "x",
		"https://youtu.be/" + id + "/extra",
		"https://www.youtube.com/channel/UC1234567890",
		"https://www.youtube.com/playlist?list=PL123",
	}
	for _, u := range bad {
		if got, valid := videoID(u); valid {
			t.Errorf("videoID(%q) = %q, accepted; want rejected", u, got)
		}
	}
}

func TestVTTText(t *testing.T) {
	// The shape of YouTube's auto captions: each cue repeats the previous line, timing tags inline.
	vtt := `WEBVTT
Kind: captions
Language: en

00:00:00.000 --> 00:00:02.000 align:start position:0%

hello<00:00:00.500><c> there</c><00:00:01.000><c> friends</c>

00:00:02.000 --> 00:00:02.010 align:start position:0%
hello there friends


00:00:02.010 --> 00:00:04.000 align:start position:0%
hello there friends
rock &amp; roll<00:00:03.000><c> today</c>

1
00:00:04.000 --> 00:00:05.000
rock &amp; roll today
`
	want := "hello there friends rock & roll today"
	if got := vttText(vtt); got != want {
		t.Errorf("vttText = %q; want %q", got, want)
	}
}

func TestParagraphs(t *testing.T) {
	sentence := strings.Repeat("word ", 30) + "end."
	text := strings.Repeat(sentence+" ", 6)
	paras := strings.Split(paragraphs(text), "\n\n")
	if len(paras) < 2 {
		t.Fatalf("got %d paragraphs; want several", len(paras))
	}
	for _, p := range paras[:len(paras)-1] {
		if !strings.HasSuffix(p, ".") {
			t.Errorf("paragraph doesn't end at a sentence: %q", p[len(p)-20:])
		}
	}
	unpunctuated := paragraphs(strings.Repeat("word ", 1000))
	for _, p := range strings.Split(unpunctuated, "\n\n") {
		if len(p) > 1005 {
			t.Errorf("paragraph of %d chars; want at most ~1000", len(p))
		}
	}
	if paragraphs("  \n ") != "" {
		t.Error("blank text should give no paragraphs")
	}
}

func TestPickTracks(t *testing.T) {
	tracks := func(keys ...string) map[string]json.RawMessage {
		m := map[string]json.RawMessage{}
		for _, k := range keys {
			m[k] = nil
		}
		return m
	}
	cases := []struct {
		name string
		got  string
		want string
	}{
		{"own language", pickCaptions(tracks("de", "uk", "en"), "uk"), "uk"},
		{"regional variant", pickCaptions(tracks("de", "en-GB"), "en"), "en-GB"},
		{"english fallback", pickCaptions(tracks("de", "en"), ""), "en"},
		{"first otherwise", pickCaptions(tracks("live_chat", "fr", "de"), ""), "de"},
		{"none", pickCaptions(tracks("live_chat"), "en"), ""},
		{"auto original", pickAutoCaptions(tracks("en", "de", "uk", "uk-orig"), "uk"), "uk-orig"},
		{"auto language", pickAutoCaptions(tracks("en", "de"), "de"), "de"},
		{"auto never a translation", pickAutoCaptions(tracks("en", "de"), ""), ""},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("%s: got %q; want %q", c.name, c.got, c.want)
		}
	}
}

func testApp(t *testing.T, queueSize int) *app {
	t.Helper()
	dir := t.TempDir()
	a := &app{jobs: map[string]*Job{}, queue: make(chan string, queueSize), jobsDir: dir}
	return a
}

func TestSubmit(t *testing.T) {
	a := testApp(t, 1)
	j, err := a.submit("aaaaaaaaaaa")
	if err != nil || j.Status != "queued" {
		t.Fatalf("first submit: %+v, %v", j, err)
	}
	if _, err := os.Stat(filepath.Join(a.jobsDir, "aaaaaaaaaaa.json")); err != nil {
		t.Errorf("job not saved: %v", err)
	}
	if _, err := a.submit("aaaaaaaaaaa"); err != nil {
		t.Errorf("same video again should return the existing job, got %v", err)
	}
	if len(a.queue) != 1 {
		t.Errorf("same video queued twice")
	}
	if _, err := a.submit("bbbbbbbbbbb"); err != errQueueFull {
		t.Errorf("full queue: got %v; want errQueueFull", err)
	}

	<-a.queue
	a.update("aaaaaaaaaaa", func(j *Job) { j.Status, j.Error = "error", "boom" })
	if j, err := a.submit("aaaaaaaaaaa"); err != nil || j.Status != "queued" || j.Error != "" {
		t.Errorf("failed job should be retried: %+v, %v", j, err)
	}
}

func TestLoadMarksInterrupted(t *testing.T) {
	a := testApp(t, 1)
	a.jobs["aaaaaaaaaaa"] = &Job{ID: "aaaaaaaaaaa", Status: "running"}
	a.jobs["bbbbbbbbbbb"] = &Job{ID: "bbbbbbbbbbb", Status: "done", Text: "hi"}
	for _, j := range a.jobs {
		a.save(j)
	}

	b := &app{jobs: map[string]*Job{}, jobsDir: a.jobsDir}
	if err := b.load(); err != nil {
		t.Fatal(err)
	}
	if j, _ := b.get("aaaaaaaaaaa"); j.Status != "error" {
		t.Errorf("interrupted job: status %q; want error", j.Status)
	}
	if j, _ := b.get("bbbbbbbbbbb"); j.Status != "done" || j.Text != "hi" {
		t.Errorf("done job changed: %+v", j)
	}
}

func TestHTTP(t *testing.T) {
	a := testApp(t, 5)
	a.jobs["ccccccccccc"] = &Job{ID: "ccccccccccc", URL: watchURL("ccccccccccc"), Status: "done",
		Title: `<script>alert(1)</script>`, Text: "first para\n\nsecond <b>para</b>", Finished: time.Now()}
	srv := httptest.NewServer(a.routes())
	defer srv.Close()

	post := func(body string) int {
		resp, err := http.Post(srv.URL+"/job", "application/json", strings.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := post(`{"url":"https://evil.example/watch?v=dQw4w9WgXcQ"}`); code != 400 {
		t.Errorf("bad host: %d; want 400", code)
	}
	if code := post(`not json`); code != 400 {
		t.Errorf("bad body: %d; want 400", code)
	}
	if code := post(`{"url":"https://youtu.be/dQw4w9WgXcQ"}`); code != 200 {
		t.Errorf("good link: %d; want 200", code)
	}

	get := func(path string) (int, string) {
		resp, err := http.Get(srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(body)
	}
	if code, body := get("/job/dQw4w9WgXcQ"); code != 200 || !strings.Contains(body, `"queued"`) {
		t.Errorf("job status: %d %s", code, body)
	}
	if code, _ := get("/t/dQw4w9WgXcQ.txt"); code != 409 {
		t.Errorf("text of unfinished job: %d; want 409", code)
	}
	code, page := get("/t/ccccccccccc")
	if code != 200 || strings.Contains(page, "<script>alert") || !strings.Contains(page, "&lt;script&gt;") {
		t.Errorf("page must escape the title: %d", code)
	}
	if !strings.Contains(page, "<p>first para</p>") || !strings.Contains(page, "second &lt;b&gt;para") {
		t.Errorf("page paragraphs missing or unescaped")
	}
	if code, body := get("/t/ccccccccccc.txt"); code != 200 || !strings.HasPrefix(body, "first para\n\nsecond") {
		t.Errorf("plain text: %d %q", code, body)
	}
	if code, _ := get("/t/nope"); code != 404 {
		t.Errorf("unknown id: %d; want 404", code)
	}
}
