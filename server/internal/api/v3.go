package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/secondbrain/server/internal/brain"
	"github.com/secondbrain/server/internal/push"
)

// Endpoints added in 0.3: settings and themes, inbox triage, web clips,
// backups and note history, email, and push notifications.
func (s *Server) routesV3(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.putSettings)
	mux.HandleFunc("GET /api/themes", s.themes)

	mux.HandleFunc("GET /api/inbox", s.inbox)
	mux.HandleFunc("POST /api/inbox/file", s.fileNote)
	mux.HandleFunc("POST /api/inbox/suggest", s.resuggest)
	mux.HandleFunc("POST /api/clip", s.clip)

	mux.HandleFunc("GET /api/backup", s.backupInfo)
	mux.HandleFunc("POST /api/backup", s.backupNow)
	mux.HandleFunc("GET /api/history/{path...}", s.history)
	mux.HandleFunc("GET /api/version", s.noteVersion)
	mux.HandleFunc("POST /api/restore", s.restore)

	mux.HandleFunc("GET /api/email", s.getEmail)
	mux.HandleFunc("PUT /api/email", s.putEmail)
	mux.HandleFunc("POST /api/email/test", s.testEmail)
	mux.HandleFunc("POST /api/email/check", s.checkEmail)
	mux.HandleFunc("POST /api/email/draft", s.draftEmail)

	mux.HandleFunc("POST /api/pair/start", s.pairStart)
	mux.HandleFunc("POST /api/pair/claim", s.pairClaim)

	mux.HandleFunc("GET /api/push", s.pushInfo)
	mux.HandleFunc("POST /api/push/subscribe", s.pushSubscribe)
	mux.HandleFunc("POST /api/push/unsubscribe", s.pushUnsubscribe)
	mux.HandleFunc("POST /api/push/test", s.pushTest)
}

// decode reads a small JSON body, answering 400 itself on failure.
func decode(w http.ResponseWriter, r *http.Request, v any, usage string) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<10)).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "body must be "+usage)
		return false
	}
	return true
}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.B.Settings())
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var p brain.SettingsPatch
	if !decode(w, r, &p, `{"theme": "...", "agent_model": "...", ...}`) {
		return
	}
	out, err := s.B.UpdateSettings(r.Context(), p)
	if err != nil {
		status := http.StatusBadGateway // Ollama unreachable while checking models
		if errors.Is(err, brain.ErrInvalid) {
			status = http.StatusBadRequest
		}
		writeErr(w, status, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) themes(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"current": s.B.CurrentTheme().ID, "themes": s.B.Themes()})
}

func (s *Server) inbox(w http.ResponseWriter, r *http.Request) {
	items, err := s.B.Inbox(intParam(r, "limit", 200))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "folders": s.B.Folders()})
}

func (s *Server) fileNote(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"`
		brain.Suggestion
	}
	if !decode(w, r, &in, `{"path": "inbox/…", "folder": "…", "tags": [...], "title": "…"}`) {
		return
	}
	n, err := s.B.File(in.Path, in.Suggestion)
	if err != nil {
		writeVaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) resuggest(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path string `json:"path"` // "" = every inbox note without a suggestion
	}
	if !decode(w, r, &in, `{"path": "inbox/…"}`) {
		return
	}
	queued := 0
	if in.Path != "" {
		s.B.QueueTriage(in.Path)
		queued = 1
	} else if items, err := s.B.Inbox(500); err == nil {
		for _, it := range items {
			if it.Suggestion == nil && !it.Pending {
				s.B.QueueTriage(it.Path)
				queued++
			}
		}
	}
	writeJSON(w, http.StatusAccepted, map[string]int{"queued": queued})
}

