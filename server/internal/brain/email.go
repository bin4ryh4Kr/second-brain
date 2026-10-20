package brain

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/secondbrain/server/internal/ai"
	"github.com/secondbrain/server/internal/mail"
	"github.com/secondbrain/server/internal/vault"
)

// Email: the server reads a mailbox (read-only) every few minutes, saves
// each new message as a note in email/ with an AI summary, and can write
// reply drafts into the mailbox's Drafts folder. It never sends mail.

// EmailStatus is what GET /api/email returns: the settings without the
// password, plus how the last check went.
type EmailStatus struct {
	mail.Config
	HasPassword bool   `json:"has_password"`
	LastCheck   int64  `json:"last_check"`
	LastError   string `json:"last_error,omitempty"`
	Imported    int    `json:"imported"` // total messages saved as notes
}

type emailState struct {
	Validity  uint32 `json:"uid_validity"`
	LastUID   uint32 `json:"last_uid"`
	LastCheck int64  `json:"last_check"`
	LastError string `json:"last_error,omitempty"`
	Imported  int    `json:"imported"`
}

type emailStore struct {
	mu    sync.Mutex
	poke  chan struct{} // check now (after settings change)
	check sync.Mutex    // one mailbox check at a time
}

const emailSummarySystem = `You triage the user's business email.
Write clean Markdown with exactly these sections:
## Summary
(1-2 sentences: who wants what)
## Action items
(- [ ] items for the user, or "None")
## Needs reply
(yes or no, then a few words why)
Use only facts from the EMAIL. No preamble.`

func (b *Brain) emailFile() string   { return filepath.Join(b.StateDir(), "email.json") }
func (b *Brain) secretsFile() string { return filepath.Join(b.StateDir(), "secrets.json") }
func (b *Brain) emailStateFile() string {
	return filepath.Join(b.StateDir(), "email-state.json")
}

