// Package tui is the terminal client: `brain tui`. It talks only to the HTTP
// API, so it works the same on the server itself or over SSH from anywhere.
package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/secondbrain/server/internal/agents"
	"github.com/secondbrain/server/internal/ai"
	"github.com/secondbrain/server/internal/brain"
	"github.com/secondbrain/server/internal/client"
	"github.com/secondbrain/server/internal/index"
)

type tab int

const (
	tabDash tab = iota
	tabSearch
	tabChat
	tabAgents
)

var tabNames = []string{"Mission Control", "Search", "Chat", "Agents"}

var (
	accent   = lipgloss.Color("#8B5CF6")
	muted    = lipgloss.Color("#8A8F98")
	good     = lipgloss.Color("#22C55E")
	bad      = lipgloss.Color("#EF4444")
	sTitle   = lipgloss.NewStyle().Bold(true).Foreground(accent)
	sMuted   = lipgloss.NewStyle().Foreground(muted)
	sGood    = lipgloss.NewStyle().Foreground(good)
	sBad     = lipgloss.NewStyle().Foreground(bad)
	sSel     = lipgloss.NewStyle().Foreground(lipgloss.Color("#FFFFFF")).Background(accent)
	sTab     = lipgloss.NewStyle().Padding(0, 2).Foreground(muted)
	sTabOn   = lipgloss.NewStyle().Padding(0, 2).Bold(true).Foreground(lipgloss.Color("#FFFFFF")).Background(accent)
	sSection = lipgloss.NewStyle().Bold(true).MarginTop(1)
	sBox     = lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(accent).Padding(0, 1)
)

// item is one selectable row (a note, a task, a search hit or an agent).
type item struct {
	label  string
	detail string
	path   string
	task   *brain.Task
	agent  string
}

type model struct {
	c      *client.Client
	w, h   int
	tab    tab
	status string
	err    error
	spin   spinner.Model

	dash      *brain.Dashboard
	dashItems []item
	cursor    map[tab]int

	search  textinput.Model
	hits    []item
	agents  []item
	loading bool

	chatIn    textinput.Model
	chatView  viewport.Model
	history   []ai.Message
	streaming bool
	partial   string
	chatCh    chan client.ChatEvent
	sources   []brain.Source

	capturing bool
	capture   textinput.Model

	viewing  bool
	noteView viewport.Model
	noteBack []item
}

func Run(c *client.Client) error {
	// Skip the terminal background-colour query: some terminals (and SSH
	// sessions through tmux) never answer it, which would stall startup.
	// Must run before any widget is created.
	lipgloss.SetHasDarkBackground(true)
	si := textinput.New()
	si.Placeholder = "search your brain…"
	ci := textinput.New()
	ci.Placeholder = "ask anything about your notes…"
	ci.CharLimit = 4000
	cap := textinput.New()
	cap.Placeholder = "capture a thought — Enter to save, Esc to cancel"
	cap.CharLimit = 8000
	sp := spinner.New()
	sp.Spinner = spinner.MiniDot
	m := &model{c: c, search: si, chatIn: ci, capture: cap, spin: sp, cursor: map[tab]int{},
		chatView: viewport.New(80, 20), noteView: viewport.New(80, 20)}
	_, err := tea.NewProgram(m, tea.WithAltScreen()).Run()
	return err
}

// ---- messages

type dashMsg struct {
	d   *brain.Dashboard
	err error
}
type hitsMsg struct {
	hits []index.Hit
	err  error
}
type agentsMsg struct {
	list []agents.Info
	err  error
}
type noteMsg struct {
	n   *client.NoteResp
	err error
}
type chatEvMsg struct {
	ev client.ChatEvent
	ok bool
}
type doneMsg struct {
	status string
	err    error
}
type tickMsg struct{}

func ctx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 30*time.Second)
}

func (m *model) loadDash() tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		d, err := m.c.Dashboard(c)
		return dashMsg{d, err}
	}
}

func (m *model) loadAgents() tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		l, err := m.c.Agents(c)
		return agentsMsg{l, err}
	}
}

