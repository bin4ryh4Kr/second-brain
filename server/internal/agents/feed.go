package agents

import (
	"context"
	"encoding/xml"
	"fmt"
	"html"
	"io"
	"net/url"
	"strings"
	"time"

	"github.com/secondbrain/server/internal/web"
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

func FetchFeed(ctx context.Context, url string) ([]Item, error) {
	data, _, err := web.Get(ctx, url, 5<<20)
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
			Title: clean(it.Title), Link: link, Summary: web.StripHTML(it.Description),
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
			Title: clean(e.Title), Link: link, Summary: web.StripHTML(firstNonEmpty(e.Summary, e.Content)),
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

func clean(s string) string { return strings.Join(strings.Fields(html.UnescapeString(s)), " ") }

func firstNonEmpty(ss ...string) string {
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			return strings.TrimSpace(s)
		}
	}
	return ""
}
