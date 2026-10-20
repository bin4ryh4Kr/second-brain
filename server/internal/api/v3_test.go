package api_test

import (
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/backend/memory"
	imapclient "github.com/emersion/go-imap/client"
	imapserver "github.com/emersion/go-imap/server"

	"github.com/secondbrain/server/internal/agents"
	"github.com/secondbrain/server/internal/brain"
	"github.com/secondbrain/server/internal/mail"
	"github.com/secondbrain/server/internal/tlsutil"
	"github.com/secondbrain/server/internal/vault"
)

type inboxResp struct {
	Items   []brain.InboxItem `json:"items"`
	Folders []string          `json:"folders"`
}

func TestInboxTriageAndFiling(t *testing.T) {
	e := setup(t)
	e.do("PUT", "/api/notes/clients/Acme.md", map[string]any{"title": "Acme", "body": "Our biggest client."}, nil)
	var n vault.Note
	if code := e.do("POST", "/api/capture", map[string]string{"text": "Acme sent invoice #42, due Friday"}, &n); code != 201 {
		t.Fatalf("capture: %d", code)
	}
	var inbox inboxResp
	waitFor(t, "a triage suggestion", func() bool {
		e.do("GET", "/api/inbox", nil, &inbox)
		return len(inbox.Items) == 1 && inbox.Items[0].Suggestion != nil
	})
	s := inbox.Items[0].Suggestion
	// "Clients" matches the existing folder; tags are cleaned and "inbox" dropped.
	if s.Folder != "clients" || strings.Join(s.Tags, ",") != "acme,invoice" || s.Title != "Acme invoice" {
		t.Fatalf("suggestion: %+v", s)
	}
	if len(inbox.Folders) == 0 || inbox.Folders[0] != "clients" {
		t.Fatalf("folders: %v", inbox.Folders)
	}

	// Reserved folders and non-inbox notes are refused.
	if code := e.do("POST", "/api/inbox/file", map[string]any{"path": n.Path, "folder": "agents"}, nil); code != 400 {
		t.Fatalf("filing into agents/: want 400, got %d", code)
	}
	if code := e.do("POST", "/api/inbox/file", map[string]any{"path": "clients/Acme.md", "folder": "x"}, nil); code != 400 {
		t.Fatalf("filing a non-inbox note: want 400, got %d", code)
	}

	var filed vault.Note
	if code := e.do("POST", "/api/inbox/file", map[string]any{"path": n.Path, "folder": s.Folder, "tags": s.Tags, "title": s.Title}, &filed); code != 200 {
		t.Fatalf("file: %d", code)
	}
	if !strings.HasPrefix(filed.Path, "clients/") || filed.Title != "Acme invoice" || filed.Meta["suggested"] != nil {
		t.Fatalf("filed note: %+v", filed)
	}
	if strings.Join(filed.Tags, ",") != "acme,invoice" {
		t.Fatalf("tags: %v (inbox tag should be gone)", filed.Tags)
	}
	if code := e.do("GET", "/api/notes/"+strings.ReplaceAll(n.Path, " ", "%20"), nil, nil); code != 404 {
		t.Fatalf("old inbox note should be gone, got %d", code)
	}
	if e.do("GET", "/api/inbox", nil, &inbox); len(inbox.Items) != 0 {
		t.Fatalf("inbox not empty: %+v", inbox.Items)
	}
}

