package agents

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"
)

type Item struct {
	Title     string
	Link      string
	Summary   string
	Source    string
	Published time.Time
}

// Generic enough for RSS 2.0, Atom and RDF/RSS 1.0.
type feedDoc struct {
	Channel struct {
		Title string    `xml:"title"`
		Items []rssItem `xml:"item"`
	} `xml:"channel"`
	RDFItems []rssItem `xml:"item"` // RSS 1.0 puts items at top level
	Title    string    `xml:"title"`
	Entries  []struct {
		Title string `xml:"title"`
		Links []struct {
			Href string `xml:"href,attr"`
			Rel  string `xml:"rel,attr"`
		} `xml:"link"`
		Summary   string `xml:"summary"`
		Content   string `xml:"content"`
		Updated   string `xml:"updated"`
		Published string `xml:"published"`
	} `xml:"entry"`
}

type rssItem struct {
	Title       string `xml:"title"`
	SourceName  string `xml:"source"` // Google News, Bing (News:Source)
	BingSource  string `xml:"Source"`
	Link        string `xml:"link"`
	GUID        string `xml:"guid"`
	Description string `xml:"description"`
	PubDate     string `xml:"pubDate"`
	Date        string `xml:"date"` // dc:date
}

var httpClient = &http.Client{Timeout: 25 * time.Second}

const userAgent = "Mozilla/5.0 (compatible; SecondBrain/0.1; personal research reader)"

func get(ctx context.Context, url string, max int64) ([]byte, string, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("User-Agent", userAgent)
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, "", err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, "", fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, max))
	return data, resp.Header.Get("Content-Type"), err
}

func FetchFeed(ctx context.Context, url string) ([]Item, error) {
	data, _, err := get(ctx, url, 5<<20)
	if err != nil {
		return nil, err
	}
	var doc feedDoc
	dec := xml.NewDecoder(strings.NewReader(string(data)))
	dec.Strict = false
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	if err := dec.Decode(&doc); err != nil {
		return nil, fmt.Errorf("parse feed %s: %w", url, err)
	}
	source := firstNonEmpty(doc.Channel.Title, doc.Title, url)
	var items []Item
	for _, it := range append(doc.Channel.Items, doc.RDFItems...) {
		link := unwrapLink(firstNonEmpty(strings.TrimSpace(it.Link), it.GUID))
		items = append(items, Item{
			Title: clean(it.Title), Link: link, Summary: StripHTML(it.Description),
			Source:    clean(firstNonEmpty(it.SourceName, it.BingSource, source)),
			Published: parseTime(firstNonEmpty(it.PubDate, it.Date)),
		})
	}
	for _, e := range doc.Entries {
		var link string
		for _, l := range e.Links {
			if l.Rel == "" || l.Rel == "alternate" {
				link = l.Href
				break
			}
		}
		items = append(items, Item{
			Title: clean(e.Title), Link: link, Summary: StripHTML(firstNonEmpty(e.Summary, e.Content)),
			Source: clean(source), Published: parseTime(firstNonEmpty(e.Published, e.Updated)),
		})
	}
	return items, nil
}

// unwrapLink turns aggregator click-tracking links into the real article URL
// so the article text can be fetched.
func unwrapLink(link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return link
	}
	if strings.HasSuffix(u.Host, "bing.com") {
		if real := u.Query().Get("url"); strings.HasPrefix(real, "http") {
			return real
		}
	}
	return link
}

var timeLayouts = []string{time.RFC1123Z, time.RFC1123, time.RFC3339, "Mon, 2 Jan 2006 15:04:05 -0700",
	"Mon, 2 Jan 2006 15:04:05 MST", "2006-01-02T15:04:05Z", "2006-01-02"}

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	for _, l := range timeLayouts {
		if t, err := time.Parse(l, s); err == nil {
			return t
		}
	}
	return time.Time{}
}

var (
	reScript = regexp.MustCompile(`(?is)<(script|style|noscript|svg|nav|footer|header|form)[^>]*>.*?</(script|style|noscript|svg|nav|footer|header|form)>`)
	reBlock  = regexp.MustCompile(`(?i)</?(p|div|br|li|h[1-6]|tr|article|section)[^>]*>`)
	reTag    = regexp.MustCompile(`(?s)<[^>]+>`)
	reSpace  = regexp.MustCompile(`[ \t\r\f]+`)
	reLines  = regexp.MustCompile(`\n\s*\n+`)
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

// FetchArticle returns readable text from a page, or "" on any failure
// (paywalls, JS-only sites); the feed summary is used instead.
func FetchArticle(ctx context.Context, url string, max int) string {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	data, ctype, err := get(ctx, url, 3<<20)
	if err != nil || !strings.Contains(ctype, "html") {
		return ""
	}
	page := string(data)
	// Prefer <article> or <main> when present.
	for _, tag := range []string{"article", "main"} {
		if i := strings.Index(strings.ToLower(page), "<"+tag); i >= 0 {
			if j := strings.LastIndex(strings.ToLower(page), "</"+tag+">"); j > i {
				page = page[i:j]
				break
			}
		}
	}
	text := StripHTML(page)
	// Keep only paragraphs that look like prose.
	var keep []string
	for _, p := range strings.Split(text, "\n\n") {
		if len(strings.Fields(p)) >= 12 {
			keep = append(keep, strings.TrimSpace(p))
		}
	}
	text = strings.Join(keep, "\n\n")
	if r := []rune(text); len(r) > max {
		text = string(r[:max])
	}
	return text
}

func clean(s string) string { return strings.Join(strings.Fields(html.UnescapeString(s)), " ") }

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
