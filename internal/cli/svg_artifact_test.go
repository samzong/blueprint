package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/workspace"
)

const sampleDiagramSVG = `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 640 360"><title>SPS Module Architecture</title><desc>System boundary overview</desc><rect x="40" y="60" width="560" height="240" fill="#ffffff" stroke="#1e293b" stroke-width="2"/><text x="320" y="185" text-anchor="middle" font-size="18" fill="#0f172a">SPS Core</text></svg>`

func TestInitAdoptsSVGDiagramArtifactAndListDiscoversIt(t *testing.T) {
	root := isolated(t)
	repoRoot := filepath.Join(root, "sps")
	dir := filepath.Join(repoRoot, ".local", "sps-module-architecture")
	put(t, dir, "sps-module-architecture.svg", sampleDiagramSVG)
	put(t, dir, "sps-module-architecture.png", "fake-png-bytes")

	beforeList := succeed(t, repoRoot, "list", "--json")
	if strings.TrimSpace(beforeList) != "[]" {
		t.Fatalf("expected empty list before init, got %s", beforeList)
	}

	succeed(t, repoRoot, "init", dir)
	if got := string(mustRead(t, filepath.Join(dir, "sps-module-architecture.svg"))); got != sampleDiagramSVG {
		t.Fatal("init modified existing SVG file")
	}
	if got := string(mustRead(t, filepath.Join(dir, "sps-module-architecture.png"))); got != "fake-png-bytes" {
		t.Fatal("init modified sibling PNG file")
	}
	if _, err := os.Lstat(filepath.Join(dir, "index.html")); !os.IsNotExist(err) {
		t.Fatalf("init should not write index.html for adopted SVG artifact, err=%v", err)
	}
	manifest, err := workspace.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if manifest.Kind != "page" || manifest.Entry != "sps-module-architecture.svg" {
		t.Fatalf("unexpected manifest: %+v", manifest)
	}

	afterList := succeed(t, repoRoot, "list", "--json")
	var listed []workspace.ProjectSummary
	if err := json.Unmarshal([]byte(afterList), &listed); err != nil {
		t.Fatal(err)
	}
	if len(listed) != 1 || listed[0].Name != "sps-module-architecture" || listed[0].Entry != "sps-module-architecture.svg" {
		t.Fatalf("expected sps-module-architecture in indexed bp list, got %+v", listed)
	}

	chkOut := succeed(t, repoRoot, "check", dir, "--json")
	var chk map[string]any
	if err := json.Unmarshal([]byte(chkOut), &chk); err != nil {
		t.Fatal(err)
	}
	if chk["pass"] != true || chk["kind"] != "page" || chk["status"] != "ok" {
		t.Fatalf("unexpected check report: %+v", chk)
	}
	succeed(t, repoRoot, "check", "--project", "sps-module-architecture")

	dryOut := succeed(t, repoRoot, "deploy", dir, "--dry-run", "--json")
	var dry dryRunReport
	if err := json.Unmarshal([]byte(dryOut), &dry); err != nil {
		t.Fatal(err)
	}
	if len(dry.Files) != 1 || dry.Files[0].Path != "index.html" {
		t.Fatalf("expected single rendered viewer index.html in deploy dry-run, got %+v", dry.Files)
	}

	previewURL, _ := previewFixture(t, repoRoot, dir)
	status, body := fetchPreview(t, previewURL)
	if status != 200 || !strings.Contains(body, "SPS Module Architecture") || !strings.Contains(body, "/__blueprint/events") {
		t.Fatalf("unexpected managed SVG preview response: status=%d", status)
	}

	succeed(t, repoRoot, "export", dir, "--format", "svg")
	exportedSVG := filepath.Join(dir, "sps-module-architecture.export.svg")
	if _, err := os.Stat(exportedSVG); err != nil {
		t.Fatalf("expected default non-colliding export.svg, err=%v", err)
	}
	outPNG := filepath.Join(root, "out.png")
	succeed(t, repoRoot, "export", dir, "--format", "png", "--output", outPNG)
	pngBytes := mustRead(t, outPNG)
	if !bytes.HasPrefix(pngBytes, []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		t.Fatal("exported PNG missing PNG magic header")
	}
}

func TestInitSVGFileArgumentAndProtectExistingHTMLProject(t *testing.T) {
	root := isolated(t)
	fileDir := filepath.Join(root, "by-file")
	svgFile := filepath.Join(fileDir, "flow.svg")
	put(t, fileDir, "flow.svg", sampleDiagramSVG)
	succeed(t, root, "init", svgFile)
	m, err := workspace.ReadManifest(fileDir)
	if err != nil || m.Entry != "flow.svg" {
		t.Fatalf("expected flow.svg entry after file init, got %+v err=%v", m, err)
	}

	htmlDir := filepath.Join(root, "existing-html")
	put(t, htmlDir, "index.html", completeHTML)
	put(t, htmlDir, "diagram.svg", sampleDiagramSVG)
	succeed(t, root, "init", htmlDir)
	if code, _, errOut := runCLI(t, root, "init", filepath.Join(htmlDir, "diagram.svg")); code == 0 || !strings.Contains(errOut, "refusing to replace existing project entry") {
		t.Fatalf("expected refusal when init svg targets existing HTML project, got code=%d err=%q", code, errOut)
	}
	after, err := workspace.ReadManifest(htmlDir)
	if err != nil || after.Entry != "index.html" {
		t.Fatalf("existing HTML project entry changed: %+v err=%v", after, err)
	}
}

