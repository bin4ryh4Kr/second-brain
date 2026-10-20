package api_test

// End-to-end tests: real vault, index, brain, agents and HTTP API, with a
// fake Ollama and a fake RSS feed. Run with -race.

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"hash/fnv"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/secondbrain/server/internal/agents"
	"github.com/secondbrain/server/internal/ai"
	"github.com/secondbrain/server/internal/api"
	"github.com/secondbrain/server/internal/brain"
	"github.com/secondbrain/server/internal/index"
	"github.com/secondbrain/server/internal/vault"
	"github.com/secondbrain/server/internal/webui"
)

const token = "test-token"

// fakeOllama embeds text as a bag-of-words hash vector (so similar words give
// similar vectors) and "chats" by echoing what it was asked. "vision" can see
// images; "embed2" is a second embedding model whose vectors have the same
// size as "embed" but live in a different space (the words are rotated).
func fakeOllama(t *testing.T, chatCalls *int, mu *sync.Mutex, chatModels *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags":
			fmt.Fprint(w, `{"models":[{"name":"chat:latest","size":2500000000,"details":{"family":"qwen3"}},`+
				`{"name":"vision:latest"},{"name":"embed:latest"},{"name":"embed2:latest"}]}`)
		case "/api/show":
			var in struct{ Model string }
			json.NewDecoder(r.Body).Decode(&in)
			caps := map[string]string{"chat": `["completion","tools"]`, "vision": `["completion","vision"]`,
				"embed": `["embedding"]`, "embed2": `["embedding"]`}[strings.TrimSuffix(in.Model, ":latest")]
			if caps == "" {
				http.Error(w, `{"error":"model not found"}`, http.StatusNotFound)
				return
			}
			fmt.Fprintf(w, `{"capabilities":%s}`, caps)
		case "/api/embed":
			var in struct {
				Model string
				Input []string
			}
			json.NewDecoder(r.Body).Decode(&in)
			shift := uint32(0)
			if in.Model == "embed2" {
				shift = 17
			}
			vecs := make([][]float32, len(in.Input))
			for i, text := range in.Input {
				v := make([]float32, 64)
				for _, word := range strings.Fields(strings.ToLower(text)) {
					h := fnv.New32a()
					h.Write([]byte(strings.Trim(word, ".,:;!?")))
					v[(h.Sum32()+shift)%64]++
				}
				vecs[i] = v
			}
			json.NewEncoder(w).Encode(map[string]any{"embeddings": vecs})
		case "/api/chat":
			var in struct {
				Model    string
				Messages []ai.Message
			}
			json.NewDecoder(r.Body).Decode(&in)
			mu.Lock()
			*chatCalls++
			*chatModels = append(*chatModels, in.Model)
			mu.Unlock()
			// Background jobs get canned answers in the shape they ask for.
			if reply := canned(in.Messages[0].Content); reply != "" {
				json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": reply}, "done": false})
				json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": ""}, "done": true})
				return
			}
			last := in.Messages[len(in.Messages)-1].Content
			if len(in.Messages[len(in.Messages)-1].Images) > 0 {
				last = "I see a red bicycle. Text in image: SALE"
			}
			if len(last) > 40 {
				last = last[:40]
			}
			for _, part := range []string{"## Answer\n", "Echo: ", strings.ReplaceAll(last, "\n", " ")} {
				json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": part}, "done": false})
			}
			json.NewEncoder(w).Encode(map[string]any{"message": map[string]string{"content": ""}, "done": true})
		default:
			http.NotFound(w, r)
		}
	}))
}

func canned(system string) string {
	switch {
	case strings.Contains(system, "You file notes"):
		return "Sure! ```json\n{\"folder\": \"Clients\", \"tags\": [\"Acme\", \"#Invoice\", \"inbox\"], \"title\": \"Acme invoice\"}\n```"
	case strings.Contains(system, "triage the user's business email"):
		return "## Summary\nJane asks if Thursday works for the quote.\n## Action items\n- [ ] Confirm Thursday\n## Needs reply\nyes, she asked a question"
	case strings.Contains(system, "You summarize documents"):
		return "## TL;DR\nA document about salon pricing.\n## Key points\n- Prices rose 5%\n## Worth remembering\nNone"
	case strings.Contains(system, "email replies"):
		return "Hi Jane,\n\nThursday works. I'll send the quote by noon."
	}
	return ""
}

