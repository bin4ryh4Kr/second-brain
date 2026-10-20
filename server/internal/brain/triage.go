package brain

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/secondbrain/server/internal/vault"
)

// Suggestion is where the AI thinks an inbox note belongs. It's stored in
// the note's frontmatter ("suggested") until the user accepts or changes it.
type Suggestion struct {
	Folder string   `json:"folder"`
	Tags   []string `json:"tags"`
	Title  string   `json:"title"`
}

// InboxItem is an inbox note with its suggestion, if one is ready.
type InboxItem struct {
	Path       string      `json:"path"`
	Title      string      `json:"title"`
	Preview    string      `json:"preview"`
	Modified   int64       `json:"modified"`
	Suggestion *Suggestion `json:"suggestion,omitempty"`
	Pending    bool        `json:"pending"` // attachments still being read
}

// reserved folders hold things the server manages; notes aren't filed there.
var reserved = map[string]bool{"inbox": true, "agents": true, "attachments": true, "daily": true, "email": true}

const triageSystem = `You file notes into the user's second brain.
Reply with JSON only, in this exact shape:
{"folder": "<folder>", "tags": ["<tag>", "<tag>"], "title": "<short title>"}
Rules:
- Prefer one of the EXISTING FOLDERS. Only invent a new folder if none fits; then use one or two lowercase words.
- 1 to 4 tags: lowercase, single words or hyphenated, about the topic (not "note" or "inbox").
- The title is at most 8 words and says what the note is about.`

// QueueTriage asks the AI, in the background, where an inbox note belongs.
func (b *Brain) QueueTriage(p string) {
	if !strings.HasPrefix(p, "inbox/") {
		return
	}
	b.queue("triage "+p, func(ctx context.Context) {
		if err := b.suggest(ctx, p); err != nil {
			log.Printf("triage %s: %v", p, err)
		}
	})
}

func (b *Brain) suggest(ctx context.Context, p string) error {
	n, err := b.Vault.Read(p)
	if err != nil {
		return nil // filed or deleted meanwhile
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	folders := b.Folders()
	prompt := fmt.Sprintf("EXISTING FOLDERS: %s\n\nNOTE TITLE: %s\n\nNOTE:\n%s",
		strings.Join(folders, ", "), n.Title, truncate(n.Body, 2500))
	out, err := b.AI.Complete(ctx, triageSystem, prompt, 120)
	if err != nil {
		return err
	}
	s, err := parseSuggestion(out, folders)
	if err != nil {
		return err
	}
	// Re-read: the user may have edited (or filed) the note while we waited.
	if n, err = b.Vault.Read(p); err != nil {
		return nil
	}
	if n.Meta == nil {
		n.Meta = map[string]any{}
	}
	n.Meta["suggested"] = map[string]any{"folder": s.Folder, "tags": s.Tags, "title": s.Title}
	return b.Save(n)
}

var jsonObject = regexp.MustCompile(`(?s)\{.*\}`)

// parseSuggestion reads the model's JSON, tolerating code fences and chatter
// around it, and cleans every field.
func parseSuggestion(out string, folders []string) (Suggestion, error) {
	var raw struct {
		Folder string   `json:"folder"`
		Tags   []string `json:"tags"`
		Title  string   `json:"title"`
	}
	if err := json.Unmarshal([]byte(jsonObject.FindString(out)), &raw); err != nil {
		return Suggestion{}, fmt.Errorf("model didn't return JSON: %.80q", out)
	}
	s := Suggestion{Folder: cleanFolder(raw.Folder, folders), Title: strings.TrimSpace(raw.Title)}
	if r := []rune(s.Title); len(r) > 80 {
		s.Title = string(r[:80])
	}
	for _, t := range raw.Tags {
		t = strings.Trim(strings.ToLower(strings.Join(strings.Fields(t), "-")), "#-")
		if t != "" && t != "inbox" && t != "note" && len(s.Tags) < 4 {
			s.Tags = append(s.Tags, t)
		}
	}
	if s.Folder == "" {
		return s, fmt.Errorf("no usable folder in %.80q", out)
	}
	return s, nil
}

// cleanFolder turns the model's folder name into a safe top-level folder:
// an existing folder when the names match apart from case, otherwise a
// short lowercase slug. Reserved folders and anything path-like are refused.
func cleanFolder(name string, existing []string) string {
	name = strings.TrimSpace(strings.Trim(name, "/ "))
	for _, f := range existing {
		if strings.EqualFold(f, name) {
			return f
		}
	}
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == ' ' || r == '-' || r == '_':
			b.WriteRune('-')
		}
	}
	slug := strings.Trim(b.String(), "-")
	if slug == "" || len(slug) > 32 || reserved[slug] {
		return ""
	}
	return slug
}

