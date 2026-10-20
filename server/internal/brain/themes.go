package brain

import (
	"encoding/json"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Theme is a colour scheme every client (web, Mac, Android) draws with, so
// one choice in Settings restyles all of them. Colours are "#RRGGBB".
//
// The names follow the original Neon design: surfaces from darkest (void)
// to lightest (raised), then accents. Light themes simply invert the
// surface order (void is the page, raised the most prominent card).
type Theme struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Dark bool   `json:"dark"`
	// Glow turns on neon shadows and the HUD corner ticks; Shape is
	// "chamfer" (cut corners) or "rounded".
	Glow  bool   `json:"glow"`
	Shape string `json:"shape"`

	Void, Base, Panel, Raised, Line string
	Primary, Secondary, Tertiary    string // links/focus, highlights, agents
	Success, Warning, Danger, Info  string
	Text, Dim, Faint                string
}

// MarshalJSON writes colours in lower case keys, matching the rest of the API.
func (t Theme) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{
		"id": t.ID, "name": t.Name, "dark": t.Dark, "glow": t.Glow, "shape": t.Shape,
		"colors": map[string]string{
			"void": t.Void, "base": t.Base, "panel": t.Panel, "raised": t.Raised, "line": t.Line,
			"primary": t.Primary, "secondary": t.Secondary, "tertiary": t.Tertiary,
			"success": t.Success, "warning": t.Warning, "danger": t.Danger, "info": t.Info,
			"text": t.Text, "dim": t.Dim, "faint": t.Faint,
		},
	})
}

var builtinThemes = []Theme{
	{ID: "neon", Name: "Neon Command", Dark: true, Glow: true, Shape: "chamfer",
		Void: "#05060B", Base: "#090B14", Panel: "#0E1120", Raised: "#151A2E", Line: "#23294A",
		Primary: "#00E5FF", Secondary: "#FF2BD6", Tertiary: "#8B5CF6",
		Success: "#3DFF8A", Warning: "#FFB020", Danger: "#FF3B5C", Info: "#3D7BFF",
		Text: "#E6ECFF", Dim: "#8A93B8", Faint: "#4A5278"},
	{ID: "midnight", Name: "Midnight", Dark: true, Shape: "rounded",
		Void: "#0B0E14", Base: "#10141C", Panel: "#161B26", Raised: "#1E2533", Line: "#2A3244",
		Primary: "#7AA2F7", Secondary: "#BB9AF7", Tertiary: "#7DCFFF",
		Success: "#9ECE6A", Warning: "#E0AF68", Danger: "#F7768E", Info: "#7AA2F7",
		Text: "#C0CAF5", Dim: "#828BB8", Faint: "#4B5274"},
	{ID: "dracula", Name: "Dracula", Dark: true, Shape: "rounded",
		Void: "#191A21", Base: "#21222C", Panel: "#282A36", Raised: "#343746", Line: "#44475A",
		Primary: "#BD93F9", Secondary: "#FF79C6", Tertiary: "#8BE9FD",
		Success: "#50FA7B", Warning: "#F1FA8C", Danger: "#FF5555", Info: "#8BE9FD",
		Text: "#F8F8F2", Dim: "#B4B8D0", Faint: "#6272A4"},
	{ID: "nord", Name: "Nord", Dark: true, Shape: "rounded",
		Void: "#242933", Base: "#2E3440", Panel: "#3B4252", Raised: "#434C5E", Line: "#4C566A",
		Primary: "#88C0D0", Secondary: "#B48EAD", Tertiary: "#81A1C1",
		Success: "#A3BE8C", Warning: "#EBCB8B", Danger: "#BF616A", Info: "#5E81AC",
		Text: "#ECEFF4", Dim: "#D8DEE9", Faint: "#7B8598"},
	{ID: "forest", Name: "Forest", Dark: true, Shape: "rounded",
		Void: "#0D1210", Base: "#121A16", Panel: "#18231D", Raised: "#203027", Line: "#2D4236",
		Primary: "#7FD1A4", Secondary: "#E6C27A", Tertiary: "#9CC5E8",
		Success: "#8FD694", Warning: "#E6C27A", Danger: "#E58A7A", Info: "#9CC5E8",
		Text: "#E3EDE6", Dim: "#9DB3A6", Faint: "#5B7466"},
	{ID: "synthwave", Name: "Synthwave", Dark: true, Glow: true, Shape: "chamfer",
		Void: "#120A1F", Base: "#1A1030", Panel: "#241640", Raised: "#2F1D52", Line: "#46307A",
		Primary: "#FF7EDB", Secondary: "#36F9F6", Tertiary: "#FEDE5D",
		Success: "#72F1B8", Warning: "#FEDE5D", Danger: "#FE4450", Info: "#36F9F6",
		Text: "#F4EEFF", Dim: "#B6A6D8", Faint: "#6C5A94"},
	{ID: "solarized-dark", Name: "Solarized Dark", Dark: true, Shape: "rounded",
		Void: "#00212B", Base: "#002B36", Panel: "#073642", Raised: "#0B4250", Line: "#1D5563",
		Primary: "#268BD2", Secondary: "#D33682", Tertiary: "#2AA198",
		Success: "#859900", Warning: "#B58900", Danger: "#DC322F", Info: "#6C71C4",
		Text: "#EEE8D5", Dim: "#93A1A1", Faint: "#586E75"},
	{ID: "high-contrast", Name: "High Contrast", Dark: true, Shape: "rounded",
		Void: "#000000", Base: "#000000", Panel: "#0A0A0A", Raised: "#161616", Line: "#FFFFFF",
		Primary: "#FFD600", Secondary: "#00E5FF", Tertiary: "#FF8AE2",
		Success: "#00FF66", Warning: "#FFB000", Danger: "#FF4040", Info: "#66B2FF",
		Text: "#FFFFFF", Dim: "#E0E0E0", Faint: "#A0A0A0"},
	{ID: "daylight", Name: "Daylight", Dark: false, Shape: "rounded",
		Void: "#F4F6FA", Base: "#EEF1F6", Panel: "#FFFFFF", Raised: "#F8FAFD", Line: "#D9DFE9",
		Primary: "#2563EB", Secondary: "#DB2777", Tertiary: "#7C3AED",
		Success: "#16A34A", Warning: "#D97706", Danger: "#DC2626", Info: "#0891B2",
		Text: "#111827", Dim: "#4B5563", Faint: "#9CA3AF"},
	{ID: "paper", Name: "Paper", Dark: false, Shape: "rounded",
		Void: "#F5F1E8", Base: "#EFE9DC", Panel: "#FBF8F1", Raised: "#FFFDF8", Line: "#DDD3BF",
		Primary: "#9A5B2E", Secondary: "#B0446B", Tertiary: "#4F6F8F",
		Success: "#4D7C3A", Warning: "#B7791F", Danger: "#B83A3A", Info: "#3F6E8C",
		Text: "#2B2620", Dim: "#6B6052", Faint: "#A89C88"},
	{ID: "solarized-light", Name: "Solarized Light", Dark: false, Shape: "rounded",
		Void: "#EEE8D5", Base: "#F3EDDA", Panel: "#FDF6E3", Raised: "#FFFBEF", Line: "#DCD3BA",
		Primary: "#268BD2", Secondary: "#D33682", Tertiary: "#2AA198",
		Success: "#859900", Warning: "#B58900", Danger: "#DC322F", Info: "#6C71C4",
		Text: "#073642", Dim: "#586E75", Faint: "#93A1A1"},
}

