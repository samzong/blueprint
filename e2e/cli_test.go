package e2e_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/testenv"
)

var binary string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "blueprint-e2e-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	name := "blueprint"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary = filepath.Join(dir, name)
	build := exec.Command("go", "build", "-trimpath", "-o", binary, "./cmd/blueprint")
	build.Dir = ".."
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "static CLI build: %v\n%s", err, out)
		os.RemoveAll(dir)
		os.Exit(1)
	}
	code := testenv.Run(m)
	if err := os.RemoveAll(dir); err != nil {
		fmt.Fprintln(os.Stderr, err)
		code = 1
	}
	os.Exit(code)
}

type cli struct {
	root string
	env  []string
}

func isolated(t *testing.T) cli {
	t.Helper()
	root := t.TempDir()
	env := []string{}
	for _, value := range os.Environ() {
		key, _, _ := strings.Cut(value, "=")
		upper := strings.ToUpper(key)
		if (runtime.GOOS != "windows" && upper == "PATH") || upper == "HOME" || upper == "USERPROFILE" || upper == "CI" || upper == "NO_COLOR" || strings.HasPrefix(upper, "BLUEPRINT_") || strings.HasPrefix(upper, "CLOUDFLARE_") || strings.HasPrefix(upper, "XDG_") {
			continue
		}
		env = append(env, value)
	}
	if runtime.GOOS != "windows" {
		env = append(env, "PATH=/usr/bin:/bin")
	}
	env = append(env, "HOME="+root, "USERPROFILE="+root, "NO_COLOR=1", "CI=true", "CLOUDFLARE_API_TOKEN=test-token", "BLUEPRINT_CONFIG_DIR="+filepath.Join(root, "config"), "BLUEPRINT_STATE_DIR="+filepath.Join(root, "state"), "BLUEPRINT_CACHE_DIR="+filepath.Join(root, "cache"))
	return cli{root, env}
}

func put(t *testing.T, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, root, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (c cli) run(t *testing.T, ok bool, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir, cmd.Env = c.root, c.env
	out, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("%v: %v\n%s", args, ctx.Err(), out)
	}
	if (err == nil) != ok {
		t.Fatalf("%v: expected success=%t, error=%v\n%s", args, ok, err, out)
	}
	if bytes.ContainsRune(out, '\x1b') {
		t.Fatalf("ANSI in plain output: %q", out)
	}
	return string(out)
}

func (c cli) runSplit(t *testing.T, ok bool, args ...string) (string, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, binary, args...)
	cmd.Dir, cmd.Env = c.root, c.env
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	if ctx.Err() != nil {
		t.Fatalf("%v: %v\nstdout:\n%s\nstderr:\n%s", args, ctx.Err(), stdout.String(), stderr.String())
	}
	if (err == nil) != ok {
		t.Fatalf("%v: expected success=%t, error=%v\nstdout:\n%s\nstderr:\n%s", args, ok, err, stdout.String(), stderr.String())
	}
	if bytes.ContainsRune(stdout.Bytes(), '\x1b') || bytes.ContainsRune(stderr.Bytes(), '\x1b') {
		t.Fatalf("ANSI in plain output: stdout=%q stderr=%q", stdout.String(), stderr.String())
	}
	return stdout.String(), stderr.String()
}

func requireContains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(got, want) {
			t.Fatalf("output does not contain %q", want)
		}
	}
}

func requireJSON(t *testing.T, raw string, dst any) {
	t.Helper()
	if err := json.Unmarshal([]byte(raw), dst); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, raw)
	}
}

func (c cli) theme(t *testing.T) {
	t.Helper()
	put(t, c.root, "config/themes/atelier/STYLE.md", "# Atelier\nUse warm colors and clear typography.\n")
	var report struct{ Pass bool }
	requireJSON(t, c.run(t, true, "theme", "check", "atelier", "--json"), &report)
	if !report.Pass {
		t.Fatal("valid STYLE.md Theme rejected")
	}
	c.run(t, true, "theme", "use", "atelier", "--json")
	var list []struct {
		ID      string
		Default bool
	}
	requireJSON(t, c.run(t, true, "theme", "list", "--json"), &list)
	if len(list) != 1 || list[0].ID != "atelier" || !list[0].Default {
		t.Fatalf("unexpected Themes: %+v", list)
	}
}

