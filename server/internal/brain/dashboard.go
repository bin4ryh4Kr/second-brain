package brain

import (
	"bufio"
	"context"
	"strings"
	"time"

	"github.com/secondbrain/server/internal/index"
)

type Task struct {
	Path  string `json:"path"`
	Title string `json:"title"` // note title
	Text  string `json:"text"`
	Line  int    `json:"line"`
}

type Stats struct {
	Notes         int `json:"notes"`
	NotesThisWeek int `json:"notes_this_week"`
	Inbox         int `json:"inbox"`
	FeedToday     int `json:"feed_today"`
	IdeasThisWeek int `json:"ideas_this_week"`
	Embedded      int `json:"embedded_chunks"`
	PendingEmbeds int `json:"pending_embeds"`
}

type Dashboard struct {
	Stats    Stats           `json:"stats"`
	AI       AIStatus        `json:"ai"`
	Feed     []index.Summary `json:"feed"`
	Ideas    []index.Summary `json:"ideas"`
	Reports  []index.Summary `json:"reports"`
	Inbox    []index.Summary `json:"inbox"`
	Recent   []index.Summary `json:"recent"`
	Tasks    []Task          `json:"tasks"`
	Runs     []index.Run     `json:"runs"`
	Greeting string          `json:"greeting"`
}

type AIStatus struct {
	OK          bool   `json:"ok"`
	Error       string `json:"error,omitempty"`
	URL         string `json:"url"`
	ChatModel   string `json:"chat_model"`
	EmbedModel  string `json:"embed_model"`
	VisionModel string `json:"vision_model"` // the model that will see images; "" = none available
	Audio       bool   `json:"audio"`        // server can transcribe audio attachments
	AudioError  string `json:"audio_error,omitempty"`
}

// AIStatus is cached briefly: dashboards poll it, and pinging an unreachable
// remote Ollama (e.g. a sleeping Mac) costs a full timeout each time.
func (b *Brain) AIStatus(ctx context.Context) AIStatus {
	b.aiMu.Lock()
	defer b.aiMu.Unlock()
	if time.Since(b.aiAt) < 15*time.Second {
		return b.aiCached
	}
	chat, _, embed := b.AI.Models()
	s := AIStatus{URL: b.AI.BaseURL, ChatModel: chat, EmbedModel: embed, OK: true}
	if err := b.AI.Ping(ctx); err != nil {
		s.OK, s.Error = false, err.Error()
	} else {
		s.VisionModel, _ = b.AI.VisionModel(ctx)
	}
	if err := b.Audio.Check(); err != nil {
		s.AudioError = err.Error()
	} else {
		s.Audio = true
	}
	b.aiCached, b.aiAt = s, time.Now()
	return s
}

// forgetAIStatus makes the next AIStatus call re-check, after a model switch.
func (b *Brain) forgetAIStatus() {
	b.aiMu.Lock()
	b.aiAt = time.Time{}
	b.aiMu.Unlock()
}

func (b *Brain) Dashboard(ctx context.Context) (*Dashboard, error) {
	now := time.Now()
	day := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
	week := now.AddDate(0, 0, -7).Unix()
	d := &Dashboard{AI: b.AIStatus(ctx)}
	var err error
	ix := b.Index
	if d.Stats.Notes, err = ix.Count("", 0); err != nil {
		return nil, err
	}
	d.Stats.NotesThisWeek, _ = ix.Count("", week)
	d.Stats.Inbox, _ = ix.Count("inbox/", 0)
	d.Stats.FeedToday, _ = ix.Count("feed/", day)
	d.Stats.IdeasThisWeek, _ = ix.Count("ideas/", week)
	_, _, embed := b.AI.Models()
	d.Stats.Embedded = ix.ChunkCount(embed)
	d.Stats.PendingEmbeds = b.PendingEmbeds()
	d.Feed, _ = ix.List("feed/", 8)
	d.Ideas, _ = ix.List("ideas/", 5)
	d.Reports, _ = ix.List("reports/", 5)
	d.Inbox, _ = ix.List("inbox/", 8)
	d.Recent, _ = ix.List("", 10)
	d.Runs, _ = ix.Runs("", 10)
	d.Tasks = b.OpenTasks(25)
	switch h := now.Hour(); {
	case h < 12:
		d.Greeting = "Good morning"
	case h < 18:
		d.Greeting = "Good afternoon"
	default:
		d.Greeting = "Good evening"
	}
	return d, nil
}

// OpenTasks collects unchecked "- [ ]" items across the vault.
func (b *Brain) OpenTasks(limit int) []Task {
	notes, _ := b.Index.WithOpenTasks(100)
	out := []Task{}
	for _, s := range notes {
		n, err := b.Vault.Read(s.Path)
		if err != nil {
			continue
		}
		sc := bufio.NewScanner(strings.NewReader(n.Body))
		line := 0
		for sc.Scan() {
			line++
			t := strings.TrimSpace(sc.Text())
			if rest, ok := strings.CutPrefix(t, "- [ ]"); ok && strings.TrimSpace(rest) != "" {
				out = append(out, Task{Path: s.Path, Title: s.Title, Text: strings.TrimSpace(rest), Line: line})
				if len(out) >= limit {
					return out
				}
			}
		}
	}
	return out
}

// CompleteTask ticks the checkbox for a task, matched by its text so a stale
// line number from a client can't tick the wrong item.
func (b *Brain) CompleteTask(path, text string) error {
	n, err := b.Vault.Read(path)
	if err != nil {
		return err
	}
	lines := strings.Split(n.Body, "\n")
	for i, l := range lines {
		t := strings.TrimSpace(l)
		if rest, ok := strings.CutPrefix(t, "- [ ]"); ok && strings.TrimSpace(rest) == text {
			lines[i] = strings.Replace(l, "- [ ]", "- [x]", 1)
			n.Body = strings.Join(lines, "\n")
			return b.Save(n)
		}
	}
	return nil
}
