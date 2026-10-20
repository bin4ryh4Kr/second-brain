package agents

import (
	"os"
	"path/filepath"

	"github.com/secondbrain/server/internal/brain"
	"github.com/secondbrain/server/internal/vault"
)

// briefingAgent is seeded into every vault, new or upgraded: it only reads
// the user's own notes, so it's useful before it's configured.
var briefingAgent = &vault.Note{
	Path: "agents/Daily Briefing.md", Title: "Daily Briefing", Tags: []string{"agent"},
	Meta: map[string]any{"kind": "briefing", "at": "07:00", "enabled": true},
	Body: `Briefing agent. Every morning at the time above, writes one "Today" note in daily/ with what came in
since yesterday (research, ideas, clips, email), what's waiting in the inbox and your open tasks.

Standing instructions:
- Keep it short enough to read in two minutes.
- Put anything with a deadline or a waiting customer at the top.
`,
}

// SeedUpgrades adds agents introduced after the vault was created, once:
// deleting one afterwards is respected.
func SeedUpgrades(b *brain.Brain) error {
	marker := filepath.Join(b.StateDir(), "seeded-briefing")
	if _, err := os.Stat(marker); err == nil {
		return nil
	}
	if _, err := b.Vault.Read(briefingAgent.Path); err != nil {
		n := *briefingAgent
		if err := b.Save(&n); err != nil {
			return err
		}
	}
	os.MkdirAll(b.StateDir(), 0o755)
	return os.WriteFile(marker, []byte("1\n"), 0o644)
}

// Seed writes starter agents and a welcome note into an empty vault.
func Seed(b *brain.Brain) error {
	if _, err := os.Stat(filepath.Join(b.Vault.Root, "agents")); err == nil {
		return nil
	}
	notes := []*vault.Note{
		{
			Path: "Welcome.md", Title: "Welcome to your Second Brain", Tags: []string{"guide"},
			Body: `# Welcome to your Second Brain

Everything here is a plain Markdown file in your vault folder — you can also open it in Obsidian.

## How it fits together
- **inbox/** — quick captures from the Mac menu bar, terminal or phone.
- **feed/** — research notes written by [[oracle]] from your RSS/news sources.
- **ideas/** — what [[muse]] thinks you should make or do next.
- **reports/** — output from prompt agents like [[weekly growth brief]].
- **agents/** — each agent is a note. Edit its settings (frontmatter) and instructions (body) to change what it does.

## Linking
Write [[Note Name]] to link notes. Links build the graph and help chat find related context.

## Tasks
Any "- [ ]" checkbox in any note shows up on Mission Control.

## Getting started
The starter agents are **paused** so nothing generic is written before they know about you.

- [ ] Describe your company in [[oracle]] and swap its sources for feeds from your industry, then switch it on
- [ ] Describe your company in [[muse]], then switch it on
- [ ] Describe your company in [[weekly growth brief]], then switch it on
`,
		},
		{
			Path: "agents/Oracle.md", Title: "Oracle", Tags: []string{"agent"},
			Meta: map[string]any{
				"kind": "research", "every": "2h", "max_items": 3, "enabled": false,
				"sources": []string{
					"https://techcrunch.com/category/artificial-intelligence/feed/",
					"https://www.theverge.com/rss/ai-artificial-intelligence/index.xml",
					"https://hnrss.org/frontpage?points=200",
				},
			},
			Body: `Research agent. Pulls the newest items from the sources above every 2 hours and writes one briefing note per item into feed/.

Standing instructions:
- Our company: (describe your company, customers and offers here so "Why it matters" is specific).
- Focus on practical things we could use or talk about this week.
- Flag anything that is a direct opportunity or threat for us.

Sources: any RSS or Atom feed URL works — most blogs, news sites, YouTube channels
(https://www.youtube.com/feeds/videos.xml?channel_id=...), subreddits (https://www.reddit.com/r/NAME/.rss)
and Substack newsletters (https://NAME.substack.com/feed) have one.
Keyword news searches (Bing/Google News RSS) also work, but check their terms of use for business use.
`,
		},
		{
			Path: "agents/Muse.md", Title: "Muse", Tags: []string{"agent"},
			Meta: map[string]any{"kind": "muse", "every": "daily", "lookback": "7d", "max_items": 5, "enabled": false},
			Body: `Idea agent. Once a day reads the last 7 days of notes (yours and the research feed) and proposes what to create or do next, saved in ideas/.

Standing instructions:
- Our company: (describe it here).
- Prefer ideas that bring in leads or revenue within 30 days.
- Mix content ideas (short video, posts, articles) with business ideas (offers, outreach, partnerships).
`,
		},
		{
			Path: "agents/Weekly Growth Brief.md", Title: "Weekly Growth Brief", Tags: []string{"agent"},
			Meta: map[string]any{"kind": "prompt", "every": "weekly", "lookback": "7d",
				"query": "growth leads customers revenue marketing sales", "enabled": false},
			Body: `Write a one-page weekly growth brief for the founder:

1. **What happened** — the most important things captured or researched this week.
2. **Opportunities** — 3 concrete growth opportunities, each with a first action.
3. **Open loops** — unfinished tasks or decisions mentioned in notes.
4. **Next week's focus** — one priority and why.

Our company: (describe it here).
`,
		},
	}
	for _, n := range notes {
		if err := b.Save(n); err != nil {
			return err
		}
	}
	return nil
}
