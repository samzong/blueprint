package svgkit

import (
	"bytes"
	"context"
	"image/png"
	"testing"
)

func TestRenderPNG_CJKText(t *testing.T) {
	t.Setenv("BLUEPRINT_CACHE_DIR", t.TempDir())

	svg := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 360 120">
		<rect width="360" height="120" fill="#ffffff"/>
		<text x="180" y="70" font-size="28" text-anchor="middle" fill="#111827">蓝图架构系统</text>
	</svg>`)

	out, err := RenderPNG(context.Background(), svg, RenderOptions{Scale: 2})
	if err != nil {
		t.Fatalf("RenderPNG CJK failed: %v", err)
	}
	if !bytes.HasPrefix(out, pngSignature) {
		t.Fatal("missing PNG magic signature")
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(out))
	if err != nil {
		t.Fatalf("decode PNG config: %v", err)
	}
	if cfg.Width != 720 || cfg.Height != 240 {
		t.Fatalf("unexpected CJK PNG size %dx%d, want 720x240", cfg.Width, cfg.Height)
	}

	fonts := DiscoverFonts()
	if len(fonts.CJK) > 0 {
		img, err := png.Decode(bytes.NewReader(out))
		if err != nil {
			t.Fatalf("decode CJK PNG: %v", err)
		}
		nonWhite := 0
		bounds := img.Bounds()
		for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
			for x := bounds.Min.X; x < bounds.Max.X; x++ {
				r, g, b, _ := img.At(x, y).RGBA()
				if r < 0xF000 || g < 0xF000 || b < 0xF000 {
					nonWhite++
				}
			}
		}
		if nonWhite < 100 {
			t.Fatalf("expected CJK glyphs to render visible inked pixels, got only %d", nonWhite)
		}
	}
}

func TestCheckCJKFontAvailability(t *testing.T) {
	cjkSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 40"><text x="10" y="20">蓝图</text></svg>`)
	arrowSVG := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 40"><text x="10" y="20">API → DB</text></svg>`)

	if err := checkCJKFontAvailability(cjkSVG, FontSet{}); err == nil {
		t.Fatal("expected error when SVG has CJK text and no CJK fonts are available")
	}
	if err := checkCJKFontAvailability(cjkSVG, FontSet{CJK: []string{"/fake/NotoSansCJK-Regular.ttc"}}); err != nil {
		t.Fatalf("unexpected error with CJK font available: %v", err)
	}
	if err := checkCJKFontAvailability(arrowSVG, FontSet{}); err != nil {
		t.Fatalf("non-CJK Unicode symbol should not require CJK font: %v", err)
	}
}