// Folders lists the vault's top-level note folders that notes can be filed
// into, most used first.
func (b *Brain) Folders() []string {
	entries, err := os.ReadDir(b.Vault.Root)
	if err != nil {
		return nil
	}
	counts := map[string]int{}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || strings.HasPrefix(name, ".") || reserved[name] {
			continue
		}
		counts[name], _ = b.Index.Count(name+"/", 0)
	}
	out := make([]string, 0, len(counts))
	for f := range counts {
		out = append(out, f)
	}
	sort.Slice(out, func(i, j int) bool {
		if counts[out[i]] != counts[out[j]] {
			return counts[out[i]] > counts[out[j]]
		}
		return out[i] < out[j]
	})
	return out
}

// Inbox lists inbox notes, newest first, with their suggestions.
func (b *Brain) Inbox(limit int) ([]InboxItem, error) {
	notes, err := b.Index.List("inbox/", limit)
	if err != nil {
		return nil, err
	}
	out := []InboxItem{}
	for _, s := range notes {
		n, err := b.Vault.Read(s.Path)
		if err != nil {
			continue
		}
		it := InboxItem{Path: n.Path, Title: n.Title, Modified: s.Modified, Preview: preview(n.Body),
			Pending: strings.Contains(n.Body, "_⏳ ")}
		if m, ok := n.Meta["suggested"].(map[string]any); ok {
			sug := Suggestion{Folder: str(m["folder"]), Title: str(m["title"])}
			if tags, ok := m["tags"].([]any); ok {
				for _, t := range tags {
					sug.Tags = append(sug.Tags, str(t))
				}
			}
			it.Suggestion = &sug
		}
		out = append(out, it)
	}
	return out, nil
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func preview(body string) string {
	var lines []string
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "![[") || strings.HasPrefix(l, "_⏳") {
			continue
		}
		lines = append(lines, l)
		if len(lines) == 3 {
			break
		}
	}
	return truncate(strings.Join(lines, " "), 200)
}

// File moves an inbox note into a folder with the given tags and title (the
// user's choice, which may differ from the suggestion).
func (b *Brain) File(p string, s Suggestion) (*vault.Note, error) {
	if !strings.HasPrefix(p, "inbox/") {
		return nil, fmt.Errorf("%w: only inbox notes can be filed", ErrInvalid)
	}
	folder := cleanFolder(s.Folder, b.Folders())
	if folder == "" {
		return nil, fmt.Errorf("%w: pick a folder (not inbox, agents, attachments, daily or email)", ErrInvalid)
	}
	return b.Move(p, folder+"/"+path.Base(p), func(n *vault.Note) {
		if n.Meta == nil {
			n.Meta = map[string]any{}
		}
		delete(n.Meta, "suggested")
		tags := []string{}
		for _, t := range n.Tags {
			if t != "inbox" {
				tags = append(tags, t)
			}
		}
		n.Tags = uniqStrings(append(tags, s.Tags...))
		if t := strings.TrimSpace(s.Title); t != "" {
			n.Title = t
		}
		n.Meta["filed"] = time.Now().Format(time.RFC3339)
	})
}

func uniqStrings(ss []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, s := range ss {
		if s = strings.TrimSpace(s); s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
