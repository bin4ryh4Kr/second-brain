package agents

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/secondbrain/server/internal/vault"
)

func TestParseDuration(t *testing.T) {
	cases := map[string]time.Duration{
		"30m": 30 * time.Minute, "2h": 2 * time.Hour, "1d": 24 * time.Hour, "daily": 24 * time.Hour,
		"weekly": 7 * 24 * time.Hour, "1m": 5 * time.Minute, // clamped to the 5m minimum
	}
	for in, want := range cases {
		if got, err := ParseDuration(in); err != nil || got != want {
			t.Errorf("%s: got %v %v, want %v", in, got, err, want)
		}
	}
	if _, err := ParseDuration("soon"); err == nil {
		t.Error("expected error for 'soon'")
	}
}

func TestFromNote(t *testing.T) {
	n := &vault.Note{Path: "agents/X.md", Title: "X", Meta: map[string]any{
		"kind": "research", "sources": []any{"https://a/feed"}, "every": "2h", "max_items": 3,
	}}
	s, err := FromNote(n)
	if err != nil || s.Output != "feed" || s.MaxItems != 3 || s.Every != 2*time.Hour || len(s.Sources) != 1 {
		t.Fatalf("got %+v, %v", s, err)
	}
	n.Meta = map[string]any{"kind": "research"}
	if _, err := FromNote(n); err == nil {
		t.Error("research agent without sources should error")
	}
}

func TestTitleKey(t *testing.T) {
	if titleKey("DeepSeek: DeepSeek v4.1 Flash 1017") != titleKey("DeepSeek-DeepSeek v4.1-Flash 1017!") {
		t.Error("expected same key for punctuation variants")
	}
}

func TestFetchFeedRSSAndAtom(t *testing.T) {
	rss := `<?xml version="1.0"?><rss version="2.0"><channel><title>Blog</title>
<item><title>Hello &amp; welcome</title><link>http://www.bing.com/news/apiclick.aspx?url=https%3a%2f%2fexample.com%2fa&amp;c=1</link>
<description><![CDATA[<p>Some <b>text</b></p>]]></description><pubDate>Sat, 17 Oct 2026 10:00:00 +0000</pubDate></item></channel></rss>`
	atom := `<?xml version="1.0"?><feed xmlns="http://www.w3.org/2005/Atom"><title>Atom</title>
<entry><title>Entry</title><link rel="alternate" href="https://example.com/b"/><summary>Sum</summary><updated>2026-10-17T10:00:00Z</updated></entry></feed>`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/atom" {
			w.Write([]byte(atom))
			return
		}
		w.Write([]byte(rss))
	}))
	defer srv.Close()

	items, err := FetchFeed(context.Background(), srv.URL+"/rss")
	if err != nil || len(items) != 1 {
		t.Fatalf("rss: %v %v", items, err)
	}
	if items[0].Title != "Hello & welcome" || items[0].Link != "https://example.com/a" || items[0].Summary != "Some text" {
		t.Errorf("rss item: %+v", items[0])
	}
	items, err = FetchFeed(context.Background(), srv.URL+"/atom")
	if err != nil || len(items) != 1 || items[0].Link != "https://example.com/b" || items[0].Published.IsZero() {
		t.Fatalf("atom: %+v %v", items, err)
	}
}
