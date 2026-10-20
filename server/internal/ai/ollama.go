// Package ai talks to an Ollama server. The brain server and the Mac can
// point at different Ollama hosts (e.g. a headless server using the Mac's GPU).
package ai

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"
)

// ErrNoVision means a message carried images but no vision model is set up.
var ErrNoVision = errors.New("no vision model: install one (e.g. ollama pull qwen3-vl:4b) and pick it in Settings")

type Client struct {
	NumCtx  int    // context window; smaller is much faster on CPU-only machines
	BaseURL string // e.g. http://127.0.0.1:11434
	HTTP    *http.Client

	// Models can be switched while the server runs (PUT /api/models), so they
	// are only read through Models() and written through SetModels().
	mu          sync.RWMutex
	chatModel   string // e.g. qwen3:4b-instruct
	visionModel string // "" = use the chat model if it can see
	embedModel  string // e.g. nomic-embed-text
	agentModel  string // background writing (agents, triage, email); "" = chat model

	capsMu sync.Mutex
	caps   map[string][]string // model → capabilities, from /api/show
}

type Message struct {
	Role    string   `json:"role"` // system | user | assistant
	Content string   `json:"content"`
	Images  []string `json:"images,omitempty"` // base64 JPEG/PNG, as Ollama expects
}

// ModelInfo describes one installed Ollama model.
type ModelInfo struct {
	Name          string   `json:"name"`
	Size          int64    `json:"size"`
	Family        string   `json:"family"`
	ParameterSize string   `json:"parameter_size"`
	Capabilities  []string `json:"capabilities"` // completion, vision, embedding, tools, thinking
}

func (m ModelInfo) Can(capability string) bool {
	for _, c := range m.Capabilities {
		if c == capability {
			return true
		}
	}
	return false
}

func New(baseURL, chatModel, embedModel string) *Client {
	return &Client{
		BaseURL:    strings.TrimRight(baseURL, "/"),
		chatModel:  chatModel,
		embedModel: embedModel,
		// Generation on small machines can take minutes; callers bound it with ctx.
		HTTP: &http.Client{Timeout: 0},
		caps: map[string][]string{},
	}
}

// Models returns the configured chat, vision and embedding models.
func (c *Client) Models() (chat, vision, embed string) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.chatModel, c.visionModel, c.embedModel
}

// SetModels switches models; empty arguments leave that model unchanged,
// except vision, where "" means "use the chat model".
func (c *Client) SetModels(chat, vision, embed string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if chat != "" {
		c.chatModel = chat
	}
	if embed != "" {
		c.embedModel = embed
	}
	c.visionModel = vision
}

// SetAgentModel picks the model for background work; "" means the chat model.
func (c *Client) SetAgentModel(m string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.agentModel = m
}

// AgentModel is the model background work uses.
func (c *Client) AgentModel() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.agentModel != "" {
		return c.agentModel
	}
	return c.chatModel
}

func (c *Client) post(ctx context.Context, path string, body any) (*http.Response, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama %s: %w", path, err)
	}
	if resp.StatusCode != http.StatusOK {
		msg, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		resp.Body.Close()
		return nil, fmt.Errorf("ollama %s: %s: %s", path, resp.Status, strings.TrimSpace(string(msg)))
	}
	return resp, nil
}

func (c *Client) numCtx() int {
	if c.NumCtx > 0 {
		return c.NumCtx
	}
	return 8192
}

// Embed returns one vector per input text, embedded with the current model.
func (c *Client) Embed(ctx context.Context, texts []string) ([][]float32, error) {
	_, _, model := c.Models()
	return c.EmbedWith(ctx, model, texts)
}

