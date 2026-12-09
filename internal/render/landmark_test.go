package render

import (
	"context"
	"testing"
)

func TestRenderedHiddenAncestorLandmarksAndCollapsedVisibleLandmark(t *testing.T) {
	requireBrowser(t)
	dir := t.TempDir()
	hiddenPanelHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="icon" href="data:,"><title>Tabs</title>
<style>body{background:#fff;color:#111;font:16px/1.5 sans-serif;margin:0;padding:16px} [hidden]{display:none!important}</style></head>
<body><main><h1>Active Tab</h1><section hidden><article><p>Inactive tab article</p></article></section><details><summary>More</summary><section><p>Collapsed details section</p></section></details></main></body></html>`
	entry := writeFile(t, dir, "index.html", hiddenPanelHTML)
	cleanRes := Check(context.Background(), TargetSpec{Format: "html", RootDir: dir, EntryFile: entry})
	if cleanRes.Status != "passed" {
		t.Fatalf("expected hidden ancestor landmarks to pass without collapsed-landmark, got status=%s diags=%+v", cleanRes.Status, cleanRes.Diagnostics)
	}

	collapsedVisibleHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="icon" href="data:,"><title>Collapsed</title>
<style>body{background:#fff;color:#111;font:16px/1.5 sans-serif;margin:0;padding:16px} .broken{height:0;overflow:hidden}</style></head>
<body><main><h1>Visible</h1><section class="broken"><p>Collapsed visible landmark</p></section></main></body></html>`
	writeFile(t, dir, "index.html", collapsedVisibleHTML)
	badRes := Check(context.Background(), TargetSpec{Format: "html", RootDir: dir, EntryFile: entry})
	if badRes.Status != "failed" || !hasDiagCode(badRes.Diagnostics, "collapsed-landmark") {
		t.Fatalf("expected visible 0px landmark to fail with collapsed-landmark, got status=%s diags=%+v", badRes.Status, badRes.Diagnostics)
	}
}