func readJSON(file string, v any) error {
	data, err := os.ReadFile(file)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func writeJSON(file string, v any, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	data, _ := json.MarshalIndent(v, "", "  ")
	tmp := file + ".tmp"
	if err := os.WriteFile(tmp, append(data, '\n'), mode); err != nil {
		return err
	}
	os.Chmod(tmp, mode)
	return os.Rename(tmp, file)
}

// secrets live in their own 0600 file, never in settings or backups.
type secrets struct {
	EmailPassword string `json:"email_password,omitempty"`
}

func (b *Brain) emailConfig() (mail.Config, error) {
	var c mail.Config
	if err := readJSON(b.emailFile(), &c); err != nil {
		return c, err
	}
	var s secrets
	if err := readJSON(b.secretsFile(), &s); err != nil {
		return c, err
	}
	c.Password = s.EmailPassword
	return c.Defaults(), nil
}

// EmailStatus returns the email settings (without the password).
func (b *Brain) EmailStatus() (EmailStatus, error) {
	c, err := b.emailConfig()
	if err != nil {
		return EmailStatus{}, err
	}
	var st emailState
	readJSON(b.emailStateFile(), &st)
	if c.Skip == nil {
		c.Skip = []string{}
	}
	return EmailStatus{Config: c, HasPassword: c.Password != "", LastCheck: st.LastCheck, LastError: st.LastError, Imported: st.Imported}, nil
}

// EmailInput is PUT /api/email. Password nil or "" keeps the saved one.
type EmailInput struct {
	mail.Config
	Password *string `json:"password"`
}

// SetEmail saves email settings. When the account changes (host or user),
// the read position is reset so the new mailbox starts from c.Days ago.
func (b *Brain) SetEmail(in EmailInput) (EmailStatus, error) {
	old, err := b.emailConfig()
	if err != nil {
		return EmailStatus{}, err
	}
	c := in.Config
	c.Host = strings.TrimSpace(c.Host)
	c.Username = strings.TrimSpace(c.Username)
	c.Password = old.Password
	if in.Password != nil && *in.Password != "" {
		c.Password = *in.Password
	}
	c = c.Defaults()
	if c.Enabled && (c.Host == "" || c.Username == "" || c.Password == "") {
		return EmailStatus{}, fmt.Errorf("%w: host, username and password are needed to turn email on", ErrInvalid)
	}
	if c.Security != "tls" && c.Security != "starttls" {
		return EmailStatus{}, fmt.Errorf("%w: security must be tls or starttls", ErrInvalid)
	}
	if c.PollMinutes < 2 {
		c.PollMinutes = 2
	}
	if c.Days > 90 {
		c.Days = 90
	}
	if err := writeJSON(b.emailFile(), c, 0o644); err != nil {
		return EmailStatus{}, err
	}
	var s secrets
	readJSON(b.secretsFile(), &s)
	s.EmailPassword = c.Password
	if err := writeJSON(b.secretsFile(), s, 0o600); err != nil {
		return EmailStatus{}, err
	}
	if old.Host != c.Host || old.Username != c.Username || old.Folder != c.Folder {
		os.Remove(b.emailStateFile())
	}
	b.pokeEmail()
	return b.EmailStatus()
}

// TestEmail logs in with the given settings (or the saved password).
func (b *Brain) TestEmail(in EmailInput) (int, error) {
	old, _ := b.emailConfig()
	c := in.Config
	c.Password = old.Password
	if in.Password != nil && *in.Password != "" {
		c.Password = *in.Password
	}
	return mail.Test(c)
}

func (b *Brain) pokeEmail() {
	select {
	case b.email.poke <- struct{}{}:
	default:
	}
}

// CheckEmail imports new messages now; it's also what the loop runs.
func (b *Brain) CheckEmail(ctx context.Context) (int, error) {
	b.email.check.Lock()
	defer b.email.check.Unlock()
	c, err := b.emailConfig()
	if err != nil || !c.Enabled {
		return 0, err
	}
	var st emailState
	readJSON(b.emailStateFile(), &st)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	msgs, validity, err := mail.Fetch(ctx, c, st.Validity, st.LastUID, 40)
	if validity != st.Validity {
		st.LastUID = 0
	}
	st.Validity = validity
	n := 0
	for _, m := range msgs {
		if !skipSender(m, c.Skip) {
			if err := b.importEmail(m, c); err != nil {
				log.Printf("email: %v", err)
				continue
			}
			n++
		}
		st.LastUID = max(st.LastUID, m.UID)
	}
	st.LastCheck, st.LastError, st.Imported = time.Now().Unix(), "", st.Imported+n
	if err != nil {
		st.LastError = err.Error()
	}
	writeJSON(b.emailStateFile(), st, 0o644)
	if n > 0 {
		b.Events.Publish(Event{Type: "email", Data: map[string]int{"new": n}})
	}
	return n, err
}

func skipSender(m mail.Message, skip []string) bool {
	from := strings.ToLower(m.From)
	for _, s := range skip {
		if s = strings.ToLower(strings.TrimSpace(s)); s != "" && strings.Contains(from, s) {
			return true
		}
	}
	return false
}

func (b *Brain) importEmail(m mail.Message, c mail.Config) error {
	date := m.Date
	if date.IsZero() {
		date = time.Now()
	}
	body := mail.StripQuoted(m.Text)
	if body == "" {
		body = "(no text)"
	}
	var sb strings.Builder
	if c.Summarize {
		sb.WriteString("_⏳ Summarizing…_\n\n")
	}
	fmt.Fprintf(&sb, "## Message\n\n**From:** %s  \n**To:** %s  \n", m.From, m.To)
	if m.Cc != "" {
		fmt.Fprintf(&sb, "**Cc:** %s  \n", m.Cc)
	}
	fmt.Fprintf(&sb, "**Date:** %s\n\n%s\n", date.Local().Format("Mon 2 Jan 2006 15:04"), truncate(body, 15000))
	meta := map[string]any{
		"from": m.From, "from_addr": m.FromAddr, "to": m.To, "date": date.Format(time.RFC3339),
		"message_id": m.MessageID, "mailbox": c.Folder, "uid": m.UID,
	}
	if m.Cc != "" {
		meta["cc"] = m.Cc
	}
	if m.References != "" {
		meta["references"] = m.References
	}
	n := &vault.Note{
		Path:  b.Vault.Unique("email/" + date.Local().Format("2006-01-02 1504 ") + vault.Slug(m.Subject) + ".md"),
		Title: m.Subject,
		Tags:  []string{"email"},
		Body:  sb.String(),
		Meta:  meta,
	}
	if err := b.Save(n); err != nil {
		return err
	}
	if c.Summarize {
		b.queue("email "+n.Path, func(ctx context.Context) { b.summarizeEmail(ctx, n.Path) })
	}
	return nil
}

func (b *Brain) summarizeEmail(ctx context.Context, p string) {
	n, err := b.Vault.Read(p)
	if err != nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	out, err := b.AI.Complete(ctx, emailSummarySystem, "EMAIL:\n\n"+truncate(n.Body, 5000), 400)
	if n, _ = b.Vault.Read(p); n == nil {
		return
	}
	section := out
	if err != nil {
		section = fmt.Sprintf("_⚠️ No summary: %v_", err)
	}
	n.Body = strings.Replace(n.Body, "_⏳ Summarizing…_", strings.TrimSpace(section), 1)
	if err == nil && needsReply(out) {
		n.Tags = uniqStrings(append(n.Tags, "needs-reply"))
	}
	if err := b.Save(n); err != nil {
		log.Printf("email summary %s: %v", p, err)
	}
}

func needsReply(summary string) bool {
	_, after, ok := strings.Cut(summary, "## Needs reply")
	return ok && strings.HasPrefix(strings.ToLower(strings.TrimSpace(after)), "yes")
}

// emailLoop checks the mailbox on its schedule, or right after settings change.
func (b *Brain) emailLoop(ctx context.Context) {
	timer := time.NewTimer(30 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-b.email.poke:
		case <-timer.C:
		}
		if n, err := b.CheckEmail(ctx); err != nil {
			log.Printf("email: %v", err)
		} else if n > 0 {
			log.Printf("email: %d new message(s)", n)
		}
		c, _ := b.emailConfig()
		if !timer.Stop() {
			select {
			case <-timer.C:
			default:
			}
		}
		timer.Reset(time.Duration(c.Defaults().PollMinutes) * time.Minute)
	}
}

