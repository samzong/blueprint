package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/samzong/blueprint/internal/workspace"
)

var ErrCancelled = errors.New("selection cancelled")

type Mode int

const (
	ModeWorkbench Mode = iota
	ModePick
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
	Preview func(string) tea.Cmd
	Deploy  func(string) tea.Cmd
	Check   func(string) tea.Cmd
	New     func() tea.Cmd
}

type Model struct {
	ctx           context.Context
	mode          Mode
	root          string
	title         string
	actions       Actions
	rows          []ArtifactRow
	cursor        int
	filter        string
	filtering     bool
	loaded        bool
	status        string
	selected      string
	cancelled     bool
	width, height int
}

func New(ctx context.Context, root string, actions Actions) Model {
	return Model{
		ctx:     ctx,
		mode:    ModeWorkbench,
		root:    root,
		title:   "Artifacts",
		actions: actions,
		width:   80,
		height:  24,
		status:  "Scanning Artifacts...",
	}
}

func NewPicker(root, title string, projects []workspace.ProjectSummary) Model {
	if strings.TrimSpace(title) == "" {
		title = "Select an Artifact"
	}
	rows := ProjectRows(root, projects)
	return Model{
		mode:   ModePick,
		root:   root,
		title:  Line(title),
		rows:   rows,
		loaded: true,
		width:  80,
		height: 24,
		status: fmt.Sprintf("%d Artifacts", len(rows)),
	}
}

func Pick(ctx context.Context, root, title string, projects []workspace.ProjectSummary, in io.Reader, out io.Writer) (string, error) {
	final, err := tea.NewProgram(
		NewPicker(root, title, projects),
		tea.WithContext(ctx),
		tea.WithInput(in),
		tea.WithOutput(out),
	).Run()
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", err
	}
	result, ok := final.(Model)
	if !ok || result.cancelled || result.selected == "" {
		return "", ErrCancelled
	}
	return result.selected, nil
}

func (m Model) Selected() string { return m.selected }

func (m Model) Cancelled() bool { return m.cancelled }

func (m Model) Init() tea.Cmd {
	if m.mode == ModePick {
		return nil
	}
	return func() tea.Msg {
		projects, err := workspace.ListProjects(m.ctx, m.root, workspace.ListOptions{})
		return ProjectsMsg{projects, err}
	}
}

func (m Model) visible() []ArtifactRow {
	result := make([]ArtifactRow, 0, len(m.rows))
	for _, r := range m.rows {
		if r.Matches(m.filter) {
			result = append(result, r)
		}
	}
	return result
}

func (m *Model) clampCursor(preferredPath string) {
	items := m.visible()
	if len(items) == 0 {
		m.cursor = 0
		return
	}
	if preferredPath != "" {
		for i, item := range items {
			if item.Summary.Path == preferredPath {
				m.cursor = i
				return
			}
		}
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= len(items) {
		m.cursor = len(items) - 1
	}
}

func (m Model) currentPath() string {
	items := m.visible()
	if m.cursor >= 0 && m.cursor < len(items) {
		return items[m.cursor].Summary.Path
	}
	return ""
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case ProjectsMsg:
		prevPath := m.currentPath()
		first := !m.loaded
		m.loaded = true
		m.rows = ProjectRows(m.root, msg.Projects)
		m.clampCursor(prevPath)
		if msg.Err != nil {
			m.status = Line(msg.Err.Error())
		} else if first || m.status == "Scanning Artifacts..." {
			m.status = fmt.Sprintf("%d Artifacts", len(m.rows))
		}
	case ActionMsg:
		m.status = Line(msg.Text)
		if msg.Err != nil {
			m.status = Line(msg.Err.Error())
		}
		if m.mode == ModeWorkbench {
			return m, m.Init()
		}
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tea.KeyPressMsg:
		key := msg.String()
		if key == "ctrl+c" {
			if m.mode == ModePick {
				m.cancelled = true
			}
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
				if clean := Line(msg.Key().Text); clean != "" {
					m.filter += clean
				}
			}
			m.cursor = 0
			m.clampCursor("")
			return m, nil
		}
		items := m.visible()
		m.clampCursor("")
		isEnter := key == "enter" || key == "kpenter" || msg.Key().Code == tea.KeyEnter
		switch {
		case key == "q":
			if m.mode == ModePick {
				m.cancelled = true
			}
			return m, tea.Quit
		case key == "/":
			m.filtering = true
		case key == "esc":
			if m.filter != "" {
				m.filter = ""
				m.cursor = 0
				m.clampCursor("")
			} else if m.mode == ModePick {
				m.cancelled = true
				return m, tea.Quit
			}
		case key == "j" || key == "down":
			if m.cursor+1 < len(items) {
				m.cursor++
			}
		case key == "k" || key == "up":
			if m.cursor > 0 {
				m.cursor--
			}
		case m.mode == ModePick && isEnter:
			if len(items) == 0 {
				break
			}
			row := items[m.cursor]
			if !row.Selectable {
				m.status = row.Error
				break
			}
			m.selected = row.Summary.Path
			return m, tea.Quit
		case m.mode == ModeWorkbench && key == "r":
			m.status = "Scanning Artifacts..."
			return m, m.Init()
		case m.mode == ModeWorkbench && key == "n":
			if m.actions.New != nil {
				return m, m.actions.New()
			}
		case m.mode == ModeWorkbench && (isEnter || key == "p" || key == "d" || key == "c"):
			if len(items) == 0 {
				break
			}
			row := items[m.cursor]
			if !row.Selectable {
				m.status = row.Error
				break
			}
			var action func(string) tea.Cmd
			switch {
			case key == "c":
				action = m.actions.Check
			case key == "d":
				action = m.actions.Deploy
			default:
				action = m.actions.Preview
			}
			if action != nil {
				return m, action(row.Summary.Path)
			}
		}
	}
	return m, nil
}

