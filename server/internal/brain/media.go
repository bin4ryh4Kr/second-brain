package brain

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"path"
	"strings"
	"time"

	"github.com/secondbrain/server/internal/ai"
	"github.com/secondbrain/server/internal/vault"
)

// Attachment is a file sent with a capture or chat. Data arrives as base64 in
// JSON, which encoding/json decodes into []byte.
type Attachment struct {
	Name string `json:"name"` // original file name, used for the stored name
	Type string `json:"type"` // MIME type; inferred from Name when empty
	Data []byte `json:"data"`
}

const (
	MaxAttachmentBytes = 25 << 20 // a long voice memo, or a large photo
	MaxAttachments     = 8
)

const describePrompt = `Describe this image for the user's personal notes, so it can be found later by search.
1. One sentence saying what it is.
2. The important details as short bullet points.
3. If there is any readable text (a document, whiteboard, sign, screenshot, receipt), copy it exactly under a line "Text in image:".
Be factual; don't guess at things you can't see.`

type mediaJob struct {
	note string // note path to update
	file string // attachment path in the vault
	kind string // image | audio
}

// kindOf classifies an attachment by its MIME type.
func kindOf(mime string) string {
	switch {
	case strings.HasPrefix(mime, "image/"):
		return "image"
	case strings.HasPrefix(mime, "audio/"):
		return "audio"
	case mime == "application/pdf":
		return "pdf"
	}
	return ""
}

// storeAttachments validates and writes attachments under attachments/,
// returning their vault paths and kinds.
func (b *Brain) storeAttachments(atts []Attachment, now time.Time) ([]string, []string, error) {
	if len(atts) > MaxAttachments {
		return nil, nil, fmt.Errorf("%w: at most %d attachments", vault.ErrBadPath, MaxAttachments)
	}
	var paths, kinds []string
	for _, a := range atts {
		if len(a.Data) == 0 {
			return nil, nil, fmt.Errorf("%w: attachment %q is empty", vault.ErrBadPath, a.Name)
		}
		if len(a.Data) > MaxAttachmentBytes {
			return nil, nil, fmt.Errorf("%w: attachment %q is over %d MB", vault.ErrBadPath, a.Name, MaxAttachmentBytes>>20)
		}
		ext := strings.ToLower(path.Ext(a.Name))
		if vault.AttachmentType(ext) == "" {
			ext = vault.ExtFor(a.Type)
		}
		mime := vault.AttachmentType(ext)
		kind := kindOf(mime)
		if kind == "" {
			return nil, nil, fmt.Errorf("%w: unsupported attachment type %q", vault.ErrBadPath, orName(a.Type, a.Name))
		}
		stem := vault.Slug(strings.TrimSuffix(path.Base(a.Name), path.Ext(a.Name)))
		if a.Name == "" {
			stem = kind
		}
		rel := b.Vault.UniqueFile("attachments/" + now.Format("2006-01-02 1504 ") + stem + ext)
		if err := b.Vault.WriteFile(rel, a.Data); err != nil {
			return nil, nil, err
		}
		paths = append(paths, rel)
		kinds = append(kinds, kind)
	}
	return paths, kinds, nil
}

func orName(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func placeholder(kind, file string) string {
	verb := map[string]string{"image": "Describing", "audio": "Transcribing", "pdf": "Reading"}[kind]
	return fmt.Sprintf("_⏳ %s %s…_", verb, path.Base(file))
}

// CaptureWith is Capture plus photos and recordings. The note is saved at
// once with each attachment embedded; descriptions and transcripts are
// filled in by the media worker, so a slow CPU never blocks the phone.
func (b *Brain) CaptureWith(text, source string, atts []Attachment) (*vault.Note, error) {
	if len(atts) == 0 {
		return b.Capture(text, source)
	}
	now := time.Now()
	paths, kinds, err := b.storeAttachments(atts, now)
	if err != nil {
		return nil, err
	}
	text = strings.TrimSpace(text)
	title := firstLine(text, 60)
	if title == "" {
		title = genericTitle(kinds, now)
	}
	var body strings.Builder
	if text != "" {
		body.WriteString(text + "\n")
	}
	for i, p := range paths {
		fmt.Fprintf(&body, "\n![[%s]]\n\n%s\n", p, placeholder(kinds[i], p))
	}
	n := &vault.Note{
		Path:  b.Vault.Unique("inbox/" + now.Format("2006-01-02 1504 ") + vault.Slug(title) + ".md"),
		Title: title,
		Tags:  []string{"inbox"},
		Body:  body.String(),
		Meta:  map[string]any{"captured": now.Format(time.RFC3339), "attachments": paths},
	}
	if source != "" {
		n.Meta["source"] = source
	}
	if err := b.Save(n); err != nil {
		return nil, err
	}
	for i, p := range paths {
		b.enqueueMedia(mediaJob{note: n.Path, file: p, kind: kinds[i]})
	}
	return n, nil // triage waits until the attachments are read (finishMedia)
}

func genericTitle(kinds []string, now time.Time) string {
	what := "Photo"
	for _, k := range kinds {
		if k == "audio" {
			what = "Voice memo"
			break
		}
		if k == "pdf" {
			what = "Document"
		}
	}
	return what + " " + now.Format("2006-01-02 15:04")
}

func (b *Brain) enqueueMedia(j mediaJob) {
	select {
	case b.mediaQ <- j:
	default:
		log.Printf("media: queue full, skipping %s", j.file)
		b.finishMedia(j, "", errors.New("server busy; re-capture to retry"))
	}
}

func (b *Brain) mediaLoop(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case j := <-b.mediaQ:
			text, err := b.processMedia(ctx, j)
			if ctx.Err() != nil {
				return
			}
			b.finishMedia(j, text, err)
		}
	}
}

