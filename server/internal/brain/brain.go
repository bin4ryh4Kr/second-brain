// Package brain is the service layer: every write goes through here so the
// vault, index, embeddings and live-event stream stay consistent.
package brain

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/secondbrain/server/internal/ai"
	"github.com/secondbrain/server/internal/audio"
	"github.com/secondbrain/server/internal/index"
	"github.com/secondbrain/server/internal/vault"
)

type Brain struct {
	Vault  *vault.Vault
	Index  *index.Index
	AI     *ai.Client
	Audio  *audio.Transcriber // nil when transcription isn't set up
	Events *Hub

	mediaQ chan mediaJob // images and recordings waiting for a description or transcript

	embedQ    chan string
	pendingMu sync.Mutex
	pending   map[string]bool // paths queued for embedding, to avoid duplicates

	aiMu     sync.Mutex
	aiCached AIStatus
	aiAt     time.Time
}

func New(v *vault.Vault, ix *index.Index, c *ai.Client) *Brain {
	return &Brain{Vault: v, Index: ix, AI: c, Events: NewHub(), embedQ: make(chan string, 4096), pending: map[string]bool{},
		mediaQ: make(chan mediaJob, 256)}
}

// Start runs background work: an initial sync, a periodic rescan for files
// edited outside the API, the embedding worker and the media worker.
func (b *Brain) Start(ctx context.Context) {
	b.Sync()
	go b.embedLoop(ctx)
	go b.mediaLoop(ctx)
	go func() {
		t := time.NewTicker(30 * time.Second)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				b.Sync()
			}
		}
	}()
}

// Sync picks up changes made directly on disk (Obsidian, git pull, rsync).
func (b *Brain) Sync() {
	changed, removed, err := b.Index.Sync(b.Vault)
	if err != nil {
		log.Printf("sync: %v", err)
	}
	for _, p := range changed {
		b.enqueueEmbed(p)
	}
	if len(changed) > 0 || removed > 0 {
		log.Printf("sync: %d changed, %d removed", len(changed), removed)
		b.Events.Publish(Event{Type: "sync", Data: map[string]int{"changed": len(changed), "removed": removed}})
	}
	// Also catch notes that were indexed but never embedded (e.g. Ollama was down).
	b.queueMissingEmbeddings()
}

func (b *Brain) Save(n *vault.Note) error {
	if err := b.Vault.Write(n); err != nil {
		return err
	}
	// Re-read so Modified matches the file's mtime and Sync won't redo it.
	if fresh, err := b.Vault.Read(n.Path); err == nil {
		*n = *fresh
	}
	if err := b.Index.Upsert(n); err != nil {
		return err
	}
	b.enqueueEmbed(n.Path)
	b.Events.Publish(Event{Type: "note", Data: map[string]string{"path": n.Path, "title": n.Title, "op": "save"}})
	return nil
}

func (b *Brain) Delete(path string) error {
	if err := b.Vault.Delete(path); err != nil {
		return err
	}
	if err := b.Index.Remove(path); err != nil {
		return err
	}
	b.Events.Publish(Event{Type: "note", Data: map[string]string{"path": path, "op": "delete"}})
	return nil
}

// Capture stores raw text in inbox/ — the fast path for phones, the menu bar
// and the terminal.
func (b *Brain) Capture(text, source string) (*vault.Note, error) {
	now := time.Now()
	text = strings.TrimSpace(text)
	title := firstLine(text, 60)
	if title == "" {
		title = "Capture " + now.Format("2006-01-02 15:04")
	}
	n := &vault.Note{
		Path:  b.Vault.Unique("inbox/" + now.Format("2006-01-02 1504 ") + vault.Slug(title) + ".md"),
		Title: title,
		Tags:  []string{"inbox"},
		Body:  text + "\n",
		Meta:  map[string]any{"captured": now.Format(time.RFC3339)},
	}
	if source != "" {
		n.Meta["source"] = source
	}
	return n, b.Save(n)
}

func firstLine(s string, max int) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	line = strings.TrimSpace(strings.TrimLeft(line, "#-*> "))
	if r := []rune(line); len(r) > max {
		line = strings.TrimSpace(string(r[:max])) + "…"
	}
	return line
}
