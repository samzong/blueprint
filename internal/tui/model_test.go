package tui

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/samzong/blueprint/internal/testenv"
	"github.com/samzong/blueprint/internal/workspace"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.Run(m))
}

func key(text string) tea.KeyPressMsg {
	return tea.KeyPressMsg(tea.Key{Text: text, Code: []rune(text)[0]})
}

func TestWorkbenchNavigationFilterAndActions(t *testing.T) {
	called := ""
	record := func(kind string) func(string) tea.Cmd {
		return func(path string) tea.Cmd {
			return func() tea.Msg { called = kind + ":" + path; return ActionMsg{Text: kind} }
		}
	}
	m := New(context.Background(), t.TempDir(), Actions{
		Check:   record("check"),
		Preview: record("preview"),
		Deploy:  record("deploy"),
		New:     func() tea.Cmd { return record("new")("") },
	})
	initCmd := m.Init()
	if initCmd == nil {
		t.Fatal("no initial scan")
	}
	if batch, ok := initCmd().(tea.BatchMsg); ok {
		foundFull := false
		for _, sub := range batch {
			if msg, ok := sub().(ProjectsMsg); ok && !msg.Cached {
				if msg.Err != nil {
					t.Fatal(msg.Err)
				}
				foundFull = true
			}
		}
		if !foundFull {
			t.Fatal("batch init missing full scan")
		}
	} else if scanned, ok := initCmd().(ProjectsMsg); !ok || scanned.Err != nil {
		t.Fatalf("unexpected init msg: %v", scanned)
	}
	projects := []workspace.ProjectSummary{
		{Name: "Alpha", Path: "/alpha"},
		{Name: "Beta", Path: "/beta"},
	}
	next, _ := m.Update(ProjectsMsg{Projects: projects})
	m = next.(Model)
	next, _ = m.Update(key("j"))
	m = next.(Model)
	if !strings.Contains(ansi.Strip(m.View().Content), "▎ · /Beta") {
		t.Fatal(m.View().Content)
	}
	_, cmd := m.Update(key("c"))
	cmd()
	if called != "check:/beta" {
		t.Fatal(called)
	}
	called = ""
	_, cmd = m.Update(key("d"))
	if cmd == nil {
		t.Fatal("d did not trigger deploy")
	}
	cmd()
	if called != "deploy:/beta" {
		t.Fatal(called)
	}
	reordered := []workspace.ProjectSummary{
		{Name: "Zero", Path: "/zero"},
		{Name: "Alpha", Path: "/alpha"},
		{Name: "Beta", Path: "/beta"},
	}
	next, _ = m.Update(ProjectsMsg{Projects: reordered})
	m = next.(Model)
	if !strings.Contains(ansi.Strip(m.View().Content), "▎ · /Beta") {
		t.Fatalf("refresh lost selected item:\n%s", m.View().Content)
	}
	next, _ = m.Update(key("/"))
	m = next.(Model)
	for _, r := range "Alpha" {
		next, _ = m.Update(key(string(r)))
		m = next.(Model)
	}
	if strings.Contains(m.View().Content, "Beta") {
		t.Fatal("filter did not hide Beta")
	}
	next, _ = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	m = next.(Model)
	called = ""
	_, cmd = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if cmd == nil {
		t.Fatal("enter did not trigger preview")
	}
	cmd()
	if called != "preview:/alpha" {
		t.Fatal(called)
	}
	called = ""
	_, cmd = m.Update(key("p"))
	cmd()
	if called != "preview:/alpha" {
		t.Fatal(called)
	}
	_, cmd = m.Update(key("n"))
	cmd()
	if called != "new:" {
		t.Fatal(called)
	}
	next, _ = m.Update(ActionMsg{Err: errors.New("check failed")})
	m = next.(Model)
	next, _ = m.Update(ProjectsMsg{Projects: projects})
	m = next.(Model)
	if !strings.Contains(m.View().Content, "check failed") {
		t.Fatal("refresh hid action failure")
	}
	if _, cmd = m.Update(key("q")); cmd == nil {
		t.Fatal("quit ignored")
	}
	if _, cmd = m.Update(key("r")); cmd == nil {
		t.Fatal("refresh ignored")
	}

	escModel := New(context.Background(), t.TempDir(), Actions{})
	next, _ = escModel.Update(ProjectsMsg{Projects: reordered})
	escModel = next.(Model)
	if !strings.Contains(ansi.Strip(escModel.View().Content), "esc/q quit") {
		t.Fatalf("workbench footer missing esc/q quit:\n%s", ansi.Strip(escModel.View().Content))
	}
	next, _ = escModel.Update(key("G"))
	escModel = next.(Model)
	if escModel.currentPath() != "/beta" {
		t.Fatalf("G did not jump to last item: %q", escModel.currentPath())
	}
	next, _ = escModel.Update(key("g"))
	escModel = next.(Model)
	if escModel.currentPath() != "/zero" {
		t.Fatalf("g did not jump to first item: %q", escModel.currentPath())
	}
	next, _ = escModel.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyPgDown}))
	escModel = next.(Model)
	if escModel.currentPath() != "/beta" {
		t.Fatalf("pgdown did not move to last item: %q", escModel.currentPath())
	}
	next, _ = escModel.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyPgUp}))
	escModel = next.(Model)
	if escModel.currentPath() != "/zero" {
		t.Fatalf("pgup did not move back to first item: %q", escModel.currentPath())
	}

	next, _ = escModel.Update(key("/"))
	escModel = next.(Model)
	if !strings.Contains(ansi.Strip(escModel.View().Content), "enter apply   esc done") {
		t.Fatalf("filtering footer mismatch:\n%s", ansi.Strip(escModel.View().Content))
	}
	next, _ = escModel.Update(key("a"))
	escModel = next.(Model)
	next, _ = escModel.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}))
	escModel = next.(Model)
	if escModel.currentPath() != "/alpha" {
		t.Fatalf("down arrow while filtering did not move cursor: %q", escModel.currentPath())
	}
	next, cmd = escModel.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEsc}))
	escModel = next.(Model)
	if cmd != nil || escModel.filtering || escModel.filter != "a" || escModel.currentPath() != "/alpha" {
		t.Fatalf("first esc while filtering should keep filter and cursor: filtering=%v filter=%q path=%q", escModel.filtering, escModel.filter, escModel.currentPath())
	}
	if !strings.Contains(ansi.Strip(escModel.View().Content), "esc clear   q quit") {
		t.Fatalf("filtered workbench footer mismatch:\n%s", ansi.Strip(escModel.View().Content))
	}
	next, cmd = escModel.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEsc}))
	escModel = next.(Model)
	if cmd != nil || escModel.filter != "" {
		t.Fatalf("second esc should clear active filter without quitting: filter=%q", escModel.filter)
	}
	_, cmd = escModel.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEsc}))
	if cmd == nil {
		t.Fatal("esc with empty filter should quit workbench")
	}

	editModel := New(context.Background(), t.TempDir(), Actions{})
	next, _ = editModel.Update(ProjectsMsg{Projects: reordered})
	editModel = next.(Model)
	next, _ = editModel.Update(key("/"))
	editModel = next.(Model)
	for _, r := range "foo bar" {
		next, _ = editModel.Update(key(string(r)))
		editModel = next.(Model)
	}
	next, _ = editModel.Update(tea.KeyPressMsg(tea.Key{Code: 'w', Mod: tea.ModCtrl}))
	editModel = next.(Model)
	if editModel.filter != "foo " {
		t.Fatalf("ctrl+w expected %q, got %q", "foo ", editModel.filter)
	}
	next, _ = editModel.Update(tea.KeyPressMsg(tea.Key{Code: 'u', Mod: tea.ModCtrl}))
	editModel = next.(Model)
	if editModel.filter != "" {
		t.Fatalf("ctrl+u expected empty filter, got %q", editModel.filter)
	}
}