func (b *Brain) processMedia(ctx context.Context, j mediaJob) (string, error) {
	file, err := b.Vault.AttachmentPath(j.file)
	if err != nil {
		return "", err
	}
	// Whisper and vision models run at a few tokens per second on a CPU.
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	switch j.kind {
	case "audio":
		return b.Audio.Transcribe(ctx, file)
	case "pdf":
		text, err := b.pdfText(ctx, j.file)
		if err != nil {
			return "", err
		}
		summary, err := b.summarize(ctx, "", text)
		if err != nil {
			return "", err
		}
		return summary + "\n\n**Text**\n\n" + text, nil
	}
	data, err := b.Vault.ReadFile(j.file)
	if err != nil {
		return "", err
	}
	return b.AI.Chat(ctx, []ai.Message{{Role: "user", Content: describePrompt,
		Images: []string{base64.StdEncoding.EncodeToString(data)}}}, nil)
}

// finishMedia swaps the attachment's placeholder for its description or
// transcript. If the user already edited the placeholder away, the result
// is appended instead, so nothing they wrote is overwritten.
func (b *Brain) finishMedia(j mediaJob, text string, err error) {
	n, rerr := b.Vault.Read(j.note)
	if rerr != nil {
		return // note deleted meanwhile
	}
	label := map[string]string{"image": "Image description", "audio": "Transcript", "pdf": "Summary"}[j.kind]
	var section string
	switch {
	case err != nil:
		log.Printf("media %s: %v", j.file, err)
		section = fmt.Sprintf("_⚠️ No %s: %v_", strings.ToLower(label), err)
	case strings.TrimSpace(text) == "":
		section = fmt.Sprintf("_No %s: nothing recognizable._", strings.ToLower(label))
	default:
		section = fmt.Sprintf("**%s**\n\n%s", label, strings.TrimSpace(text))
	}
	ph := placeholder(j.kind, j.file)
	if strings.Contains(n.Body, ph) {
		n.Body = strings.Replace(n.Body, ph, section, 1)
	} else {
		n.Body = strings.TrimRight(n.Body, "\n") + "\n\n" + section + "\n"
	}
	// A voice memo with no typed text gets its title from what was said.
	if j.kind == "audio" && err == nil && strings.HasPrefix(n.Title, "Voice memo ") {
		if t := firstLine(text, 60); t != "" {
			n.Title = t
		}
	}
	if err := b.Save(n); err != nil {
		log.Printf("media %s: saving %s: %v", j.file, j.note, err)
		return
	}
	if !strings.Contains(n.Body, "_⏳ ") {
		b.QueueTriage(n.Path)
	}
}

// ChatAttachments stores the images of a saved chat so the note can embed them.
func (b *Brain) ChatAttachments(images []string) []string {
	var atts []Attachment
	for i, img := range images {
		data, err := base64.StdEncoding.DecodeString(img)
		if err != nil {
			continue
		}
		atts = append(atts, Attachment{Name: fmt.Sprintf("chat image %d.jpg", i+1), Type: "image/jpeg", Data: data})
	}
	paths, _, err := b.storeAttachments(atts, time.Now())
	if err != nil {
		log.Printf("chat attachments: %v", err)
	}
	return paths
}