func fakeFeed(t *testing.T) *httptest.Server {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/rss":
			fmt.Fprintf(w, `<?xml version="1.0"?><rss version="2.0"><channel><title>Salon News</title>
<item><title>Salons adopt AI booking</title><link>%[1]s/a1</link><description>Booking</description><pubDate>Sat, 17 Oct 2026 10:00:00 +0000</pubDate></item>
<item><title>Salons adopt AI booking!</title><link>%[1]s/a1-dupe</link><description>Same story, other feed</description><pubDate>Sat, 17 Oct 2026 09:00:00 +0000</pubDate></item>
<item><title>Paywalled scoop</title><link>%[1]s/paywall</link><description>Short.</description><pubDate>Fri, 16 Oct 2026 10:00:00 +0000</pubDate></item>
</channel></rss>`, srv.URL)
		case "/a1":
			fmt.Fprint(w, `<html><body><article><p>`+strings.Repeat("Salons across the country are adopting AI booking assistants to cut no-shows and fill gaps. ", 12)+`</p></article></body></html>`)
		default:
			w.WriteHeader(http.StatusForbidden) // paywall: no article text
		}
	}))
	return srv
}

type env struct {
	t          *testing.T
	srv        *httptest.Server
	b          *brain.Brain
	runner     *agents.Runner
	chats      *int
	mu         *sync.Mutex
	chatModels *[]string // model of every /api/chat call, in order
}

func setup(t *testing.T) *env { return setupWith(t, nil) }