func TestPickerParityCancellationAndErrorGuard(t *testing.T) {
	url := "https://beta.workers.dev"
	protected := true
	projects := []workspace.ProjectSummary{
		{Path: "/work/broken", Error: "invalid manifest"},
		{Name: "Beta", Path: "/work/sub/beta", Deployed: true, Protected: &protected, URL: &url},
	}
	m := NewPicker("/work", "Deploy", projects)
	view := ansi.Strip(m.View().Content)
	if !strings.Contains(view, "BLUEPRINT  ·  DEPLOY") {
		t.Fatalf("missing action title:\n%s", view)
	}
	if !strings.Contains(view, "✕ broken") || !strings.Contains(view, "invalid") || !strings.Contains(view, "Error: invalid manifest") {
		t.Fatalf("broken artifact not rendered cleanly:\n%s", view)
	}
	next, cmd := m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	m = next.(Model)
	if cmd != nil || m.Selected() != "" {
		t.Fatalf("picker allowed selecting broken artifact: selected=%q", m.Selected())
	}
	next, _ = m.Update(key("j"))
	m = next.(Model)
	view = ansi.Strip(m.View().Content)
	if !strings.Contains(view, "● sub/Beta") || !strings.Contains(view, url+"  ·  auth") {
		t.Fatalf("picker metadata missing:\n%s", view)
	}
	next, cmd = m.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	m = next.(Model)
	if cmd == nil || m.Selected() != "/work/sub/beta" || m.Cancelled() {
		t.Fatalf("picker failed to select valid artifact: selected=%q cancelled=%v", m.Selected(), m.Cancelled())
	}

	cancelModel := NewPicker("/work", "Preview", projects)
	next, _ = cancelModel.Update(key("/"))
	cancelModel = next.(Model)
	next, _ = cancelModel.Update(key("b"))
	cancelModel = next.(Model)
	next, _ = cancelModel.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEsc}))
	cancelModel = next.(Model)
	if cancelModel.Cancelled() {
		t.Fatal("esc while filtering should exit filter mode, not cancel picker")
	}
	next, cmd = cancelModel.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEsc}))
	cancelModel = next.(Model)
	if cancelModel.Cancelled() || cmd != nil || cancelModel.filter != "" {
		t.Fatal("esc with active filter should clear filter before cancelling")
	}
	next, cmd = cancelModel.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEsc}))
	cancelModel = next.(Model)
	if !cancelModel.Cancelled() || cmd == nil || cancelModel.Selected() != "" {
		t.Fatal("esc with empty filter should cancel picker")
	}
}

