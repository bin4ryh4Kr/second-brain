package brain

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/secondbrain/server/internal/ai"
	"github.com/secondbrain/server/internal/index"
)

// Search blends keyword (FTS5) and semantic (embedding) results with
// reciprocal rank fusion, so exact names and fuzzy meaning both work. If
// Ollama is unavailable it silently degrades to keyword-only.
func (b *Brain) Search(ctx context.Context, q string, limit int) ([]index.Hit, error) {
	kw, err := b.Index.Keyword(q, limit*2)
	if err != nil {
		return nil, err
	}
	sem := relevant(b.semantic(ctx, q, limit*3), 0.15)

	const k = 60.0 // standard RRF constant
	byPath := map[string]*index.Hit{}
	for i, h := range kw {
		h.Score = 1 / (k + float64(i))
		byPath[h.Path] = &h
	}
	// Chunks arrive best-first; only a note's best chunk counts.
	rank, counted := 0, map[string]bool{}
	for _, c := range sem {
		if counted[c.Path] {
			continue
		}
		counted[c.Path] = true
		h, ok := byPath[c.Path]
		if !ok {
			h = &index.Hit{Path: c.Path, Title: b.Index.Title(c.Path), Snippet: snippet(c.Text)}
			byPath[c.Path] = h
		}
		h.Score += 1 / (k + float64(rank))
		rank++
	}
	out := make([]index.Hit, 0, len(byPath))
	for _, h := range byPath {
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Score > out[j].Score })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}

func (b *Brain) semantic(ctx context.Context, q string, limit int) []index.Chunk {
	_, _, model := b.AI.Models()
	if strings.TrimSpace(q) == "" || b.Index.ChunkCount(model) == 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	_, prefix := ai.EmbedPrefixes(model)
	vecs, err := b.AI.EmbedWith(ctx, model, []string{prefix + q})
	if err != nil {
		return nil
	}
	chunks, err := b.Index.Semantic(vecs[0], model, limit)
	if err != nil {
		return nil
	}
	return chunks
}

// relevant keeps chunks scoring within `spread` of the best match and above
// an absolute floor. nomic-embed-text scores unrelated text around 0.5, so a
// fixed threshold alone either lets everything through or drops real hits.
func relevant(chunks []index.Chunk, spread float64) []index.Chunk {
	const floor = 0.55
	if len(chunks) == 0 || chunks[0].Score < floor {
		return nil
	}
	cut := max(floor, chunks[0].Score-spread)
	out := chunks[:0:0]
	for _, c := range chunks {
		if c.Score >= cut {
			out = append(out, c)
		}
	}
	return out
}

func snippet(s string) string {
	// Drop the title line Chunk() prepended.
	if _, rest, ok := strings.Cut(s, "\n\n"); ok {
		s = rest
	}
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > 220 {
		s = string(r[:220]) + "…"
	}
	return s
}

type Source struct {
	Path  string `json:"path"`
	Title string `json:"title"`
}

const askSystem = `You are the user's second brain: a concise, practical assistant that answers from the user's own notes.
Rules:
- Ground answers in the NOTES below when they are relevant, and cite them inline as [[Note Title]].
- If the notes don't cover the question, say so briefly, then answer from general knowledge and label it as such.
- Prefer short paragraphs and bullet points. No preamble.
- If the user sends an image, look at it closely and answer about what it shows, using the NOTES where they help.
Today is %s.`

// Ask answers the latest user message using retrieved notes as context.
// history is the full conversation (user/assistant turns).
func (b *Brain) Ask(ctx context.Context, history []ai.Message, onDelta func(string)) (string, []Source, error) {
	history = append([]ai.Message(nil), history...) // the caller keeps its copy unchanged
	var question string
	for i := len(history) - 1; i >= 0; i-- {
		if history[i].Role == "user" {
			if strings.TrimSpace(history[i].Content) == "" && len(history[i].Images) > 0 {
				history[i].Content = "What's in this image?"
			}
			question = history[i].Content
			break
		}
	}
	if question == "" {
		return "", nil, fmt.Errorf("no user message")
	}

	chunks := relevant(b.semantic(ctx, question, 6), 0.08)
	kw, _ := b.Index.Keyword(question, 3)

	var ctxText strings.Builder
	seen := map[string]bool{}
	var sources []Source
	add := func(path, text string) {
		title := b.Index.Title(path)
		fmt.Fprintf(&ctxText, "--- NOTE: %s (%s)\n%s\n\n", title, path, text)
		if !seen[path] {
			seen[path] = true
			sources = append(sources, Source{Path: path, Title: title})
		}
	}
	for _, c := range chunks {
		add(c.Path, c.Text)
	}
	for _, h := range kw {
		if !seen[h.Path] {
			if n, err := b.Vault.Read(h.Path); err == nil {
				add(h.Path, truncate(n.Body, chunkSize))
			}
		}
	}

	system := fmt.Sprintf(askSystem, time.Now().Format("Monday 2 January 2006"))
	if ctxText.Len() > 0 {
		system += "\n\nNOTES:\n" + ctxText.String()
	} else {
		system += "\n\nNOTES: (no relevant notes found)"
	}
	msgs := append([]ai.Message{{Role: "system", Content: system}}, trimHistory(history, 10)...)
	answer, err := b.AI.Chat(ctx, msgs, onDelta)
	return answer, sources, err
}

func trimHistory(h []ai.Message, max int) []ai.Message {
	out := make([]ai.Message, 0, len(h))
	for _, m := range h {
		if m.Role == "user" || m.Role == "assistant" {
			out = append(out, m)
		}
	}
	if len(out) > max {
		out = out[len(out)-max:]
	}
	return keepImages(out)
}

// keepImages decides which messages still carry their images when the
// conversation is sent to the model again. Every image costs the vision
// model hundreds of tokens and seconds of CPU time on each turn, but
// dropping one means the model can no longer answer questions about it.
//
// Only the most recent message with images keeps them: follow-up questions
// about the latest photo still work, while older photos are summarized by
// the model's earlier answers in the history.
func keepImages(msgs []ai.Message) []ai.Message {
	latest := -1
	for i := len(msgs) - 1; i >= 0; i-- {
		if len(msgs[i].Images) > 0 {
			latest = i
			break
		}
	}
	out := make([]ai.Message, len(msgs))
	for i, m := range msgs {
		if i != latest {
			m.Images = nil // m is a copy; the caller's history is untouched
		}
		out[i] = m
	}
	return out
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