func TestManagedSVGEntryFileTargetingAndBoundaries(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "arch-entry")
	svgEntry := filepath.Join(dir, "arch-entry.svg")
	put(t, dir, "arch-entry.svg", sampleDiagramSVG)
	succeed(t, root, "init", dir)

	chkOut := succeed(t, root, "check", svgEntry, "--json")
	var chk map[string]any
	if err := json.Unmarshal([]byte(chkOut), &chk); err != nil {
		t.Fatal(err)
	}
	if chk["pass"] != true || chk["kind"] != "page" {
		t.Fatalf("expected managed page check for adopted svg entry file, got %+v", chk)
	}
	dryOut := succeed(t, root, "deploy", svgEntry, "--dry-run", "--json")
	var dry dryRunReport
	if err := json.Unmarshal([]byte(dryOut), &dry); err != nil {
		t.Fatal(err)
	}
	if dry.Kind != "page" || len(dry.Files) != 1 || dry.Files[0].Path != "index.html" {
		t.Fatalf("expected managed page deploy dry-run for svg entry file, got %+v", dry)
	}

	bothDir := filepath.Join(root, "both-files")
	put(t, bothDir, "arch.svg", sampleDiagramSVG)
	put(t, bothDir, "index.html", completeHTML)
	succeed(t, root, "init", filepath.Join(bothDir, "arch.svg"))
	succeed(t, root, "init", bothDir)
	bothManifest, err := workspace.ReadManifest(bothDir)
	if err != nil || bothManifest.Entry != "arch.svg" {
		t.Fatalf("re-running init on adopted svg directory overwrote entry: %+v err=%v", bothManifest, err)
	}

	fakeHome := filepath.Join(root, "fakehome")
	t.Setenv("HOME", fakeHome)
	t.Setenv("USERPROFILE", fakeHome)
	desktop := filepath.Join(fakeHome, "Desktop")
	put(t, desktop, "loose.svg", sampleDiagramSVG)
	put(t, desktop, "loose.png", "keep-user-png")
	if code, _, errOut := runCLI(t, root, "check", desktop); code == 0 || !strings.Contains(errOut, "broad system or personal directory") {
		t.Fatalf("expected broad directory refusal on desktop svg check, got code=%d err=%q", code, errOut)
	}
	if code, _, errOut := runCLI(t, root, "deploy", desktop, "--dry-run"); code == 0 || !strings.Contains(errOut, "broad system or personal directory") {
		t.Fatalf("expected broad directory refusal on desktop svg deploy dry-run, got code=%d err=%q", code, errOut)
	}
	if code, _, errOut := runCLI(t, root, "export", desktop, "--format", "svg"); code == 0 || !strings.Contains(errOut, "broad system or personal directory") {
		t.Fatalf("expected broad directory refusal on desktop svg export, got code=%d err=%q", code, errOut)
	}
	if _, err := os.Lstat(filepath.Join(desktop, "loose.export.svg")); !os.IsNotExist(err) {
		t.Fatalf("desktop svg export should not write loose.export.svg, err=%v", err)
	}
	if code, _, errOut := runCLI(t, root, "export", desktop, "--format", "png"); code == 0 || !strings.Contains(errOut, "broad system or personal directory") {
		t.Fatalf("expected broad directory refusal on desktop png export, got code=%d err=%q", code, errOut)
	}
	if got := string(mustRead(t, filepath.Join(desktop, "loose.png"))); got != "keep-user-png" {
		t.Fatalf("desktop png export overwrote existing png: %q", got)
	}
	put(t, desktop, "second.svg", sampleDiagramSVG)
	if code, _, errOut := runCLI(t, root, "check", desktop); code == 0 || !strings.Contains(errOut, "broad system or personal directory") {
		t.Fatalf("expected broad directory refusal before scanning multiple desktop svgs, got code=%d err=%q", code, errOut)
	}

	multiDir := filepath.Join(root, "multi-svg")
	put(t, multiDir, "alpha.svg", sampleDiagramSVG)
	put(t, multiDir, "beta.svg", sampleDiagramSVG)
	if code, _, errOut := runCLI(t, root, "check", multiDir); code == 0 || !strings.Contains(errOut, "multiple SVG diagrams") {
		t.Fatalf("expected multi-svg ambiguity error on check, got code=%d err=%q", code, errOut)
	}
	if code, _, errOut := runCLI(t, root, "export", multiDir, "--format", "svg"); code == 0 || !strings.Contains(errOut, "multiple SVG diagrams") {
		t.Fatalf("expected multi-svg ambiguity error on export, got code=%d err=%q", code, errOut)
	}

	upperDir := filepath.Join(root, "upper-svg")
	put(t, upperDir, "Arch.SVG", sampleDiagramSVG)
	succeed(t, root, "init", upperDir)
	succeed(t, root, "export", upperDir, "--format", "svg")
	if _, err := os.Stat(filepath.Join(upperDir, "Arch.export.svg")); err != nil {
		t.Fatalf("expected Arch.export.svg for uppercase SVG export, err=%v", err)
	}
}
