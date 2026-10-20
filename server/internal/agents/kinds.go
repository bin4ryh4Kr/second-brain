package agents

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/secondbrain/server/internal/web"
)

// articleChars is how much of an article the model reads. On a CPU, reading
// the prompt is most of the time an agent takes: about 4,000 characters is
// 1,000 tokens, enough for the substance of a news article.
const articleChars = 4000

// research: pull feeds, keep unseen items, summarize each into its own note.
func (r *Runner) research(ctx context.Context, s *Spec) ([]string, error) {
	var items []Item
	var feedErrs []string
	for _, src := range s.Sources {
		got, err := FetchFeed(ctx, src)
		if err != nil {
			feedErrs = append(feedErrs, err.Error())
			continue
		}
		items = append(items, got...)
	}
	if len(items) == 0 && len(feedErrs) > 0 {
		return nil, fmt.Errorf("all feeds failed: %s", strings.Join(feedErrs, "; "))
	}
	// Problems that don't stop the run still belong in its message: a feed
	// that silently fails looks exactly like a feed with nothing new.
	var notes []string
	if len(feedErrs) > 0 {
		notes = append(notes, fmt.Sprintf("%d of %d feeds failed: %s", len(feedErrs), len(s.Sources), strings.Join(feedErrs, "; ")))
	}
	report := func(outputs []string, err error) ([]string, error) {
		if err == nil && len(notes) > 0 {
			err = warning{strings.Join(notes, " · ")}
		}
		return outputs, err
	}
	sort.SliceStable(items, func(i, j int) bool { return items[i].Published.After(items[j].Published) })

	var fresh []Item
	inRun := map[string]bool{}
	for _, it := range items {
		tkey := "title:" + titleKey(it.Title)
		if it.Link == "" || inRun[tkey] || r.B.Index.IsSeen(s.Path, it.Link) || r.B.Index.IsSeen(s.Path, tkey) {
			continue
		}
		inRun[tkey] = true
		if len(fresh) < s.MaxItems {
			fresh = append(fresh, it)
		} else {
			// Older backlog beyond this run's budget is skipped for good, so a
			// newly added feed doesn't trigger hundreds of summaries.
			r.B.Index.MarkSeen(s.Path, it.Link)
			r.B.Index.MarkSeen(s.Path, tkey)
		}
	}
	if len(fresh) == 0 {
		notes = append(notes, fmt.Sprintf("no new articles: all %d in the feeds were already read", len(items)))
	}

	var outputs []string
	for _, it := range fresh {
		if ctx.Err() != nil {
			return outputs, ctx.Err()
		}
		content, quality := web.FetchArticle(ctx, it.Link, articleChars).Text, "full article text"
		if len(content) < 400 {
			content, quality = it.Summary, "feed summary only — the article itself could not be fetched"
		}
		meta := map[string]any{"source_url": it.Link, "source": it.Source, "content": quality}
		if !it.Published.IsZero() {
			meta["published"] = it.Published.Format(time.RFC3339)
		}
		if len(content) < 300 {
			// Too little to summarize honestly: a small model given only a
			// headline will invent details. Save the link for a human instead.
			meta["content"] = "headline only"
			body := fmt.Sprintf("# %s\n\n**Source:** [%s](%s)\n\n> The article couldn't be read automatically "+
				"(paywall, script-only page or blocked), so no AI summary was written. Open the link to read it.\n\n%s",
				it.Title, it.Source, it.Link, content)
			p, err := r.write(s, it.Title, []string{"research", "unread"}, meta, body)
			if err != nil {
				return outputs, err
			}
			r.markDone(s, it)
			outputs = append(outputs, p)
			continue
		}
		prompt := fmt.Sprintf("SOURCE: %s\nTITLE: %s\nURL: %s\nPUBLISHED: %s\nCONTENT AVAILABLE: %s\n\nCONTENT:\n%s\n\n"+
			"Write a research note with exactly these sections:\n"+
			"## TL;DR\n(2-3 sentences)\n## Key points\n(up to 6 bullets of facts stated in CONTENT)\n"+
			"## Why it matters\n(for the user's business, per the standing instructions)\n"+
			"## Content angles\n(3 bullets: post/video/article ideas this enables)\n\n"+
			"STRICT RULE: every fact, number, name and quote must come from CONTENT above. Never invent studies, "+
			"statistics, institutions or quotes. If CONTENT is thin, say so in the TL;DR and keep Key points short.",
			it.Source, it.Title, it.Link, it.Published.Format("2006-01-02"), quality, truncate(content, articleChars))
		summary, err := r.B.AI.Complete(ctx, system(s, "You are a sharp research analyst who briefs a busy founder."), prompt, 700)
		if err != nil {
			return outputs, err
		}
		body := fmt.Sprintf("# %s\n\n**Source:** [%s](%s)\n\n%s", it.Title, it.Source, it.Link, summary)
		p, err := r.write(s, it.Title, []string{"research"}, meta, body)
		if err != nil {
			return outputs, err
		}
		r.markDone(s, it)
		outputs = append(outputs, p)
	}
	if len(feedErrs) > 0 {
		log.Printf("agent %s: some feeds failed: %s", s.Name, strings.Join(feedErrs, "; "))
	}
	return report(outputs, nil)
}

