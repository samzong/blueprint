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
	Cached   bool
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
	statusIsErr   bool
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
		status:  "Scanning...",
	}
}

func NewPicker(root, title string, projects []workspace.ProjectSummary) Model {
	if strings.TrimSpace(title) == "" {
		title = "Select"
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
	return tea.Batch(
		func() tea.Msg {
			projects, ok, err := workspace.ListProjectsIndexed(m.ctx, m.root, workspace.ListOptions{})
			if err != nil || !ok {
				return nil
			}
			return ProjectsMsg{Projects: projects, Cached: true}
		},
		func() tea.Msg {
			projects, err := workspace.ListProjects(m.ctx, m.root, workspace.ListOptions{})
			return ProjectsMsg{Projects: projects, Err: err}
		},
	)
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
		if msg.Cached && m.loaded {
			return m, nil
		}
		prevPath := m.currentPath()
		first := !m.loaded
		m.loaded = true
		m.rows = ProjectRows(m.root, msg.Projects)
		m.clampCursor(prevPath)
		if msg.Err != nil {
			m.status = Line(msg.Err.Error())
			m.statusIsErr = true
		} else if first || m.status == "Scanning..." {
			m.status = ""
			m.statusIsErr = false
		}
	case ActionMsg:
		if msg.Err != nil {
			m.status = Line(msg.Err.Error())
			m.statusIsErr = true
		} else if msg.Text != "" && msg.Text != "Ready" {
			m.status = Line(msg.Text)
			m.statusIsErr = false
		} else {
			m.status = ""
			m.statusIsErr = false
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
				m.status = ""
				m.statusIsErr = false
			}
		case key == "k" || key == "up":
			if m.cursor > 0 {
				m.cursor--
				m.status = ""
				m.statusIsErr = false
			}
		case m.mode == ModePick && isEnter:
			if len(items) == 0 {
				break
			}
			row := items[m.cursor]
			if !row.Selectable {
				m.status = row.Error
				m.statusIsErr = true
				break
			}
			m.selected = row.Summary.Path
			return m, tea.Quit
		case m.mode == ModeWorkbench && key == "r":
			m.status = "Scanning..."
			m.statusIsErr = false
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
				m.statusIsErr = true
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

func padRight(styled string, targetWidth int) string {
	w := ansi.StringWidth(styled)
	if w >= targetWidth {
		return styled
	}
	return styled + strings.Repeat(" ", targetWidth-w)
}

func (m Model) View() tea.View {
	accent := lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("6"))
	liveStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	authStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	errStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("1"))
	muted := lipgloss.NewStyle().Faint(true)

	width := max(1, m.width)
	items := m.visible()
	cursor := m.cursor
	if len(items) == 0 {
		cursor = 0
	} else if cursor < 0 {
		cursor = 0
	} else if cursor >= len(items) {
		cursor = len(items) - 1
	}

	leftHeader := accent.Render("Blueprint") + muted.Render(" · ") + Line(m.title)
	counter := ""
	if m.loaded {
		if len(items) == 0 {
			counter = fmt.Sprintf("0/%d", len(m.rows))
		} else if len(items) != len(m.rows) {
			counter = fmt.Sprintf("%d/%d (%d)", cursor+1, len(items), len(m.rows))
		} else {
			counter = fmt.Sprintf("%d/%d", cursor+1, len(items))
		}
	}
	header := leftHeader
	if counter != "" {
		gap := width - ansi.StringWidth(leftHeader) - ansi.StringWidth(counter)
		if gap >= 2 {
			header = leftHeader + strings.Repeat(" ", gap) + muted.Render(counter)
		}
	}

	limit := max(1, m.height-6)
	start := max(0, cursor-limit+1)
	end := min(len(items), start+limit)

	presetWidth := 0
	maxPathWidth := 0
	for i := start; i < end; i++ {
		if w := ansi.StringWidth(items[i].Preset); w > presetWidth {
			presetWidth = w
		}
		if w := ansi.StringWidth(items[i].Label()); w > maxPathWidth {
			maxPathWidth = w
		}
	}
	if presetWidth > 16 {
		presetWidth = 16
	}
	const prefixWidth = 4
	const colGap = 2
	availPath := width - prefixWidth - colGap - presetWidth
	if availPath < 12 {
		availPath = max(1, width-prefixWidth)
	}
	pathColWidth := min(maxPathWidth, availPath)
	if pathColWidth < 12 && availPath >= 12 {
		pathColWidth = min(12, availPath)
	}
	showPreset := width >= prefixWidth+pathColWidth+colGap+presetWidth && presetWidth > 0

	rows := make([]string, 0, max(1, end-start))
	for i := start; i < end; i++ {
		item := items[i]
		marker := "  "
		if i == cursor {
			marker = accent.Render("▎ ")
		}
		var dot string
		switch {
		case !item.Selectable:
			dot = errStyle.Render("✕") + " "
		case item.Status == "deployed (protected)":
			dot = authStyle.Render("●") + " "
		case item.Status == "deployed":
			dot = liveStyle.Render("●") + " "
		default:
			dot = muted.Render("·") + " "
		}
		dir, leaf := item.SplitLabel(pathColWidth)
		var labelStyled string
		switch {
		case i == cursor && !item.Selectable:
			labelStyled = errStyle.Bold(true).Render(dir + leaf)
		case i == cursor:
			labelStyled = accent.Render(dir + leaf)
		case !item.Selectable:
			labelStyled = errStyle.Render(dir + leaf)
		default:
			if dir != "" {
				labelStyled = muted.Render(dir) + leaf
			} else {
				labelStyled = leaf
			}
		}
		if showPreset {
			preset := truncateLine(item.Preset, presetWidth)
			var presetStyled string
			switch {
			case i == cursor && !item.Selectable:
				presetStyled = errStyle.Render(preset)
			case i == cursor:
				presetStyled = accent.Render(preset)
			case !item.Selectable:
				presetStyled = errStyle.Render(preset)
			default:
				presetStyled = muted.Render(preset)
			}
			rows = append(rows, marker+dot+padRight(labelStyled, pathColWidth)+strings.Repeat(" ", colGap)+presetStyled)
		} else {
			rows = append(rows, marker+dot+labelStyled)
		}
	}
	if len(items) == 0 && m.loaded {
		if m.mode == ModePick {
			rows = append(rows, muted.Render("  No matching Artifacts."))
		} else {
			rows = append(rows, muted.Render("  No Artifacts found. Press n to create one."))
		}
	}

	scrollHint := ""
	if remaining := len(items) - end; remaining > 0 {
		scrollHint = fmt.Sprintf(" ▼ %d more", remaining)
	} else if start > 0 {
		scrollHint = fmt.Sprintf(" ▲ %d above", start)
	}
	ruleWidth := max(0, width-ansi.StringWidth(scrollHint))
	divider := muted.Render(strings.Repeat("─", ruleWidth) + scrollHint)

	meta := ""
	switch {
	case m.filtering:
		meta = accent.Render("/") + " " + Line(m.filter) + "_"
	case m.status != "":
		if m.statusIsErr {
			meta = errStyle.Render(Line(m.status))
		} else {
			meta = Line(m.status)
		}
		if m.filter != "" {
			meta += muted.Render("  ·  /" + Line(m.filter))
		}
	case m.filter != "":
		meta = accent.Render("/") + " " + Line(m.filter)
		if len(items) > 0 {
			if line := items[cursor].MetaLine(); line != "" {
				meta += muted.Render("  ·  " + line)
			}
		}
	case len(items) > 0:
		line := items[cursor].MetaLine()
		if items[cursor].Error != "" {
			meta = errStyle.Render(line)
		} else if line != "" {
			meta = muted.Render(line)
		}
	}

	footer := muted.Render("enter preview  d deploy  c check  n new  / filter  q quit")
	if m.mode == ModePick {
		footer = muted.Render("enter select  / filter  esc cancel")
	}

	content := header + "\n\n" + strings.Join(rows, "\n") + "\n" + divider + "\n" + meta + "\n" + footer
	lines := strings.Split(content, "\n")
	for i, line := range lines {
		lines[i] = truncateLine(line, width)
	}
	view := tea.NewView(strings.Join(lines, "\n"))
	view.AltScreen = true
	return view
}
