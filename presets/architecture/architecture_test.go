package architecture

import (
	"context"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
)

const validDiagramSVG = `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 640 360">
  <title>Gateway Topology</title>
  <desc>Shows edge proxy forwarding requests to worker pool.</desc>
  <rect id="bg" x="0" y="0" width="640" height="360" fill="#ffffff"/>
  <rect id="edge" x="40" y="120" width="180" height="80" rx="8" fill="#eff6ff" stroke="#2563eb"/>
  <text x="130" y="165" font-size="16" text-anchor="middle" fill="#171a21">Edge Proxy</text>
</svg>`

func writeTestFile(t *testing.T, root string, rel string, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestArchitectureRegistrationAndSpec(t *testing.T) {
	p, ok := catalog.Lookup(catalog.PresetArchitecture)
	if !ok {
		t.Fatal("architecture preset not registered")
	}
	spec := p.Spec()
	if spec.ID != catalog.PresetArchitecture || spec.Delivery != catalog.KindStaticSingle || spec.SupportsUserTheme || !spec.SupportsOutputFlag {
		t.Fatalf("unexpected spec: %+v", spec)
	}
}

func TestArchitectureCreateCheckStageAndExport(t *testing.T) {
	t.Setenv("BLUEPRINT_CACHE_DIR", t.TempDir())
	root := t.TempDir()
	writeTestFile(t, root, "src/diagram.svg", validDiagramSVG)
	writeTestFile(t, root, "src/style.css", ":root { --bp-bg: #f8fafc; }\n")

	p := New()
	entry, err := p.Create(catalog.BuildContext{
		Context:     context.Background(),
		ProjectRoot: root,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if err := p.Check(catalog.CheckContext{
		Context:     context.Background(),
		ProjectRoot: root,
		EntryPath:   entry,
	}); err != nil {
		t.Fatalf("Check failed: %v", err)
	}

	htmlBytes, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	htmlStr := string(htmlBytes)
	if !strings.Contains(htmlStr, `data-blueprint-preset="architecture"`) {
		t.Fatal("missing data-blueprint-preset=\"architecture\"")
	}
	if !strings.Contains(htmlStr, "--bp-bg: #f8fafc") {
		t.Fatal("missing custom src/style.css")
	}
	if !strings.Contains(htmlStr, `data-download="svg"`) || !strings.Contains(htmlStr, `data-download="png"`) {
		t.Fatal("missing export toolbar buttons")
	}

	svgOut, err := ExportDiagram(context.Background(), entry, "svg", "")
	if err != nil {
		t.Fatalf("ExportDiagram svg from HTML failed: %v", err)
	}
	exportedSVG, err := os.ReadFile(svgOut)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(exportedSVG), `data-blueprint-diagram="true"`) {
		t.Fatal("exported SVG missing diagram marker")
	}

	pngOutPath := filepath.Join(t.TempDir(), "out.png")
	pngOut, err := ExportDiagram(context.Background(), root, "png", pngOutPath)
	if err != nil {
		t.Fatalf("ExportDiagram png from project root failed: %v", err)
	}
	pngBytes, err := os.ReadFile(pngOut)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(strings.NewReader(string(pngBytes)))
	if err != nil {
		t.Fatalf("invalid exported PNG: %v", err)
	}
	if cfg.Width != 640 || cfg.Height != 360 {
		t.Fatalf("unexpected PNG dimensions %dx%d, want 640x360", cfg.Width, cfg.Height)
	}

	if _, err := ExportDiagram(context.Background(), entry, "svg", filepath.Join(root, "src", "diagram.svg")); err == nil || !strings.Contains(err.Error(), "overwrite") {
		t.Fatalf("expected self-overwrite protection on src/diagram.svg, got %v", err)
	}

	stageDir := t.TempDir()
	staged, err := p.StageSite(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}, stageDir)
	if err != nil {
		t.Fatalf("StageSite failed: %v", err)
	}
	if !staged.SingleFile || staged.EntryFile != filepath.Join(stageDir, "index.html") {
		t.Fatalf("unexpected staged output: %+v", staged)
	}

	stale := strings.Replace(validDiagramSVG, "Edge Proxy", "Updated Proxy", 1)
	writeTestFile(t, root, "src/diagram.svg", stale)
	if err := p.Check(catalog.CheckContext{Context: context.Background(), ProjectRoot: root, EntryPath: entry}); err == nil {
		t.Fatal("Check accepted stale architecture entry")
	}
}

func TestArchitectureValidationFailures(t *testing.T) {
	cases := []struct {
		name string
		svg  string
	}{
		{"missing-marker", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><title>T</title><desc>D</desc><rect width="10" height="10"/></svg>`},
		{"fixed-width", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" width="100" viewBox="0 0 100 100"><title>T</title><desc>D</desc><rect width="10" height="10"/></svg>`},
		{"missing-title", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 100 100"><desc>D</desc><rect width="10" height="10"/></svg>`},
		{"missing-desc", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 100 100"><title>T</title><rect width="10" height="10"/></svg>`},
		{"duplicate-id", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 100 100"><title>T</title><desc>D</desc><rect id="a" width="10" height="10"/><rect id="a" width="5" height="5"/></svg>`},
		{"nested-svg", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 100 100"><title>T</title><desc>D</desc><svg viewBox="0 0 10 10"><rect width="10" height="10"/></svg></svg>`},
		{"script", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 100 100"><title>T</title><desc>D</desc><script>alert(1)</script><rect width="10" height="10"/></svg>`},
		{"foreign-object", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 100 100"><title>T</title><desc>D</desc><foreignObject width="10" height="10"/><rect width="10" height="10"/></svg>`},
		{"event-handler", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 100 100"><title>T</title><desc>D</desc><rect onclick="x()" width="10" height="10"/></svg>`},
		{"external-href", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 100 100"><title>T</title><desc>D</desc><a href="https://example.com"><rect width="10" height="10"/></a></svg>`},
		{"css-import", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 100 100"><title>T</title><desc>D</desc><style>@import "x.css";</style><rect width="10" height="10"/></svg>`},
		{"cdata-title-xss", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 100 100"><title>T<x><![CDATA[><script>alert(1)</script>]]></x></title><desc>D</desc><rect width="10" height="10"/></svg>`},
	}

	p := New()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, root, "src/diagram.svg", tc.svg)
			if _, err := p.Create(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}