var hexColor = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

// Themes returns the built-in themes plus any custom ones dropped into
// <vault>/.brain/themes/*.json (same shape as a GET /api/themes entry).
func (b *Brain) Themes() []Theme {
	out := append([]Theme(nil), builtinThemes...)
	files, _ := filepath.Glob(filepath.Join(b.StateDir(), "themes", "*.json"))
	sort.Strings(files)
	for _, f := range files {
		t, err := loadTheme(f)
		if err != nil {
			log.Printf("theme %s: %v", filepath.Base(f), err)
			continue
		}
		out = append(out, t)
	}
	return out
}

func loadTheme(file string) (Theme, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return Theme{}, err
	}
	var in struct {
		ID, Name, Shape string
		Dark, Glow      bool
		Colors          map[string]string
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return Theme{}, err
	}
	if in.ID == "" {
		in.ID = strings.TrimSuffix(filepath.Base(file), ".json")
	}
	t := Theme{ID: "custom-" + strings.TrimPrefix(in.ID, "custom-"), Name: orName(in.Name, in.ID), Dark: in.Dark, Glow: in.Glow, Shape: in.Shape}
	if t.Shape != "chamfer" {
		t.Shape = "rounded"
	}
	// Missing colours fall back to the closest built-in base theme.
	base := builtinThemes[1]
	if !in.Dark {
		base = builtinThemes[8]
	}
	pick := func(key, def string) string {
		if c := in.Colors[key]; hexColor.MatchString(c) {
			return strings.ToUpper(c)
		}
		return def
	}
	t.Void, t.Base, t.Panel = pick("void", base.Void), pick("base", base.Base), pick("panel", base.Panel)
	t.Raised, t.Line = pick("raised", base.Raised), pick("line", base.Line)
	t.Primary, t.Secondary, t.Tertiary = pick("primary", base.Primary), pick("secondary", base.Secondary), pick("tertiary", base.Tertiary)
	t.Success, t.Warning, t.Danger, t.Info = pick("success", base.Success), pick("warning", base.Warning), pick("danger", base.Danger), pick("info", base.Info)
	t.Text, t.Dim, t.Faint = pick("text", base.Text), pick("dim", base.Dim), pick("faint", base.Faint)
	return t, nil
}

// Theme finds a theme by id.
func (b *Brain) Theme(id string) (Theme, bool) {
	for _, t := range b.Themes() {
		if t.ID == id {
			return t, true
		}
	}
	return Theme{}, false
}

// CurrentTheme is the chosen theme, or Neon.
func (b *Brain) CurrentTheme() Theme {
	if t, ok := b.Theme(b.Settings().Theme); ok {
		return t
	}
	return builtinThemes[0]
}
