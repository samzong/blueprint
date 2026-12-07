package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/samzong/blueprint/internal/workspace"
)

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
	m := New(context.Background(), t.TempDir(), Actions{Check: record("check"), Preview: record("preview"), New: func() tea.Cmd { return record("new")("") }})
	if m.Init() == nil {
		t.Fatal("no initial scan")
	}
	scanned := m.Init()().(ProjectsMsg)
	if scanned.Err != nil {
		t.Fatal(scanned.Err)
	}
	projects := []workspace.ProjectSummary{{Name: "Alpha", Path: "/alpha", Preset: "html"}, {Name: "Beta", Path: "/beta", Preset: "slides"}}
	next, _ := m.Update(ProjectsMsg{Projects: projects})
	m = next.(Model)
	next, _ = m.Update(key("j"))
	m = next.(Model)
	if !strings.Contains(m.View().Content, "> Beta") {
		t.Fatal(m.View().Content)
	}
	_, cmd := m.Update(key("c"))
	cmd()
	if called != "check:/beta" {
		t.Fatal(called)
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
}

func TestH1UntrustedTerminalFields(t *testing.T) {
	m := New(context.Background(), t.TempDir(), Actions{})
	value := "bad\nFORGED\r\a\u0085\x1b[31mred\x1b[0m"
	next, _ := m.Update(ProjectsMsg{Projects: []workspace.ProjectSummary{{Name: value, Preset: value, Path: value, Theme: &value, URL: &value, Error: value}}})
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
	}{
		{workspace.ProjectSummary{Name: "A", Path: "/a", Preset: "slides", Theme: &named}, "Theme: dify-x"},
		{workspace.ProjectSummary{Name: "B", Path: "/b", Preset: "pitch", CustomStyle: true}, "Theme: custom"},
		{workspace.ProjectSummary{Name: "C", Path: "/c", Preset: "html"}, "Theme: default"},
	} {
		m := New(context.Background(), t.TempDir(), Actions{})
		next, _ := m.Update(ProjectsMsg{Projects: []workspace.ProjectSummary{tc.summary}})
		if view := next.(Model).View().Content; !strings.Contains(view, tc.want) {
			t.Fatalf("expected %q in view:\n%s", tc.want, view)
		}
	}
}
