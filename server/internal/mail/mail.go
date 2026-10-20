// Package mail reads a mailbox over IMAP and stores reply drafts in it. It
// never sends mail: drafts wait in the Drafts folder for the user to review
// and send from their normal mail app.
package mail

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/emersion/go-imap"
	"github.com/emersion/go-imap/client"
	_ "github.com/emersion/go-message/charset" // decode ISO-8859-1, Windows-1252 … bodies
	gomail "github.com/emersion/go-message/mail"
)

// Config is an IMAP account. Password is never written to JSON responses.
type Config struct {
	Enabled  bool   `json:"enabled"`
	Host     string `json:"host"`     // e.g. mail.spacemail.com
	Port     int    `json:"port"`     // 993 (TLS) or 143 (STARTTLS)
	Security string `json:"security"` // tls | starttls
	Username string `json:"username"` // usually the full address
	Password string `json:"-"`
	Address  string `json:"address"` // the From address for drafts; "" = Username
	Name     string `json:"name"`    // display name for drafts
	Folder   string `json:"folder"`  // mailbox to read; "" = INBOX
	Drafts   string `json:"drafts"`  // drafts mailbox; "" = find it
	// PollMinutes between checks; Days of history to read the first time.
	PollMinutes int  `json:"poll_minutes"`
	Days        int  `json:"days"`
	Summarize   bool `json:"summarize"` // AI summary + action items per email
	// Skip senders containing any of these (newsletters, no-reply robots).
	Skip      []string `json:"skip"`
	Signature string   `json:"signature"`
}

// Defaults fills unset fields.
func (c Config) Defaults() Config {
	if c.Port == 0 {
		c.Port = 993
	}
	if c.Security == "" {
		c.Security = "tls"
	}
	if c.Folder == "" {
		c.Folder = "INBOX"
	}
	if c.PollMinutes <= 0 {
		c.PollMinutes = 10
	}
	if c.Days <= 0 {
		c.Days = 7
	}
	if c.Address == "" {
		c.Address = c.Username
	}
	return c
}

// Message is one email, reduced to what a note needs.
type Message struct {
	UID        uint32
	MessageID  string
	InReplyTo  string
	References string
	From       string // "Name <addr>"
	FromAddr   string
	To, Cc     string
	Subject    string
	Date       time.Time
	Text       string
}

const timeout = 30 * time.Second

// RootCAs overrides the system's trusted certificates (tests use a
// private CA); nil means the system's.
var RootCAs *x509.CertPool

func dial(c Config) (*client.Client, error) {
	c = c.Defaults()
	if c.Host == "" || c.Username == "" || c.Password == "" {
		return nil, errors.New("email isn't set up: host, username and password are required")
	}
	addr := net.JoinHostPort(c.Host, strconv.Itoa(c.Port))
	d := &net.Dialer{Timeout: timeout}
	cfg := &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12, RootCAs: RootCAs}
	var cl *client.Client
	var err error
	switch c.Security {
	case "starttls":
		if cl, err = client.DialWithDialer(d, addr); err == nil {
			if err = cl.StartTLS(cfg); err != nil {
				cl.Logout()
			}
		}
	case "tls":
		cl, err = client.DialWithDialerTLS(d, addr, cfg)
	default:
		return nil, fmt.Errorf("security must be tls or starttls, not %q", c.Security)
	}
	if err != nil {
		return nil, fmt.Errorf("connecting to %s: %w", addr, err)
	}
	cl.Timeout = timeout
	if err := cl.Login(c.Username, c.Password); err != nil {
		cl.Logout()
		return nil, fmt.Errorf("login failed for %s: %w", c.Username, err)
	}
	return cl, nil
}

// Test logs in and opens the mailbox, returning how many messages it holds.
func Test(c Config) (int, error) {
	c = c.Defaults()
	cl, err := dial(c)
	if err != nil {
		return 0, err
	}
	defer cl.Logout()
	mb, err := cl.Select(c.Folder, true)
	if err != nil {
		return 0, fmt.Errorf("opening %s: %w", c.Folder, err)
	}
	return int(mb.Messages), nil
}

// Fetch returns messages newer than afterUID, oldest first, at most max.
// The mailbox is opened read-only and bodies are peeked, so nothing is
// marked as read. If the mailbox's UIDVALIDITY changed (or afterUID is 0),
// it starts over from the last c.Days days.
func Fetch(ctx context.Context, c Config, validity, afterUID uint32, max int) ([]Message, uint32, error) {
	c = c.Defaults()
	cl, err := dial(c)
	if err != nil {
		return nil, validity, err
	}
	defer cl.Logout()
	mb, err := cl.Select(c.Folder, true)
	if err != nil {
		return nil, validity, fmt.Errorf("opening %s: %w", c.Folder, err)
	}
	crit := imap.NewSearchCriteria()
	if mb.UidValidity != validity || afterUID == 0 {
		afterUID = 0
		crit.Since = time.Now().AddDate(0, 0, -c.Days)
	} else {
		crit.Uid = new(imap.SeqSet)
		crit.Uid.AddRange(afterUID+1, 0) // n:* — always includes the newest, filtered below
	}
	uids, err := cl.UidSearch(crit)
	if err != nil {
		return nil, mb.UidValidity, err
	}
	var want []uint32
	for _, u := range uids {
		if u > afterUID {
			want = append(want, u)
		}
	}
	if len(want) == 0 {
		return nil, mb.UidValidity, nil
	}
	sortUIDs(want)
	if len(want) > max {
		want = want[:max] // oldest first; the rest come next time
	}
	set := new(imap.SeqSet)
	set.AddNum(want...)
	section := &imap.BodySectionName{Peek: true}
	ch := make(chan *imap.Message, 16)
	done := make(chan error, 1)
	go func() { done <- cl.UidFetch(set, []imap.FetchItem{imap.FetchUid, section.FetchItem()}, ch) }()
	var out []Message
	for m := range ch {
		if ctx.Err() != nil {
			continue // drain
		}
		r := m.GetBody(section)
		if r == nil {
			continue
		}
		msg, err := Parse(r)
		if err != nil {
			continue
		}
		msg.UID = m.Uid
		out = append(out, msg)
	}
	if err := <-done; err != nil {
		return out, mb.UidValidity, err
	}
	sortMessages(out)
	return out, mb.UidValidity, ctx.Err()
}