func (m *model) doSearch(q string) tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		h, err := m.c.Search(c, q)
		return hitsMsg{h, err}
	}
}

func (m *model) openNote(path string) tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		n, err := m.c.Note(c, path)
		return noteMsg{n, err}
	}
}

func (m *model) action(f func(context.Context) error, okText string) tea.Cmd {
	return func() tea.Msg {
		c, cancel := ctx()
		defer cancel()
		err := f(c)
		return doneMsg{okText, err}
	}
}

func waitChat(ch chan client.ChatEvent) tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-ch
		return chatEvMsg{ev, ok}
	}
}

func tick() tea.Cmd {
	return tea.Tick(20*time.Second, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.loadDash(), m.loadAgents(), m.spin.Tick, tick())
}

// ---- update

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.chatView.Width, m.chatView.Height = msg.Width-2, max(5, msg.Height-8)
		m.noteView.Width, m.noteView.Height = msg.Width-2, max(5, msg.Height-6)
		m.search.Width, m.chatIn.Width, m.capture.Width = msg.Width-6, msg.Width-6, msg.Width-8
		m.renderChat()
		return m, nil

	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spin, cmd = m.spin.Update(msg)
		return m, cmd

	case tickMsg:
		if m.tab == tabDash || m.tab == tabAgents {
			return m, tea.Batch(m.loadDash(), m.loadAgents(), tick())
		}
		return m, tick()

	case dashMsg:
		m.err = msg.err
		if msg.err == nil {
			m.dash = msg.d
			m.buildDashItems()
		}
		return m, nil

	case agentsMsg:
		if msg.err == nil {
			m.agents = nil
			for _, a := range msg.list {
				state := sGood.Render("on")
				if !a.Enabled {
					state = sMuted.Render("off")
				}
				if a.Running {
					state = sTitle.Render("running")
				}
				if a.Error != "" {
					state = sBad.Render("error: " + a.Error)
				}
				m.agents = append(m.agents, item{
					label:  fmt.Sprintf("%-22s %-9s every %-7s", a.Name, a.Kind, a.EveryText),
					detail: fmt.Sprintf("last %s · %s", client.Ago(a.LastRun), state),
					path:   a.Path, agent: a.Name,
				})
			}
		}
		return m, nil

	case hitsMsg:
		m.loading = false
		m.err = msg.err
		m.hits = nil
		for _, h := range msg.hits {
			m.hits = append(m.hits, item{label: h.Title, detail: h.Snippet, path: h.Path})
		}
		m.cursor[tabSearch] = 0
		if len(m.hits) > 0 {
			m.search.Blur()
		}
		return m, nil

	case noteMsg:
		if msg.err != nil {
			m.err = msg.err
			return m, nil
		}
		m.viewing = true
		m.noteBack = nil
		n := msg.n.Note
		var b strings.Builder
		b.WriteString(sTitle.Render(n.Title) + "\n" + sMuted.Render(n.Path+"  "+strings.Join(n.Tags, " #")) + "\n\n")
		b.WriteString(lipgloss.NewStyle().Width(m.noteView.Width - 2).Render(n.Body))
		if len(msg.n.Backlinks) > 0 {
			b.WriteString("\n\n" + sSection.Render("Linked from") + "\n")
			for _, l := range msg.n.Backlinks {
				b.WriteString("  ← " + l.Title + "\n")
			}
		}
		m.noteView.SetContent(b.String())
		m.noteView.GotoTop()
		return m, nil

	case doneMsg:
		m.err = msg.err
		if msg.err == nil {
			m.status = msg.status
		}
		return m, tea.Batch(m.loadDash(), m.loadAgents())

	case chatEvMsg:
		if !msg.ok {
			m.streaming = false
			return m, nil
		}
		e := msg.ev
		if e.Error != "" {
			m.err = fmt.Errorf("%s", e.Error)
			m.streaming = false
			return m, nil
		}
		m.partial += e.Delta
		if e.Done {
			m.history = append(m.history, ai.Message{Role: "assistant", Content: firstNonEmpty(e.Answer, m.partial)})
			m.partial, m.sources, m.streaming = "", e.Sources, false
		}
		m.renderChat()
		return m, waitChat(m.chatCh)

	case tea.KeyMsg:
		return m.key(msg)
	}
	return m, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (m *model) key(k tea.KeyMsg) (tea.Model, tea.Cmd) {
	if k.String() == "ctrl+c" {
		return m, tea.Quit
	}
	if m.capturing {
		switch k.String() {
		case "esc":
			m.capturing = false
			return m, nil
		case "enter":
			text := m.capture.Value()
			m.capturing = false
			m.capture.Reset()
			if strings.TrimSpace(text) == "" {
				return m, nil
			}
			return m, m.action(func(c context.Context) error { _, err := m.c.Capture(c, text); return err }, "captured to inbox")
		}
		var cmd tea.Cmd
		m.capture, cmd = m.capture.Update(k)
		return m, cmd
	}
	if m.viewing {
		switch k.String() {
		case "esc", "q", "backspace":
			m.viewing = false
			return m, nil
		}
		var cmd tea.Cmd
		m.noteView, cmd = m.noteView.Update(k)
		return m, cmd
	}

	// Text inputs swallow keys while focused.
	if m.tab == tabSearch && m.search.Focused() {
		switch k.String() {
		case "enter":
			m.loading = true
			return m, m.doSearch(m.search.Value())
		case "esc", "down":
			m.search.Blur()
			return m, nil
		case "tab":
			return m.switchTab((m.tab + 1) % 4)
		}
		var cmd tea.Cmd
		m.search, cmd = m.search.Update(k)
		return m, cmd
	}
	if m.tab == tabChat {
		switch k.String() {
		case "enter":
			q := strings.TrimSpace(m.chatIn.Value())
			if q == "" || m.streaming {
				return m, nil
			}
			m.chatIn.Reset()
			m.history = append(m.history, ai.Message{Role: "user", Content: q})
			m.streaming, m.partial, m.sources = true, "", nil
			m.chatCh = make(chan client.ChatEvent, 64)
			hist := append([]ai.Message(nil), m.history...)
			go func(ch chan client.ChatEvent) {
				err := m.c.Chat(context.Background(), hist, func(e client.ChatEvent) { ch <- e })
				if err != nil {
					ch <- client.ChatEvent{Error: err.Error()}
				}
				close(ch)
			}(m.chatCh)
			m.renderChat()
			return m, waitChat(m.chatCh)
		case "tab":
			return m.switchTab((m.tab + 1) % 4)
		case "esc":
			return m.switchTab(tabDash)
		case "pgup", "pgdown", "up", "down":
			var cmd tea.Cmd
			m.chatView, cmd = m.chatView.Update(k)
			return m, cmd
		case "ctrl+l":
			m.history, m.sources = nil, nil
			m.renderChat()
			return m, nil
		}
		var cmd tea.Cmd
		m.chatIn, cmd = m.chatIn.Update(k)
		return m, cmd
	}

	items := m.items()
	cur := m.cursor[m.tab]
	switch k.String() {
	case "q":
		return m, tea.Quit
	case "tab":
		return m.switchTab((m.tab + 1) % 4)
	case "shift+tab":
		return m.switchTab((m.tab + 3) % 4)
	case "1", "2", "3", "4":
		return m.switchTab(tab(k.String()[0] - '1'))
	case "/":
		return m.switchTab(tabSearch)
	case "c":
		m.capturing = true
		return m, m.capture.Focus()
	case "up", "k":
		m.cursor[m.tab] = max(0, cur-1)
	case "down", "j":
		m.cursor[m.tab] = min(len(items)-1, cur+1)
	case "g":
		return m, tea.Batch(m.loadDash(), m.loadAgents())
	case "enter":
		if cur < len(items) && items[cur].path != "" {
			return m, m.openNote(items[cur].path)
		}
	case "x":
		if m.tab == tabDash && cur < len(items) && items[cur].task != nil {
			t := items[cur].task
			return m, m.action(func(c context.Context) error { return m.c.CompleteTask(c, t.Path, t.Text) }, "task done ✓")
		}
	case "r":
		if m.tab == tabAgents && cur < len(items) {
			name := items[cur].agent
			return m, m.action(func(c context.Context) error { return m.c.RunAgent(c, name) }, "started "+name)
		}
	}
	return m, nil
}

