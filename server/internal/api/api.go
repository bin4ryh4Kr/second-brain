// Package api is the HTTP contract shared by the macOS app, Android app and
// terminal client. See docs/API.md.
package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/secondbrain/server/internal/agents"
	"github.com/secondbrain/server/internal/ai"
	"github.com/secondbrain/server/internal/brain"
	"github.com/secondbrain/server/internal/push"
	"github.com/secondbrain/server/internal/vault"
)

const Version = "0.3.1"

type Server struct {
	B      *brain.Brain
	Agents *agents.Runner
	Token  string // if set, every /api/ request needs "Authorization: Bearer <Token>"
	Push   *push.Service
	// Web serves the browser app at /; CACert, if set, is offered at /ca.crt
	// so devices can trust the server's private HTTPS certificate.
	Web    http.Handler
	CACert string

	pair pairing
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "version": Version})
	})
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /api/dashboard", s.dashboard)
	mux.HandleFunc("GET /api/notes", s.listNotes)
	mux.HandleFunc("GET /api/notes/{path...}", s.getNote)
	mux.HandleFunc("PUT /api/notes/{path...}", s.putNote)
	mux.HandleFunc("DELETE /api/notes/{path...}", s.deleteNote)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("POST /api/capture", s.capture)
	mux.HandleFunc("POST /api/chat", s.chat)
	mux.HandleFunc("GET /api/graph", s.graph)
	mux.HandleFunc("GET /api/resolve", s.resolve)
	mux.HandleFunc("POST /api/tasks/complete", s.completeTask)
	mux.HandleFunc("GET /api/agents", s.listAgents)
	mux.HandleFunc("POST /api/agents/run", s.runAgent)
	mux.HandleFunc("GET /api/runs", s.runs)
	mux.HandleFunc("POST /api/sync", s.sync)
	mux.HandleFunc("GET /api/models", s.models)
	mux.HandleFunc("PUT /api/models", s.setModels)
	mux.HandleFunc("GET /api/files/{path...}", s.file)
	mux.HandleFunc("GET /api/events", s.events)
	s.routesV3(mux)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { writeErr(w, http.StatusNotFound, "no such endpoint") })
	if s.CACert != "" {
		mux.HandleFunc("GET /ca.crt", func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/x-x509-ca-cert")
			w.Header().Set("Content-Disposition", `attachment; filename="second-brain-ca.crt"`)
			http.ServeFile(w, r, s.CACert)
		})
	}
	if s.Web != nil {
		mux.Handle("/", s.Web)
	}
	return logRequests(s.auth(mux))
}

func (s *Server) auth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The web app's files are public (they hold no data); everything
		// under /api/ except the health check needs the token.
		if s.Token != "" && strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/health" && r.URL.Path != "/api/pair/claim" {
			got, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if got == "" {
				got = r.URL.Query().Get("token") // EventSource clients can't set headers
			}
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.Token)) != 1 {
				writeErr(w, http.StatusUnauthorized, "unauthorized")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/events" && r.URL.Path != "/api/health" {
			log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
		}
	})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"version": Version, "vault": s.B.Vault.Root, "ai": s.B.AIStatus(r.Context()),
		"embedded_chunks": s.B.EmbeddedChunks(), "pending_embeds": s.B.PendingEmbeds(),
	})
}

func (s *Server) dashboard(w http.ResponseWriter, r *http.Request) {
	d, err := s.B.Dashboard(r.Context())
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (s *Server) listNotes(w http.ResponseWriter, r *http.Request) {
	notes, err := s.B.Index.List(r.URL.Query().Get("prefix"), intParam(r, "limit", 500))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, notes)
}

func (s *Server) getNote(w http.ResponseWriter, r *http.Request) {
	p := r.PathValue("path")
	n, err := s.B.Vault.Read(p)
	if err != nil {
		writeVaultErr(w, err)
		return
	}
	back, err := s.B.Index.Backlinks(p)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"note": n, "backlinks": back})
}

type noteInput struct {
	Title string         `json:"title"`
	Tags  []string       `json:"tags"`
	Body  string         `json:"body"`
	Meta  map[string]any `json:"meta"`
}