// Parse reads an RFC 5322 message, keeping its plain-text body (or the
// text of its HTML part when there is no plain one).
func Parse(r io.Reader) (Message, error) {
	mr, err := gomail.CreateReader(r)
	if err != nil && mr == nil {
		return Message{}, err
	}
	h := mr.Header
	var msg Message
	msg.Subject, _ = h.Subject()
	if msg.Subject == "" {
		msg.Subject = "(no subject)"
	}
	msg.Date, _ = h.Date()
	msg.MessageID, _ = h.MessageID()
	if ids, _ := h.MsgIDList("In-Reply-To"); len(ids) > 0 {
		msg.InReplyTo = ids[0]
	}
	if ids, _ := h.MsgIDList("References"); len(ids) > 0 {
		msg.References = "<" + strings.Join(ids, "> <") + ">"
	}
	if from, _ := h.AddressList("From"); len(from) > 0 {
		msg.From, msg.FromAddr = formatAddr(from[0]), from[0].Address
	}
	msg.To = addrList(h, "To")
	msg.Cc = addrList(h, "Cc")
	var plain, html string
	for {
		p, err := mr.NextPart()
		if err != nil {
			break
		}
		ih, ok := p.Header.(*gomail.InlineHeader)
		if !ok {
			continue // attachment
		}
		ct, _, _ := ih.ContentType()
		data, _ := io.ReadAll(io.LimitReader(p.Body, 1<<20))
		switch {
		case ct == "text/plain" && plain == "":
			plain = string(data)
		case ct == "text/html" && html == "":
			html = string(data)
		}
	}
	msg.Text = plain
	if strings.TrimSpace(msg.Text) == "" {
		msg.Text = htmlText(html)
	}
	msg.Text = strings.TrimSpace(strings.ReplaceAll(msg.Text, "\r\n", "\n"))
	return msg, nil
}

func addrList(h gomail.Header, key string) string {
	list, _ := h.AddressList(key)
	var out []string
	for _, a := range list {
		out = append(out, formatAddr(a))
	}
	return strings.Join(out, ", ")
}

func formatAddr(a *gomail.Address) string {
	if a.Name == "" {
		return a.Address
	}
	return a.Name + " <" + a.Address + ">"
}

// Draft is a reply to store in the Drafts folder.
type Draft struct {
	To, Cc, Subject, Body string
	InReplyTo, References string
}

// SaveDraft appends a draft (flagged \Draft) to the drafts mailbox and
// returns the mailbox name it used.
func SaveDraft(c Config, d Draft) (string, error) {
	c = c.Defaults()
	cl, err := dial(c)
	if err != nil {
		return "", err
	}
	defer cl.Logout()
	box := c.Drafts
	if box == "" {
		if box, err = findDrafts(cl); err != nil {
			return "", err
		}
	}
	var buf bytes.Buffer
	var h gomail.Header
	h.SetDate(time.Now())
	h.SetAddressList("From", []*gomail.Address{{Name: c.Name, Address: c.Address}})
	if to, err := gomail.ParseAddressList(d.To); err == nil {
		h.SetAddressList("To", to)
	}
	if cc, err := gomail.ParseAddressList(d.Cc); err == nil && d.Cc != "" {
		h.SetAddressList("Cc", cc)
	}
	h.SetSubject(d.Subject)
	h.GenerateMessageID()
	if d.InReplyTo != "" {
		h.Set("In-Reply-To", "<"+d.InReplyTo+">")
		h.Set("References", strings.TrimSpace(d.References+" <"+d.InReplyTo+">"))
	}
	h.Set("Content-Type", "text/plain; charset=utf-8")
	w, err := gomail.CreateSingleInlineWriter(&buf, h)
	if err != nil {
		return "", err
	}
	io.WriteString(w, strings.ReplaceAll(d.Body, "\n", "\r\n"))
	w.Close()
	if err := cl.Append(box, []string{imap.DraftFlag, imap.SeenFlag}, time.Now(), &buf); err != nil {
		return "", fmt.Errorf("saving the draft in %s: %w", box, err)
	}
	return box, nil
}

// findDrafts uses the \Drafts special-use flag, then common names.
func findDrafts(cl *client.Client) (string, error) {
	ch := make(chan *imap.MailboxInfo, 64)
	done := make(chan error, 1)
	go func() { done <- cl.List("", "*", ch) }()
	var names []string
	special := ""
	for m := range ch {
		names = append(names, m.Name)
		for _, a := range m.Attributes {
			if a == `\Drafts` && special == "" {
				special = m.Name
			}
		}
	}
	if err := <-done; err != nil {
		return "", err
	}
	if special != "" {
		return special, nil
	}
	for _, want := range []string{"Drafts", "INBOX.Drafts", "Draft", "INBOX/Drafts"} {
		for _, n := range names {
			if strings.EqualFold(n, want) {
				return n, nil
			}
		}
	}
	return "", errors.New("couldn't find a Drafts folder; set it in the email settings")
}
