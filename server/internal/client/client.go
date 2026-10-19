// Package client is a small Go client for the brain HTTP API, used by the
// CLI subcommands and the terminal UI.
package client

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/secondbrain/server/internal/agents"
	"github.com/secondbrain/server/internal/ai"
	"github.com/secondbrain/server/internal/brain"
	"github.com/secondbrain/server/internal/index"
	"github.com/secondbrain/server/internal/vault"
)

type Client struct {
	Base  string
	Token string
	HTTP  *http.Client
}

func New(base, token string) *Client {
	return &Client{Base: strings.TrimRight(base, "/"), Token: token, HTTP: &http.Client{}}
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rd io.Reader
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.Base+path, rd)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach brain server at %s: %w", c.Base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct {
			Error string `json:"error"`
		}
		json.NewDecoder(resp.Body).Decode(&e)
		if e.Error == "" {
			e.Error = resp.Status
		}
		return fmt.Errorf("%s", e.Error)
	}
	if out != nil {
		return json.NewDecoder(resp.Body).Decode(out)
	}
	return nil
}

func esc(p string) string {
	parts := strings.Split(p, "/")
	for i, s := range parts {
		parts[i] = url.PathEscape(s)
	}
	return strings.Join(parts, "/")
}

func (c *Client) Dashboard(ctx context.Context) (*brain.Dashboard, error) {
	var d brain.Dashboard
	return &d, c.do(ctx, "GET", "/api/dashboard", nil, &d)
}

func (c *Client) Notes(ctx context.Context, prefix string) ([]index.Summary, error) {
	var out []index.Summary
	return out, c.do(ctx, "GET", "/api/notes?prefix="+url.QueryEscape(prefix), nil, &out)
}

type NoteResp struct {
	Note      vault.Note      `json:"note"`
	Backlinks []index.Summary `json:"backlinks"`
}

func (c *Client) Note(ctx context.Context, path string) (*NoteResp, error) {
	var out NoteResp
	return &out, c.do(ctx, "GET", "/api/notes/"+esc(path), nil, &out)
}

func (c *Client) Search(ctx context.Context, q string) ([]index.Hit, error) {
	var out []index.Hit
	return out, c.do(ctx, "GET", "/api/search?q="+url.QueryEscape(q), nil, &out)
}

func (c *Client) Capture(ctx context.Context, text string) (*vault.Note, error) {
	var out vault.Note
	return &out, c.do(ctx, "POST", "/api/capture", map[string]string{"text": text, "source": "terminal"}, &out)
}

func (c *Client) Agents(ctx context.Context) ([]agents.Info, error) {
	var out []agents.Info
	return out, c.do(ctx, "GET", "/api/agents", nil, &out)
}

func (c *Client) RunAgent(ctx context.Context, name string) error {
	return c.do(ctx, "POST", "/api/agents/run", map[string]string{"agent": name}, nil)
}

func (c *Client) CompleteTask(ctx context.Context, path, text string) error {
	return c.do(ctx, "POST", "/api/tasks/complete", map[string]string{"path": path, "text": text}, nil)
}

type ChatEvent struct {
	Delta   string         `json:"delta"`
	Done    bool           `json:"done"`
	Answer  string         `json:"answer"`
	Sources []brain.Source `json:"sources"`
	Error   string         `json:"error"`
}

// Chat streams a reply; onEvent receives each NDJSON event.
func (c *Client) Chat(ctx context.Context, msgs []ai.Message, onEvent func(ChatEvent)) error {
	data, _ := json.Marshal(map[string]any{"messages": msgs})
	req, err := http.NewRequestWithContext(ctx, "POST", c.Base+"/api/chat", bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.Token != "" {
		req.Header.Set("Authorization", "Bearer "+c.Token)
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("cannot reach brain server at %s: %w", c.Base, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		b, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("chat: %s %s", resp.Status, b)
	}
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 1<<20), 4<<20)
	for sc.Scan() {
		var e ChatEvent
		if json.Unmarshal(sc.Bytes(), &e) == nil {
			onEvent(e)
			if e.Error != "" {
				return fmt.Errorf("%s", e.Error)
			}
		}
	}
	return sc.Err()
}

type Models struct {
	ChatModel    string         `json:"chat_model"`
	VisionModel  string         `json:"vision_model"`
	VisionActive string         `json:"vision_active"`
	EmbedModel   string         `json:"embed_model"`
	Models       []ai.ModelInfo `json:"models"`
}

func (c *Client) Models(ctx context.Context) (*Models, error) {
	var out Models
	return &out, c.do(ctx, http.MethodGet, "/api/models", nil, &out)
}

// SetModels switches models; nil leaves one unchanged.
func (c *Client) SetModels(ctx context.Context, chat, vision *string) (*Models, error) {
	body := map[string]*string{}
	if chat != nil {
		body["chat_model"] = chat
	}
	if vision != nil {
		body["vision_model"] = vision
	}
	var out Models
	return &out, c.do(ctx, http.MethodPut, "/api/models", body, &out)
}

func Ago(unix int64) string {
	if unix == 0 {
		return "never"
	}
	d := time.Since(time.Unix(unix, 0))
	switch {
	case d < 0:
		return "soon"
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%dm ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf("%dd ago", int(d.Hours()/24))
	}
}