func (s *Server) putNote(w http.ResponseWriter, r *http.Request) {
	var in noteInput
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<20)).Decode(&in); err != nil {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	n := &vault.Note{Path: r.PathValue("path"), Title: in.Title, Tags: in.Tags, Body: in.Body, Meta: in.Meta}
	if err := s.B.Save(n); err != nil {
		writeVaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) deleteNote(w http.ResponseWriter, r *http.Request) {
	if err := s.B.Delete(r.PathValue("path")); err != nil {
		writeVaultErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	hits, err := s.B.Search(r.Context(), r.URL.Query().Get("q"), intParam(r, "limit", 20))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, hits)
}

// Attachments arrive base64-encoded, which inflates them by a third.
const maxUpload = brain.MaxAttachments * brain.MaxAttachmentBytes * 4 / 3

func (s *Server) capture(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Text        string             `json:"text"`
		Source      string             `json:"source"`
		Attachments []brain.Attachment `json:"attachments"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxUpload)).Decode(&in)
	if err != nil || (strings.TrimSpace(in.Text) == "" && len(in.Attachments) == 0) {
		writeErr(w, http.StatusBadRequest, `body must be {"text": "...", "attachments": [{"name", "type", "data"}]}`)
		return
	}
	n, err := s.B.CaptureWith(in.Text, in.Source, in.Attachments)
	if err != nil {
		writeVaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

// chat streams newline-delimited JSON:
//
//	{"delta":"..."}                         repeated
//	{"done":true,"sources":[...],"answer":"..."} once at the end
//	{"error":"..."}                         on failure
func (s *Server) chat(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Messages []ai.Message `json:"messages"`
		Save     bool         `json:"save"` // store the Q&A as a note in chats/
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxUpload)).Decode(&in); err != nil || len(in.Messages) == 0 {
		writeErr(w, http.StatusBadRequest, `body must be {"messages":[{"role":"user","content":"...","images":["<base64>"]}]}`)
		return
	}
	w.Header().Set("Content-Type", "application/x-ndjson")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	flusher, _ := w.(http.Flusher)
	enc := json.NewEncoder(w)
	send := func(v any) {
		enc.Encode(v)
		if flusher != nil {
			flusher.Flush()
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	answer, sources, err := s.B.Ask(ctx, in.Messages, func(d string) { send(map[string]string{"delta": d}) })
	if err != nil {
		send(map[string]string{"error": err.Error()})
		return
	}
	if sources == nil {
		sources = []brain.Source{}
	}
	out := map[string]any{"done": true, "sources": sources, "answer": answer}
	if in.Save {
		if p, err := s.saveChat(in.Messages, answer); err == nil {
			out["saved"] = p
		}
	}
	send(out)
}

func (s *Server) saveChat(msgs []ai.Message, answer string) (string, error) {
	last := msgs[len(msgs)-1]
	q := strings.TrimSpace(last.Content)
	title := q
	if title == "" {
		title = "Image question"
	}
	if r := []rune(title); len(r) > 60 {
		title = string(r[:60]) + "…"
	}
	var embeds strings.Builder
	for _, p := range s.B.ChatAttachments(last.Images) {
		fmt.Fprintf(&embeds, "\n![[%s]]\n", p)
	}
	n := &vault.Note{
		Path:  s.B.Vault.Unique("chats/" + time.Now().Format("2006-01-02 ") + vault.Slug(title) + ".md"),
		Title: title, Tags: []string{"chat"},
		Body: fmt.Sprintf("## Question\n%s\n%s\n## Answer\n%s\n", q, embeds.String(), answer),
	}
	return n.Path, s.B.Save(n)
}

func (s *Server) graph(w http.ResponseWriter, r *http.Request) {
	nodes, edges, err := s.B.Index.Graph()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": nodes, "edges": edges})
}

// resolve maps a [[wikilink]] name to a note path.
func (s *Server) resolve(w http.ResponseWriter, r *http.Request) {
	p, ok := s.B.Index.Resolve(r.URL.Query().Get("name"))
	if !ok {
		writeErr(w, http.StatusNotFound, "no note named "+r.URL.Query().Get("name"))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"path": p})
}

func (s *Server) completeTask(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
		Text string `json:"text"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil || in.Path == "" || in.Text == "" {
		writeErr(w, http.StatusBadRequest, `body must be {"path":"...","text":"..."}`)
		return
	}
	if err := s.B.CompleteTask(in.Path, in.Text); err != nil {
		writeVaultErr(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) listAgents(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.Agents.List())
}

func (s *Server) runAgent(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Agent string `json:"agent"` // name or path
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil || in.Agent == "" {
		writeErr(w, http.StatusBadRequest, `body must be {"agent":"Oracle"}`)
		return
	}
	if err := s.Agents.RunNow(r.Context(), in.Agent); err != nil {
		writeErr(w, http.StatusConflict, err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "started"})
}

func (s *Server) runs(w http.ResponseWriter, r *http.Request) {
	runs, err := s.B.Index.Runs(r.URL.Query().Get("agent"), intParam(r, "limit", 50))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, runs)
}

func (s *Server) sync(w http.ResponseWriter, r *http.Request) {
	s.B.Sync()
	w.WriteHeader(http.StatusNoContent)
}

// events is a Server-Sent Events stream of brain.Event values.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeErr(w, http.StatusInternalServerError, "streaming unsupported")
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Accel-Buffering", "no")
	ch, unsub := s.B.Events.Subscribe()
	defer unsub()
	fmt.Fprint(w, ": connected\n\n")
	flusher.Flush()
	ping := time.NewTicker(25 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			fmt.Fprint(w, ": ping\n\n")
		case e := <-ch:
			data, _ := json.Marshal(e)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", e.Type, data)
		}
		flusher.Flush()
	}
}

