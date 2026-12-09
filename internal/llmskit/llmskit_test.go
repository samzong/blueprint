package llmskit

import (
	"strings"
	"testing"
)

func TestFromHTMLStructuredAndSanitized(t *testing.T) {
	raw := `<!doctype html>
<html>
<head>
  <title>Quarterly Report</title>
  <link rel="alternate" type="text/markdown" href="./llms.txt">
  <link rel="stylesheet" href="./style.css">
  <style>body{color:red}</style>
</head>
<body>
  <main>
    <h1>Quarterly Report</h1>
    <p>Revenue grew by 24% across <a href="https://example.com/q4">Q4 results</a> and <a href="javascript:alert(1)">ignored js</a>.</p>
    <img src="data:image/png;base64,AAAA" alt="Revenue Chart">
    <ul><li>Item A</li><li>Item B</li></ul>
    <table><tr><th>Metric</th><th>Value</th></tr><tr><td>ARR</td><td>$12M</td></tr></table>
    <pre><code>blueprint check .</code></pre>
  </main>
  <script>window.secret = 1;</script>
  <div data-blueprint-preview-ui="true"><button>Annotate</button></div>
</body>
</html>`

	hrefs := AlternateMarkdownHrefs([]byte(raw))
	if len(hrefs) != 1 || hrefs[0] != "./llms.txt" {
		t.Fatalf("unexpected alternate markdown hrefs: %+v", hrefs)
	}

	md, err := FromHTML("Fallback", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# Quarterly Report",
		"[Q4 results](https://example.com/q4)",
		"- Item A",
		"| Metric | Value |",
		"| ARR | $12M |",
		"blueprint check .",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("missing %q in markdown:\n%s", want, md)
		}
	}
	for _, forbid := range []string{"window.secret", "Annotate", "base64", "javascript:"} {
		if strings.Contains(md, forbid) {
			t.Fatalf("unexpected %q leaked into markdown:\n%s", forbid, md)
		}
	}
}

func TestFromSVGTopologyAndFallbackLabels(t *testing.T) {
	svg := `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 800 400">
  <title>Payment Pipeline</title>
  <desc>End-to-end payment processing topology.</desc>
  <defs><style>.label{font-size:12px}</style></defs>
  <g data-bp-node="gateway"><text>API Gateway</text></g>
  <g data-bp-node="ledger" data-bp-label="Ledger Service"><text>SQLite</text></g>
  <g data-bp-edge="gateway->ledger" data-bp-label="HTTPS POST"></g>
  <g aria-label="Observability"><text>Metrics</text><text>Traces</text></g>
</svg>`

	md, err := FromSVG("fallback", []byte(svg))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# Payment Pipeline",
		"`viewBox: 0 0 800 400`",
		"> End-to-end payment processing topology.",
		"- `gateway`: API Gateway",
		"- `ledger`: Ledger Service — SQLite",
		"- `gateway` -> `ledger`: HTTPS POST",
		"- **Observability**: Metrics · Traces",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("missing %q in SVG markdown:\n%s", want, md)
		}
	}
}

func TestFromHTMLRevealDeckSpeakerNotesAndLocales(t *testing.T) {
	raw := `<!doctype html><html lang="en"><head><title>Architecture Talk</title></head><body>
<div class="reveal"><div class="slides">
  <section><h1>Opening</h1><p>Key context for reviewers.</p><aside class="notes"><p>Pause for questions.</p></aside></section>
  <section><h2>Metrics</h2><table><tr><th>Format</th><th>Output</th></tr><tr><td>html</td><td>llms.txt</td></tr></table><img src="data:image/png;base64,BBBB" alt="Diagram"></section>
</div></div>
<template data-slides-lang="fr" data-slides-title="Discours"><section><h1>Bonjour</h1><aside class="notes">Parler lentement.</aside></section></template>
</body></html>`
	md, err := FromHTML("Fallback", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"# Architecture Talk",
		"## Slide 1: Opening",
		"Key context for reviewers.",
		"Speaker notes:\nPause for questions.",
		"## Slide 2: Metrics",
		"| html | llms.txt |",
		"## Locale: fr — Discours",
		"## Slide 1: Bonjour",
		"Speaker notes:\nParler lentement.",
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("missing %q in Reveal deck markdown:\n%s", want, md)
		}
	}
	if strings.Contains(md, "base64") {
		t.Fatalf("base64 leaked into Reveal deck markdown:\n%s", md)
	}
}

