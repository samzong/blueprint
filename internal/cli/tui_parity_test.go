package cli

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/tui"
	"github.com/samzong/blueprint/internal/workspace"
)

func TestListWorkbenchPickerSurfaceParity(t *testing.T) {
	root := isolated(t)
	htmlDir := fixture(t, root, "html")
	succeed(t, root, "create", "html", htmlDir)

	slidesDir := fixture(t, root, "slides")
	put(t, slidesDir, "src/slides.json", `{"title":"Deck","lang":"en","theme":"dify-x"}`)
	succeed(t, root, "create", "slides", slidesDir)

	deployedDir := filepath.Join(root, "deployed-app")
	put(t, deployedDir, "index.html", completeHTML)
	succeed(t, root, "create", "html", deployedDir)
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
	for _, want := range []string{"NAME", "PRESET", "THEME", "STATUS", "PATH", "URL"} {
		if !strings.Contains(listOut, want) {
			t.Fatalf("list output missing column %q:\n%s", want, listOut)
		}
	}

	rows := tui.ProjectRows(root, projects)
	workbench := tui.New(context.Background(), root, tui.Actions{})
	next, _ := workbench.Update(tui.ProjectsMsg{Projects: projects})
	workbenchView := next.(tui.Model).View().Content
	pickerView := tui.NewPicker(root, pickerTitle(actionDeploy), projects).View().Content

	if !strings.Contains(pickerView, "Deploy · Select an Artifact") {
		t.Fatalf("picker missing action title:\n%s", pickerView)
	}
	if !strings.Contains(workbenchView, "d deploy") {
		t.Fatalf("workbench missing deploy shortcut:\n%s", workbenchView)
	}

	for _, row := range rows {
		if !strings.Contains(listOut, row.Name) || !strings.Contains(listOut, row.Preset) || !strings.Contains(listOut, row.Theme) || !strings.Contains(listOut, row.Status) || !strings.Contains(listOut, row.DisplayPath) {
			t.Fatalf("list output diverged from row %+v:\n%s", row, listOut)
		}
		label := row.Name + " [" + row.Preset + "]"
		if !strings.Contains(workbenchView, label) {
			t.Fatalf("workbench missing %q:\n%s", label, workbenchView)
		}
		if !strings.Contains(pickerView, label) {
			t.Fatalf("picker missing %q:\n%s", label, pickerView)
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
