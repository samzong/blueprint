package cli

import (
	"bytes"
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
)

func TestListWorkbenchPickerSurfaceParity(t *testing.T) {
	root := isolated(t)
	put(t, root, "config/themes/brand/THEME.md", "# Brand\nClean look.\n")
	pageDir := fixture(t, root, "page")
	succeed(t, root, "init", pageDir)

	themedDir := filepath.Join(root, "themed-site")
	succeed(t, root, "init", themedDir, "--theme", "brand")

	deployedDir := filepath.Join(root, "deployed-app")
	put(t, deployedDir, "index.html", completeHTML)
	succeed(t, root, "init", deployedDir)
	isProtected := true
	if err := workspace.RecordDeployment(deployedDir, workspace.Deployment{
		Account:    "acc-1",
		WorkerName: "deployed-app",
		URL:        "https://deployed-app.workers.dev",
		Provider:   "cloudflare-workers",
		Protected:  &isProtected,
	}); err != nil {
		t.Fatal(err)
	}

	brokenDir := filepath.Join(root, "broken-site")
	put(t, brokenDir, ".blueprint.json", "{")

	projects, err := workspace.ListProjects(context.Background(), root, workspace.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(projects) != 4 {
		t.Fatalf("expected 4 projects, got %d", len(projects))
	}

	listOut := succeed(t, root, "list")
	for _, want := range []string{"ARTIFACT", "THEME", "URL"} {
		if !strings.Contains(listOut, want) {
			t.Fatalf("list output missing column %q:\n%s", want, listOut)
		}
	}
	for _, noise := range []string{"KIND", "STATUS"} {
		if strings.Contains(listOut, noise) {
			t.Fatalf("list output should omit redundant column %q:\n%s", noise, listOut)
		}
	}

	rows := tui.ProjectRows(root, projects)
	workbench := tui.New(context.Background(), root, tui.Actions{})
	next, _ := workbench.Update(tui.ProjectsMsg{Projects: projects})
	workbenchView := ansi.Strip(next.(tui.Model).View().Content)
	pickerView := ansi.Strip(tui.NewPicker(root, pickerTitle(actionDeploy), projects).View().Content)

	if !strings.Contains(pickerView, "BLUEPRINT  ·  DEPLOY") {
		t.Fatalf("picker missing action title:\n%s", pickerView)
	}
	if !strings.Contains(workbenchView, "d deploy") {
		t.Fatalf("workbench missing deploy shortcut:\n%s", workbenchView)
	}

	for _, row := range rows {
		if !strings.Contains(listOut, row.Label()) || !strings.Contains(listOut, row.Theme) {
			t.Fatalf("list output diverged from row %+v:\n%s", row, listOut)
		}
		if row.ListURL() != "" && !strings.Contains(listOut, row.ListURL()) {
			t.Fatalf("list output missing URL/error %q:\n%s", row.ListURL(), listOut)
		}
		if !strings.Contains(workbenchView, row.Label()) || !strings.Contains(workbenchView, row.Theme) {
			t.Fatalf("workbench missing %q / %q:\n%s", row.Label(), row.Theme, workbenchView)
		}
		if !strings.Contains(pickerView, row.Label()) || !strings.Contains(pickerView, row.Theme) {
			t.Fatalf("picker missing %q / %q:\n%s", row.Label(), row.Theme, pickerView)
		}
	}

	o, err := (Options{CWD: root, Interactive: false}).defaults()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := o.selectTarget(context.Background(), actionDeploy, []string{"broken-site"}, ""); err == nil || !strings.Contains(err.Error(), "invalid") {
		t.Fatalf("expected invalid manifest error for broken-site, got %v", err)
	}
	if _, err := o.selectTarget(context.Background(), actionPreview, nil, ""); err == nil || !strings.Contains(err.Error(), "no Artifact selected") {
		t.Fatalf("expected non-interactive error, got %v", err)
	}
}

func TestThemeListDualModeSurface(t *testing.T) {
	root := isolated(t)

	emptyPlain := succeed(t, root, "theme", "list")
	for _, want := range []string{"THEME", "VERSION", "DESCRIPTION"} {
		if !strings.Contains(emptyPlain, want) {
			t.Fatalf("empty plain theme list missing column %q:\n%s", want, emptyPlain)
		}
	}

	var emptyTTYOut, emptyTTYErr bytes.Buffer
	emptyCmd := NewRoot(Options{CWD: root, In: strings.NewReader(""), Out: &emptyTTYOut, Err: &emptyTTYErr, Interactive: true})
	emptyCmd.SetArgs([]string{"theme", "list"})
	if err := emptyCmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("interactive empty theme list failed: %v", err)
	}
	emptyTTY := ansi.Strip(emptyTTYOut.String())
	if !strings.Contains(emptyTTY, "THEMES  (1)") || !strings.Contains(emptyTTY, "technical-report (builtin)") {
		t.Fatalf("unexpected interactive empty theme list:\n%s", emptyTTY)
	}

	longDesc := "Multi-chapter workshop, organizational boundary, and strategy alignment briefing pages with full-bleed cobalt covers, crisp paper analytical chapters, and stage pipelines."
	put(t, root, "config/themes/briefing/THEME.md", "# Briefing\n\nCrisp paper analytical chapters.\n")
	put(t, root, "config/themes/briefing/theme.json", `{
  "id": "briefing",
  "version": "0.3.0",
  "description": "`+longDesc+`",
  "mode": "light",
  "palettes": {
    "light": {
      "surfaces": { "bg": "#ffffff" },
      "text": { "fg": "#111111" },
      "marks": { "accent": "#003399" }
    }
  }
}
`)
	put(t, root, ".blueprint/themes/repo-brand/THEME.md", "---\nversion: 1.2.0\ndescription: |\n  First line\n  Second line\n---\n\n# Repo Brand\n\nInternal guidelines.\n")
	put(t, root, "config/themes/minimal-md/THEME.md", "# Minimal\n\nClean editorial prose.\n")
	put(t, root, "config/themes/broken/THEME.md", "")

	succeed(t, root, "theme", "use", "briefing")

	plainOut := succeed(t, root, "theme", "list")
	for _, want := range []string{
		"THEME", "VERSION", "DESCRIPTION",
		"briefing (default)", "0.3.0", longDesc,
		"repo-brand (project)", "1.2.0", "First line Second line",
		"minimal-md",
		"broken", "invalid", "error:",
	} {
		if !strings.Contains(plainOut, want) {
			t.Fatalf("plain theme list missing %q:\n%s", want, plainOut)
		}
	}
	if strings.Contains(plainOut, "MODE") {
		t.Fatalf("plain theme list should omit MODE column:\n%s", plainOut)
	}
	if !strings.Contains(succeed(t, root, "theme", "list", "--json"), `"mode": "light"`) {
		t.Fatal("theme list --json should retain mode metadata")
	}
	if strings.Contains(plainOut, "First lineSecond line") {
		t.Fatalf("plain theme list glued multiline description words:\n%s", plainOut)
	}

	var plainWriterOut, plainWriterErr bytes.Buffer
	noColorCmd := NewRoot(Options{CWD: root, In: strings.NewReader(""), Out: plainWriter{&plainWriterOut}, Err: &plainWriterErr, Interactive: true})
	noColorCmd.SetArgs([]string{"theme", "list"})
	if err := noColorCmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("plainWriter theme list failed: %v", err)
	}
	if !strings.Contains(plainWriterOut.String(), "THEME") || !strings.Contains(plainWriterOut.String(), longDesc) {
		t.Fatalf("plainWriter interactive theme list should emit untruncated tabwriter table:\n%s", plainWriterOut.String())
	}

	var ttyOut, ttyErr bytes.Buffer
	ttyCmd := NewRoot(Options{CWD: root, In: strings.NewReader(""), Out: &ttyOut, Err: &ttyErr, Interactive: true})
	ttyCmd.SetArgs([]string{"theme", "list"})
	if err := ttyCmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("interactive theme list failed: %v", err)
	}
	ttyPlain := ansi.Strip(ttyOut.String())
	for _, want := range []string{
		"THEMES  (5)",
		"● briefing (default)",
		"· repo-brand (project)",
		"· minimal-md",
		"✕ broken",
		"First line Second line",
	} {
		if !strings.Contains(ttyPlain, want) {
			t.Fatalf("interactive theme list missing %q:\n%s", want, ttyPlain)
		}
	}

	entries, err := themes.ListThemes(root)
	if err != nil {
		t.Fatal(err)
	}
	narrow := ansi.Strip(tui.RenderThemeTable(tui.ThemeRows(entries), 72))
	if !strings.Contains(narrow, "…") {
		t.Fatalf("expected truncated description at width 72:\n%s", narrow)
	}
	for _, line := range strings.Split(narrow, "\n") {
		if w := ansi.StringWidth(line); w > 72 {
			t.Fatalf("line width %d exceeds terminal width 72: %q", w, line)
		}
	}
}

func TestDirectoryInputFormEscCancelAndWhitespace(t *testing.T) {
	dir := ""
	form := newDirectoryInputForm("Artifact directory", &dir, strings.NewReader(""), &bytes.Buffer{})
	form.Init()
	if view := ansi.Strip(form.View()); !strings.Contains(view, "esc cancel") {
		t.Fatalf("expected esc cancel hint in form view:\n%s", view)
	}
	for range 3 {
		form.Update(tea.KeyPressMsg(tea.Key{Text: " ", Code: tea.KeySpace}))
	}
	form.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEnter}))
	if form.State != huh.StateNormal || len(form.Errors()) == 0 {
		t.Fatalf("expected whitespace-only directory to fail validation, state=%v errs=%v", form.State, form.Errors())
	}
	form.Update(tea.KeyPressMsg(tea.Key{Code: tea.KeyEsc}))
	if form.State != huh.StateAborted {
		t.Fatalf("expected esc to abort directory input form, got state=%v", form.State)
	}
}