const draftSystem = `You write email replies for the user, in their voice: clear, warm, professional and brief.
Rules:
- Reply to the EMAIL below. Answer its questions; don't repeat it back.
- Use facts from the user's NOTES when they help. Never invent prices, dates, commitments or facts that aren't in the EMAIL, NOTES or INSTRUCTIONS; write [check: …] where the user must fill something in.
- Plain text only: no subject line, no Markdown, no placeholders like [Your Name].
- End before the signature; it is added separately.`

// DraftReply writes a reply to an email note with the chat model, saves it
// in the mailbox's Drafts folder and under the note. It does not send.
func (b *Brain) DraftReply(ctx context.Context, p, instructions string) (string, string, error) {
	if !strings.HasPrefix(p, "email/") {
		return "", "", fmt.Errorf("%w: drafts can only answer notes in email/", ErrInvalid)
	}
	n, err := b.Vault.Read(p)
	if err != nil {
		return "", "", err
	}
	c, err := b.emailConfig()
	if err != nil {
		return "", "", err
	}
	if c.Host == "" || c.Password == "" {
		return "", "", fmt.Errorf("%w: set up email in Settings first", ErrInvalid)
	}
	var notes strings.Builder
	if hits, err := b.Search(ctx, n.Title, 4); err == nil {
		for _, h := range hits {
			if h.Path == p || strings.HasPrefix(h.Path, "email/") {
				continue
			}
			if hn, err := b.Vault.Read(h.Path); err == nil {
				fmt.Fprintf(&notes, "--- %s\n%s\n\n", hn.Title, truncate(hn.Body, 1200))
			}
		}
	}
	_, msg, _ := strings.Cut(n.Body, "## Message")
	prompt := fmt.Sprintf("EMAIL (subject: %s):\n%s\n\nNOTES:\n%s\nINSTRUCTIONS FROM THE USER:\n%s",
		n.Title, truncate(msg, 6000), orNoneText(notes.String()), orNoneText(instructions))
	text, err := b.AI.Chat(ctx, []ai.Message{{Role: "system", Content: draftSystem}, {Role: "user", Content: prompt}}, nil)
	if err != nil {
		return "", "", err
	}
	text = strings.TrimSpace(text)
	if c.Signature != "" {
		text += "\n\n" + strings.TrimSpace(c.Signature)
	}
	subject := n.Title
	if !strings.HasPrefix(strings.ToLower(subject), "re:") {
		subject = "Re: " + subject
	}
	to := fmt.Sprint(n.Meta["from"])
	box, err := mail.SaveDraft(c, mail.Draft{
		To: to, Subject: subject, Body: text,
		InReplyTo: fmt.Sprint(orEmpty(n.Meta["message_id"])), References: fmt.Sprint(orEmpty(n.Meta["references"])),
	})
	if err != nil {
		return text, "", err
	}
	// Keep a copy in the note, so the brain remembers what was proposed.
	n.Body = strings.TrimRight(n.Body, "\n") + fmt.Sprintf("\n\n## Draft reply (%s, saved to %s)\n\n%s\n",
		time.Now().Format("2 Jan 15:04"), box, quoteBlock(text))
	b.Save(n)
	return text, box, nil
}

func orEmpty(v any) any {
	if v == nil {
		return ""
	}
	return v
}

func orNoneText(s string) string {
	if strings.TrimSpace(s) == "" {
		return "(none)\n"
	}
	return s
}

func quoteBlock(s string) string {
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = "> " + l
	}
	return strings.Join(lines, "\n")
}