// muse: look at what the user (and the research agents) produced recently and
// propose what to create or do next.
func (r *Runner) muse(ctx context.Context, s *Spec) ([]string, error) {
	since := time.Now().Add(-s.Lookback).Unix()
	recent, err := r.B.Index.Since(since, 200)
	if err != nil {
		return nil, err
	}
	var ctxText strings.Builder
	used := 0
	for _, n := range recent {
		if strings.HasPrefix(n.Path, Folder) || strings.HasPrefix(n.Path, s.Output+"/") {
			continue // don't feed the muse its own ideas or agent configs
		}
		note, err := r.B.Vault.Read(n.Path)
		if err != nil {
			continue
		}
		fmt.Fprintf(&ctxText, "### [[%s]]\n%s\n\n", note.Title, truncate(note.Body, 700))
		if used++; used >= 25 || ctxText.Len() > 16000 {
			break
		}
	}
	if used == 0 {
		return nil, fmt.Errorf("no notes modified in the last %s to draw ideas from", s.LookbackText)
	}
	prompt := fmt.Sprintf("Here are the %d most recent notes from the user's second brain:\n\n%s\n"+
		"Find patterns, tensions and opportunities across them. Propose %d ideas. For each idea use:\n"+
		"## <short punchy title>\n- **What:** one sentence\n- **Why now:** cite the notes that inspired it by copying their [[...]] heading exactly\n"+
		"- **Format:** (e.g. short video, blog post, offer, outreach campaign, process change)\n- **First step:** something doable today\n\n"+
		"Finish with a section `## Pick of the day` naming the single best idea and why.",
		used, ctxText.String(), max(3, min(s.MaxItems, 8)))
	ideas, err := r.B.AI.Complete(ctx, system(s, "You are a creative strategist who spots what to make next from a founder's notes."), prompt, 1500)
	if err != nil {
		return nil, err
	}
	title := "Ideas " + time.Now().Format("2006-01-02 15h")
	p, err := r.write(s, title, []string{"ideas"}, nil, "# "+title+"\n\n"+ideas)
	if err != nil {
		return nil, err
	}
	return []string{p}, nil
}

// prompt: a general-purpose agent. It gathers context by searching the brain
// for `query` (or the instructions) plus recent notes, then follows the
// instructions to produce a report.
func (r *Runner) prompt(ctx context.Context, s *Spec) ([]string, error) {
	if s.Instructions == "" {
		return nil, fmt.Errorf("prompt agents need instructions in the note body")
	}
	q := s.Query
	if q == "" {
		q = truncate(s.Instructions, 300)
	}
	hits, err := r.B.Search(ctx, q, 10)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var ctxText strings.Builder
	addNote := func(path string) {
		if seen[path] || strings.HasPrefix(path, Folder) {
			return
		}
		seen[path] = true
		if n, err := r.B.Vault.Read(path); err == nil {
			fmt.Fprintf(&ctxText, "### [[%s]]\n%s\n\n", n.Title, truncate(n.Body, 1200))
		}
	}
	for _, h := range hits {
		addNote(h.Path)
	}
	recent, _ := r.B.Index.Since(time.Now().Add(-s.Lookback).Unix(), 15)
	for _, n := range recent {
		if ctxText.Len() > 18000 {
			break
		}
		addNote(n.Path)
	}
	prompt := "RELEVANT NOTES FROM THE USER'S SECOND BRAIN:\n\n" + ctxText.String() +
		"\nFollow your standing instructions using these notes. Cite notes by copying their [[...]] heading exactly where you use them."
	out, err := r.B.AI.Complete(ctx, system(s, "You are an autonomous operations agent working for a founder."), prompt, 1500)
	if err != nil {
		return nil, err
	}
	title := s.Name + " " + time.Now().Format("2006-01-02")
	p, err := r.write(s, title, []string{"report"}, nil, "# "+title+"\n\n"+out)
	if err != nil {
		return nil, err
	}
	return []string{p}, nil
}