func TestH1UntrustedTerminalFields(t *testing.T) {
	m := New(context.Background(), t.TempDir(), Actions{})
	value := "bad\nFORGED\r\a\u0085\x1b[31mred\x1b[0m"
	next, _ := m.Update(ProjectsMsg{Projects: []workspace.ProjectSummary{{Name: value, Path: value, Theme: &value, URL: &value, Error: value}}})
	view := next.(Model).View().Content
	if strings.Contains(view, "bad\n") || strings.ContainsAny(view, "\r\a\u0085") {
		t.Fatal("untrusted controls reached workbench")
	}
}

func TestInspectorThemeLabels(t *testing.T) {
	named := "dify-x"
	for _, tc := range []struct {
		summary workspace.ProjectSummary
		want    string
		forbid  string
	}{
		{workspace.ProjectSummary{Name: "A", Path: "/a", Theme: &named}, "dify-x", ""},
		{workspace.ProjectSummary{Name: "B", Path: "/b", CustomStyle: true}, "custom", ""},
		{workspace.ProjectSummary{Name: "C", Path: "/c"}, "/C", "default"},
	} {
		m := New(context.Background(), t.TempDir(), Actions{})
		next, _ := m.Update(ProjectsMsg{Projects: []workspace.ProjectSummary{tc.summary}})
		view := ansi.Strip(next.(Model).View().Content)
		if !strings.Contains(view, tc.want) {
			t.Fatalf("expected %q in view:\n%s", tc.want, view)
		}
		if tc.forbid != "" && strings.Contains(view, tc.forbid) {
			t.Fatalf("unexpected noise %q in view:\n%s", tc.forbid, view)
		}
	}
}

func randomProjects(rng *rand.Rand, root string) []workspace.ProjectSummary {
	n := rng.IntN(8)
	themes := []string{"", "dify-x", "paper-mint", "calm\r\n"}
	out := make([]workspace.ProjectSummary, 0, n)
	for i := range n {
		p := workspace.ProjectSummary{
			Path:        fmt.Sprintf("%s/item-%d", root, i),
			Deployed:    rng.IntN(2) == 1,
			CustomStyle: rng.IntN(2) == 1,
		}
		switch rng.IntN(4) {
		case 0:
			p.Name = ""
		case 1:
			p.Name = fmt.Sprintf("Artifact %d", i)
		case 2:
			p.Name = "poison\n\r\a\u0085\x1b[31mred\x1b[0m"
		case 3:
			p.Name = fmt.Sprintf("proj-%d", i)
		}
		if t := themes[rng.IntN(len(themes))]; t != "" {
			v := t
			p.Theme = &v
		}
		if p.Deployed {
			u := fmt.Sprintf("https://item-%d.workers.dev", i)
			p.URL = &u
			prot := rng.IntN(2) == 1
			p.Protected = &prot
		}
		if rng.IntN(3) == 0 {
			p.Error = "broken\nmanifest\x1b[31m"
		}
		out = append(out, p)
	}
	return out
}