func truncateLine(line string, width int) string {
	w := max(1, width)
	if w <= 3 {
		return ansi.Truncate(line, w, "")
	}
	return ansi.Truncate(line, w, "...")
}

func (m Model) View() tea.View {
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	muted := lipgloss.NewStyle().Faint(true)
	header := accent.Render("Blueprint") + "  " + Line(m.title) + "\n\n"
	items := m.visible()
	cursor := m.cursor
	if len(items) == 0 {
		cursor = 0
	} else if cursor < 0 {
		cursor = 0
	} else if cursor >= len(items) {
		cursor = len(items) - 1
	}
	var rows []string
	limit := max(1, m.height-12)
	start := max(0, cursor-limit+1)
	for i := start; i < len(items) && i < start+limit; i++ {
		marker := "  "
		if i == cursor {
			marker = "> "
		}
		item := items[i]
		badge := item.Status
		row := fmt.Sprintf("%s%s [%s]  %s", marker, item.Name, item.Preset, badge)
		switch {
		case i == cursor && !item.Selectable:
			row = errStyle.Bold(true).Render(row)
		case i == cursor:
			row = accent.Render(row)
		case !item.Selectable:
			row = errStyle.Render(row)
		default:
			row = fmt.Sprintf("%s%s [%s]  %s", marker, item.Name, item.Preset, muted.Render(badge))
		}
		rows = append(rows, row)
	}
	if len(items) == 0 && m.loaded {
		if m.mode == ModePick {
			rows = append(rows, "No matching Artifacts. Press esc to clear filter or q to cancel.")
		} else {
			rows = append(rows, "No Artifacts found. Press n to create one.")
		}
	}
	inspector := ""
	if len(items) > 0 {
		p := items[cursor]
		inspector = fmt.Sprintf("\nTheme: %s   Status: %s\n%s", p.Theme, p.Status, p.DisplayPath)
		if p.URL != "" {
			inspector += "\n" + p.URL
		}
		if p.Error != "" {
			inspector += "\nError: " + p.Error
		}
	}
	filter := ""
	if m.filtering || m.filter != "" {
		filter = "\nFilter: " + Line(m.filter)
	}
	footer := "enter/p preview  d deploy  c check  n new  / filter  j/k move  r refresh  q quit"
	if m.mode == ModePick {
		footer = "enter select  / filter  j/k move  esc/q cancel"
	}
	content := header + strings.Join(rows, "\n") + inspector + filter + "\n\n" + Line(m.status) + "\n" + footer
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		lines[i] = truncateLine(line, m.width)
	}
	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	return view
}
