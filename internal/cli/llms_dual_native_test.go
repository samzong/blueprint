package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

func dryRunPaths(t *testing.T, raw string) []string {
	t.Helper()
	var plan struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(raw), &plan); err != nil {
		t.Fatalf("invalid dry-run JSON: %v\n%s", err, raw)
	}
	out := make([]string, 0, len(plan.Files))
	for _, f := range plan.Files {
		out = append(out, f.Path)
	}
	sort.Strings(out)
	return out
}

func TestSlidesDualNativeCompanionsAndFaultInjection(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "talk")
	succeed(t, root, "init", "--slides", dir, "--no-theme")
	put(t, dir, "src/slides.html", `<section><h1>System Overview</h1><p>Static single binary.</p><aside class="notes"><p>Mention zero Node runtime.</p></aside></section>
<section><h2>Benchmarks</h2><table><tr><th>Metric</th><th>Value</th></tr><tr><td>Cold start</td><td>12ms</td></tr></table></section>`)
	succeed(t, root, "build", dir)
	succeed(t, root, "check", dir)

	htmlOut := string(mustRead(t, filepath.Join(dir, "index.html")))
	if !strings.Contains(htmlOut, `rel="alternate" type="text/markdown" title="LLMs Summary" href="./llms.txt"`) || !strings.Contains(htmlOut, `href="./llms-full.txt"`) {
		t.Fatalf("slides index.html missing alternate markdown links")
	}
	llmsIdx := string(mustRead(t, filepath.Join(dir, "llms.txt")))
	llmsFull := string(mustRead(t, filepath.Join(dir, "llms-full.txt")))
	if !strings.Contains(llmsIdx, "1. System Overview") || !strings.Contains(llmsIdx, "2. Benchmarks") {
		t.Fatalf("unexpected slides llms.txt:\n%s", llmsIdx)
	}
	if !strings.Contains(llmsFull, "Mention zero Node runtime.") || !strings.Contains(llmsFull, "| Cold start | 12ms |") {
		t.Fatalf("unexpected slides llms-full.txt:\n%s", llmsFull)
	}

	paths := dryRunPaths(t, succeed(t, root, "deploy", dir, "--dry-run", "--json"))
	if strings.Join(paths, ",") != "index.html,llms-full.txt,llms.txt" {
		t.Fatalf("expected slides dry-run to stage index.html + companions only, got %v", paths)
	}

	put(t, dir, "llms.txt", "# Hand edited companion\n")
	if code, _, errOut := runCLI(t, root, "build", dir); code == 0 || !strings.Contains(errOut, "refusing to overwrite modified llms.txt") {
		t.Fatalf("expected build to refuse overwriting modified slides llms.txt, got code=%d err=%q", code, errOut)
	}
	if code, _, errOut := runCLI(t, root, "check", dir); code == 0 || !strings.Contains(errOut, "llms.txt was modified") {
		t.Fatalf("expected check to fail on modified slides llms.txt, got code=%d err=%q", code, errOut)
	}
}

func TestDocsAlternateMarkdownDiscovery(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "handbook")
	succeed(t, root, "init", "--docs", dir, "--no-theme")
	succeed(t, root, "build", dir)
	succeed(t, root, "check", dir)

	htmlOut := string(mustRead(t, filepath.Join(dir, "index.html")))
	if !strings.Contains(htmlOut, `rel="alternate" type="text/markdown" title="LLMs Summary" href="./llms.txt"`) || !strings.Contains(htmlOut, `href="./llms-full.txt"`) {
		t.Fatalf("docs index.html missing alternate markdown links")
	}
}

