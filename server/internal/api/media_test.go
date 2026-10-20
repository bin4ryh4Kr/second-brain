package api_test

import (
	"bufio"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/secondbrain/server/internal/ai"
	"github.com/secondbrain/server/internal/audio"
	"github.com/secondbrain/server/internal/brain"
	"github.com/secondbrain/server/internal/index"
	"github.com/secondbrain/server/internal/vault"
)

// A 1×1 PNG: small, but a real image file.
var tinyPNG, _ = base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")

func (e *env) note(path string) *vault.Note {
	e.t.Helper()
	var nr struct{ Note vault.Note }
	if code := e.do("GET", "/api/notes/"+strings.ReplaceAll(path, " ", "%20"), nil, &nr); code != 200 {
		e.t.Fatalf("GET %s: %d", path, code)
	}
	return &nr.Note
}

func (e *env) chatModelsUsed() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]string(nil), *e.chatModels...)
}

// chat posts one conversation and returns the final event.
func (e *env) chat(msgs []ai.Message) map[string]any {
	e.t.Helper()
	data, _ := json.Marshal(map[string]any{"messages": msgs})
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/chat", strings.NewReader(string(data)))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		e.t.Fatal(err)
	}
	defer resp.Body.Close()
	var last map[string]any
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		last = nil
		json.Unmarshal(sc.Bytes(), &last)
	}
	return last
}

func TestEmbeddingModelSwitchReembeds(t *testing.T) {
	e := setup(t)
	e.do("PUT", "/api/notes/Bike Shop.md", map[string]any{"title": "Bike Shop", "body": "Notes about the bicycle repair shop on Main Street."}, nil)
	waitFor(t, "first embeddings", func() bool { return e.b.PendingEmbeds() == 0 && e.b.EmbeddedChunks() >= 5 })
	before := e.b.EmbeddedChunks()

	// Same vector size, different space: old vectors must not be compared.
	e.b.AI.SetModels("", "", "embed2")
	if n := e.b.EmbeddedChunks(); n != 0 {
		t.Fatalf("after switching models, %d chunks still count as embedded", n)
	}
	e.b.Sync() // what the 30-second rescan does
	waitFor(t, "re-embedding with embed2", func() bool { return e.b.PendingEmbeds() == 0 && e.b.EmbeddedChunks() == before })

	var hits []index.Hit
	e.do("GET", "/api/search?q=bicycle%20repair", nil, &hits)
	if len(hits) == 0 || hits[0].Path != "Bike Shop.md" {
		t.Fatalf("search after re-embed: %+v", hits)
	}
}

func TestModelsAPI(t *testing.T) {
	e := setup(t)
	var m struct {
		ChatModel, VisionModel, VisionActive, EmbedModel string `json:",omitempty"`
		Models                                           []ai.ModelInfo
	}
	type resp = struct {
		ChatModel    string         `json:"chat_model"`
		VisionModel  string         `json:"vision_model"`
		VisionActive string         `json:"vision_active"`
		EmbedModel   string         `json:"embed_model"`
		Models       []ai.ModelInfo `json:"models"`
	}
	_ = m
	var r resp
	if code := e.do("GET", "/api/models", nil, &r); code != 200 {
		t.Fatalf("GET /api/models: %d", code)
	}
	if len(r.Models) != 4 || r.ChatModel != "chat" || r.VisionActive != "" {
		t.Fatalf("models: %+v", r)
	}
	if v, _ := ai.Installed(r.Models, "vision"); !v.Can("vision") {
		t.Fatalf("vision capability missing: %+v", r.Models)
	}

	for _, bad := range []map[string]string{{"chat_model": "embed"}, {"chat_model": "missing"}, {"vision_model": "chat"}} {
		if code := e.do("PUT", "/api/models", bad, nil); code != 400 {
			t.Errorf("PUT %v: want 400, got %d", bad, code)
		}
	}
	if code := e.do("PUT", "/api/models", map[string]string{"vision_model": "vision"}, &r); code != 200 || r.VisionActive != "vision" || r.ChatModel != "chat" {
		t.Fatalf("set vision: %d %+v", code, r)
	}
	saved, err := os.ReadFile(filepath.Join(e.b.Vault.Root, ".brain", "settings.json"))
	if err != nil || !strings.Contains(string(saved), `"vision_model": "vision"`) {
		t.Fatalf("settings not saved: %s %v", saved, err)
	}
	var d brain.Dashboard
	if e.do("GET", "/api/dashboard", nil, &d); d.AI.VisionModel != "vision" {
		t.Fatalf("dashboard should report the vision model right away: %+v", d.AI)
	}
}