func TestWebClipAndPDF(t *testing.T) {
	pdftotext := fakeTool(t, "pdftotext", `echo "Salon pricing report. `+strings.Repeat("Prices for cuts and colour rose five percent this year. ", 8)+`"`)
	e := setupWith(t, func(b *brain.Brain) { b.PDFTool = pdftotext })
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/post":
			fmt.Fprint(w, `<html><head><title>Pricing in 2026 | Salon Weekly</title></head><body><nav>menu</nav><article><p>`+
				strings.Repeat("Salons are raising prices to keep up with rent and wages this year. ", 10)+`</p></article></body></html>`)
		case "/report.pdf":
			w.Header().Set("Content-Type", "application/pdf")
			fmt.Fprint(w, "%PDF-1.4 fake")
		default:
			http.NotFound(w, r)
		}
	}))
	defer site.Close()

	// A capture that is only a link becomes a clip.
	var n vault.Note
	if code := e.do("POST", "/api/capture", map[string]string{"text": site.URL + "/post"}, &n); code != 201 || !strings.HasPrefix(n.Path, "clips/") {
		t.Fatalf("clip: %d %s", code, n.Path)
	}
	var got *vault.Note
	waitFor(t, "the page summary", func() bool { got = e.note(n.Path); return strings.Contains(got.Body, "## TL;DR") })
	if got.Title != "Pricing in 2026 | Salon Weekly" || !strings.Contains(got.Body, "## Full text") || strings.Contains(got.Body, "menu") {
		t.Fatalf("clipped page: %q\n%s", got.Title, got.Body)
	}

	// An online PDF is stored as an attachment and read with pdftotext.
	if code := e.do("POST", "/api/clip", map[string]string{"url": site.URL + "/report.pdf"}, &n); code != 201 {
		t.Fatalf("pdf clip: %d", code)
	}
	waitFor(t, "the PDF summary", func() bool { got = e.note(n.Path); return strings.Contains(got.Body, "## TL;DR") })
	if !strings.Contains(got.Body, "![[attachments/") || !strings.Contains(got.Body, "rose five percent") {
		t.Fatalf("pdf clip: %s", got.Body)
	}

	// A PDF attached to a capture is summarized like a photo is described.
	code := e.do("POST", "/api/capture", map[string]any{"text": "contract", "attachments": []map[string]any{
		{"name": "contract.pdf", "type": "application/pdf", "data": []byte("%PDF-1.4 x")}}}, &n)
	if code != 201 {
		t.Fatalf("pdf capture: %d", code)
	}
	waitFor(t, "the attachment summary", func() bool { got = e.note(n.Path); return strings.Contains(got.Body, "**Summary**") })

	// Only web addresses can be clipped.
	if code := e.do("POST", "/api/clip", map[string]string{"url": "ftp://example.com/x"}, nil); code != 400 {
		t.Fatalf("non-http clip: want 400, got %d", code)
	}
}

func TestBackupHistoryRestore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	e := setup(t)
	put := func(body string) {
		e.do("PUT", "/api/notes/plans/Q4.md", map[string]any{"title": "Q4", "body": body}, nil)
	}
	snap := func() bool {
		var r struct{ Changed bool }
		if code := e.do("POST", "/api/backup", nil, &r); code != 200 {
			t.Fatalf("backup: %d", code)
		}
		return r.Changed
	}
	put("version one")
	if !snap() {
		t.Fatal("first snapshot should commit")
	}
	if snap() {
		t.Fatal("nothing changed; second snapshot should be a no-op")
	}
	put("version two")
	snap()

	var hist []brain.Snapshot
	if code := e.do("GET", "/api/history/plans/Q4.md", nil, &hist); code != 200 || len(hist) != 2 {
		t.Fatalf("history: %d %+v", code, hist)
	}
	var old vault.Note
	e.do("GET", "/api/version?path=plans/Q4.md&commit="+hist[1].Commit, nil, &old)
	if old.Body != "version one" {
		t.Fatalf("old version: %q", old.Body)
	}
	if code := e.do("GET", "/api/version?path=plans/Q4.md&commit=--output=x", nil, nil); code != 400 {
		t.Fatalf("bad commit id: want 400, got %d", code)
	}
	if code := e.do("POST", "/api/restore", map[string]string{"path": "plans/Q4.md", "commit": hist[1].Commit}, nil); code != 200 {
		t.Fatalf("restore: %d", code)
	}
	if n := e.note("plans/Q4.md"); n.Body != "version one" {
		t.Fatalf("restored: %q", n.Body)
	}
	// The index, settings and secrets in .brain/ never go into backups.
	out, _ := exec.Command("git", "-C", e.b.Vault.Root, "ls-files").Output()
	if strings.Contains(string(out), ".brain/") || !strings.Contains(string(out), "plans/Q4.md") {
		t.Fatalf("tracked files: %s", out)
	}
	var info brain.BackupStatus
	if e.do("GET", "/api/backup", nil, &info); info.Last == nil || !info.Enabled || info.Hour != 3 {
		t.Fatalf("backup info: %+v", info)
	}
}