func (c cli) snapshot(t *testing.T, dir string) {
	t.Helper()
	if got := read(t, dir, ".blueprint/theme/STYLE.md"); got != read(t, c.root, "config/themes/atelier/STYLE.md") {
		t.Fatal("Theme snapshot differs from STYLE.md")
	}
	var manifest struct{ Theme *struct{ ID string } }
	requireJSON(t, read(t, dir, ".blueprint.json"), &manifest)
	if manifest.Theme == nil || manifest.Theme.ID != "atelier" {
		t.Fatalf("missing Theme identity: %+v", manifest)
	}
}

func TestPageAndTheme(t *testing.T) {
	c := isolated(t)
	c.theme(t)
	dir := filepath.Join(c.root, "empty")
	c.run(t, true, "init", dir)
	c.run(t, true, "check", dir)
	c.snapshot(t, dir)
	put(t, dir, ".blueprint/theme/STYLE.md", "Tampered Theme")
	c.run(t, false, "check", dir)
	adopted := filepath.Join(c.root, "adopted")
	original := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Existing</title><style>main{color:teal}</style></head><body><main>Keep this layout</main></body></html>`
	put(t, adopted, "index.html", original)
	c.run(t, true, "init", adopted)
	if got := read(t, adopted, "index.html"); got != original {
		t.Fatal("adoption changed author HTML or injected chrome")
	}
	if _, err := os.Stat(filepath.Join(adopted, ".blueprint/theme")); !os.IsNotExist(err) {
		t.Fatal("adoption implicitly applied the default Theme")
	}
	c.run(t, true, "init", adopted, "--theme", "atelier")
	c.snapshot(t, adopted)
	c.run(t, true, "check", adopted)
}

func TestSlidesBuildFastCheckAndLocales(t *testing.T) {
	c := isolated(t)
	c.theme(t)
	dir := filepath.Join(c.root, "slides")
	put(t, dir, "src/slides.json", `{"title":"Open deck","lang":"en","locales":[{"lang":"en","label":"English"},{"lang":"fr","label":"French","source":"fr.html"}]}`)
	put(t, dir, "src/slides.html", `<section><h1>English story</h1></section>`)
	put(t, dir, "src/fr.html", `<section><h1>Histoire</h1></section>`)
	put(t, dir, "src/style.css", `:root{--bp-accent:#14532d}`)
	c.run(t, true, "init", "--slides", dir)
	c.run(t, true, "build", dir)
	c.snapshot(t, dir)
	c.run(t, true, "check", dir)

	output := read(t, dir, "index.html")
	requireContains(t, output, `data-slides-lang="fr"`, "Histoire", "English story", "--bp-accent:#14532d", "Reveal.initialize")
	stamp := regexp.MustCompile(`name="blueprint:stamp" content="slides:([^:]+):`).FindStringSubmatch(output)
	if len(stamp) != 2 {
		t.Fatal("missing compiler stamp")
	}
	if !htmlkit.VerifyFastCheck([]byte(output), "slides", stamp[1]) {
		t.Fatal("valid compiler output rejected by VerifyFastCheck")
	}

	tampered := strings.Replace(output, "English story", "Changed story", 1)
	put(t, dir, "index.html", tampered)
	c.run(t, false, "check", dir)
	c.run(t, false, "build", dir)

	put(t, dir, "index.html", output)
	put(t, dir, "src/fr.html", `<section>Changed translation</section>`)
	c.run(t, false, "check", dir)
	c.run(t, true, "build", dir)
	c.run(t, true, "check", dir)
	requireContains(t, read(t, dir, "index.html"), "Changed translation")
}

func TestDocsMermaidLinksAndOutputsGuard(t *testing.T) {
	c := isolated(t)
	c.theme(t)
	dir := filepath.Join(c.root, "docs")
	put(t, dir, "src/docs.json", `{"title":"System docs","lang":"en"}`)
	put(t, dir, "src/docs/README.md", "# Welcome\n\nSee [setup](guides/setup.md).\n\n| Name | State |\n| --- | --- |\n| System | ~~old~~ |\n\n- [x] Ready\n\n```mermaid\ngraph TD\nA-->B\n```\n")
	put(t, dir, "src/docs/guides/setup.md", "# Setup\n\nUse the [home](../README.md).\n")
	c.run(t, true, "init", "--docs", dir)
	c.run(t, true, "build", dir)
	c.run(t, true, "check", dir)
	c.snapshot(t, dir)
	requireContains(t, read(t, dir, "index.html"), ":where(", "<table>", "<del>old</del>", `type="checkbox"`, `<pre class="mermaid">`, "Setup")
	requireContains(t, read(t, dir, "llms.txt"), "Welcome", "Setup")
	requireContains(t, read(t, dir, "llms-full.txt"), "Use the", "Welcome")

	put(t, dir, "llms.txt", "# Hand edited\n")
	c.run(t, false, "build", dir)

	put(t, dir, "src/docs/guides/setup.md", "# Setup\n\n[Missing](absent.md)\n")
	c.run(t, false, "build", dir)
}

func startPreview(t *testing.T, c cli, dir string) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	listener.Close()
	cmd := exec.Command(binary, "preview", dir, "--port", fmt.Sprint(port))
	cmd.Dir, cmd.Env = c.root, c.env
	var log bytes.Buffer
	cmd.Stdout, cmd.Stderr = &log, &log
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	t.Cleanup(func() {
		if runtime.GOOS == "windows" {
			_ = cmd.Process.Kill()
			<-done
			return
		}
		cmd.Process.Signal(os.Interrupt)
		select {
		case err := <-done:
			if err != nil {
				t.Errorf("preview shutdown: %v\n%s", err, log.String())
			}
		case <-time.After(5 * time.Second):
			cmd.Process.Kill()
			<-done
			t.Error("preview did not stop after interrupt")
		}
	})
	url := fmt.Sprintf("http://127.0.0.1:%d", port)
	client := http.Client{Timeout: 200 * time.Millisecond}
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		res, err := client.Get(url)
		if err == nil {
			io.Copy(io.Discard, res.Body)
			res.Body.Close()
			if res.StatusCode == 200 {
				return url
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("preview did not become ready at %s", url)
	return ""
}

func TestLivePreviewServer(t *testing.T) {
	for _, id := range []string{"page", "docs"} {
		t.Run(id, func(t *testing.T) {
			c := isolated(t)
			c.theme(t)
			dir := filepath.Join(c.root, id)
			if id == "docs" {
				put(t, dir, "src/docs.json", `{"title":"Preview docs","lang":"en"}`)
				put(t, dir, "src/docs/README.md", "# Preview Docs\n\nLive reload check.\n")
				c.run(t, true, "init", "--docs", dir)
				c.run(t, true, "build", dir)
			} else {
				c.run(t, true, "init", dir)
			}
			c.run(t, true, "check", dir)
			c.snapshot(t, dir)
			url := startPreview(t, c, dir)
			res, err := http.Get(url)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := io.ReadAll(res.Body)
			res.Body.Close()
			if err != nil {
				t.Fatal(err)
			}
			if res.StatusCode != 200 {
				t.Fatalf("preview status=%d", res.StatusCode)
			}
			requireContains(t, string(raw), "<html", "/__blueprint/events")
		})
	}
}

func TestCLICommands(t *testing.T) {
	c := isolated(t)
	if got := strings.TrimSpace(c.run(t, true, "--version")); got == "" || strings.Contains(got, "\n") {
		t.Fatalf("invalid version: %q", got)
	}
	c.theme(t)
	var palette struct{ Pass bool }
	requireJSON(t, c.run(t, true, "palette", "check", "#2563eb,#dc2626", "--mode", "light", "--json"), &palette)
	if !palette.Pass {
		t.Fatal("valid categorical palette rejected")
	}
	c.run(t, true, "skill", "install", "--scope", "project", "--agent", "codex", "--dry-run")
	if _, err := os.Stat(filepath.Join(c.root, ".agents")); !os.IsNotExist(err) {
		t.Fatal("skill dry-run wrote project files")
	}
	tree := filepath.Join(c.root, "artifacts")
	for i := range 21 {
		c.run(t, true, "init", filepath.Join(tree, fmt.Sprintf("artifact-%02d", i)))
	}
	var projects []struct {
		Kind      string
		Path      string
		ProjectID string `json:"projectId"`
	}
	requireJSON(t, c.run(t, true, "list", "--root", tree, "--json"), &projects)
	if len(projects) != 21 {
		t.Fatalf("discovered %d Artifacts, want 21", len(projects))
	}
	seen := map[string]bool{}
	for _, p := range projects {
		if p.Kind != "page" || seen[p.Path] {
			t.Fatalf("invalid discovery: %+v", p)
		}
		seen[p.Path] = true
	}
}

func TestKindPinnedDefaultSkippedAndExternalDocsOutput(t *testing.T) {
	c := isolated(t)
	put(t, c.root, "config/themes/page-only/STYLE.md", "# Page Only\nNeutral starter theme.\n")
	put(t, c.root, "config/themes/page-only/theme.json", `{"kind":"page"}`)
	c.run(t, true, "theme", "use", "page-only", "--json")

	pageDir := filepath.Join(c.root, "page-demo")
	c.run(t, true, "init", pageDir)
	pageOut := read(t, pageDir, "index.html")
	requireContains(t, pageOut, "--bp-bg: #ffffff;", "--bp-accent: #111111;")

	docsDir := filepath.Join(c.root, "docs-skip")
	put(t, docsDir, "src/docs.json", `{"title":"Neutral Docs","lang":"en"}`)
	put(t, docsDir, "src/docs/README.md", "# Hello\n\nBody.\n")
	outDocs, errDocs := c.runSplit(t, true, "init", "--docs", docsDir)
	requireContains(t, errDocs, "Skipped default theme page-only (does not apply to docs)")
	if strings.Contains(outDocs, "Skipped default theme") {
		t.Fatalf("unexpected stdout for skipped default theme:\n%s", outDocs)
	}
	c.run(t, true, "build", docsDir)
	if _, err := os.Stat(filepath.Join(docsDir, ".blueprint/theme")); !os.IsNotExist(err) {
		t.Fatal("skipped default theme wrote snapshot to docs")
	}
	c.run(t, false, "build", docsDir, "--theme", "page-only")

	put(t, c.root, "config/themes/universal-theme/STYLE.md", "# Universal Theme\nNeutral editorial theme.\n")
	put(t, c.root, "config/themes/universal-theme/theme.json", `{"mode":"light","palettes":{"light":{"surfaces":{"bg":"#f3f2f1","surface":"#ffffff"},"text":{"fg":"#0b0c0c","muted":"#505a5f"},"marks":{"border":"#6f777b","accent":"#1d70b8"}}}}`)
	externalDocsDir := filepath.Join(c.root, "docs-ext-src")
	put(t, externalDocsDir, "src/docs.json", `{"title":"External Output Docs","lang":"en"}`)
	put(t, externalDocsDir, "src/docs/README.md", "# Hello\n\nBody.\n")
	c.run(t, true, "init", "--docs", externalDocsDir)
	externalOut := filepath.Join(c.root, "docs-ext-out", "index.html")
	c.run(t, true, "build", externalDocsDir, "--theme", "universal-theme", "--output", externalOut)
	requireContains(t, read(t, filepath.Dir(externalOut), "index.html"), `data-blueprint-theme="universal-theme"`, "--bp-bg:#f3f2f1;", "--bp-accent:#1d70b8;")
	if _, err := os.Stat(filepath.Join(externalDocsDir, ".blueprint/theme")); !os.IsNotExist(err) {
		t.Fatal("external output left transient theme snapshot in source directory")
	}
}
