package e2e_test

import (
	"bytes"
	"image/png"
	"path/filepath"
	"testing"
)

func TestArchitectureCJKExport(t *testing.T) {
	c := isolated(t)
	dir := filepath.Join(c.root, "architecture")
	source := `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 640 360"><title>系统架构</title><desc>用户请求进入服务</desc><rect width="640" height="360" fill="#fff"/><text x="80" y="180" font-size="48" fill="#123456">用户 → 服务 → 数据库</text></svg>`
	put(t, dir, "src/diagram.svg", source)
	c.run(t, true, "create", "architecture", dir)
	c.run(t, true, "check", dir)
	c.run(t, true, "export", dir, "--format", "svg", "--output", filepath.Join(c.root, "diagram.svg"))
	requireContains(t, read(t, c.root, "diagram.svg"), "系统架构", "用户 → 服务 → 数据库")
	c.run(t, true, "export", dir, "--format", "png", "--output", filepath.Join(c.root, "diagram.png"))
	raw := []byte(read(t, c.root, "diagram.png"))
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width != 640 || cfg.Height != 360 {
		t.Fatalf("invalid PNG dimensions: %+v %v", cfg, err)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	ink := 0
	for y := 100; y < 210; y++ {
		for x := 60; x < 620; x++ {
			r, g, b, a := img.At(x, y).RGBA()
			if a > 0 && r < 0xeeee && g < 0xeeee && b < 0xeeee {
				ink++
			}
		}
	}
	if ink < 300 {
		t.Fatalf("CJK diagram is blank: %d dark pixels", ink)
	}
}