func TestPageDualNativeCompanionFaultInjectionAndExport(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "report")
	succeed(t, root, "init", dir, "--no-theme")
	succeed(t, root, "check", dir)

	paths := dryRunPaths(t, succeed(t, root, "deploy", dir, "--dry-run", "--json"))
	if strings.Join(paths, ",") != "index.html,llms.txt" {
		t.Fatalf("expected page dry-run to stage index.html and llms.txt, got %v", paths)
	}

	put(t, dir, ".assetsignore", "llms.txt\n")
	ignoredPaths := dryRunPaths(t, succeed(t, root, "deploy", dir, "--dry-run", "--json"))
	if strings.Join(ignoredPaths, ",") != "index.html" {
		t.Fatalf("expected .assetsignore to exclude llms.txt, got %v", ignoredPaths)
	}
	if err := os.Remove(filepath.Join(dir, ".assetsignore")); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(filepath.Join(dir, "llms.txt")); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCLI(t, root, "check", dir); code == 0 || !strings.Contains(errOut, "linked markdown companion") {
		t.Fatalf("expected check to fail when linked llms.txt is missing, got code=%d err=%q", code, errOut)
	}

	put(t, dir, "llms.txt", "# Leak\nfile:///etc/passwd\n")
	if code, _, errOut := runCLI(t, root, "check", dir); code == 0 || !strings.Contains(errOut, "file://") {
		t.Fatalf("expected check to reject file:// in llms.txt, got code=%d err=%q", code, errOut)
	}

	put(t, dir, "llms.txt", "   \n\t ")
	if code, _, errOut := runCLI(t, root, "check", dir); code == 0 || !strings.Contains(errOut, "must not be empty") {
		t.Fatalf("expected check to reject empty llms.txt, got code=%d err=%q", code, errOut)
	}

	succeed(t, root, "export", dir, "--format", "llms")
	succeed(t, root, "check", dir)
	exported := string(mustRead(t, filepath.Join(dir, "llms.txt")))
	if !strings.Contains(exported, "# report") || !strings.Contains(exported, "Make it yours") {
		t.Fatalf("unexpected exported page llms.txt:\n%s", exported)
	}
}

func TestSVGAndStandaloneExportLLMsAndCopyForAI(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "arch")
	svgBody := `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 640 360"><title>System Topology</title><desc>CLI to Cloudflare flow</desc><g data-bp-node="cli"><text>Blueprint CLI</text></g><g data-bp-node="edge"><text>Cloudflare Edge</text></g><g data-bp-edge="cli->edge" data-bp-label="HTTP/2 upload"></g></svg>`
	put(t, dir, "arch.svg", svgBody)
	succeed(t, root, "init", dir)

	u, _ := previewFixture(t, root, dir)
	status, previewBody := fetchPreview(t, u)
	if status != 200 || !strings.Contains(previewBody, `data-copy="llms"`) || !strings.Contains(previewBody, "Copy for AI") {
		t.Fatalf("expected SVG preview to include Copy for AI button, status=%d", status)
	}

	beforePaths := dryRunPaths(t, succeed(t, root, "deploy", dir, "--dry-run", "--json"))
	if strings.Join(beforePaths, ",") != "index.html" {
		t.Fatalf("expected adopted svg without llms.txt to stage index.html only, got %v", beforePaths)
	}

	succeed(t, root, "export", dir, "--format", "llms")
	llmsOut := string(mustRead(t, filepath.Join(dir, "llms.txt")))
	if !strings.Contains(llmsOut, "# System Topology") || !strings.Contains(llmsOut, "`cli` -> `edge`: HTTP/2 upload") {
		t.Fatalf("unexpected exported SVG llms.txt:\n%s", llmsOut)
	}

	afterPaths := dryRunPaths(t, succeed(t, root, "deploy", dir, "--dry-run", "--json"))
	if strings.Join(afterPaths, ",") != "index.html,llms.txt" {
		t.Fatalf("expected adopted svg with llms.txt to stage both files, got %v", afterPaths)
	}

	looseSVG := filepath.Join(root, "loose.svg")
	put(t, root, "loose.svg", svgBody)
	succeed(t, root, "export", looseSVG, "--format", "llms")
	if !strings.Contains(string(mustRead(t, filepath.Join(root, "loose.llms.txt"))), "`cli` -> `edge`: HTTP/2 upload") {
		t.Fatal("loose SVG export --format llms missing topology")
	}

	looseHTML := filepath.Join(root, "brief.html")
	put(t, root, "brief.html", `<!doctype html><html><head><title>Brief</title></head><body><h1>Brief</h1><p>Direct summary.</p></body></html>`)
	succeed(t, root, "export", looseHTML, "--format", "llms")
	if !strings.Contains(string(mustRead(t, filepath.Join(root, "brief.llms.txt"))), "Direct summary.") {
		t.Fatal("loose HTML export --format llms missing content")
	}

	looseMD := filepath.Join(root, "guide.md")
	put(t, root, "guide.md", "# Guide\n\nStep one.\n")
	succeed(t, root, "export", looseMD, "--format", "llms")
	if !strings.Contains(string(mustRead(t, filepath.Join(root, "guide.llms.txt"))), "# Guide") {
		t.Fatal("loose Markdown export --format llms missing heading")
	}
}

