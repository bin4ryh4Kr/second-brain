package agents

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/secondbrain/server/internal/brain"
	"github.com/secondbrain/server/internal/vault"
)

type Runner struct {
	B *brain.Brain

	mu      sync.Mutex
	running map[string]bool // queued or running
	active  string          // path of the agent holding the slot
	// One agent at a time: a local model can only do one thing well at once,
	// and parallel generations on an 8 GB machine just thrash memory.
	slot chan struct{}
}

func NewRunner(b *brain.Brain) *Runner {
	return &Runner{B: b, running: map[string]bool{}, slot: make(chan struct{}, 1)}
}

type Info struct {
	*Spec
	Error   string `json:"error,omitempty"`
	LastRun int64  `json:"last_run"`
	NextRun int64  `json:"next_run"`
	Running bool   `json:"running"` // working now
	Queued  bool   `json:"queued"`  // waiting for another agent to finish
}

// warning is a problem worth reporting that didn't stop the run, such as one
// feed out of three failing. The run still counts as ok.
type warning struct{ msg string }

func (w warning) Error() string { return w.msg }

// List returns every agent note, including ones with config errors so the
// UI can show what's wrong.
func (r *Runner) List() []Info {
	notes, _ := r.B.Index.List(Folder, 1000)
	out := []Info{}
	for _, s := range notes {
		n, err := r.B.Vault.Read(s.Path)
		if err != nil {
			continue
		}
		spec, err := FromNote(n)
		info := Info{Spec: spec}
		if err != nil {
			info.Spec = &Spec{Name: n.Title, Path: n.Path}
			info.Error = err.Error()
		}
		info.LastRun = r.B.Index.LastRun(info.Path)
		if spec != nil && spec.Enabled {
			info.NextRun = spec.Next(info.LastRun, time.Now())
		}
		r.mu.Lock()
		info.Running = r.active == info.Path
		info.Queued = r.running[info.Path] && !info.Running
		r.mu.Unlock()
		out = append(out, info)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Start checks once a minute for agents that are due.
func (r *Runner) Start(ctx context.Context) {
	r.B.Index.FailStaleRuns()
	go func() {
		// Let the initial sync and embeddings settle first.
		select {
		case <-ctx.Done():
			return
		case <-time.After(20 * time.Second):
		}
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for {
			now := time.Now().Unix()
			for _, a := range r.List() {
				if a.Error == "" && a.Enabled && !a.Running && now >= a.NextRun {
					go r.run(ctx, a.Spec)
				}
			}
			select {
			case <-ctx.Done():
				return
			case <-t.C:
			}
		}
	}()
}

// RunNow triggers an agent by note path or name.
func (r *Runner) RunNow(ctx context.Context, nameOrPath string) error {
	for _, a := range r.List() {
		if a.Path == nameOrPath || strings.EqualFold(a.Name, nameOrPath) {
			if a.Error != "" {
				return fmt.Errorf("%s", a.Error)
			}
			if a.Running {
				return fmt.Errorf("%s is already running", a.Name)
			}
			if a.Queued {
				return fmt.Errorf("%s is already queued; it runs when the current agent finishes", a.Name)
			}
			go r.run(context.WithoutCancel(ctx), a.Spec)
			return nil
		}
	}
	return fmt.Errorf("no agent named %q", nameOrPath)
}

func (r *Runner) run(ctx context.Context, s *Spec) {
	r.mu.Lock()
	if r.running[s.Path] {
		r.mu.Unlock()
		return
	}
	r.running[s.Path] = true
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		delete(r.running, s.Path)
		r.mu.Unlock()
	}()

	// Record the run before waiting for the slot so the schedule doesn't
	// re-trigger it every minute while it queues.
	id, err := r.B.Index.StartRun(s.Path)
	if err != nil {
		log.Printf("agent %s: %v", s.Name, err)
		return
	}
	r.B.Events.Publish(brain.Event{Type: "run", Data: map[string]any{"agent": s.Name, "status": "queued"}})

	select {
	case r.slot <- struct{}{}:
	case <-ctx.Done():
		r.B.Index.FinishRun(id, "error", "cancelled before it started (server shutting down)", nil)
		return
	}
	r.mu.Lock()
	r.active = s.Path
	r.mu.Unlock()
	defer func() {
		r.mu.Lock()
		r.active = ""
		r.mu.Unlock()
		<-r.slot
	}()
	r.B.Index.BeginRun(id)
	r.B.Events.Publish(brain.Event{Type: "run", Data: map[string]any{"agent": s.Name, "status": "running"}})

	ctx, cancel := context.WithTimeout(ctx, 30*time.Minute)
	defer cancel()
	start := time.Now()
	var outputs []string
	switch s.Kind {
	case Research:
		outputs, err = r.research(ctx, s)
	case Muse:
		outputs, err = r.muse(ctx, s)
	case Prompt:
		outputs, err = r.prompt(ctx, s)
	case Briefing:
		outputs, err = r.briefing(ctx, s)
	}
	status, msg := "ok", fmt.Sprintf("%d note(s) in %s", len(outputs), time.Since(start).Round(time.Second))
	var w warning
	if errors.As(err, &w) {
		msg, err = msg+" · "+w.msg, nil
	}
	if err != nil {
		status, msg = "error", err.Error()
		if len(outputs) > 0 {
			msg = fmt.Sprintf("%s (after %d note(s))", msg, len(outputs))
		}
	}
	log.Printf("agent %s: %s: %s", s.Name, status, msg)
	r.B.Index.FinishRun(id, status, msg, outputs)
	r.B.Events.Publish(brain.Event{Type: "run", Data: map[string]any{"agent": s.Name, "status": status, "message": msg}})
	switch {
	case status == "error":
		r.B.NotifyUser(s.Name+" failed", msg, s.Path)
	case s.Kind == Briefing && len(outputs) > 0:
		r.B.NotifyUser("Your briefing is ready", "Today's summary from your second brain.", outputs[0])
	case len(outputs) > 0:
		r.B.NotifyUser(fmt.Sprintf("%s: %d new note(s)", s.Name, len(outputs)), r.B.Index.Title(outputs[0]), outputs[0])
	}
}

func (r *Runner) write(s *Spec, title string, tags []string, meta map[string]any, body string) (string, error) {
	day := time.Now().Format("2006-01-02")
	n := &vault.Note{
		Path:  r.B.Vault.Unique(fmt.Sprintf("%s/%s %s.md", s.Output, day, vault.Slug(title))),
		Title: title,
		Tags:  uniq(append([]string{s.Output}, tags...)),
		Body:  body + fmt.Sprintf("\n\n---\n*Generated by agent [[%s]] on %s.*\n", vault.Key(s.Path), time.Now().Format("2006-01-02 15:04")),
		Meta:  meta,
	}
	if n.Meta == nil {
		n.Meta = map[string]any{}
	}
	n.Meta["agent"] = s.Name
	return n.Path, r.B.Save(n)
}

func system(s *Spec, role string) string {
	sys := role + "\nWrite in clean Markdown. Be specific and concrete; no filler, no preamble, no closing remarks.\nToday is " +
		time.Now().Format("Monday 2 January 2006") + "."
	if s.Instructions != "" {
		sys += "\n\nThe user's standing instructions for this agent:\n" + s.Instructions
	}
	return sys
}

func uniq(ss []string) []string {
	seen := map[string]bool{}
	out := ss[:0]
	for _, s := range ss {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