// imapServer runs an in-memory IMAP server over TLS with a private CA.
func imapServer(t *testing.T) (port int) {
	dir := t.TempDir()
	if err := tlsutil.Init(dir, []string{"127.0.0.1"}); err != nil {
		t.Fatal(err)
	}
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, tlsutil.ServerCert), filepath.Join(dir, tlsutil.ServerKey))
	if err != nil {
		t.Fatal(err)
	}
	caPEM, _ := os.ReadFile(filepath.Join(dir, tlsutil.CACert))
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	mail.RootCAs = pool
	t.Cleanup(func() { mail.RootCAs = nil })

	s := imapserver.New(memory.New())
	s.AllowInsecureAuth = true
	l, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	go s.Serve(l)
	t.Cleanup(func() { s.Close() })
	return l.Addr().(*net.TCPAddr).Port
}

func imapDial(t *testing.T, port int) *imapclient.Client {
	c, err := imapclient.DialTLS(fmt.Sprintf("127.0.0.1:%d", port), &tls.Config{ServerName: "127.0.0.1", RootCAs: mail.RootCAs})
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Login("username", "password"); err != nil {
		t.Fatal(err)
	}
	return c
}

func appendMail(t *testing.T, c *imapclient.Client, from, subject, body string) {
	msg := "From: " + from + "\r\nTo: me@business.com\r\nSubject: " + subject + "\r\nDate: " + time.Now().Format(time.RFC1123Z) +
		"\r\nMessage-ID: <" + strings.ReplaceAll(subject, " ", "") + "@test>\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n" + body
	if err := c.Append("INBOX", nil, time.Now(), bytes.NewBufferString(msg)); err != nil {
		t.Fatal(err)
	}
}

func TestEmailImportAndDraft(t *testing.T) {
	port := imapServer(t)
	c := imapDial(t, port)
	defer c.Logout()
	appendMail(t, c, "Jane Doe <jane@acme.com>", "Quote for Thursday?", "Hi! Could you send the quote by Thursday?\r\n\r\nOn Mon, someone wrote:\r\n> old thread")
	appendMail(t, c, "Weekly <news@letter.com>", "Newsletter", "Ten tips")
	if err := c.Create("Drafts"); err != nil {
		t.Fatal(err)
	}

	e := setup(t)
	cfg := map[string]any{"enabled": true, "host": "127.0.0.1", "port": port, "security": "tls", "username": "username",
		"password": "password", "address": "me@business.com", "name": "Me", "drafts": "Drafts", "summarize": true,
		"skip": []string{"letter.com"}, "signature": "Best,\nMe"}
	if code := e.do("POST", "/api/email/test", cfg, nil); code != 200 {
		t.Fatalf("test connection: %d", code)
	}
	bad := map[string]any{"host": "127.0.0.1", "port": port, "security": "tls", "username": "username", "password": "wrong"}
	if code := e.do("POST", "/api/email/test", bad, nil); code != 502 {
		t.Fatalf("wrong password: want 502, got %d", code)
	}
	var raw map[string]any
	if code := e.do("PUT", "/api/email", cfg, &raw); code != 200 {
		t.Fatalf("save email: %d %v", code, raw)
	}
	if _, leaked := raw["password"]; leaked || raw["has_password"] != true {
		t.Fatalf("password must never be returned: %v", raw)
	}
	if st, _ := os.Stat(filepath.Join(e.b.Vault.Root, ".brain", "secrets.json")); st == nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("secrets file must be 0600: %v", st)
	}
	data, _ := os.ReadFile(filepath.Join(e.b.Vault.Root, ".brain", "email.json"))
	if strings.Contains(string(data), "password") {
		t.Fatalf("password in email.json: %s", data)
	}

	var jane string
	waitFor(t, "the email to be imported and summarized", func() bool {
		notes, _ := e.b.Index.List("email/", 10)
		for _, n := range notes {
			if n.Title == "Quote for Thursday?" {
				jane = n.Path
				return strings.Contains(e.note(n.Path).Body, "## Summary")
			}
		}
		return false
	})
	n := e.note(jane)
	if !strings.Contains(strings.Join(n.Tags, ","), "needs-reply") || strings.Contains(n.Body, "old thread") || n.Meta["from_addr"] != "jane@acme.com" {
		t.Fatalf("email note: tags %v meta %v\n%s", n.Tags, n.Meta, n.Body)
	}
	if notes, _ := e.b.Index.List("email/", 10); len(notes) != 2 { // the seed message and Jane's; the newsletter is skipped
		t.Fatalf("want 2 email notes, got %d", len(notes))
	}
	var r struct{ New int }
	if e.do("POST", "/api/email/check", nil, &r); r.New != 0 {
		t.Fatalf("second check should find nothing new, got %d", r.New)
	}

	// Reading is read-only: Jane's message is still unread.
	if _, err := c.Select("INBOX", false); err != nil {
		t.Fatal(err)
	}
	if ids, _ := c.Search(&imap.SearchCriteria{WithoutFlags: []string{imap.SeenFlag}}); len(ids) != 2 {
		t.Fatalf("messages should stay unread, unseen = %v", ids)
	}

	var d struct{ Draft, Mailbox string }
	if code := e.do("POST", "/api/email/draft", map[string]string{"path": jane, "instructions": "say yes"}, &d); code != 200 {
		t.Fatalf("draft: %d", code)
	}
	if d.Mailbox != "Drafts" || !strings.Contains(d.Draft, "Thursday works") || !strings.HasSuffix(d.Draft, "Best,\nMe") {
		t.Fatalf("draft: %+v", d)
	}
	mb, err := c.Select("Drafts", true)
	if err != nil || mb.Messages != 1 {
		t.Fatalf("drafts mailbox: %v %+v", err, mb)
	}
	ch := make(chan *imap.Message, 1)
	section := &imap.BodySectionName{}
	seq := new(imap.SeqSet)
	seq.AddNum(1)
	if err := c.Fetch(seq, []imap.FetchItem{imap.FetchFlags, section.FetchItem()}, ch); err != nil {
		t.Fatal(err)
	}
	m := <-ch
	body, _ := io.ReadAll(m.GetBody(section))
	if !strings.Contains(string(body), "In-Reply-To: <QuoteforThursday?@test>") || !strings.Contains(string(body), "Subject: Re: Quote for Thursday?") ||
		!strings.Contains(strings.Join(m.Flags, " "), imap.DraftFlag) {
		t.Fatalf("draft message: flags %v\n%s", m.Flags, body)
	}
	if !strings.Contains(e.note(jane).Body, "## Draft reply") {
		t.Fatal("the note should keep a copy of the draft")
	}
	if code := e.do("POST", "/api/email/draft", map[string]string{"path": "clients/x.md"}, nil); code != 400 {
		t.Fatalf("draft for a non-email note: want 400, got %d", code)
	}
}

