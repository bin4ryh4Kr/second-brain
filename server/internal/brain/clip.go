package brain

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/url"
	"os/exec"
	"strings"
	"time"

	"github.com/secondbrain/server/internal/vault"
	"github.com/secondbrain/server/internal/web"
)

// clipText is how much of a page or PDF is kept in the note for search;
// clipPrompt is how much the model reads to summarize it.
const (
	clipText   = 30000
	clipPrompt = 5000
)

const summarizeSystem = `You summarize documents for the user's personal notes.
Write clean Markdown with exactly these sections:
## TL;DR
(2-3 sentences)
## Key points
(up to 7 bullets)
## Worth remembering
(names, numbers, dates, deadlines or decisions; "None" if there are none)
Every fact must come from the DOCUMENT. Never invent details. No preamble.`

// IsURL reports whether a capture is nothing but a web address, which is
// what the share sheet sends for a page.
func IsURL(s string) bool {
	s = strings.TrimSpace(s)
	if strings.ContainsAny(s, " \n\t") {
		return false
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// Clip saves a web page (or an online PDF) into clips/: the note appears at
// once, and the text and summary are filled in in the background.
func (b *Brain) Clip(link, source string) (*vault.Note, error) {
	now := time.Now()
	u, _ := url.Parse(strings.TrimSpace(link))
	title := u.Host + u.Path
	if len([]rune(title)) > 60 {
		title = string([]rune(title)[:60]) + "…"
	}
	n := &vault.Note{
		Path:  b.Vault.Unique("clips/" + now.Format("2006-01-02 1504 ") + vault.Slug(title) + ".md"),
		Title: title,
		Tags:  []string{"clip"},
		Body:  fmt.Sprintf("**Source:** <%s>\n\n_⏳ Reading the page…_\n", u.String()),
		Meta:  map[string]any{"captured": now.Format(time.RFC3339), "source_url": u.String()},
	}
	if source != "" {
		n.Meta["source"] = source
	}
	if err := b.Save(n); err != nil {
		return nil, err
	}
	b.queue("clip "+n.Path, func(ctx context.Context) { b.finishClip(ctx, n.Path, u.String()) })
	return n, nil
}

func (b *Brain) finishClip(ctx context.Context, notePath, link string) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	page, err := web.Fetch(ctx, link, clipText)
	var pdfFile string
	if err == nil && page.Type == "application/pdf" {
		// Keep the PDF itself, like any attachment, and read its text.
		paths, _, serr := b.storeAttachments([]Attachment{{Name: pdfName(link), Type: "application/pdf", Data: page.Data}}, time.Now())
		if serr != nil {
			err = serr
		} else {
			pdfFile = paths[0]
			page.Text, err = b.pdfText(ctx, pdfFile)
		}
	}
	var summary string
	if err == nil && len(strings.TrimSpace(page.Text)) < 200 {
		err = errors.New("the page had almost no readable text (it may need a login or JavaScript)")
	}
	if err == nil {
		summary, err = b.summarize(ctx, page.Title, page.Text)
	}

	n, rerr := b.Vault.Read(notePath)
	if rerr != nil {
		return // deleted meanwhile
	}
	var body strings.Builder
	fmt.Fprintf(&body, "**Source:** <%s>\n\n", link)
	if pdfFile != "" {
		fmt.Fprintf(&body, "![[%s]]\n\n", pdfFile)
	}
	if err != nil {
		log.Printf("clip %s: %v", link, err)
		fmt.Fprintf(&body, "_⚠️ Couldn't read this page: %v_\n", err)
	} else {
		body.WriteString(summary + "\n\n## Full text\n\n" + page.Text + "\n")
	}
	keepUserText(n, &body)
	n.Body = body.String()
	if page.Title != "" {
		n.Title = page.Title
	}
	if err := b.Save(n); err != nil {
		log.Printf("clip %s: %v", notePath, err)
	}
}

// keepUserText carries over anything the user typed into the note while it
// was being read, so a background update never loses their words.
func keepUserText(n *vault.Note, body *strings.Builder) {
	_, after, ok := strings.Cut(n.Body, "_⏳ Reading the page…_")
	if ok && strings.TrimSpace(after) != "" {
		body.WriteString("\n" + strings.TrimSpace(after) + "\n")
	}
}

func pdfName(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return "document.pdf"
	}
	name := u.Path[strings.LastIndex(u.Path, "/")+1:]
	if !strings.HasSuffix(strings.ToLower(name), ".pdf") {
		name = "document.pdf"
	}
	return name
}

// summarize asks the agent model for a TL;DR of a document.
func (b *Brain) summarize(ctx context.Context, title, text string) (string, error) {
	prompt := "DOCUMENT"
	if title != "" {
		prompt += " (" + title + ")"
	}
	prompt += ":\n\n" + truncate(text, clipPrompt)
	return b.AI.Complete(ctx, summarizeSystem, prompt, 700)
}

// pdfText extracts a PDF attachment's text with poppler's pdftotext. It
// reads at most 40 pages; that covers contracts, invoices and papers.
func (b *Brain) pdfText(ctx context.Context, file string) (string, error) {
	p, err := b.Vault.AttachmentPath(file)
	if err != nil {
		return "", err
	}
	tool := b.PDFTool
	if tool == "" {
		tool = "pdftotext"
	}
	out, err := exec.CommandContext(ctx, tool, "-enc", "UTF-8", "-l", "40", p, "-").Output()
	if errors.Is(err, exec.ErrNotFound) {
		return "", errors.New("pdftotext isn't installed on the server (sudo apt install poppler-utils)")
	}
	if err != nil {
		return "", fmt.Errorf("pdftotext: %w", err)
	}
	text := strings.TrimSpace(string(out))
	if text == "" {
		return "", errors.New("the PDF has no text layer (it's a scan); send it as photos to have it read")
	}
	return truncate(text, clipText), nil
}
