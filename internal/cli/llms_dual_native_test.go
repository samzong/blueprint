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

func TestRevealDeckExportLLMsWithSpeakerNotes(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "talk")
	succeed(t, root, "init", dir, "--no-theme")
	put(t, dir, "index.html", `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>System Overview</title><link rel="alternate" type="text/markdown" href="./llms.txt"></head><body>
<div class="reveal"><div class="slides">
  <section><h1>System Overview</h1><p>Static single binary.</p><aside class="notes"><p>Mention zero Node runtime.</p></aside></section>
  <section><h2>Benchmarks</h2><table><tr><th>Metric</th><th>Value</th></tr><tr><td>Cold start</td><td>12ms</td></tr></table></section>
</div></div></body></html>`)
	succeed(t, root, "export", dir, "--format", "llms")
	succeed(t, root, "check", dir)

	llmsOut := string(mustRead(t, filepath.Join(dir, "llms.txt")))
	for _, want := range []string{"## Slide 1: System Overview", "Speaker notes:\nMention zero Node runtime.", "## Slide 2: Benchmarks", "| Cold start | 12ms |"} {
		if !strings.Contains(llmsOut, want) {
			t.Fatalf("unexpected Reveal deck llms.txt missing %q:\n%s", want, llmsOut)
		}
	}

	paths := dryRunPaths(t, succeed(t, root, "deploy", dir, "--dry-run", "--json"))
	if strings.Join(paths, ",") != "index.html,llms.txt" {
		t.Fatalf("expected dry-run to stage index.html + llms.txt, got %v", paths)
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
	if code, _, errOut := runCLI(t, root, "export", pageDir, "--format", "bogus"); code == 0 || !strings.Contains(errOut, "svg, png, pdf, or llms") {
		t.Fatalf("expected invalid format error to mention llms, got code=%d err=%q", code, errOut)
	}

	mdDir := filepath.Join(root, "docs-code-examples")
	put(t, mdDir, "security.md", "# Security\n\nNever link `file://` paths or `{{version}}`.\n\n```html\n<img src=\"file:///etc/passwd\">\n```\n")
	succeed(t, root, "check", mdDir)

	unmanagedDir := filepath.Join(root, "unmanaged")
	unmanagedHTML := filepath.Join(unmanagedDir, "index.html")
	put(t, unmanagedDir, "index.html", `<!doctype html><html><head><title>Standalone</title><link rel="alternate" type="text/markdown" href="./llms.txt"></head><body><h1>Standalone</h1></body></html>`)
	put(t, unmanagedDir, "llms.txt", "# Standalone\n")
	if code, _, errOut := runCLI(t, root, "deploy", unmanagedHTML, "--dry-run"); code == 0 || !strings.Contains(errOut, "local relative companions") {
		t.Fatalf("expected unmanaged single-file deploy with local companion link to fail, got code=%d err=%q", code, errOut)
	}
}