func TestThemesAndSettings(t *testing.T) {
	e := setup(t)
	var th struct {
		Current string           `json:"current"`
		Themes  []map[string]any `json:"themes"`
	}
	if e.do("GET", "/api/themes", nil, &th); th.Current != "neon" || len(th.Themes) < 10 {
		t.Fatalf("themes: %s, %d", th.Current, len(th.Themes))
	}
	if code := e.do("PUT", "/api/settings", map[string]string{"theme": "nord"}, nil); code != 200 {
		t.Fatalf("set theme: %d", code)
	}
	if e.do("GET", "/api/themes", nil, &th); th.Current != "nord" {
		t.Fatalf("theme not saved: %s", th.Current)
	}
	os.MkdirAll(filepath.Join(e.b.Vault.Root, ".brain", "themes"), 0o755)
	os.WriteFile(filepath.Join(e.b.Vault.Root, ".brain", "themes", "salon.json"),
		[]byte(`{"name": "Salon Pink", "dark": false, "colors": {"primary": "#E91E63", "text": "not-a-colour"}}`), 0o644)
	e.do("GET", "/api/themes", nil, &th)
	last := th.Themes[len(th.Themes)-1]
	colors := last["colors"].(map[string]any)
	if last["id"] != "custom-salon" || colors["primary"] != "#E91E63" || colors["text"] != "#111827" {
		t.Fatalf("custom theme: %v", last)
	}
	for _, bad := range []map[string]any{{"theme": "nope"}, {"agent_model": "embed"}, {"backup_hour": 25}, {"notify_url": "javascript:x"}} {
		if code := e.do("PUT", "/api/settings", bad, nil); code != 400 {
			t.Errorf("PUT settings %v: want 400, got %d", bad, code)
		}
	}
	var s brain.Settings
	if code := e.do("PUT", "/api/settings", map[string]any{"agent_model": "vision", "backup_hour": 4}, &s); code != 200 || s.AgentModel != "vision" || s.Theme != "nord" {
		t.Fatalf("settings: %d %+v", code, s)
	}
	if got := e.b.AI.AgentModel(); got != "vision" {
		t.Fatalf("agent model not applied: %s", got)
	}
}

