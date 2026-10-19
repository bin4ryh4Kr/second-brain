package brain

import (
	"context"
	"log"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/secondbrain/server/internal/ai"
	"github.com/secondbrain/server/internal/index"
)

const chunkSize = 1200 // characters; ~300 tokens, well inside nomic-embed-text's window

func (b *Brain) enqueueEmbed(path string) {
	b.pendingMu.Lock()
	defer b.pendingMu.Unlock()
	if b.pending[path] {
		return
	}
	select {
	case b.embedQ <- path:
		b.pending[path] = true
	default: // queue full; the periodic Sync will pick it up later
	}
}

func (b *Brain) PendingEmbeds() int {
	b.pendingMu.Lock()
	defer b.pendingMu.Unlock()
	return len(b.pending)
}

// EmbeddedChunks counts chunks embedded with the current model.
func (b *Brain) EmbeddedChunks() int {
	_, _, model := b.AI.Models()
	return b.Index.ChunkCount(model)
}

func (b *Brain) queueMissingEmbeddings() {
	notes, err := b.Index.List("", 100000)
	if err != nil {
		return
	}
	_, _, model := b.AI.Models()
	for _, n := range notes {
		if cur, emb := b.Index.EmbeddedHash(n.Path); cur != "" && index.EmbedKey(cur, model) != emb {
			b.enqueueEmbed(n.Path)
		}
	}
}

func (b *Brain) embedLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case path := <-b.embedQ:
			err := b.embedNote(ctx, path)
			b.pendingMu.Lock()
			delete(b.pending, path)
			b.pendingMu.Unlock()
			if err != nil {
				log.Printf("embed %s: %v", path, err)
				// Ollama down or model missing: back off instead of spinning.
				select {
				case <-ctx.Done():
					return
				case <-time.After(30 * time.Second):
				}
			}
		}
	}
}

func (b *Brain) embedNote(ctx context.Context, path string) error {
	_, _, model := b.AI.Models()
	cur, emb := b.Index.EmbeddedHash(path)
	key := index.EmbedKey(cur, model)
	if cur == "" || key == emb {
		return nil // deleted, or already up to date
	}
	n, err := b.Vault.Read(path)
	if err != nil {
		return nil // removed since it was queued
	}
	chunks := Chunk(n.Title, n.Body)
	prefix, _ := ai.EmbedPrefixes(model)
	inputs := make([]string, len(chunks))
	for i, c := range chunks {
		inputs[i] = prefix + c
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	vecs, err := b.AI.EmbedWith(ctx, model, inputs)
	if err != nil {
		return err
	}
	return b.Index.PutChunks(path, key, chunks, vecs)
}

// Chunk splits a note on paragraph boundaries into pieces of roughly
// chunkSize characters, each prefixed with the note title so a chunk still
// makes sense on its own when retrieved.
func Chunk(title, body string) []string {
	var out []string
	var cur strings.Builder
	flush := func() {
		if s := strings.TrimSpace(cur.String()); s != "" {
			out = append(out, title+"\n\n"+s)
		}
		cur.Reset()
	}
	for _, para := range strings.Split(body, "\n\n") {
		para = strings.TrimSpace(para)
		if para == "" {
			continue
		}
		if cur.Len() > 0 && cur.Len()+len(para) > chunkSize {
			flush()
		}
		// A single huge paragraph gets hard-split.
		for len(para) > chunkSize {
			cut := strings.LastIndexAny(para[:chunkSize], ".\n ")
			if cut < chunkSize/2 {
				cut = chunkSize
				// Never split inside a multi-byte character.
				for cut > 0 && !utf8.RuneStart(para[cut]) {
					cut--
				}
			}
			cur.WriteString(para[:cut])
			flush()
			para = strings.TrimSpace(para[cut:])
		}
		cur.WriteString(para)
		cur.WriteString("\n\n")
	}
	flush()
	if len(out) == 0 {
		out = []string{title}
	}
	return out
}