func (m *model) switchTab(t tab) (tea.Model, tea.Cmd) {
	m.tab = t
	m.search.Blur()
	m.chatIn.Blur()
	switch t {
	case tabSearch:
		return m, m.search.Focus()
	case tabChat:
		return m, m.chatIn.Focus()
	case tabAgents:
		return m, m.loadAgents()
	}
	return m, m.loadDash()
}

func (m *model) items() []item {
	switch m.tab {
	case tabDash:
		return m.dashItems
	case tabSearch:
		return m.hits
	case tabAgents:
		return m.agents
	}
	return nil
}

func (m *model) buildDashItems() {
	d := m.dash
	var out []item
	add := func(prefix string, list []index.Summary) {
		for _, s := range list {
			out = append(out, item{label: prefix + s.Title, detail: client.Ago(s.Modified), path: s.Path})
		}
	}
	for i := range d.Tasks {
		t := d.Tasks[i]
		out = append(out, item{label: "☐ " + t.Text, detail: t.Title, path: t.Path, task: &t})
	}
	add("✦ ", d.Ideas)
	add("◉ ", d.Feed)
	add("▤ ", d.Reports)
	add("✎ ", d.Inbox)
	m.dashItems = out
	if m.cursor[tabDash] >= len(out) {
		m.cursor[tabDash] = max(0, len(out)-1)
	}
}

