// Package agents runs scheduled automations defined as notes in agents/.
// An agent is a Markdown file: frontmatter configures it, the body is its
// instructions. Editing the note (in the Mac app, Obsidian or vim) changes
// the agent — no code or restart needed.
package agents

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/secondbrain/server/internal/vault"
)

const Folder = "agents/"

type Kind string

const (
	Research Kind = "research" // pull RSS/Atom feeds, summarize new items into notes
	Muse     Kind = "muse"     // read recent notes, propose ideas
	Prompt   Kind = "prompt"   // run instructions over notes found by a search query
	Briefing Kind = "briefing" // morning summary: new notes, email, inbox, tasks
)

type Spec struct {
	Name         string        `json:"name"`
	Path         string        `json:"path"`
	Kind         Kind          `json:"kind"`
	Enabled      bool          `json:"enabled"`
	Every        time.Duration `json:"-"`
	EveryText    string        `json:"every"`
	At           string        `json:"at,omitempty"` // "07:00": run daily at this local time instead of every N
	Sources      []string      `json:"sources,omitempty"`
	MaxItems     int           `json:"max_items,omitempty"`
	Output       string        `json:"output"`
	Query        string        `json:"query,omitempty"`
	Lookback     time.Duration `json:"-"`
	LookbackText string        `json:"lookback,omitempty"`
	Instructions string        `json:"instructions"`
}

func FromNote(n *vault.Note) (*Spec, error) {
	m := n.Meta
	s := &Spec{
		Name:         n.Title,
		Path:         n.Path,
		Kind:         Kind(str(m["kind"])),
		Enabled:      true,
		Instructions: strings.TrimSpace(n.Body),
		Query:        str(m["query"]),
		Output:       strings.Trim(str(m["output"]), "/"),
		MaxItems:     num(m["max_items"], 5),
	}
	if v, ok := m["enabled"].(bool); ok {
		s.Enabled = v
	}
	switch s.Kind {
	case Research, Muse, Prompt, Briefing:
	case "":
		return nil, fmt.Errorf("%s: missing 'kind' (research, muse, prompt or briefing)", n.Path)
	default:
		return nil, fmt.Errorf("%s: unknown kind %q", n.Path, s.Kind)
	}
	var err error
	s.EveryText = orDefault(str(m["every"]), "6h")
	if s.Every, err = ParseDuration(s.EveryText); err != nil {
		return nil, fmt.Errorf("%s: every: %w", n.Path, err)
	}
	if s.At = str(m["at"]); s.At != "" {
		if _, err := time.Parse("15:04", s.At); err != nil {
			return nil, fmt.Errorf("%s: at: use a 24-hour time like 07:00", n.Path)
		}
		s.EveryText = "daily"
		s.Every = 24 * time.Hour
	}
	s.LookbackText = orDefault(str(m["lookback"]), "7d")
	if s.Lookback, err = ParseDuration(s.LookbackText); err != nil {
		return nil, fmt.Errorf("%s: lookback: %w", n.Path, err)
	}
	if list, ok := m["sources"].([]any); ok {
		for _, x := range list {
			if u := strings.TrimSpace(fmt.Sprint(x)); u != "" {
				s.Sources = append(s.Sources, u)
			}
		}
	}
	if s.Output == "" {
		s.Output = map[Kind]string{Research: "feed", Muse: "ideas", Prompt: "reports", Briefing: "daily"}[s.Kind]
	}
	if s.Kind == Research && len(s.Sources) == 0 {
		return nil, fmt.Errorf("%s: research agents need 'sources' (RSS/Atom URLs)", n.Path)
	}
	return s, nil
}

// Next is when an agent that last ran at last (unix seconds, 0 = never)
// runs again. Agents with "at" run once a day at that local time; the
// others run every Every, and right away if they never ran.
func (s *Spec) Next(last int64, now time.Time) int64 {
	if s.At == "" {
		if last == 0 {
			return now.Unix()
		}
		return last + int64(s.Every.Seconds())
	}
	t, _ := time.Parse("15:04", s.At)
	from := now
	if last > 0 {
		from = time.Unix(last, 0)
	}
	next := time.Date(from.Year(), from.Month(), from.Day(), t.Hour(), t.Minute(), 0, 0, now.Location())
	if !next.After(from) {
		next = next.AddDate(0, 0, 1)
	}
	return next.Unix()
}

// ParseDuration accepts Go durations plus "d"/"w" units and the words
// hourly/daily/weekly. Minimum interval is 5 minutes to protect the machine.
func ParseDuration(s string) (time.Duration, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "hourly":
		return time.Hour, nil
	case "daily":
		return 24 * time.Hour, nil
	case "weekly":
		return 7 * 24 * time.Hour, nil
	}
	mult := time.Duration(0)
	switch {
	case strings.HasSuffix(s, "d"):
		mult = 24 * time.Hour
	case strings.HasSuffix(s, "w"):
		mult = 7 * 24 * time.Hour
	}
	var d time.Duration
	if mult > 0 {
		n, err := strconv.ParseFloat(strings.TrimSpace(s[:len(s)-1]), 64)
		if err != nil {
			return 0, fmt.Errorf("bad duration %q", s)
		}
		d = time.Duration(n * float64(mult))
	} else {
		var err error
		if d, err = time.ParseDuration(s); err != nil {
			return 0, fmt.Errorf("bad duration %q (try 30m, 6h, 1d, daily)", s)
		}
	}
	if d < 5*time.Minute {
		d = 5 * time.Minute
	}
	return d, nil
}

func str(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

func num(v any, def int) int {
	switch t := v.(type) {
	case int:
		return t
	case float64:
		return int(t)
	case string:
		if n, err := strconv.Atoi(t); err == nil {
			return n
		}
	}
	return def
}

func orDefault(s, def string) string {
	if s == "" {
		return def
	}
	return s
}