// setupWith lets a test configure the brain before its workers start.
func setupWith(t *testing.T, configure func(*brain.Brain)) *env {
	t.Helper()
	var chats int
	var chatModels []string
	mu := &sync.Mutex{}
	ollama := fakeOllama(t, &chats, mu, &chatModels)
	t.Cleanup(ollama.Close)

	v, err := vault.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ix, err := index.Open(filepath.Join(v.Root, ".brain", "index.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ix.Close() })
	b := brain.New(v, ix, ai.New(ollama.URL, "chat", "embed"))
	if err := agents.Seed(b); err != nil {
		t.Fatal(err)
	}
	if configure != nil {
		configure(b)
	}
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	b.Start(ctx)
	runner := agents.NewRunner(b) // scheduler not started: tests trigger runs
	srv := httptest.NewServer((&api.Server{B: b, Agents: runner, Token: token, Web: webui.Handler()}).Handler())
	t.Cleanup(srv.Close)
	return &env{t: t, srv: srv, b: b, runner: runner, chats: &chats, mu: mu, chatModels: &chatModels}
}

func (e *env) do(method, path string, body any, out any) int {
	e.t.Helper()
	var rd io.Reader
	if body != nil {
		data, _ := json.Marshal(body)
		rd = strings.NewReader(string(data))
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, rd)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	if out != nil {
		json.NewDecoder(resp.Body).Decode(out)
	}
	return resp.StatusCode
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if cond() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestAuthAndPathSafety(t *testing.T) {
	e := setup(t)
	resp, _ := http.Get(e.srv.URL + "/api/notes")
	if resp.StatusCode != 401 {
		t.Fatalf("no token: got %d", resp.StatusCode)
	}
	resp, _ = http.Get(e.srv.URL + "/api/health")
	if resp.StatusCode != 200 {
		t.Fatalf("health should be open: %d", resp.StatusCode)
	}
	for _, p := range []string{"/api/notes/..%2F..%2Fetc%2Fpasswd", "/api/notes/.brain%2Findex.db", "/api/notes/x.txt"} {
		if code := e.do("GET", p, nil, nil); code != 400 && code != 404 {
			t.Errorf("%s: got %d", p, code)
		}
	}
	if code := e.do("PUT", "/api/notes/../../escape.md", map[string]string{"body": "x"}, nil); code == 200 {
		if _, err := os.Stat(filepath.Join(filepath.Dir(filepath.Dir(e.b.Vault.Root)), "escape.md")); err == nil {
			t.Fatal("wrote outside the vault")
		}
	}
}

func TestSeedStartsPausedAndClean(t *testing.T) {
	e := setup(t)
	var list []agents.Info
	e.do("GET", "/api/agents", nil, &list)
	if len(list) != 3 {
		t.Fatalf("want 3 seeded agents, got %d", len(list))
	}
	for _, a := range list {
		if a.Enabled || a.Error != "" {
			t.Errorf("%s: enabled=%v error=%q — seeded agents must start paused and valid", a.Name, a.Enabled, a.Error)
		}
	}
	var d brain.Dashboard
	e.do("GET", "/api/dashboard", nil, &d)
	if d.Stats.Notes != 4 || len(d.Runs) != 0 || len(d.Feed) != 0 {
		t.Fatalf("fresh vault should have only 4 starter notes and no runs: %+v", d.Stats)
	}
	if len(d.Tasks) != 3 {
		t.Fatalf("want 3 getting-started tasks, got %d", len(d.Tasks))
	}
}

func TestNotesLinksSearchChat(t *testing.T) {
	e := setup(t)
	put := func(path, title, body string) {
		if code := e.do("PUT", "/api/notes/"+path, map[string]any{"title": title, "body": body}, nil); code != 200 {
			t.Fatalf("PUT %s: %d", path, code)
		}
	}
	put("projects/Salon Webinar.md", "Salon Webinar", "Plan a webinar teaching salon owners AI booking. See [[Pricing Ideas]].\n- [ ] book the venue")
	put("Pricing Ideas.md", "Pricing Ideas", "Tiered pricing for 😀 salons — unicode safe. "+strings.Repeat("é", 2000))

	var nr struct {
		Note      vault.Note
		Backlinks []index.Summary
	}
	e.do("GET", "/api/notes/Pricing%20Ideas.md", nil, &nr)
	if len(nr.Backlinks) != 1 || nr.Backlinks[0].Path != "projects/Salon Webinar.md" {
		t.Fatalf("backlinks: %+v", nr.Backlinks)
	}
	var res map[string]string
	if e.do("GET", "/api/resolve?name=salon%20webinar", nil, &res); res["path"] != "projects/Salon Webinar.md" {
		t.Fatalf("resolve: %v", res)
	}

	waitFor(t, "embeddings", func() bool { return e.b.PendingEmbeds() == 0 && e.b.EmbeddedChunks() >= 6 })
	var hits []index.Hit
	e.do("GET", "/api/search?q=webinar%20for%20salon%20owners", nil, &hits)
	if len(hits) == 0 || hits[0].Path != "projects/Salon Webinar.md" {
		t.Fatalf("search: %+v", hits)
	}

	// Chat streams NDJSON deltas, then a done event with sources.
	data, _ := json.Marshal(map[string]any{"messages": []ai.Message{{Role: "user", Content: "What is my salon webinar plan?"}}, "save": true})
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/chat", strings.NewReader(string(data)))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var deltas int
	var done struct {
		Done    bool
		Answer  string
		Sources []brain.Source
		Saved   string
	}
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		var ev map[string]json.RawMessage
		json.Unmarshal(sc.Bytes(), &ev)
		if _, ok := ev["delta"]; ok {
			deltas++
		}
		if _, ok := ev["done"]; ok {
			json.Unmarshal(sc.Bytes(), &done)
		}
	}
	if deltas < 2 || !done.Done || !strings.Contains(done.Answer, "Echo:") || done.Saved == "" {
		t.Fatalf("chat: deltas=%d done=%+v", deltas, done)
	}
	found := false
	for _, s := range done.Sources {
		found = found || s.Path == "projects/Salon Webinar.md"
	}
	if !found {
		t.Fatalf("chat sources missing the webinar note: %+v", done.Sources)
	}

	// Ticking the task updates the file and the dashboard.
	if code := e.do("POST", "/api/tasks/complete", map[string]string{"path": "projects/Salon Webinar.md", "text": "book the venue"}, nil); code != 204 {
		t.Fatalf("complete task: %d", code)
	}
	raw, _ := os.ReadFile(filepath.Join(e.b.Vault.Root, "projects", "Salon Webinar.md"))
	if !strings.Contains(string(raw), "- [x] book the venue") {
		t.Fatalf("task not ticked:\n%s", raw)
	}
}

func TestExternalEditsAreSynced(t *testing.T) {
	e := setup(t)
	path := filepath.Join(e.b.Vault.Root, "From Obsidian.md")
	os.WriteFile(path, []byte("# Zanzibarquux\nwritten outside the app"), 0o644)
	e.do("POST", "/api/sync", nil, nil)
	var hits []index.Hit
	e.do("GET", "/api/search?q=zanzibarquux", nil, &hits)
	if len(hits) == 0 {
		t.Fatal("external file not indexed after sync")
	}
	os.Remove(path)
	e.do("POST", "/api/sync", nil, nil)
	e.do("GET", "/api/search?q=zanzibarquux", nil, &hits)
	if len(hits) != 0 {
		t.Fatalf("deleted file still indexed: %+v", hits)
	}
}

func TestAgentsEndToEnd(t *testing.T) {
	e := setup(t)
	feed := fakeFeed(t)
	defer feed.Close()

	// Enable Oracle with the fake feed, as the apps' agent editors do.
	var nr struct{ Note vault.Note }
	e.do("GET", "/api/notes/agents/Oracle.md", nil, &nr)
	nr.Note.Meta["enabled"] = true
	// The second feed is blocked (403), like a site that refuses bots.
	nr.Note.Meta["sources"] = []string{feed.URL + "/rss", feed.URL + "/blocked"}
	if code := e.do("PUT", "/api/notes/agents/Oracle.md", map[string]any{"title": nr.Note.Title, "tags": nr.Note.Tags, "body": nr.Note.Body, "meta": nr.Note.Meta}, nil); code != 200 {
		t.Fatalf("save agent: %d", code)
	}

	run := func(name string) index.Run {
		t.Helper()
		before := len(mustRuns(e, name))
		if code := e.do("POST", "/api/agents/run", map[string]string{"agent": name}, nil); code != 202 {
			t.Fatalf("run %s: %d", name, code)
		}
		var last index.Run
		waitFor(t, name+" run", func() bool {
			runs := mustRuns(e, name)
			if len(runs) > before && runs[0].Status != "running" && runs[0].Status != "queued" {
				last = runs[0]
				return true
			}
			return false
		})
		return last
	}

	r := run("Oracle")
	if r.Status != "ok" || len(r.Outputs) != 2 {
		t.Fatalf("oracle run: %+v (want 2 notes: the story once, plus the paywalled link)", r)
	}
	if !strings.Contains(r.Message, "1 of 2 feeds failed") || !strings.Contains(r.Message, "403") {
		t.Fatalf("a failing feed must be reported even when others work: %q", r.Message)
	}
	var feedNotes []index.Summary
	e.do("GET", "/api/notes?prefix=feed/", nil, &feedNotes)
	var full, headline string
	for _, n := range feedNotes {
		raw, _ := os.ReadFile(filepath.Join(e.b.Vault.Root, filepath.FromSlash(n.Path)))
		if strings.Contains(n.Title, "Paywalled") {
			headline = string(raw)
		} else {
			full = string(raw)
		}
	}
	if !strings.Contains(full, "Echo:") || !strings.Contains(full, "source_url:") {
		t.Fatalf("full-article note missing AI summary or source:\n%s", full)
	}
	if strings.Contains(headline, "Echo:") || !strings.Contains(headline, "headline only") {
		t.Fatalf("headline-only item must not get an AI summary:\n%s", headline)
	}

	// Second run: everything already seen, nothing new written.
	if r := run("Oracle"); r.Status != "ok" || len(r.Outputs) != 0 || !strings.Contains(r.Message, "no new articles") {
		t.Fatalf("second oracle run should find nothing new, and say so: %+v", r)
	}

	// Paused agents still run on demand; Muse writes ideas, the prompt agent a report.
	if r := run("Muse"); r.Status != "ok" || len(r.Outputs) != 1 || !strings.HasPrefix(r.Outputs[0], "ideas/") {
		t.Fatalf("muse: %+v", r)
	}
	if r := run("Weekly Growth Brief"); r.Status != "ok" || len(r.Outputs) != 1 || !strings.HasPrefix(r.Outputs[0], "reports/") {
		t.Fatalf("prompt agent: %+v", r)
	}

	// Agent output must not add tasks to the to-do list.
	var d brain.Dashboard
	e.do("GET", "/api/dashboard", nil, &d)
	for _, task := range d.Tasks {
		if !strings.HasPrefix(task.Path, "Welcome") {
			t.Errorf("agent note leaked a task: %+v", task)
		}
	}
}

func mustRuns(e *env, agent string) []index.Run {
	var runs []index.Run
	e.do("GET", "/api/runs?agent="+strings.ReplaceAll("agents/"+agent+".md", " ", "%20"), nil, &runs)
	return runs
}

func TestConcurrentWrites(t *testing.T) {
	e := setup(t)
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(2)
		go func(i int) {
			defer wg.Done()
			e.do("PUT", "/api/notes/shared.md", map[string]string{"title": "Shared", "body": fmt.Sprintf("version %d", i)}, nil)
		}(i)
		go func(i int) {
			defer wg.Done()
			e.do("POST", "/api/capture", map[string]string{"text": fmt.Sprintf("capture %d", i)}, nil)
		}(i)
	}
	wg.Wait()
	var notes []index.Summary
	e.do("GET", "/api/notes?prefix=inbox/", nil, &notes)
	if len(notes) != 20 {
		t.Fatalf("want 20 distinct captures, got %d", len(notes))
	}
	raw, err := os.ReadFile(filepath.Join(e.b.Vault.Root, "shared.md"))
	if err != nil || !strings.Contains(string(raw), "version") {
		t.Fatalf("shared note corrupted: %v %q", err, raw)
	}
	leftovers, _ := filepath.Glob(filepath.Join(e.b.Vault.Root, ".tmp-*"))
	if len(leftovers) != 0 {
		t.Fatalf("temp files left behind: %v", leftovers)
	}
}
