// Package web fetches pages for research agents and web clips, and turns
// HTML into text a small model can read.
package web

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"mime"
	"net"
	"net/http"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const userAgent = "Mozilla/5.0 (compatible; SecondBrain/0.3; personal research reader)"

// ErrBlocked is returned for addresses the server must not fetch for a
// client: its own loopback services (Ollama, the brain API) and link-local
// metadata endpoints.
var ErrBlocked = errors.New("refusing to fetch a loopback or link-local address")

// AllowLoopback lifts the loopback rule; tests serve pages from 127.0.0.1.
var AllowLoopback = false

var dialer = &net.Dialer{
	Timeout: 10 * time.Second,
	Control: func(_, address string, _ syscall.RawConn) error {
		host, _, err := net.SplitHostPort(address)
		if err != nil {
			return err
		}
		ip := net.ParseIP(host)
		if ip != nil && ip.IsLoopback() && AllowLoopback {
			return nil
		}
		if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.IsUnspecified() {
			return ErrBlocked
		}
		return nil
	},
}

// Client checks every connection after DNS resolution, so a hostname that
// points at 127.0.0.1 is refused too.
var Client = &http.Client{
	Timeout:   30 * time.Second,
	Transport: &http.Transport{DialContext: dialer.DialContext, Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: 10 * time.Second},
}

// Get downloads up to max bytes and returns the body and its media type.
func Get(ctx context.Context, url string, max int64) ([]byte, string, error) {
	if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") {
		return nil, "", fmt.Errorf("not a web address: %q", url)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := Client.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, max))
	mt, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	return data, mt, err
}

var (
	reScript = regexp.MustCompile(`(?is)<(script|style|noscript|svg|nav|footer|header|form|aside)[^>]*>.*?</(script|style|noscript|svg|nav|footer|header|form|aside)>`)
	reBlock  = regexp.MustCompile(`(?i)</?(p|div|br|li|h[1-6]|tr|article|section|blockquote|pre)[^>]*>`)
	reTag    = regexp.MustCompile(`(?s)<[^>]+>`)
	reSpace  = regexp.MustCompile(`[ \t\r\f]+`)
	reLines  = regexp.MustCompile(`\n\s*\n+`)
	reTitle  = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reOGT    = regexp.MustCompile(`(?is)<meta[^>]+property=["']og:title["'][^>]+content=["']([^"']+)["']`)
)

// StripHTML is a deliberately simple HTML→text pass: good enough to give a
// small model the gist of an article without pulling in a DOM parser.
func StripHTML(s string) string {
	s = reScript.ReplaceAllString(s, " ")
	s = reBlock.ReplaceAllString(s, "\n")
	s = reTag.ReplaceAllString(s, " ")
	s = html.UnescapeString(s)
	s = reSpace.ReplaceAllString(s, " ")
	s = reLines.ReplaceAllString(s, "\n\n")
	return strings.TrimSpace(s)
}

// Page is a fetched web page reduced to its readable text.
type Page struct {
	Title string
	Text  string
	Type  string // media type, e.g. text/html or application/pdf
	Data  []byte // the raw download, kept for PDFs
}

// Fetch downloads a page or document (up to 25 MB, for PDFs).
func Fetch(ctx context.Context, url string, maxText int) (Page, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	data, mt, err := Get(ctx, url, 25<<20)
	if err != nil {
		return Page{}, err
	}
	p := Page{Type: mt}
	switch {
	case mt == "application/pdf" || strings.HasPrefix(string(data), "%PDF-"):
		p.Type, p.Data = "application/pdf", data
	case strings.Contains(mt, "html"):
		page := string(data)
		if m := reOGT.FindStringSubmatch(page); m != nil {
			p.Title = clean(m[1])
		} else if m := reTitle.FindStringSubmatch(page); m != nil {
			p.Title = clean(m[1])
		}
		p.Text = Readable(page, maxText)
	case strings.HasPrefix(mt, "text/"):
		p.Text = truncate(string(data), maxText)
	default:
		return p, fmt.Errorf("can't read %s pages", orUnknown(mt))
	}
	return p, nil
}

// FetchArticle returns readable text from a page; Text is "" on any
// failure (paywalls, JS-only sites), and callers fall back to a summary.
func FetchArticle(ctx context.Context, url string, max int) Page {
	p, err := Fetch(ctx, url, max)
	if err != nil || p.Type == "application/pdf" {
		return Page{}
	}
	return p
}

// Readable keeps the article body: <article> or <main> when present, and
// only paragraphs that look like prose.
func Readable(page string, max int) string {
	lower := strings.ToLower(page)
	for _, tag := range []string{"article", "main"} {
		if i := strings.Index(lower, "<"+tag); i >= 0 {
			if j := strings.LastIndex(lower, "</"+tag+">"); j > i {
				page = page[i:j]
				break
			}
		}
	}
	var keep []string
	for _, p := range strings.Split(StripHTML(page), "\n\n") {
		if len(strings.Fields(p)) >= 12 {
			keep = append(keep, strings.TrimSpace(p))
		}
	}
	return truncate(strings.Join(keep, "\n\n"), max)
}

func truncate(s string, n int) string {
	if r := []rune(s); n > 0 && len(r) > n {
		return string(r[:n])
	}
	return s
}

func clean(s string) string { return strings.Join(strings.Fields(html.UnescapeString(s)), " ") }

func orUnknown(s string) string {
	if s == "" {
		return "unknown"
	}
	return s
}