func (s *Server) clip(w http.ResponseWriter, r *http.Request) {
	var in struct {
		URL    string `json:"url"`
		Source string `json:"source"`
	}
	if !decode(w, r, &in, `{"url": "https://…"}`) {
		return
	}
	if !brain.IsURL(in.URL) {
		writeErr(w, http.StatusBadRequest, "url must be an http(s) address")
		return
	}
	n, err := s.B.Clip(in.URL, in.Source)
	if err != nil {
		writeVaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

func (s *Server) backupInfo(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.B.BackupInfo(r.Context()))
}

func (s *Server) backupNow(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	snap, err := s.B.Backup(ctx, "Snapshot "+time.Now().Format("2006-01-02 15:04"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"snapshot": snap, "changed": snap != nil})
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	snaps, err := s.B.History(r.Context(), r.PathValue("path"))
	if err != nil {
		writeVaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, snaps)
}

func (s *Server) noteVersion(w http.ResponseWriter, r *http.Request) {
	n, err := s.B.Version(r.Context(), r.URL.Query().Get("path"), r.URL.Query().Get("commit"))
	if err != nil {
		writeVaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	var in struct{ Path, Commit string }
	if !decode(w, r, &in, `{"path": "…", "commit": "…"}`) {
		return
	}
	n, err := s.B.Restore(r.Context(), in.Path, in.Commit)
	if err != nil {
		writeVaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, n)
}

func (s *Server) getEmail(w http.ResponseWriter, r *http.Request) {
	st, err := s.B.EmailStatus()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) putEmail(w http.ResponseWriter, r *http.Request) {
	var in brain.EmailInput
	if !decode(w, r, &in, `{"enabled": true, "host": "…", "username": "…", "password": "…"}`) {
		return
	}
	st, err := s.B.SetEmail(in)
	if err != nil {
		writeVaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) testEmail(w http.ResponseWriter, r *http.Request) {
	var in brain.EmailInput
	if !decode(w, r, &in, `{"host": "…", "username": "…", "password": "…"}`) {
		return
	}
	n, err := s.B.TestEmail(in)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "messages": n})
}

func (s *Server) checkEmail(w http.ResponseWriter, r *http.Request) {
	n, err := s.B.CheckEmail(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"new": n})
}

func (s *Server) draftEmail(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Path         string `json:"path"`
		Instructions string `json:"instructions"`
	}
	if !decode(w, r, &in, `{"path": "email/…", "instructions": "…"}`) {
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Minute)
	defer cancel()
	text, box, err := s.B.DraftReply(ctx, in.Path, in.Instructions)
	if err != nil {
		if text != "" { // written, but the mailbox refused it
			writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error(), "draft": text})
			return
		}
		writeVaultErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"draft": text, "mailbox": box})
}

func (s *Server) pushInfo(w http.ResponseWriter, r *http.Request) {
	if s.Push == nil {
		writeErr(w, http.StatusNotImplemented, "push notifications are off")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"public_key": s.Push.PublicKey(), "devices": s.Push.Devices()})
}

func (s *Server) pushSubscribe(w http.ResponseWriter, r *http.Request) {
	var sub push.Subscription
	if s.Push == nil || !decode(w, r, &sub, `a PushSubscription as JSON`) {
		if s.Push == nil {
			writeErr(w, http.StatusNotImplemented, "push notifications are off")
		}
		return
	}
	if sub.Device == "" {
		sub.Device = deviceName(r.UserAgent())
	}
	if err := s.Push.Subscribe(sub); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) pushUnsubscribe(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Endpoint string `json:"endpoint"`
	}
	if s.Push == nil || !decode(w, r, &in, `{"endpoint": "…"}`) {
		if s.Push == nil {
			writeErr(w, http.StatusNotImplemented, "push notifications are off")
		}
		return
	}
	s.Push.Unsubscribe(in.Endpoint)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) pushTest(w http.ResponseWriter, r *http.Request) {
	s.B.NotifyUser("Second Brain", "Notifications work on this device.", "")
	w.WriteHeader(http.StatusAccepted)
}

// deviceName turns a User-Agent into "Chrome on Android" for Settings.
func deviceName(ua string) string {
	browser, os := "Browser", ""
	for _, b := range []string{"Edg", "Firefox", "Chrome", "Safari"} {
		if strings.Contains(ua, b+"/") {
			browser = map[string]string{"Edg": "Edge"}[b]
			if browser == "" {
				browser = b
			}
			break
		}
	}
	for _, o := range []string{"Android", "iPhone", "iPad", "Mac OS X", "Windows", "Linux"} {
		if strings.Contains(ua, o) {
			os = map[string]string{"Mac OS X": "macOS"}[o]
			if os == "" {
				os = o
			}
			break
		}
	}
	if os == "" {
		return browser
	}
	return browser + " on " + os
}
