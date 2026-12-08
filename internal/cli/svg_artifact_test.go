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
