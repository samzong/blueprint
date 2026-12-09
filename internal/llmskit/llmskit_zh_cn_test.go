package llmskit

import (
	"strings"
	"testing"
)

func TestChineseExtractionAcrossHTMLSVGAndSlides(t *testing.T) {
	htmlMD, err := FromHTML("回退", []byte(`<!doctype html><html><head><title>架构说明</title></head><body><h1>架构说明</h1><p>同时面向人类与智能体阅读。</p></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(htmlMD, "# 架构说明") || !strings.Contains(htmlMD, "同时面向人类与智能体阅读。") {
		t.Fatalf("unexpected Chinese HTML markdown:\n%s", htmlMD)
	}

	svgMD, err := FromSVG("架构图", []byte(`<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 640 360"><title>产研总线</title><desc>核心拓扑图</desc><g data-bp-node="cli"><text>静态二进制</text></g><g data-bp-node="cf"><text>边缘托管</text></g><g data-bp-edge="cli->cf" data-bp-label="直传"></g></svg>`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(svgMD, "# 产研总线") || !strings.Contains(svgMD, "`cli` -> `cf`: 直传") {
		t.Fatalf("unexpected Chinese SVG markdown:\n%s", svgMD)
	}

	deckMD, err := FromHTML("产品发布演讲", []byte(`<!doctype html><html lang="zh-CN"><head><title>产品发布演讲</title></head><body><div class="reveal"><div class="slides"><section><h1>核心价值</h1><p>零构建依赖</p><aside class="notes"><p>强调单二进制优势</p></aside></section></div></div></body></html>`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(deckMD, "## Slide 1: 核心价值") || !strings.Contains(deckMD, "强调单二进制优势") {
		t.Fatalf("unexpected Chinese Reveal deck markdown:\n%s", deckMD)
	}
}
