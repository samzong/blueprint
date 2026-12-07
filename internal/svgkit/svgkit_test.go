package svgkit

import (
	"bytes"
	"context"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestValidateSVG_ValidAndUnsafe(t *testing.T) {
	valid := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 320 180"><defs><linearGradient id="g"><stop offset="0%" stop-color="#111"/></linearGradient></defs><rect width="320" height="180" style="fill:url(#g)"/></svg>`)
	meta, err := ValidateSVG(valid)
	if err != nil {
		t.Fatalf("expected valid svg, got %v", err)
	}
	if meta.Width != 320 || meta.Height != 180 || meta.ViewBox != "0 0 320 180" {
		t.Fatalf("unexpected metadata: %+v", meta)
	}

	withSizeOnly := []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="240" height="120"><circle cx="60" cy="60" r="40" fill="#2563eb"/></svg>`)
	meta2, err := ValidateSVG(withSizeOnly)
	if err != nil {
		t.Fatalf("expected valid width/height svg, got %v", err)
	}
	if meta2.Width != 240 || meta2.Height != 120 {
		t.Fatalf("unexpected size-only metadata: %+v", meta2)
	}

	invalidCases := []struct {
		name string
		svg  string
	}{
		{"empty", ""},
		{"not-svg", `<html><body><rect/></body></html>`},
		{"unclosed", `<svg viewBox="0 0 100 100"><rect width="10" height="10">`},
		{"no-visual-content", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><title>Empty</title></svg>`},
		{"only-defs", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100"><defs><rect id="r" width="10" height="10"/></defs></svg>`},
		{"bad-viewbox", `<svg viewBox="0 0 -10 100"><rect width="10" height="10"/></svg>`},
		{"script", `<svg viewBox="0 0 100 100"><script>alert(1)</script><rect width="10" height="10"/></svg>`},
		{"event-handler", `<svg viewBox="0 0 100 100" onload="alert(1)"><rect width="10" height="10"/></svg>`},
		{"javascript-href", `<svg viewBox="0 0 100 100"><a href="javascript:alert(1)"><rect width="10" height="10"/></a></svg>`},
		{"file-url", `<svg viewBox="0 0 100 100"><image href="file:///etc/passwd" width="10" height="10"/></svg>`},
		{"external-image", `<svg viewBox="0 0 100 100"><image href="https://example.com/a.png" width="10" height="10"/></svg>`},
		{"css-import", `<svg viewBox="0 0 100 100"><style>@import "https://example.com/a.css";</style><rect width="10" height="10"/></svg>`},
		{"css-external-url", `<svg viewBox="0 0 100 100"><rect width="10" height="10" style="fill:url(http://example.com/p.png)"/></svg>`},
	}

	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ValidateSVG([]byte(tc.svg)); err == nil {
				t.Fatalf("expected error for %s", tc.name)
			}
		})
	}
}

func TestRenderPNG_DiskCacheAndSizing(t *testing.T) {
	cacheRoot := t.TempDir()
	t.Setenv("BLUEPRINT_CACHE_DIR", cacheRoot)

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 160 80">
		<rect x="8" y="8" width="144" height="64" rx="8" fill="#1d4ed8"/>
		<text x="80" y="46" font-size="16" text-anchor="middle" fill="#ffffff">Blueprint</text>
	</svg>`)

	ctx := context.Background()
	out, err := RenderPNG(ctx, svg, RenderOptions{})
	if err != nil {
		t.Fatalf("RenderPNG default failed: %v", err)
	}
	if !bytes.HasPrefix(out, pngSignature) {
		t.Fatal("output missing PNG signature")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode png config: %v", err)
	}
	if cfg.Width != 160 || cfg.Height != 80 {
		t.Fatalf("unexpected PNG dimensions %dx%d, want 160x80", cfg.Width, cfg.Height)
	}

	wazeroCacheDir := filepath.Join(cacheRoot, "wazero")
	entries, err := os.ReadDir(wazeroCacheDir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("expected non-empty wazero compilation cache in %s (err=%v, entries=%v)", wazeroCacheDir, err, entries)
	}

	scaled, err := RenderPNG(ctx, svg, RenderOptions{Width: 320, Background: "#ffffff"})
	if err != nil {
		t.Fatalf("RenderPNG scaled+background failed: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(scaled))
	if err != nil {
		t.Fatalf("decode scaled png: %v", err)
	}
	if img.Bounds().Dx() != 320 || img.Bounds().Dy() != 160 {
		t.Fatalf("unexpected scaled dimensions %dx%d, want 320x160", img.Bounds().Dx(), img.Bounds().Dy())
	}
	corner := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA)
	if corner != (color.NRGBA{R: 255, G: 255, B: 255, A: 255}) {
		t.Fatalf("expected white background corner pixel, got %+v", corner)
	}

	if _, err := RenderPNG(ctx, []byte(`<svg viewBox="0 0 10 10"><script>bad()</script><rect width="10" height="10"/></svg>`), RenderOptions{}); err == nil {
		t.Fatal("expected unsafe SVG to fail before rendering")
	}

	eng2, err := newWasmEngine(ctx, wazeroCacheDir)
	if err != nil {
		t.Fatalf("second newWasmEngine with warm disk cache failed: %v", err)
	}
	defer eng2.close(ctx)
	out2, err := eng2.render(ctx, svg, 160, 80, false)
	if err != nil {
		t.Fatalf("warm disk cache render failed: %v", err)
	}
	if !bytes.HasPrefix(out2, pngSignature) {
		t.Fatal("warm disk cache output missing PNG signature")
	}
}

func TestResolveCacheDirOrder(t *testing.T) {
	t.Setenv("BLUEPRINT_CACHE_DIR", "/tmp/bp-cache")
	t.Setenv("XDG_CACHE_HOME", "/tmp/xdg-cache")
	if got := ResolveCacheDir(); got != filepath.Join("/tmp/bp-cache", "wazero") {
		t.Fatalf("expected BLUEPRINT_CACHE_DIR precedence, got %q", got)
	}

	t.Setenv("BLUEPRINT_CACHE_DIR", "")
	if got := ResolveCacheDir(); got != filepath.Join("/tmp/xdg-cache", "blueprint", "wazero") {
		t.Fatalf("expected XDG_CACHE_HOME fallback, got %q", got)
	}
}

func TestRenderPNG_WithoutXMLNS(t *testing.T) {
	t.Setenv("BLUEPRINT_CACHE_DIR", t.TempDir())
	svg := []byte(`<svg viewBox="0 0 64 64"><rect width="64" height="64" fill="#10b981"/></svg>`)
	out, err := RenderPNG(context.Background(), svg, RenderOptions{Height: 32})
	if err != nil {
		t.Fatalf("RenderPNG without xmlns failed: %v", err)
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode png config: %v", err)
	}
	if cfg.Width != 32 || cfg.Height != 32 {
		t.Fatalf("unexpected dimensions %dx%d, want 32x32", cfg.Width, cfg.Height)
	}
}
