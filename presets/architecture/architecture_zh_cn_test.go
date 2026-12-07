package architecture

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
)

func TestArchitectureExportPNGWithCJKText(t *testing.T) {
	t.Setenv("BLUEPRINT_CACHE_DIR", t.TempDir())
	root := t.TempDir()
	svg := `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 400 200">
  <title>系统边界图</title>
  <desc>展示边缘网关与本地编译引擎边界。</desc>
  <rect x="0" y="0" width="400" height="200" fill="#ffffff"/>
  <rect x="24" y="48" width="160" height="84" rx="8" fill="#eff6ff" stroke="#2563eb"/>
  <text x="104" y="96" font-size="16" text-anchor="middle" fill="#0f172a">边缘网关</text>
  <rect x="216" y="48" width="160" height="84" rx="8" fill="#f0fdf4" stroke="#16a34a"/>
  <text x="296" y="96" font-size="16" text-anchor="middle" fill="#0f172a">编译引擎</text>
</svg>`
	writeTestFile(t, root, "src/diagram.svg", svg)

	p := New()
	entry, err := p.Create(catalog.BuildContext{
		Context:     context.Background(),
		ProjectRoot: root,
	})
	if err != nil {
		t.Fatalf("Create CJK diagram failed: %v", err)
	}

	outPath := filepath.Join(t.TempDir(), "cjk.png")
	exported, err := ExportDiagram(context.Background(), entry, "png", outPath)
	if err != nil {
		t.Fatalf("ExportDiagram CJK PNG failed: %v", err)
	}
	raw, err := os.ReadFile(exported)
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		t.Fatalf("decode CJK PNG: %v", err)
	}
	if cfg.Width != 400 || cfg.Height != 200 {
		t.Fatalf("unexpected CJK PNG dimensions %dx%d, want 400x200", cfg.Width, cfg.Height)
	}
}