func TestPropertyModelStateMachineInvariants(t *testing.T) {
	widths := []int{0, 1, 2, 3, 4, 10, 40, 80, 160}
	heights := []int{0, 1, 5, 12, 24, 48}
	keys := []tea.KeyPressMsg{
		key("j"),
		key("k"),
		key("g"),
		key("G"),
		tea.KeyPressMsg(tea.Key{Code: tea.KeyDown}),
		tea.KeyPressMsg(tea.Key{Code: tea.KeyUp}),
		tea.KeyPressMsg(tea.Key{Code: tea.KeyHome}),
		tea.KeyPressMsg(tea.Key{Code: tea.KeyEnd}),
		tea.KeyPressMsg(tea.Key{Code: tea.KeyPgUp}),
		tea.KeyPressMsg(tea.Key{Code: tea.KeyPgDown}),
		tea.KeyPressMsg(tea.Key{Code: 'u', Mod: tea.ModCtrl}),
		tea.KeyPressMsg(tea.Key{Code: 'w', Mod: tea.ModCtrl}),
		key("/"),
		key("a"),
		key("1"),
		key("e"),
		tea.KeyPressMsg(tea.Key{Text: "x\n\r\x1b[31m", Code: 'x'}),
		tea.KeyPressMsg(tea.Key{Code: tea.KeyBackspace}),
		tea.KeyPressMsg(tea.Key{Code: tea.KeyEsc}),
		tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}),
		key("p"),
		key("d"),
		key("c"),
		key("r"),
	}

	for seed := range uint64(80) {
		rng := rand.New(rand.NewPCG(seed+1, seed*7+3))
		root := "/work/root"
		for _, mode := range []Mode{ModeWorkbench, ModePick} {
			projects := randomProjects(rng, root)
			errPaths := map[string]bool{}
			for _, p := range projects {
				row := ProjectRow(root, p)
				if row.Name == "" || row.Theme == "" || row.Status == "" {
					t.Fatalf("seed=%d empty projected field: %+v", seed, row)
				}
				if row.Selectable != (p.Error == "") {
					t.Fatalf("seed=%d selectable mismatch: %+v", seed, row)
				}
				if p.Error != "" {
					errPaths[p.Path] = true
				}
			}

			var m Model
			if mode == ModeWorkbench {
				guard := func(path string) tea.Cmd {
					if errPaths[path] {
						t.Fatalf("seed=%d workbench invoked action on errored artifact %q", seed, path)
					}
					return nil
				}
				m = New(context.Background(), root, Actions{Preview: guard, Deploy: guard, Check: guard})
				next, _ := m.Update(ProjectsMsg{Projects: projects})
				m = next.(Model)
			} else {
				m = NewPicker(root, "Deploy", projects)
			}

			for step := range 50 {
				switch rng.IntN(10) {
				case 0:
					w := widths[rng.IntN(len(widths))]
					h := heights[rng.IntN(len(heights))]
					next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
					m = next.(Model)
				case 1:
					if mode == ModeWorkbench {
						projects = randomProjects(rng, root)
						errPaths = map[string]bool{}
						for _, p := range projects {
							if p.Error != "" {
								errPaths[p.Path] = true
							}
						}
						next, _ := m.Update(ProjectsMsg{Projects: projects})
						m = next.(Model)
					}
				case 2:
					next, _ := m.Update(ActionMsg{Text: "Done\n\x1b[31m", Err: nil})
					m = next.(Model)
				default:
					next, _ := m.Update(keys[rng.IntN(len(keys))])
					m = next.(Model)
				}

				items := m.visible()
				if len(items) == 0 && m.cursor != 0 {
					t.Fatalf("seed=%d step=%d cursor=%d with empty visible list", seed, step, m.cursor)
				}
				if len(items) > 0 && (m.cursor < 0 || m.cursor >= len(items)) {
					t.Fatalf("seed=%d step=%d cursor=%d out of bounds len=%d", seed, step, m.cursor, len(items))
				}
				if mode == ModePick && m.Selected() != "" && errPaths[m.Selected()] {
					t.Fatalf("seed=%d step=%d picker selected errored artifact %q", seed, step, m.Selected())
				}

				view := m.View().Content
				plain := ansi.Strip(view)
				if strings.ContainsAny(plain, "\r\a\u0085\x00") {
					t.Fatalf("seed=%d step=%d control char leaked into view", seed, step)
				}
				maxW := max(1, m.width)
				for _, line := range strings.Split(view, "\n") {
					if got := ansi.StringWidth(line); got > maxW {
						t.Fatalf("seed=%d step=%d line width %d > max %d: %q", seed, step, got, maxW, line)
					}
				}
			}
		}
	}
}
