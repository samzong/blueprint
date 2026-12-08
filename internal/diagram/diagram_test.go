package diagram

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/testenv"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.Run(m))
}

const sampleValidSVG = `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 800 400">
  <title>System Architecture</title>
  <desc>Client connects to API server</desc>
  <rect x="40" y="60" width="220" height="90" rx="8" fill="#ffffff" stroke="#1e293b" stroke-width="2"/>
  <text x="150" y="110" text-anchor="middle" font-family="sans-serif" font-size="16" fill="#0f172a">Client</text>
  <rect x="420" y="60" width="220" height="90" rx="8" fill="#ffffff" stroke="#1e293b" stroke-width="2"/>
  <text x="530" y="110" text-anchor="middle" font-family="sans-serif" font-size="16" fill="#0f172a">API Server</text>
  <line x1="260" y1="105" x2="420" y2="105" stroke="#1e293b" stroke-width="2"/>
</svg>`

func TestCheckFileAndRejectInvalidSVG(t *testing.T) {
	dir := t.TempDir()
	svgPath := filepath.Join(dir, "arch.svg")
	if err := os.WriteFile(svgPath, []byte(sampleValidSVG), 0o644); err != nil {
		t.Fatal(err)
	}
	src, err := CheckFile(context.Background(), svgPath)
	if err != nil {
		t.Fatalf("CheckFile valid SVG failed: %v", err)
	}
	if src.Width != 800 || src.Height != 400 || src.Title != "System Architecture" {
		t.Fatalf("unexpected parsed source: %+v", src)
	}

	previewHTML := RenderPreviewHTML(src)
	if !bytes.Contains(previewHTML, []byte("#4a515c")) || !bytes.Contains(previewHTML, []byte("System Architecture")) {
		t.Fatal("RenderPreviewHTML missing expected viewer markup or accessible contrast token")
	}

	invalidCases := map[string]string{
		"foreignObject": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 200"><foreignObject width="100" height="50"><div>bad</div></foreignObject></svg>`,
		"script":        `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 200"><script>alert(1)</script></svg>`,
		"externalImage": `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 400 200"><image href="https://example.com/a.png" width="10" height="10"/></svg>`,
	}
	for name, body := range invalidCases {
		t.Run(name, func(t *testing.T) {
			p := filepath.Join(dir, name+".svg")
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := CheckFile(context.Background(), p); err == nil {
				t.Fatalf("invalid SVG %s was accepted", name)
			}
		})
	}
}

func TestExportStandaloneSVGAndLegacyDir(t *testing.T) {
	dir := t.TempDir()
	svgPath := filepath.Join(dir, "flow.svg")
	if err := os.WriteFile(svgPath, []byte(sampleValidSVG), 0o644); err != nil {
		t.Fatal(err)
	}

	outSVG, err := Export(context.Background(), svgPath, "svg", "")
	if err != nil {
		t.Fatalf("Export svg failed: %v", err)
	}
	if !strings.HasSuffix(outSVG, "flow.export.svg") {
		t.Fatalf("expected non-clobbering default export path, got %s", outSVG)
	}
	svgData, err := os.ReadFile(outSVG)
	if err != nil || !bytes.Contains(svgData, []byte("<?xml")) {
		t.Fatalf("invalid exported svg: %v", err)
	}

	if _, err := Export(context.Background(), svgPath, "svg", svgPath); err == nil {
		t.Fatal("Export allowed overwriting source svg")
	}

	outPNG, err := Export(context.Background(), svgPath, "png", filepath.Join(dir, "flow.png"))
	if err != nil {
		t.Fatalf("Export png failed: %v", err)
	}
	pngData, err := os.ReadFile(outPNG)
	if err != nil || len(pngData) < 8 || !bytes.Equal(pngData[:8], []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}) {
		t.Fatalf("invalid exported png: err=%v len=%d", err, len(pngData))
	}

	legacyDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(legacyDir, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(legacyDir, "src", "diagram.svg"), []byte(sampleValidSVG), 0o644); err != nil {
		t.Fatal(err)
	}
	legacyOut, err := Export(context.Background(), legacyDir, "png", "")
	if err != nil {
		t.Fatalf("Export legacy dir failed: %v", err)
	}
	if filepath.Base(legacyOut) != "diagram.png" {
		t.Fatalf("unexpected legacy export path: %s", legacyOut)
	}
}