func TestWebAppServedAndAPIProtected(t *testing.T) {
	e := setup(t)
	for _, p := range []string{"/", "/app.js", "/views.js", "/sw.js", "/manifest.webmanifest", "/some/deep/link"} {
		resp, err := http.Get(e.srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 200 || resp.Header.Get("Content-Security-Policy") == "" {
			t.Fatalf("GET %s: %d csp=%q", p, resp.StatusCode, resp.Header.Get("Content-Security-Policy"))
		}
		if p == "/some/deep/link" && !strings.Contains(string(body), `<div id="app">`) {
			t.Fatalf("unknown paths should serve the app: %.80s", body)
		}
	}
	if resp, _ := http.Get(e.srv.URL + "/missing.js"); resp.StatusCode != 404 {
		t.Fatalf("missing file: want 404, got %d", resp.StatusCode)
	}
	resp, _ := http.Get(e.srv.URL + "/api/inbox")
	if resp.StatusCode != 401 {
		t.Fatalf("API without token: want 401, got %d", resp.StatusCode)
	}
	if code := e.do("GET", "/api/does-not-exist", nil, nil); code != 404 {
		t.Fatalf("unknown API path: want 404, got %d", code)
	}
}

func TestDailyBriefing(t *testing.T) {
	e := setup(t)
	if err := agentsSeedUpgrades(e); err != nil {
		t.Fatal(err)
	}
	e.do("PUT", "/api/notes/feed/2026-10-19 Salon AI.md", map[string]any{"title": "Salon AI", "body": "## TL;DR\nSalons use AI booking."}, nil)
	e.do("PUT", "/api/notes/projects/Launch.md", map[string]any{"title": "Launch", "body": "- [ ] Email the printer"}, nil)
	if code := e.do("POST", "/api/agents/run", map[string]string{"agent": "Daily Briefing"}, nil); code != 202 {
		t.Fatalf("run briefing: %d", code)
	}
	var runs []map[string]any
	waitFor(t, "the briefing", func() bool {
		e.do("GET", "/api/runs?agent=agents/Daily%20Briefing.md", nil, &runs)
		return len(runs) > 0 && runs[0]["status"] != "queued" && runs[0]["status"] != "running"
	})
	if runs[0]["status"] != "ok" {
		t.Fatalf("briefing run: %v", runs[0])
	}
	notes, _ := e.b.Index.List("daily/", 5)
	if len(notes) != 1 || !strings.HasPrefix(notes[0].Title, "Today ") {
		t.Fatalf("daily notes: %+v", notes)
	}
}

func agentsSeedUpgrades(e *env) error { return agents.SeedUpgrades(e.b) }

func TestPairingCodes(t *testing.T) {
	e := setup(t)
	claim := func(code string) (int, string) {
		resp, err := http.Post(e.srv.URL+"/api/pair/claim", "application/json", strings.NewReader(`{"code":"`+code+`"}`))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct{ Token string }
		json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out.Token
	}
	// Making a code needs the token; claiming one doesn't.
	if resp, _ := http.Post(e.srv.URL+"/api/pair/start", "application/json", nil); resp.StatusCode != 401 {
		t.Fatalf("start without token: %d", resp.StatusCode)
	}
	var c struct{ Code string }
	e.do("POST", "/api/pair/start", nil, &c)
	if len(c.Code) != 6 {
		t.Fatalf("code: %q", c.Code)
	}
	if status, tok := claim(c.Code); status != 200 || tok != token {
		t.Fatalf("claim: %d %q", status, tok)
	}
	if status, _ := claim(c.Code); status != 403 {
		t.Fatalf("a code works once; second claim: %d", status)
	}
	// Guessing: after 10 wrong codes, open codes are cancelled and claims lock.
	e.do("POST", "/api/pair/start", nil, &c)
	for i := 0; i < 10; i++ {
		claim(fmt.Sprintf("x%05d", i))
	}
	if status, _ := claim(c.Code); status != 429 {
		t.Fatalf("after 10 wrong guesses: want 429, got %d", status)
	}
}