func truncate(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

func (r *Runner) markDone(s *Spec, it Item) {
	r.B.Index.MarkSeen(s.Path, it.Link)
	r.B.Index.MarkSeen(s.Path, "title:"+titleKey(it.Title))
}

// titleKey normalizes a headline so the same story from two feeds (or with
// different punctuation) is only researched once.
func titleKey(t string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(t) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// briefing: a morning summary of everything that arrived since the last
// briefing (agent notes, clips, email), what's waiting in the inbox and the
// open tasks, written as one "Today" note in daily/.
func (r *Runner) briefing(ctx context.Context, s *Spec) ([]string, error) {
	since := r.B.Index.LastRun(s.Path)
	// LastRun is this run (it was recorded when it was queued); use the one
	// before it, or a day for the first briefing.
	if runs, _ := r.B.Index.Runs(s.Path, 2); len(runs) == 2 {
		since = runs[1].Started
	} else {
		since = time.Now().Add(-24 * time.Hour).Unix()
	}
	recent, err := r.B.Index.Since(since, 300)
	if err != nil {
		return nil, err
	}
	var arrived, mail strings.Builder
	nArrived, nMail := 0, 0
	for _, n := range recent {
		folder, _, _ := strings.Cut(n.Path, "/")
		switch folder {
		case "agents", "daily", "inbox", "attachments":
			continue
		}
		note, err := r.B.Vault.Read(n.Path)
		if err != nil {
			continue
		}
		if folder == "email" {
			if nMail < 20 && mail.Len() < 7000 {
				fmt.Fprintf(&mail, "### [[%s]]\nFrom: %v\n%s\n\n", note.Title, note.Meta["from"], truncate(emailGist(note.Body), 500))
				nMail++
			}
			continue
		}
		if nArrived < 25 && arrived.Len() < 9000 {
			fmt.Fprintf(&arrived, "### [[%s]] (%s)\n%s\n\n", note.Title, folder, truncate(gist(note.Body), 400))
			nArrived++
		}
	}
	inbox, _ := r.B.Inbox(15)
	var inboxText strings.Builder
	for _, it := range inbox {
		fmt.Fprintf(&inboxText, "- [[%s]]", it.Title)
		if it.Suggestion != nil {
			fmt.Fprintf(&inboxText, " (suggested: %s)", it.Suggestion.Folder)
		}
		inboxText.WriteString("\n")
	}
	var tasks strings.Builder
	for _, t := range r.B.OpenTasks(12) {
		fmt.Fprintf(&tasks, "- %s (in [[%s]])\n", t.Text, t.Title)
	}
	if nArrived+nMail+len(inbox) == 0 && tasks.Len() == 0 {
		return nil, warning{"nothing new since the last briefing"}
	}
	prompt := fmt.Sprintf("NEW NOTES SINCE THE LAST BRIEFING (%d):\n%s\nNEW EMAIL (%d):\n%s\nINBOX WAITING TO BE SORTED (%d):\n%s\nOPEN TASKS:\n%s\n"+
		"Write today's briefing with exactly these sections, skipping any that would be empty:\n"+
		"## Top 3 for today\n(the three things most worth the user's attention, each one line with a [[link]])\n"+
		"## What came in\n(group the new notes by theme; one line each, with the [[link]])\n"+
		"## Email that needs you\n(only messages that need a reply or action; who, what, by when)\n"+
		"## Inbox\n(one line: how many notes wait to be sorted)\n"+
		"## Open tasks\n(the most important few, as - [ ] items copied exactly)\n\n"+
		"Copy every [[...]] link exactly as written above. Never invent notes, emails or facts.",
		nArrived, orNone(arrived.String()), nMail, orNone(mail.String()), len(inbox), orNone(inboxText.String()), orNone(tasks.String()))
	out, err := r.B.AI.Complete(ctx, system(s, "You are a chief of staff writing a founder's morning briefing."), prompt, 1200)
	if err != nil {
		return nil, err
	}
	title := "Today " + time.Now().Format("Monday 2 January")
	p, err := r.write(s, title, []string{"briefing"}, nil, "# "+title+"\n\n"+out)
	if err != nil {
		return nil, err
	}
	return []string{p}, nil
}

// gist is the start of a note without its source line, enough for a model
// to know what it's about. Agent notes lead with their TL;DR.
func gist(body string) string {
	if _, after, ok := strings.Cut(body, "## TL;DR"); ok {
		body = after
	}
	var keep []string
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSpace(l)
		if l == "" || strings.HasPrefix(l, "# ") || strings.HasPrefix(l, "**Source:**") || strings.HasPrefix(l, "![[") {
			continue
		}
		keep = append(keep, l)
	}
	return strings.Join(keep, " ")
}

// emailGist prefers the AI summary of an email note over its raw text.
func emailGist(body string) string {
	if _, after, ok := strings.Cut(body, "## Summary"); ok {
		before, _, _ := strings.Cut(after, "## Message")
		return gist(before)
	}
	return gist(body)
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(none)\n"
	}
	return s
}
