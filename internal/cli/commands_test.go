package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/testenv"
	"github.com/samzong/blueprint/internal/workspace"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.Run(m))
}

func put(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func isolated(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("CLOUDFLARE_API_TOKEN", "test-api-token")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "")
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(root, "config"))
	t.Setenv("BLUEPRINT_STATE_DIR", filepath.Join(root, "state"))
	t.Setenv("BLUEPRINT_CACHE_DIR", filepath.Join(root, "cache"))
	return root
}

type rejectNetwork struct{}

func (rejectNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	return nil, fmt.Errorf("network access is disabled in CLI tests")
}

func runCLI(t *testing.T, root string, args ...string) (int, string, string) {
	t.Helper()
	var out, err bytes.Buffer
	code := Execute(context.Background(), args, Options{CWD: root, In: strings.NewReader(""), Out: &out, Err: &err, HTTPClient: &http.Client{Transport: rejectNetwork{}}})
	if strings.ContainsAny(out.String()+err.String(), "\x1b") {
		t.Fatalf("ANSI in non-TTY output for %v", args)
	}
	return code, out.String(), err.String()
}

func succeed(t *testing.T, root string, args ...string) string {
	t.Helper()
	code, out, err := runCLI(t, root, args...)
	if code != 0 {
		t.Fatalf("%v: exit %d: %s", args, code, err)
	}
	return out
}