func (m *model) renderChat() {
	var b strings.Builder
	width := max(20, m.chatView.Width-4)
	wrap := lipgloss.NewStyle().Width(width)
	if len(m.history) == 0 {
		b.WriteString(sMuted.Render("Ask questions about your notes. Answers cite the notes they used.\nctrl+l clears the conversation."))
	}
	for _, msg := range m.history {
		if msg.Role == "user" {
			b.WriteString(sTitle.Render("you") + "\n" + wrap.Render(msg.Content) + "\n\n")
		} else {
			b.WriteString(sGood.Render("brain") + "\n" + wrap.Render(msg.Content) + "\n\n")
		}
	}
	if m.streaming {
		b.WriteString(sGood.Render("brain") + " " + m.spin.View() + "\n" + wrap.Render(m.partial) + "\n")
	}
	if len(m.sources) > 0 {
		b.WriteString(sMuted.Render("sources:") + "\n")
		for _, s := range m.sources {
			b.WriteString(sMuted.Render("  · "+s.Title) + "\n")
		}
	}
	m.chatView.SetContent(b.String())
	m.chatView.GotoBottom()
}

// ---- view

func (m *model) View() string {
	if m.w == 0 {
		return "loading…"
	}
	var tabs []string
	for i, n := range tabNames {
		label := fmt.Sprintf("%d %s", i+1, n)
		if tab(i) == m.tab {
			tabs = append(tabs, sTabOn.Render(label))
		} else {
			tabs = append(tabs, sTab.Render(label))
		}
	}
	header := lipgloss.JoinHorizontal(lipgloss.Top, tabs...)

	var body string
	switch {
	case m.viewing:
		body = m.noteView.View()
	case m.tab == tabDash:
		body = m.viewDash()
	case m.tab == tabSearch:
		body = m.search.View() + "\n\n" + m.viewList(m.hits, m.h-8, true)
		if m.loading {
			body = m.search.View() + "\n\n" + m.spin.View() + " searching…"
		}
	case m.tab == tabChat:
		body = m.chatView.View() + "\n" + sBox.Width(m.w-4).Render(m.chatIn.View())
	case m.tab == tabAgents:
		body = sMuted.Render("Agents are notes in agents/ — edit them in the Mac app, Obsidian or any editor.") +
			"\n\n" + m.viewList(m.agents, m.h-8, true)
	}
	if m.capturing {
		body = sBox.Width(m.w-4).Render(sTitle.Render("Quick capture")+"\n"+m.capture.View()) + "\n\n" + body
	}

	footer := m.footer()
	gap := m.h - lipgloss.Height(header) - lipgloss.Height(body) - lipgloss.Height(footer) - 1
	if gap < 0 {
		lines := strings.Split(body, "\n")
		body = strings.Join(lines[:max(0, len(lines)+gap)], "\n")
		gap = 0
	}
	return header + "\n" + body + strings.Repeat("\n", gap) + "\n" + footer
}

