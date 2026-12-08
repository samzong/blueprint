package cli

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
)

func TestListWorkbenchPickerSurfaceParity(t *testing.T) {
	root := isolated(t)
	put(t, root, "config/themes/brand/STYLE.md", "# Brand\nClean look.\n")
	pageDir := fixture(t, root, "page")
	succeed(t, root, "init", pageDir)

	slidesDir := fixture(t, root, "slides")
	succeed(t, root, "init", "--slides", slidesDir, "--theme", "brand")
	succeed(t, root, "build", slidesDir)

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
	for _, want := range []string{"ARTIFACT", "KIND", "URL"} {
		if !strings.Contains(listOut, want) {
			t.Fatalf("list output missing column %q:\n%s", want, listOut)
		}
	}
	for _, noise := range []string{"THEME", "STATUS"} {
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
		if !strings.Contains(listOut, row.Label()) || !strings.Contains(listOut, row.Kind) {
			t.Fatalf("list output diverged from row %+v:\n%s", row, listOut)
		}
		if row.ListURL() != "" && !strings.Contains(listOut, row.ListURL()) {
			t.Fatalf("list output missing URL/error %q:\n%s", row.ListURL(), listOut)
		}
		if !strings.Contains(workbenchView, row.Label()) || !strings.Contains(workbenchView, row.Kind) {
			t.Fatalf("workbench missing %q / %q:\n%s", row.Label(), row.Kind, workbenchView)
		}
		if !strings.Contains(pickerView, row.Label()) || !strings.Contains(pickerView, row.Kind) {
			t.Fatalf("picker missing %q / %q:\n%s", row.Label(), row.Kind, pickerView)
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