func fixture(t *testing.T, root, id string) string {
	t.Helper()
	dir := filepath.Join(root, id)
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	switch id {
	case "slides":
		put(t, dir, "src/slides.json", `{"title":"Test","lang":"en"}`)
		put(t, dir, "src/slides.html", `<section><h1>Original</h1></section>`)
	case "docs", "archive":
		put(t, dir, "src/docs.json", `{"title":"Test"}`)
		put(t, dir, "src/docs/README.md", "# Test\n\nContent.\n")
	case "diagram":
		put(t, dir, "src/diagram.svg", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 640 360"><title>Test</title><desc>Diagram</desc><rect width="640" height="360" fill="#ffffff"/></svg>`)
	}
	return dir
}

func initKindArgs(kind catalog.Kind, dir string) []string {
	switch kind {
	case catalog.KindSlides:
		return []string{"init", "--slides", dir}
	case catalog.KindDocs:
		return []string{"init", "--docs", dir}
	default:
		return []string{"init", dir}
	}
}

func TestInitBuildCheckAndDiscovery(t *testing.T) {
	root := isolated(t)
	for _, kind := range catalog.AllIDs() {
		t.Run(string(kind), func(t *testing.T) {
			dir := fixture(t, root, string(kind))
			output := succeed(t, root, initKindArgs(kind, dir)...)
			if strings.Contains(output, "pnpm") {
				t.Fatal(output)
			}
			if kind == catalog.KindSlides || kind == catalog.KindDocs {
				succeed(t, root, "build", dir)
			}
			project, err := workspace.FindProject(dir)
			if err != nil {
				t.Fatal(err)
			}
			if project.Manifest.Kind != kind {
				t.Fatalf("manifest kind = %q, want %q", project.Manifest.Kind, kind)
			}
			checkJSON := succeed(t, dir, "check", "--json")
			if !strings.Contains(checkJSON, `"pass": true`) {
				t.Fatalf("unexpected check JSON: %s", checkJSON)
			}
			succeed(t, root, "check", "--project", project.Manifest.ProjectID)
		})
	}
	var projects []workspace.ProjectSummary
	if err := json.Unmarshal([]byte(succeed(t, root, "list", "--json")), &projects); err != nil || len(projects) != 3 {
		t.Fatalf("projects=%d err=%v", len(projects), err)
	}
	if got := succeed(t, root, "list", "--deployed", "--json"); strings.TrimSpace(got) != "[]" {
		t.Fatal(got)
	}
	succeed(t, root, "list")
	put(t, filepath.Join(root, "slides"), "src/slides.html", "<section><h1>Updated</h1></section>")
	if code, _, _ := runCLI(t, root, "check", filepath.Join(root, "slides")); code == 0 {
		t.Fatal("stale generated output accepted")
	}
}

func TestTargetAndThemeBoundaries(t *testing.T) {
	root := isolated(t)
	put(t, root, "config/themes/calm/STYLE.md", "# Calm\nClear typography.\n")
	succeed(t, root, "theme", "check", "calm", "--json")
	succeed(t, root, "theme", "use", "calm")
	succeed(t, root, "theme", "list")
	succeed(t, root, "theme", "list", "--json")
	dir := fixture(t, root, "page")
	succeed(t, root, "init", dir)
	project, err := workspace.FindProject(dir)
	if err != nil || project.Manifest.Theme == nil {
		t.Fatalf("snapshot missing: %v", err)
	}
	put(t, dir, ".blueprint/theme/STYLE.md", "Tampered")
	if code, _, _ := runCLI(t, dir, "check"); code == 0 {
		t.Fatal("tampered snapshot accepted")
	}
	succeed(t, root, "init", dir, "--no-theme")
	if _, err := os.Lstat(filepath.Join(dir, ".blueprint/theme")); !os.IsNotExist(err) {
		t.Fatal("snapshot retained")
	}
	succeed(t, root, "theme", "use", "--clear")
	put(t, root, "config/themes/broken/STYLE.md", "")
	if code, out, _ := runCLI(t, root, "theme", "check", "broken", "--json"); code == 0 || !strings.Contains(out, `"pass": false`) {
		t.Fatal("invalid Theme accepted")
	}
	put(t, root, "loose.html", `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Loose</title></head><body>Loose</body></html>`)
	succeed(t, root, "check", "loose.html")
	if err := os.Symlink(filepath.Join(root, "loose.html"), filepath.Join(root, "link.html")); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := runCLI(t, root, "check", "link.html"); code == 0 {
		t.Fatal("symlink accepted")
	}
	put(t, dir, ".blueprint.json", "{}")
	if code, _, _ := runCLI(t, dir, "check"); code == 0 {
		t.Fatal("invalid manifest accepted")
	}
}

func TestExportAndPaletteContracts(t *testing.T) {
	root := isolated(t)
	svgFile := filepath.Join(root, "diagram.svg")
	put(t, root, "diagram.svg", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 640 360"><title>Test</title><desc>Diagram</desc><rect width="640" height="360" fill="#ffffff"/></svg>`)
	succeed(t, root, "check", svgFile)
	for _, format := range []string{"svg", "png"} {
		path := filepath.Join(root, "out."+format)
		succeed(t, root, "export", svgFile, "--format", format, "--output", path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if format == "png" {
			if _, err := png.Decode(bytes.NewReader(data)); err != nil {
				t.Fatal(err)
			}
		} else if !bytes.Contains(data, []byte("<svg")) {
			t.Fatal("invalid SVG export")
		}
	}
	succeed(t, root, "palette", "check", "#000000", "--kind", "text", "--surface", "#ffffff", "--json")
	code, out, _ := runCLI(t, root, "palette", "check", "#ffffff", "--kind", "text", "--surface", "#ffffff", "--json")
	if code == 0 || !strings.Contains(out, `"pass": false`) {
		t.Fatal("inaccessible palette accepted")
	}
}

func TestNativeSkillAndFastPath(t *testing.T) {
	root := isolated(t)
	succeed(t, root, "skill", "install", "--scope", "project", "--agent", "codex", "--dry-run", "--yes")
	if _, err := os.Stat(filepath.Join(root, ".agents")); !os.IsNotExist(err) {
		t.Fatal("dry run wrote install files")
	}
	for _, args := range [][]string{nil, {"--help"}, {"--version"}, {"list", "--json"}} {
		succeed(t, root, args...)
	}
	if code, _, _ := runCLI(t, root, "unknown"); code == 0 {
		t.Fatal("unknown command succeeded")
	}
	for _, env := range []map[string]string{{"NO_COLOR": "1"}, {"TERM": "dumb"}, {"CI": "true"}} {
		if !FastPath(nil, true, true, func(key string) string { return env[key] }) {
			t.Fatal("environment did not select plain output")
		}
	}
	if FastPath(nil, true, true, func(string) string { return "" }) {
		t.Fatal("TTY workbench bypassed")
	}
	if !FastPath([]string{"list", "--json"}, true, true, func(string) string { return "" }) {
		t.Fatal("JSON selected styled output")
	}
}