func TestExportLLMsSecurityBoundariesAndRegressions(t *testing.T) {
	root := isolated(t)

	outside := t.TempDir()
	put(t, outside, "sub/secret.html", `<!doctype html><html><head><title>Secret</title></head><body><h1>Top Secret</h1></body></html>`)
	proj := filepath.Join(root, "symlink-proj")
	if err := os.MkdirAll(proj, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(proj, "link")); err != nil {
		t.Fatal(err)
	}
	put(t, proj, ".blueprint.json", `{"schemaVersion":1,"projectId":"p1","name":"symlink-proj","entry":"link/sub/secret.html","createdWith":"0.4.0","kind":"page","deployment":null}`)
	if code, _, errOut := runCLI(t, root, "export", proj, "--format", "llms"); code == 0 || !strings.Contains(errOut, "symbolic link") {
		t.Fatalf("expected export --format llms to reject symlinked entry dir, got code=%d err=%q", code, errOut)
	}

	pageDir := filepath.Join(root, "protect-page")
	succeed(t, root, "init", pageDir, "--no-theme")
	if code, _, errOut := runCLI(t, root, "export", pageDir, "--format", "llms", "--output", filepath.Join(pageDir, "index.html")); code == 0 || !strings.Contains(errOut, "refusing to overwrite source file") {
		t.Fatalf("expected export --format llms to refuse overwriting index.html, got code=%d err=%q", code, errOut)
	}
	if code, _, errOut := runCLI(t, root, "export", pageDir, "--format", "bogus"); code == 0 || !strings.Contains(errOut, "svg, png, or llms") {
		t.Fatalf("expected invalid format error to mention llms, got code=%d err=%q", code, errOut)
	}

	docsDir := filepath.Join(root, "docs-code-examples")
	succeed(t, root, "init", "--docs", docsDir, "--no-theme")
	put(t, docsDir, "src/docs/security.md", "# Security\n\nNever link `file://` paths or `{{version}}`.\n\n```html\n<img src=\"file:///etc/passwd\">\n```\n")
	succeed(t, root, "build", docsDir)
	succeed(t, root, "check", docsDir)

	unmanagedDir := filepath.Join(root, "unmanaged")
	unmanagedHTML := filepath.Join(unmanagedDir, "index.html")
	put(t, unmanagedDir, "index.html", `<!doctype html><html><head><title>Standalone</title><link rel="alternate" type="text/markdown" href="./llms.txt"></head><body><h1>Standalone</h1></body></html>`)
	put(t, unmanagedDir, "llms.txt", "# Standalone\n")
	if code, _, errOut := runCLI(t, root, "deploy", unmanagedHTML, "--dry-run"); code == 0 || !strings.Contains(errOut, "local relative companions") {
		t.Fatalf("expected unmanaged single-file deploy with local companion link to fail, got code=%d err=%q", code, errOut)
	}
}