// EmbedWith embeds with a specific model, so a caller that records which
// model produced the vectors can't race a concurrent model switch.
func (c *Client) EmbedWith(ctx context.Context, model string, texts []string) ([][]float32, error) {
	resp, err := c.post(ctx, "/api/embed", map[string]any{
		"model": model, "input": texts, "truncate": true,
	})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Embeddings [][]float32 `json:"embeddings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if len(out.Embeddings) != len(texts) {
		return nil, fmt.Errorf("ollama embed: got %d vectors for %d texts", len(out.Embeddings), len(texts))
	}
	return out.Embeddings, nil
}

// EmbedPrefixes returns the task prefixes an embedding model was trained
// with. nomic-embed-text needs them; most other models want none, and
// mxbai/snowflake only prefix the query.
func EmbedPrefixes(model string) (doc, query string) {
	m := strings.ToLower(model)
	switch {
	case strings.Contains(m, "nomic-embed"):
		return "search_document: ", "search_query: "
	case strings.Contains(m, "mxbai-embed"), strings.Contains(m, "snowflake-arctic-embed"):
		return "", "Represent this sentence for searching relevant passages: "
	}
	return "", ""
}

// Chat streams the reply, calling onDelta for each visible chunk, and returns
// the full text. Reasoning ("thinking") output is disabled and stripped:
// agents want answers, and small models think for a very long time.
// Conversations that carry images go to the vision model.
func (c *Client) Chat(ctx context.Context, msgs []Message, onDelta func(string)) (string, error) {
	model, _, _ := c.Models()
	return c.chat(ctx, model, msgs, 0, onDelta)
}

// chat sends msgs to model (or the vision model, if they carry images).
// maxTokens > 0 caps the reply length, which bounds how long a CPU spends.
func (c *Client) chat(ctx context.Context, model string, msgs []Message, maxTokens int, onDelta func(string)) (string, error) {
	if hasImages(msgs) {
		var err error
		if model, err = c.VisionModel(ctx); err != nil {
			return "", err
		}
	}
	opts := map[string]any{"num_ctx": c.numCtx(), "temperature": 0.4}
	if maxTokens > 0 {
		opts["num_predict"] = maxTokens
	}
	resp, err := c.post(ctx, "/api/chat", map[string]any{
		"model":    model,
		"messages": msgs,
		"stream":   true,
		"think":    false,
		"options":  opts,
		// Keep the model warm between agent runs, but free RAM eventually.
		"keep_alive": "10m",
	})
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var full strings.Builder
	filter := &thinkFilter{}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var chunk struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
			Done  bool   `json:"done"`
			Error string `json:"error"`
		}
		if err := json.Unmarshal(sc.Bytes(), &chunk); err != nil {
			continue
		}
		if chunk.Error != "" {
			return full.String(), fmt.Errorf("ollama chat: %s", chunk.Error)
		}
		if vis := filter.Feed(chunk.Message.Content); vis != "" {
			full.WriteString(vis)
			if onDelta != nil {
				onDelta(vis)
			}
		}
		if chunk.Done {
			break
		}
	}
	if err := sc.Err(); err != nil {
		return full.String(), err
	}
	return StripThink(full.String()), nil
}

// Complete is a non-streaming call for background work (agents, triage,
// email). It uses the agent model, and maxTokens > 0 caps the reply.
func (c *Client) Complete(ctx context.Context, system, prompt string, maxTokens int) (string, error) {
	return c.chat(ctx, c.AgentModel(), []Message{{Role: "system", Content: system}, {Role: "user", Content: prompt}}, maxTokens, nil)
}

func hasImages(msgs []Message) bool {
	for _, m := range msgs {
		if len(m.Images) > 0 {
			return true
		}
	}
	return false
}

// VisionModel resolves which model looks at images: the configured vision
// model, else the chat model if it can see, else ErrNoVision.
func (c *Client) VisionModel(ctx context.Context) (string, error) {
	chat, vision, _ := c.Models()
	if vision != "" {
		return vision, nil
	}
	if c.can(ctx, chat, "vision") {
		return chat, nil
	}
	return "", ErrNoVision
}

// Capabilities asks Ollama what a model can do. Results are cached: they
// only change if a model is re-pulled under the same name.
func (c *Client) Capabilities(ctx context.Context, model string) ([]string, error) {
	c.capsMu.Lock()
	cached, ok := c.caps[model]
	c.capsMu.Unlock()
	if ok {
		return cached, nil
	}
	resp, err := c.post(ctx, "/api/show", map[string]any{"model": model})
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var out struct {
		Capabilities []string `json:"capabilities"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	if out.Capabilities == nil {
		out.Capabilities = []string{}
	}
	c.capsMu.Lock()
	c.caps[model] = out.Capabilities
	c.capsMu.Unlock()
	return out.Capabilities, nil
}