func TestImageCaptureAndChat(t *testing.T) {
	e := setup(t)
	// No vision model yet: image chat fails clearly, text chat still works.
	img := base64.StdEncoding.EncodeToString(tinyPNG)
	if ev := e.chat([]ai.Message{{Role: "user", Content: "what is this?", Images: []string{img}}}); !strings.Contains(ev["error"].(string), "vision model") {
		t.Fatalf("want a no-vision-model error, got %v", ev)
	}
	e.do("PUT", "/api/models", map[string]string{"vision_model": "vision"}, nil)

	var n vault.Note
	code := e.do("POST", "/api/capture", map[string]any{"source": "test",
		"attachments": []map[string]any{{"name": "street.png", "type": "image/png", "data": tinyPNG}}}, &n)
	if code != 201 {
		t.Fatalf("capture: %d", code)
	}
	if !strings.HasPrefix(n.Title, "Photo ") || !strings.Contains(n.Body, "![[attachments/") || !strings.Contains(n.Body, "⏳ Describing") {
		t.Fatalf("capture note: %q / %q", n.Title, n.Body)
	}
	var described *vault.Note
	waitFor(t, "image description", func() bool {
		described = e.note(n.Path)
		return strings.Contains(described.Body, "**Image description**")
	})
	if !strings.Contains(described.Body, "red bicycle") || strings.Contains(described.Body, "⏳") {
		t.Fatalf("description not filled in: %q", described.Body)
	}
	// The description is the first model call after capture (inbox triage
	// follows it, on the chat model).
	if got := e.chatModelsUsed(); len(got) == 0 || got[0] != "vision" {
		t.Fatalf("description should use the vision model, used %v", got)
	}

	// The stored image is served back, and only files inside the vault are.
	att := n.Meta["attachments"].([]any)[0].(string)
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/files/"+strings.ReplaceAll(att, " ", "%20"), nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/png" || string(body) != string(tinyPNG) {
		t.Fatalf("GET file: %d %s (%d bytes)", resp.StatusCode, resp.Header.Get("Content-Type"), len(body))
	}
	for _, p := range []string{"/api/files/..%2F..%2Fetc%2Fpasswd", "/api/files/.brain%2Findex.db", "/api/files/Welcome.md", "/api/files/attachments%2Fnope.png"} {
		if code := e.do("GET", p, nil, nil); code != 400 && code != 404 {
			t.Errorf("%s: got %d", p, code)
		}
	}
	if code := e.do("POST", "/api/capture", map[string]any{"attachments": []map[string]any{{"name": "evil.html", "data": []byte("<script>")}}}, nil); code != 400 {
		t.Errorf("html attachment: want 400, got %d", code)
	}

	// Chat routes image turns to the vision model and text turns to the chat model.
	if ev := e.chat([]ai.Message{{Role: "user", Images: []string{img}}}); ev["done"] != true {
		t.Fatalf("image chat: %v", ev)
	}
	e.chat([]ai.Message{{Role: "user", Content: "thanks"}})
	got := e.chatModelsUsed()
	if got[len(got)-2] != "vision" || got[len(got)-1] != "chat" {
		t.Fatalf("models used: %v", got)
	}
}

// fakeTool writes an executable shell script for tests.
func fakeTool(t *testing.T, name, script string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAudioCapture(t *testing.T) {
	model := filepath.Join(t.TempDir(), "ggml-test.bin")
	os.WriteFile(model, []byte("model"), 0o644)
	// ffmpeg's last argument is the output file; whisper prints the transcript.
	ffmpeg := fakeTool(t, "ffmpeg", `for a; do out="$a"; done; printf 'RIFF' > "$out"`)
	whisper := fakeTool(t, "whisper-cli", `printf ' Call the supplier about Q4 pricing.\n [BLANK_AUDIO]\n And book the venue.\n'`)
	e := setupWith(t, func(b *brain.Brain) { b.Audio = audio.New(whisper, model, ffmpeg, "auto") })

	var d brain.Dashboard
	if e.do("GET", "/api/dashboard", nil, &d); !d.AI.Audio {
		t.Fatalf("audio should be available: %+v", d.AI)
	}
	var n vault.Note
	if code := e.do("POST", "/api/capture", map[string]any{"attachments": []map[string]any{{"name": "memo.m4a", "type": "audio/mp4", "data": []byte("fake audio")}}}, &n); code != 201 {
		t.Fatalf("capture: %d", code)
	}
	var done *vault.Note
	waitFor(t, "transcript", func() bool {
		done = e.note(n.Path)
		return strings.Contains(done.Body, "**Transcript**")
	})
	if !strings.Contains(done.Body, "Call the supplier about Q4 pricing. And book the venue.") || strings.Contains(done.Body, "BLANK_AUDIO") {
		t.Fatalf("transcript: %q", done.Body)
	}
	if done.Title != "Call the supplier about Q4 pricing. And book the venue." {
		t.Fatalf("voice memo should be titled from its transcript, got %q", done.Title)
	}
}

func TestAudioCaptureWithoutWhisper(t *testing.T) {
	e := setup(t)
	var n vault.Note
	e.do("POST", "/api/capture", map[string]any{"text": "meeting recap", "attachments": []map[string]any{{"name": "memo.ogg", "data": []byte("x")}}}, &n)
	waitFor(t, "failure note", func() bool { return strings.Contains(e.note(n.Path).Body, "⚠️ No transcript") })
	if got := e.note(n.Path); got.Title != "meeting recap" || !strings.Contains(got.Body, "BRAIN_WHISPER_MODEL") {
		t.Fatalf("should keep the typed title and say how to enable audio: %q %q", got.Title, got.Body)
	}
}
