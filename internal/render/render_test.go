package render

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/diagram"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/presets/archive"
	"github.com/samzong/blueprint/presets/slides"
)

func requireBrowser(t *testing.T) string {
	t.Helper()
	exe, err := DiscoverBrowser(os.Getenv)
	if err != nil {
		t.Skipf("skipping live CDP test: %v", err)
	}
	return exe
}

func hasDiagCode(diags []Diagnostic, code string) bool {
	for _, d := range diags {
		if d.Code == code {
			return true
		}
	}
	return false
}

func writeFile(t *testing.T, root, rel, content string) string {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return full
}

func TestRenderedFaultInjection_SandboxBlocksLocalAndAllowsExternalSkip(t *testing.T) {
	requireBrowser(t)
	var canaryHits atomic.Int32
	canary := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		canaryHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer canary.Close()

	dir := t.TempDir()
	wsURL := "ws" + strings.TrimPrefix(canary.URL, "http") + "/ws"
	badHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="icon" href="data:,"><title>Probe</title>
<style>body{background:#fff;color:#111;font:16px/1.5 sans-serif;margin:0;padding:16px}</style></head>
<body><main><h1>Security Test</h1><img src="http://169.254.169.254/latest/meta-data/" alt="meta"></main>
<script>
fetch(` + "`" + canary.URL + "/secret`" + `).catch(()=>{});
try { new WebSocket(` + "`" + wsURL + "`" + `); } catch(e) {}
try { window.open(` + "`" + canary.URL + "/popup`" + `); } catch(e) {}
</script></body></html>`
	entry := writeFile(t, dir, "index.html", badHTML)

	res := Check(context.Background(), TargetSpec{Kind: "page", RootDir: dir, EntryFile: entry})
	if canaryHits.Load() != 0 {
		t.Fatalf("sandbox leaked %d request(s) to local canary server", canaryHits.Load())
	}
	if res.Status != "failed" || !hasDiagCode(res.Diagnostics, "blocked-unsafe-request") {
		t.Fatalf("expected blocked-unsafe-request failure, got status=%s diags=%+v", res.Status, res.Diagnostics)
	}
	wsBlocked := false
	for _, d := range res.Diagnostics {
		if d.Code == "blocked-unsafe-request" && strings.Contains(d.URL, "/ws") {
			wsBlocked = true
		}
	}
	if !wsBlocked {
		t.Fatalf("expected WebSocket blocked-unsafe-request diagnostic, got %+v", res.Diagnostics)
	}

	goodHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="icon" href="data:,"><link rel="stylesheet" href="https://fonts.googleapis.com/css2?family=Inter"><title>Clean</title>
<style>body{background:#fff;color:#111;font:16px/1.5 sans-serif;margin:0;padding:16px}</style></head>
<body><main><h1>Safe External Link</h1><p>External font stylesheet is skipped cleanly by the sandbox.</p></main></body></html>`
	writeFile(t, dir, "index.html", goodHTML)
	cleanRes := Check(context.Background(), TargetSpec{Kind: "page", RootDir: dir, EntryFile: entry})
	if cleanRes.Status != "passed" {
		t.Fatalf("expected clean external font page to pass, got status=%s diags=%+v", cleanRes.Status, cleanRes.Diagnostics)
	}
	if len(cleanRes.SkippedExternalURLs) == 0 {
		t.Fatalf("expected external font URL to be recorded in SkippedExternalURLs")
	}
}

func TestRenderedFaultInjection_Local404ExceptionOverflowControlsAndSrOnly(t *testing.T) {
	requireBrowser(t)
	dir := t.TempDir()
	badHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="icon" href="data:,"><title>Defects</title>
<style>body{background:#fff;color:#111;font:16px/1.5 sans-serif;margin:0} #wide{width:900px;height:20px;background:#eee}</style></head>
<body><main>
<h1>Defects</h1>
<div id="wide">Overflow</div>
<img src="./missing.png" alt="missing">
<button id="icon-btn"><svg width="16" height="16" viewBox="0 0 16 16"><style>.a{fill:#111}</style><rect class="a" width="16" height="16"/></svg></button>
<input id="q" type="search" placeholder="Search">
</main><script>throw new Error("injected boom");</script></body></html>`
	entry := writeFile(t, dir, "index.html", badHTML)

	res := Check(context.Background(), TargetSpec{Kind: "page", RootDir: dir, EntryFile: entry})
	if res.Status != "failed" {
		t.Fatalf("expected failed status, got %+v", res)
	}
	for _, want := range []string{"resource-failed", "uncaught-exception", "horizontal-overflow", "unnamed-control", "unlabeled-input"} {
		if !hasDiagCode(res.Diagnostics, want) {
			t.Errorf("missing expected diagnostic %q in %+v", want, res.Diagnostics)
		}
	}

	writeFile(t, dir, "present.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="16" height="16"><rect width="16" height="16" fill="#111"/></svg>`)
	fixedHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="icon" href="data:,"><title>Fixed</title>
<style>
body{background:#fff;color:#111;font:16px/1.5 sans-serif;margin:0;padding:16px}
#wide{max-width:100%;padding:8px;background:#f5f5f5}
.sr-only{position:absolute;width:1px;height:1px;padding:0;margin:-1px;overflow:hidden;clip:rect(0,0,0,0);white-space:nowrap;border:0;color:#ffffff}
</style></head>
<body><main>
<h1>Fixed</h1>
<div id="wide">Fits cleanly</div>
<img src="./present.svg" alt="present">
<button id="icon-btn" aria-label="Action"><svg width="16" height="16" viewBox="0 0 16 16"><style>.a{fill:#111}</style><rect class="a" width="16" height="16"/></svg></button>
<label for="q" class="sr-only">Search records</label>
<input id="q" type="search" placeholder="Search">
</main></body></html>`
	writeFile(t, dir, "index.html", fixedHTML)

	cleanRes := Check(context.Background(), TargetSpec{Kind: "page", RootDir: dir, EntryFile: entry})
	if cleanRes.Status != "passed" {
		t.Fatalf("expected fixed page with .sr-only label to pass, got status=%s diags=%+v", cleanRes.Status, cleanRes.Diagnostics)
	}
}

func TestRenderedFaultInjection_DarkModeContrast(t *testing.T) {
	requireBrowser(t)
	dir := t.TempDir()
	badDarkHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="icon" href="data:,"><title>Dark</title>
<style>
body{background:#ffffff;color:#111111;font:16px/1.5 sans-serif;margin:0;padding:16px}
@media (prefers-color-scheme: dark) {
  body{background:#111827;color:#374151}
}
</style></head><body><main><h1>Mode test</h1><p>Readable in light, low contrast in dark.</p></main></body></html>`
	entry := writeFile(t, dir, "index.html", badDarkHTML)

	res := Check(context.Background(), TargetSpec{Kind: "page", RootDir: dir, EntryFile: entry})
	if res.Status != "failed" {
		t.Fatalf("expected dark-mode low contrast failure, got %+v", res)
	}
	foundDarkLow := false
	for _, d := range res.Diagnostics {
		if d.Code == "low-contrast" && d.Mode == "dark" {
			foundDarkLow = true
		}
		if d.Code == "low-contrast" && d.Mode == "light" {
			t.Errorf("unexpected light-mode contrast failure: %+v", d)
		}
	}
	if !foundDarkLow {
		t.Fatalf("expected low-contrast diagnostic with mode=dark, got %+v", res.Diagnostics)
	}

	fixedDarkHTML := strings.Replace(badDarkHTML, "color:#374151", "color:#f3f4f6", 1)
	writeFile(t, dir, "index.html", fixedDarkHTML)
	cleanRes := Check(context.Background(), TargetSpec{Kind: "page", RootDir: dir, EntryFile: entry})
	if cleanRes.Status != "passed" {
		t.Fatalf("expected fixed light+dark page to pass, got status=%s diags=%+v", cleanRes.Status, cleanRes.Diagnostics)
	}
}

func TestRenderedFaultInjection_SVGCollisionOverflowAndRotatedLabels(t *testing.T) {
	requireBrowser(t)
	dir := t.TempDir()
	badSVG := `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 640 360"><title>Fault SVG</title><desc>Overlap and overflow</desc><rect width="640" height="360" fill="#ffffff"/><text id="t1" x="100" y="120" font-size="18" fill="#111111">Alpha Node</text><text id="t2" x="105" y="124" font-size="18" fill="#111111">Beta Node</text><text id="t3" x="615" y="200" font-size="18" fill="#111111">Overflowing Label</text></svg>`
	src, err := diagram.ParseSource([]byte(badSVG), "bad.svg")
	if err != nil {
		t.Fatal(err)
	}
	entry := writeFile(t, dir, "index.html", string(diagram.RenderPreviewHTML(src)))
	res := Check(context.Background(), TargetSpec{Kind: "svg", RootDir: dir, EntryFile: entry})
	if res.Status != "failed" || !hasDiagCode(res.Diagnostics, "svg-text-overlap") || !hasDiagCode(res.Diagnostics, "svg-text-overflow") {
		t.Fatalf("expected svg-text-overlap and svg-text-overflow, got status=%s diags=%+v", res.Status, res.Diagnostics)
	}

	goodSVG := `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 640 360"><title>Clean SVG</title><desc>Separated and rotated non-overlapping labels</desc><rect width="640" height="360" fill="#ffffff"/><text id="t1" x="80" y="100" font-size="16" fill="#111111">Alpha Node</text><text id="t2" x="80" y="160" font-size="16" fill="#111111">Beta Node</text><text id="r1" x="240" y="280" font-size="14" fill="#111111" transform="rotate(-45 240 280)">Series January</text><text id="r2" x="275" y="280" font-size="14" fill="#111111" transform="rotate(-45 275 280)">Series February</text></svg>`
	goodSrc, err := diagram.ParseSource([]byte(goodSVG), "good.svg")
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, dir, "index.html", string(diagram.RenderPreviewHTML(goodSrc)))
	cleanRes := Check(context.Background(), TargetSpec{Kind: "svg", RootDir: dir, EntryFile: entry})
	if cleanRes.Status != "passed" {
		t.Fatalf("expected clean responsive + rotated SVG to pass, got status=%s diags=%+v", cleanRes.Status, cleanRes.Diagnostics)
	}
}

func TestRenderedFaultInjection_SlidesStageOverflowDensityAllowAndLocales(t *testing.T) {
	requireBrowser(t)
	root := t.TempDir()
	writeFile(t, root, "src/slides.json", `{"title":"Stage Deck","lang":"en","locales":[{"lang":"en","label":"EN","source":"slides.html"},{"lang":"fr","label":"FR","source":"fr.html"}]}`)
	writeFile(t, root, "src/slides.html", `<section><h1>Overview</h1><p>Fits comfortably.</p></section><section data-density="allow"><h1>Tall</h1><div style="height:1250px;background:#eee">Exceeds 1080</div></section>`)
	writeFile(t, root, "src/fr.html", `<section><h1 style="font-size:260px;line-height:1.4">Texte tres long qui depasse la scene</h1></section><section><h1>OK</h1></section>`)

	h := slides.Handler{}
	entry, err := h.Build(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatalf("slides build should succeed with data-density=allow: %v", err)
	}
	res := Check(context.Background(), TargetSpec{Kind: "slides", RootDir: root, EntryFile: entry})
	if res.Status != "failed" {
		t.Fatalf("expected slide-stage-overflow failure, got %+v", res)
	}
	foundEN2, foundFR1 := false, false
	for _, d := range res.Diagnostics {
		if d.Code == "slide-stage-overflow" && d.Locale == "en" && d.Slide == "2.1" {
			foundEN2 = true
		}
		if d.Code == "slide-stage-overflow" && d.Locale == "fr" && d.Slide == "1.1" {
			foundFR1 = true
		}
	}
	if !foundEN2 || !foundFR1 {
		t.Fatalf("expected overflow on en/2.1 and fr/1.1, got %+v", res.Diagnostics)
	}

	writeFile(t, root, "src/slides.html", `<section><h1>Overview</h1><p>Fits comfortably.</p></section><section data-density="allow"><h1>Compact</h1><div style="height:400px;background:#f5f5f5;color:#111">Fits 1080</div></section>`)
	writeFile(t, root, "src/fr.html", `<section><h1>Bonjour</h1><p>Bien ajuste.</p></section><section><h1>OK</h1></section>`)
	if _, err := h.Build(catalog.BuildContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	cleanRes := Check(context.Background(), TargetSpec{Kind: "slides", RootDir: root, EntryFile: entry})
	if cleanRes.Status != "passed" {
		t.Fatalf("expected fixed multilingual slides to pass, got status=%s diags=%+v", cleanRes.Status, cleanRes.Diagnostics)
	}
}

func TestRenderedFaultInjection_DocsBuiltAndThemeInvariants(t *testing.T) {
	requireBrowser(t)

	docsRoot := t.TempDir()
	writeFile(t, docsRoot, "src/docs.json", `{"title":"System Docs","lang":"en"}`)
	writeFile(t, docsRoot, "src/docs/README.md", "# Welcome\n\nSee [Setup](guides/setup.md#install).\n\n```mermaid\ngraph TD\nA-->B\n```\n")
	writeFile(t, docsRoot, "src/docs/guides/setup.md", "# Setup\n\n## Install\n\nRun blueprint build.\n")
	h := archive.New()
	docsEntry, err := h.Build(catalog.BuildContext{ProjectRoot: docsRoot})
	if err != nil {
		t.Fatalf("docs build failed: %v", err)
	}
	docsRes := Check(context.Background(), TargetSpec{Kind: "docs", RootDir: docsRoot, EntryFile: docsEntry})
	if docsRes.Status != "passed" {
		t.Fatalf("expected built docs with Mermaid and multiple pages to pass rendered check, got status=%s diags=%+v", docsRes.Status, docsRes.Diagnostics)
	}

	exe := requireBrowser(t)
	srv, err := delivery.StartPreview(context.Background(), delivery.PreviewOptions{
		RootDir:           docsRoot,
		EntryPath:         docsEntry,
		DisableLiveReload: true,
		DisableWatcher:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()
	br, err := launchBrowser(context.Background(), exe, srv.Addr())
	if err != nil {
		t.Fatal(err)
	}
	defer br.Close()
	var tgt struct {
		TargetID string `json:"targetId"`
	}
	if err := br.client.Call(context.Background(), "", "Target.createTarget", map[string]any{"url": "about:blank"}, &tgt); err != nil {
		t.Fatal(err)
	}
	var att struct {
		SessionID string `json:"sessionId"`
	}
	if err := br.client.Call(context.Background(), "", "Target.attachToTarget", map[string]any{"targetId": tgt.TargetID, "flatten": true}, &att); err != nil {
		t.Fatal(err)
	}
	_ = br.client.Call(context.Background(), att.SessionID, "Page.enable", nil, nil)
	_ = br.client.Call(context.Background(), att.SessionID, "Runtime.enable", nil, nil)
	var loadMu sync.Mutex
	var loadCh chan struct{}
	br.client.OnEvent(func(ev cdpEvent) {
		if ev.Method == "Page.loadEventFired" {
			loadMu.Lock()
			if loadCh != nil {
				close(loadCh)
				loadCh = nil
			}
			loadMu.Unlock()
		}
	})
	runner := &pageRunner{
		ctx:    context.Background(),
		client: br.client,
		sid:    att.SessionID,
		loadMu: &loadMu,
		loadCh: &loadCh,
	}
	if err := runner.navigate(srv.URL()); err != nil {
		t.Fatal(err)
	}
	var searchCheck struct {
		CountText     string `json:"countText"`
		FirstDocTitle string `json:"firstDocTitle"`
		HasChip       bool   `json:"hasChip"`
		HasSnippet    bool   `json:"hasSnippet"`
		AnchorHash    string `json:"anchorHash"`
		ActiveTitle   string `json:"activeTitle"`
	}
	if err := runner.evalMain(`(() => {
		const f = document.getElementById('filter');
		f.value = 'install';
		f.dispatchEvent(new Event('input', { bubbles: true }));
		const countText = document.getElementById('doc-count').textContent;
		const firstBtn = document.querySelector('#docs .search-result .doc-button');
		const firstDocTitle = firstBtn ? firstBtn.title : '';
		const chip = document.querySelector('.search-heading-chip');
		const snippet = document.querySelector('.search-result-snippet mark.search-hit');
		if (chip) chip.click();
		return {
			countText,
			firstDocTitle,
			hasChip: Boolean(chip),
			hasSnippet: Boolean(snippet),
			anchorHash: location.hash,
			activeTitle: document.title,
		};
	})()`, &searchCheck); err != nil {
		t.Fatal(err)
	}
	if searchCheck.CountText != "2 / 2" || searchCheck.FirstDocTitle != "guides/setup.md" || !searchCheck.HasChip || !searchCheck.HasSnippet || searchCheck.AnchorHash != "#/guides/setup#install" {
		t.Fatalf("unexpected docs search/anchor runtime behavior: %+v", searchCheck)
	}

	themeDir := t.TempDir()
	writeFile(t, themeDir, "THEME.md", `---
id: crisp
version: 0.1.0
description: Crisp spacing theme
invariants: |
  {
    "typography": { "bodyMinPx": 15, "bodyMaxPx": 18, "h1ToBodyMinRatio": 1.8 },
    "desktopGaps": [{ "from": "header", "to": "main", "minPx": 40, "maxPx": 80 }],
    "forbiddenSelectors": [".banned-pill"]
  }
---

# Crisp
Maintain clear header-to-main separation.
`)
	validatedTheme, err := themes.ValidateTheme(themeDir, "crisp")
	if err != nil {
		t.Fatal(err)
	}

	pageDir := t.TempDir()
	badPage := `<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="icon" href="data:,"><title>Themed</title>
<style>body{background:#fff;color:#111;font:16px/1.5 sans-serif;margin:0;padding:16px} header{margin:0} main{margin-top:0} h1{font-size:32px;margin:0}</style></head>
<body><header><h1>Title</h1></header><main><p>Content</p><div class="banned-pill">Pill</div></main></body></html>`
	pageEntry := writeFile(t, pageDir, "index.html", badPage)
	badRes := Check(context.Background(), TargetSpec{Kind: "page", RootDir: pageDir, EntryFile: pageEntry, Theme: validatedTheme})
	if badRes.Status != "failed" || badRes.ThemeInvariants != "failed" || !hasDiagCode(badRes.Diagnostics, "theme-gap-violation") || !hasDiagCode(badRes.Diagnostics, "theme-forbidden-element") {
		t.Fatalf("expected theme-gap-violation and theme-forbidden-element, got status=%s themeInv=%s diags=%+v", badRes.Status, badRes.ThemeInvariants, badRes.Diagnostics)
	}

	goodPage := `<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="icon" href="data:,"><title>Themed</title>
<style>body{background:#fff;color:#111;font:16px/1.5 sans-serif;margin:0;padding:16px} header{margin:0} main{margin-top:48px} h1{font-size:32px;margin:0}</style></head>
<body><header><h1>Title</h1></header><main><p>Content</p></main></body></html>`
	writeFile(t, pageDir, "index.html", goodPage)
	goodRes := Check(context.Background(), TargetSpec{Kind: "page", RootDir: pageDir, EntryFile: pageEntry, Theme: validatedTheme})
	if goodRes.Status != "passed" || goodRes.ThemeInvariants != "verified" {
		t.Fatalf("expected verified theme invariants, got status=%s themeInv=%s diags=%+v", goodRes.Status, goodRes.ThemeInvariants, goodRes.Diagnostics)
	}
}

func TestRenderedCancelCleansUp(t *testing.T) {
	requireBrowser(t)
	dir := t.TempDir()
	entry := writeFile(t, dir, "index.html", `<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="icon" href="data:,"><title>Cancel</title></head><body><main><p>Hello</p></main></body></html>`)
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	res := Check(ctx, TargetSpec{Kind: "page", RootDir: dir, EntryFile: entry, Timeout: 150 * time.Millisecond})
	if res.Status != "unverified" && res.Status != "passed" {
		t.Fatalf("expected clean unverified or passed on tight deadline, got %+v", res)
	}
}