func TestFromHTMLGenericContainersAndDirectText(t *testing.T) {
	raw := `<!doctype html><html><head><title>KPI Dashboard</title></head><body>
  <div class="kpi">Revenue grew 40% <strong>YoY</strong></div>
  <dl><dt>ARR</dt><dd>$12.4M</dd></dl>
  <figure><figcaption>Quarterly trend</figcaption></figure>
  <details><summary>Methodology</summary><div>Measured weekly</div></details>
  <section>Direct section copy</section>
</body></html>`
	md, err := FromHTML("Fallback", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Revenue grew 40% YoY", "ARR", "$12.4M", "Quarterly trend", "Methodology", "Measured weekly", "Direct section copy"} {
		if !strings.Contains(md, want) {
			t.Fatalf("missing %q in generic container extraction:\n%s", want, md)
		}
	}
}

func TestFromHTMLRevealDirectSectionAndDivText(t *testing.T) {
	raw := `<!doctype html><html><head><title>KPI Talk</title></head><body><div class="reveal"><div class="slides"><section><div class="stat">42% faster</div></section><section>Second vertical slide</section></div></div></body></html>`
	md, err := FromHTML("Fallback", []byte(raw))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(md, "42% faster") || !strings.Contains(md, "Second vertical slide") {
		t.Fatalf("missing direct container text in Reveal deck extraction:\n%s", md)
	}
}

func TestValidateCompanionAllowsCodeBlocksAndInlineBackticks(t *testing.T) {
	valid := []string{
		"# Docs\n\nNever use `file://` URLs or `{{version}}` in output.\n",
		"# Docs\n\n```html\n<img src=\"file:///etc/passwd\">\n<p>{{title}}</p>\n```\n",
		"# Docs\n\n~~~markdown\nfile:///tmp/example and __PROJECT_TITLE__\n~~~\n",
	}
	for _, doc := range valid {
		if err := ValidateCompanion("llms.txt", []byte(doc)); err != nil {
			t.Fatalf("expected valid markdown with code examples to pass, got %v for:\n%s", err, doc)
		}
	}
}

func TestResolveLocalCompanionPathRejectsNetworkPrefix(t *testing.T) {
	for _, raw := range []string{"//example.com/llms.txt", `\\host\share\llms.txt`, "https://example.com/llms.txt"} {
		_, isLocal, err := ResolveLocalCompanionPath(raw)
		if err != nil || isLocal {
			t.Fatalf("expected %q to be treated as non-local, got isLocal=%v err=%v", raw, isLocal, err)
		}
	}
}

func TestValidateCompanionRejectsBadInputs(t *testing.T) {
	if err := ValidateCompanion("llms.txt", []byte("# Valid\n\n```go\n{{ .Title }}\n```\n")); err != nil {
		t.Fatalf("valid markdown with fenced template failed: %v", err)
	}
	cases := []struct {
		name string
		data []byte
	}{
		{"empty", []byte("   \n\t ")},
		{"invalid-utf8", []byte{0xff, 0xfe}},
		{"file-url", []byte("# Bad\nSee file:///etc/passwd\n")},
		{"project-token", []byte("# __PROJECT_TITLE__\n")},
		{"brace-token", []byte("# {{title}}\n")},
	}
	for _, tc := range cases {
		if err := ValidateCompanion("llms.txt", tc.data); err == nil {
			t.Fatalf("expected error for %s", tc.name)
		}
	}
}