func (m *model) footer() string {
	var keys string
	switch {
	case m.viewing:
		keys = "↑↓ scroll · esc back"
	case m.tab == tabDash:
		keys = "↑↓ move · enter open · x done · c capture · / search · g refresh · q quit"
	case m.tab == tabSearch:
		keys = "enter search · ↓ results · enter open · tab next · c capture"
	case m.tab == tabChat:
		keys = "enter send · ↑↓ scroll · ctrl+l clear · esc back"
	case m.tab == tabAgents:
		keys = "↑↓ move · r run now · enter open config · g refresh"
	}
	line := sMuted.Render(keys)
	if m.err != nil {
		line = sBad.Render("error: "+m.err.Error()) + "  " + line
	} else if m.status != "" {
		line = sGood.Render(m.status) + "  " + line
	}
	return line
}

func (m *model) viewDash() string {
	d := m.dash
	if d == nil {
		return m.spin.View() + " connecting to " + m.c.Base
	}
	ai := sGood.Render("● " + d.AI.ChatModel)
	if !d.AI.OK {
		ai = sBad.Render("● AI offline: " + d.AI.Error)
	}
	s := d.Stats
	stat := func(n int, label string) string {
		return sTitle.Render(fmt.Sprint(n)) + " " + sMuted.Render(label)
	}
	stats := strings.Join([]string{
		stat(s.Notes, "notes"), stat(s.NotesThisWeek, "this week"), stat(s.Inbox, "inbox"),
		stat(s.FeedToday, "researched today"), stat(s.IdeasThisWeek, "idea sets"),
	}, "   ")
	var runs []string
	for i, r := range d.Runs {
		if i >= 3 {
			break
		}
		st := sGood.Render(r.Status)
		if r.Status == "error" {
			st = sBad.Render(r.Status)
		} else if r.Status == "running" {
			st = sTitle.Render(r.Status)
		}
		name := strings.TrimSuffix(strings.TrimPrefix(r.Agent, "agents/"), ".md")
		runs = append(runs, fmt.Sprintf("%s %s %s", name, st, sMuted.Render(client.Ago(r.Started)+" · "+r.Message)))
	}
	head := sTitle.Render(d.Greeting) + "   " + ai + "\n" + stats
	if len(runs) > 0 {
		head += "\n" + sMuted.Render("recent agent runs: ") + "\n  " + strings.Join(runs, "\n  ")
	}
	legend := sMuted.Render("☐ task  ✦ ideas  ◉ research  ▤ report  ✎ inbox")
	return head + "\n\n" + legend + "\n" + m.viewList(m.dashItems, m.h-lipgloss.Height(head)-7, false)
}

func (m *model) viewList(items []item, height int, twoLine bool) string {
	if len(items) == 0 {
		return sMuted.Render("  (nothing here yet)")
	}
	per := 1
	if twoLine {
		per = 2
	}
	rows := max(1, height/per)
	cur := m.cursor[m.tab]
	start := 0
	if cur >= rows {
		start = cur - rows + 1
	}
	var b strings.Builder
	for i := start; i < len(items) && i < start+rows; i++ {
		it := items[i]
		label := truncate(it.label, m.w-20)
		line := " " + label + " " + sMuted.Render(truncate(it.detail, max(0, m.w-lipgloss.Width(label)-6)))
		if twoLine {
			line = " " + label + "\n   " + sMuted.Render(truncate(it.detail, m.w-6))
		}
		if i == cur {
			line = sSel.Render(">") + line
		} else {
			line = " " + line
		}
		b.WriteString(line + "\n")
	}
	return b.String()
}

func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if n <= 1 {
		return ""
	}
	if r := []rune(s); len(r) > n {
		return string(r[:n-1]) + "…"
	}
	return s
}