func (c *Client) can(ctx context.Context, model, capability string) bool {
	caps, err := c.Capabilities(ctx, model)
	if err != nil {
		return false
	}
	return ModelInfo{Capabilities: caps}.Can(capability)
}

// List returns every installed model with its capabilities.
func (c *Client) List(ctx context.Context) ([]ModelInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	tags, err := c.tags(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ModelInfo, 0, len(tags))
	for _, t := range tags {
		m := ModelInfo{Name: t.Name, Size: t.Size, Family: t.Details.Family, ParameterSize: t.Details.ParameterSize}
		m.Capabilities, _ = c.Capabilities(ctx, t.Name)
		if m.Capabilities == nil {
			m.Capabilities = []string{}
		}
		out = append(out, m)
	}
	return out, nil
}

type tag struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	Details struct {
		Family        string `json:"family"`
		ParameterSize string `json:"parameter_size"`
	} `json:"details"`
}

func (c *Client) tags(ctx context.Context) ([]tag, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/tags", nil)
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, fmt.Errorf("ollama unreachable at %s: %w", c.BaseURL, err)
	}
	defer resp.Body.Close()
	var out struct {
		Models []tag `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, err
	}
	return out.Models, nil
}

// Installed reports whether name matches an installed model, treating
// "model" and "model:latest" as the same.
func Installed(models []ModelInfo, name string) (ModelInfo, bool) {
	for _, m := range models {
		if m.Name == name || strings.TrimSuffix(m.Name, ":latest") == name {
			return m, true
		}
	}
	return ModelInfo{}, false
}

// Ping checks that Ollama is reachable and the configured models are
// installed. A missing vision model is reported too: it was chosen explicitly.
func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tags, err := c.tags(ctx)
	if err != nil {
		return err
	}
	have := map[string]bool{}
	for _, m := range tags {
		have[m.Name] = true
		have[strings.TrimSuffix(m.Name, ":latest")] = true
	}
	chat, vision, embed := c.Models()
	for _, want := range []string{chat, embed, vision, c.AgentModel()} {
		if want != "" && !have[want] {
			return fmt.Errorf("ollama model %q not installed (run: ollama pull %s)", want, want)
		}
	}
	return nil
}

// thinkFilter removes <think>…</think> spans from a token stream, for models
// that ignore "think": false and inline their reasoning anyway.
type thinkFilter struct {
	buf     string
	inThink bool
}

func (f *thinkFilter) Feed(s string) string {
	f.buf += s
	var out strings.Builder
	for {
		if f.inThink {
			i := strings.Index(f.buf, "</think>")
			if i < 0 {
				// Keep a tail in case the closing tag is split across chunks.
				if len(f.buf) > 8 {
					f.buf = f.buf[len(f.buf)-8:]
				}
				return out.String()
			}
			f.buf = f.buf[i+len("</think>"):]
			f.inThink = false
			continue
		}
		i := strings.Index(f.buf, "<think>")
		if i < 0 {
			// Emit everything except a possible partial "<think" at the end.
			keep := partialSuffix(f.buf, "<think>")
			out.WriteString(f.buf[:len(f.buf)-keep])
			f.buf = f.buf[len(f.buf)-keep:]
			return out.String()
		}
		out.WriteString(f.buf[:i])
		f.buf = f.buf[i+len("<think>"):]
		f.inThink = true
	}
}

func partialSuffix(s, tag string) int {
	for n := len(tag) - 1; n > 0; n-- {
		if strings.HasSuffix(s, tag[:n]) {
			return n
		}
	}
	return 0
}

var thinkBlock = regexp.MustCompile(`(?s)<think>.*?</think>`)

// StripThink removes reasoning blocks from a complete string. Some
// reasoning-only models omit the opening tag and emit just "</think>", so
// anything before a stray closing tag is dropped too.
func StripThink(s string) string {
	s = thinkBlock.ReplaceAllString(s, "")
	if i := strings.LastIndex(s, "</think>"); i >= 0 {
		s = s[i+len("</think>"):]
	}
	return strings.TrimSpace(s)
}
