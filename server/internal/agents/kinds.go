package agents

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"
)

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

	var outputs []string
	for _, it := range fresh {
		if ctx.Err() != nil {
			return outputs, ctx.Err()
		}
		content, quality := FetchArticle(ctx, it.Link, 6000), "full article text"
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
			it.Source, it.Title, it.Link, it.Published.Format("2006-01-02"), quality, truncate(content, 6000))
		summary, err := r.B.AI.Complete(ctx, system(s, "You are a sharp research analyst who briefs a busy founder."), prompt)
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
	return outputs, nil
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
	ideas, err := r.B.AI.Complete(ctx, system(s, "You are a creative strategist who spots what to make next from a founder's notes."), prompt)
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
	out, err := r.B.AI.Complete(ctx, system(s, "You are an autonomous operations agent working for a founder."), prompt)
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