type modelsResponse struct {
	ChatModel    string         `json:"chat_model"`
	AgentModel   string         `json:"agent_model"`   // as chosen; "" = the chat model
	VisionModel  string         `json:"vision_model"`  // as chosen; "" = automatic
	VisionActive string         `json:"vision_active"` // the model that will see images, "" = none
	EmbedModel   string         `json:"embed_model"`
	Models       []ai.ModelInfo `json:"models"`
}

func (s *Server) modelsState(ctx context.Context) (modelsResponse, error) {
	list, err := s.B.AI.List(ctx)
	if err != nil {
		return modelsResponse{}, err
	}
	chat, vision, embed := s.B.AI.Models()
	active, _ := s.B.AI.VisionModel(ctx)
	return modelsResponse{ChatModel: chat, AgentModel: s.B.Settings().AgentModel, VisionModel: vision, VisionActive: active, EmbedModel: embed, Models: list}, nil
}

// models lists installed Ollama models with what each can do.
func (s *Server) models(w http.ResponseWriter, r *http.Request) {
	out, err := s.modelsState(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// setModels switches the chat and/or vision model live: {"chat_model": "…",
// "vision_model": "…"}. Omit a key to keep it; vision_model "" means automatic.
func (s *Server) setModels(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ChatModel   *string `json:"chat_model"`
		VisionModel *string `json:"vision_model"`
		AgentModel  *string `json:"agent_model"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&in); err != nil || (in.ChatModel == nil && in.VisionModel == nil && in.AgentModel == nil) {
		writeErr(w, http.StatusBadRequest, `body must be {"chat_model": "...", "vision_model": "...", "agent_model": "..."}`)
		return
	}
	if _, err := s.B.UpdateSettings(r.Context(), brain.SettingsPatch{ChatModel: in.ChatModel, VisionModel: in.VisionModel, AgentModel: in.AgentModel}); err != nil {
		status := http.StatusBadGateway // Ollama unreachable
		if errors.Is(err, brain.ErrInvalid) {
			status = http.StatusBadRequest
		}
		writeErr(w, status, err.Error())
		return
	}
	s.models(w, r)
}

// file serves an attachment (image or recording) from the vault.
func (s *Server) file(w http.ResponseWriter, r *http.Request) {
	p, err := s.B.Vault.AttachmentPath(r.PathValue("path"))
	if err != nil {
		writeVaultErr(w, err)
		return
	}
	f, err := os.Open(p)
	if err != nil {
		writeVaultErr(w, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil || st.IsDir() {
		writeErr(w, http.StatusNotFound, "file not found")
		return
	}
	w.Header().Set("Content-Type", vault.AttachmentType(p))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, st.Name(), st.ModTime(), f)
}

func intParam(r *http.Request, name string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(name)); err == nil && v > 0 && v <= 5000 {
		return v
	}
	return def
}

func writeVaultErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, vault.ErrBadPath), errors.Is(err, brain.ErrInvalid):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, fs.ErrNotExist):
		writeErr(w, http.StatusNotFound, "not found")
	default:
		writeErr(w, http.StatusInternalServerError, err.Error())
	}
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}
