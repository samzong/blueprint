package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/samzong/blueprint/internal/workspace"
)

type ProjectsMsg struct {
	Projects []workspace.ProjectSummary
	Err      error
}
type ActionMsg struct {
	Text string
	Err  error
}
type Actions struct {
	Preview, Check func(string) tea.Cmd
	New            func() tea.Cmd
}
type Model struct {
	ctx           context.Context
	root          string
	actions       Actions
	projects      []workspace.ProjectSummary
	cursor        int
	filter        string
	filtering     bool
	loaded        bool
	status        string
	width, height int
}

func New(ctx context.Context, root string, actions Actions) Model {
	return Model{ctx: ctx, root: root, actions: actions, width: 80, height: 24, status: "Scanning Artifacts..."}
}
func (m Model) Init() tea.Cmd {
	return func() tea.Msg {
		projects, err := workspace.ListProjects(m.ctx, m.root, workspace.ListOptions{})
		return ProjectsMsg{projects, err}
	}
}
func (m Model) visible() []workspace.ProjectSummary {
	result := []workspace.ProjectSummary{}
	for _, p := range m.projects {
		if strings.Contains(strings.ToLower(p.Name+" "+p.Preset+" "+p.Path), strings.ToLower(m.filter)) {
			result = append(result, p)
		}
	}
	return result
}
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case ProjectsMsg:
		first := !m.loaded
		m.loaded = true
		m.projects = msg.Projects
		m.cursor = 0
		if msg.Err != nil {
			m.status = msg.Err.Error()
		} else if first || m.status == "Scanning Artifacts..." {
			m.status = fmt.Sprintf("%d Artifacts", len(m.projects))
		}
	case ActionMsg:
		m.status = msg.Text
		if msg.Err != nil {
			m.status = msg.Err.Error()
		}
		return m, m.Init()
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" {
			return m, tea.Quit
		}
		if m.filtering {
			switch key {
			case "enter", "esc":
				m.filtering = false
			case "backspace":
				r := []rune(m.filter)
				if len(r) > 0 {
					m.filter = string(r[:len(r)-1])
				}
			default:
				m.filter += msg.Key().Text
			}
			m.cursor = 0
			return m, nil
		}
		items := m.visible()
		switch key {
		case "q":
			return m, tea.Quit
		case "/":
			m.filtering = true
		case "esc":
			m.filter = ""
			m.cursor = 0
		case "j", "down":
			if m.cursor+1 < len(items) {
				m.cursor++
			}
		case "k", "up":
			if m.cursor > 0 {
				m.cursor--
			}
		case "r":
			m.status = "Scanning Artifacts..."
			return m, m.Init()
		case "n":
			if m.actions.New != nil {
				return m, m.actions.New()
			}
		case "enter", "kpenter", "p", "c":
			if len(items) > 0 {
				if items[m.cursor].Error != "" {
					m.status = items[m.cursor].Error
					break
				}
				action := m.actions.Check
				if key != "c" {
					action = m.actions.Preview
				}
				if action != nil {
					return m, action(items[m.cursor].Path)
				}
			}
		default:
			if msg.Key().Code == tea.KeyEnter && len(items) > 0 {
				if items[m.cursor].Error != "" {
					m.status = items[m.cursor].Error
					break
				}
				if m.actions.Preview != nil {
					return m, m.actions.Preview(items[m.cursor].Path)
				}
			}
		}
	}
	return m, nil
}
func (m Model) View() tea.View {
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	header := accent.Render("Blueprint") + "  Artifacts\n\n"
	items := m.visible()
	var rows []string
	limit := max(1, m.height-12)
	start := max(0, m.cursor-limit+1)
	for i := start; i < len(items) && i < start+limit; i++ {
		marker := "  "
		if i == m.cursor {
			marker = "> "
		}
		row := fmt.Sprintf("%s%s [%s]", marker, Line(items[i].Name), Line(items[i].Preset))
		if i == m.cursor {
			row = accent.Render(row)
		}
		rows = append(rows, row)
	}
	if len(items) == 0 && m.loaded {
		rows = append(rows, "No Artifacts found. Press n to create one.")
	}
	inspector := ""
	if len(items) > 0 {
		p := items[m.cursor]
		theme := "default"
		if p.Theme != nil && *p.Theme != "" {
			theme = *p.Theme
		} else if p.CustomStyle {
			theme = "custom"
		}
		status := "local"
		if p.Deployed {
			status = "deployed"
		}
		inspector = fmt.Sprintf("\nTheme: %s   Status: %s\n%s", Line(theme), status, Line(p.Path))
		if p.URL != nil {
			inspector += "\n" + Line(*p.URL)
		}
		if p.Error != "" {
			inspector += "\nError: " + Line(p.Error)
		}
	}
	filter := ""
	if m.filtering || m.filter != "" {
		filter = "\nFilter: " + Line(m.filter)
	}
	content := header + strings.Join(rows, "\n") + inspector + filter + "\n\n" + Line(m.status) + "\nenter/p preview  c check  n new  / filter  j/k move  r refresh  q quit"
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, max(1, m.width), "...")
	}
	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	return view
}
