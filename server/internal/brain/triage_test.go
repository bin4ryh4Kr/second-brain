package brain

import "testing"

func TestParseSuggestion(t *testing.T) {
	folders := []string{"Clients", "projects"}
	cases := []struct {
		out, folder, tags string
		ok                bool
	}{
		{`{"folder": "clients", "tags": ["Acme Corp", "#invoice"], "title": "Invoice"}`, "Clients", "acme-corp,invoice", true},
		{"Here you go:\n```json\n{\"folder\":\"Recipes\",\"tags\":[\"food\"]}\n```", "recipes", "food", true},
		{`{"folder": "../etc", "tags": []}`, "etc", "", true},
		{`{"folder": "inbox", "tags": ["x"]}`, "", "", false},
		{`{"folder": "agents"}`, "", "", false},
		{`no json at all`, "", "", false},
	}
	for _, c := range cases {
		s, err := parseSuggestion(c.out, folders)
		if (err == nil) != c.ok {
			t.Errorf("%q: err %v", c.out, err)
			continue
		}
		if c.ok && (s.Folder != c.folder || join(s.Tags) != c.tags) {
			t.Errorf("%q: got %q %v", c.out, s.Folder, s.Tags)
		}
	}
}

func join(ss []string) string {
	out := ""
	for i, s := range ss {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}
