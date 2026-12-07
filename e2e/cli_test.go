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
	code := m.Run()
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

func TestHTMLAndTheme(t *testing.T) {
	c := isolated(t)
	c.theme(t)
	dir := filepath.Join(c.root, "empty")
	c.run(t, true, "create", "html", dir)
	c.run(t, true, "check", dir)
	c.snapshot(t, dir)
	put(t, dir, ".blueprint/theme/STYLE.md", "Tampered Theme")
	c.run(t, false, "check", dir)
	adopted := filepath.Join(c.root, "adopted")
	original := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Existing</title><style>main{color:teal}</style></head><body><main>Keep this layout</main></body></html>`
	put(t, adopted, "index.html", original)
	c.run(t, true, "create", "html", adopted)
	if got := read(t, adopted, "index.html"); got != original {
		t.Fatal("adoption changed author HTML or injected chrome")
	}
	if _, err := os.Stat(filepath.Join(adopted, ".blueprint/theme")); !os.IsNotExist(err) {
		t.Fatal("adoption implicitly applied the default Theme")
	}
	c.run(t, true, "create", "html", adopted, "--theme", "atelier")
	c.snapshot(t, adopted)
	c.run(t, true, "check", adopted)
}

func TestOpenAestheticsAndFastCheck(t *testing.T) {
	for _, id := range []string{"pitch", "briefing"} {
		t.Run(id, func(t *testing.T) {
			c := isolated(t)
			c.theme(t)
			dir := filepath.Join(c.root, id)
			source := "src/sections.html"
			if id == "briefing" {
				source = "src/slides.html"
			}
			put(t, dir, "src/"+id+".json", `{"title":"Free composition","lang":"en"}`)
			put(t, dir, source, `<section class="author-layout"><h1>Original story</h1></section><section><h2>Evidence</h2></section>`)
			put(t, dir, "src/style.css", `.author-layout{color:#14532d;letter-spacing:0.01em}`)
			c.run(t, true, "create", id, dir)
			c.snapshot(t, dir)
			c.run(t, true, "check", dir)
			output := read(t, dir, "index.html")
			requireContains(t, output, "Original story", ".author-layout{color:#14532d;letter-spacing:0.01em}", ":where(")
			stamp := regexp.MustCompile(`name="blueprint:stamp" content="` + id + `:([^:]+):`).FindStringSubmatch(output)
			if len(stamp) != 2 {
				t.Fatal("missing compiler stamp")
			}
			raw := []byte(output)
			start := time.Now()
			for range 50 {
				if !htmlkit.VerifyFastCheck(raw, id, stamp[1]) {
					t.Fatal("valid compiler output rejected by VerifyFastCheck")
				}
			}
			elapsed := time.Since(start) / 50
			t.Logf("VerifyFastCheck: %s/op", elapsed)
			tampered := strings.Replace(output, "Original story", "Changed story", 1)
			if htmlkit.VerifyFastCheck([]byte(tampered), id, stamp[1]) {
				t.Fatal("VerifyFastCheck accepted modified output")
			}
			put(t, dir, "index.html", tampered)
			c.run(t, false, "check", dir)
			put(t, dir, "index.html", output)
			put(t, dir, source, `<section><h1>Changed source</h1></section>`)
			c.run(t, false, "check", dir)
			c.run(t, true, "create", id, dir)
			c.run(t, true, "check", dir)
			requireContains(t, read(t, dir, "index.html"), "Changed source")
		})
	}
}

func TestSlidesOpenThemeAndLocales(t *testing.T) {
	for _, theme := range []string{"", "author-direction"} {
		t.Run("theme="+theme, func(t *testing.T) {
			c := isolated(t)
			dir := filepath.Join(c.root, "slides")
			cfg := map[string]any{"title": "Open deck", "lang": "en", "locales": []map[string]string{{"lang": "en", "label": "English"}, {"lang": "fr", "label": "French", "source": "fr.html"}}}
			if theme != "" {
				cfg["theme"] = theme
			}
			raw, err := json.Marshal(cfg)
			if err != nil {
				t.Fatal(err)
			}
			put(t, dir, "src/slides.json", string(raw))
			put(t, dir, "src/slides.html", `<section><h1>English story</h1></section>`)
			put(t, dir, "src/fr.html", `<section><h1>Histoire</h1></section>`)
			put(t, dir, "src/style.css", `:root{--bp-accent:#14532d}`)
			c.run(t, true, "create", "slides", dir)
			c.run(t, true, "check", dir)
			c.theme(t)
			if theme != "" {
				out := c.run(t, false, "create", "slides", dir, "--theme", "atelier")
				requireContains(t, out, "conflicts with src/slides.json theme")
				delete(cfg, "theme")
				updated, err := json.Marshal(cfg)
				if err != nil {
					t.Fatal(err)
				}
				put(t, dir, "src/slides.json", string(updated))
			}
			c.run(t, true, "create", "slides", dir, "--theme", "atelier")
			c.snapshot(t, dir)
			requireContains(t, read(t, dir, "index.html"), `data-slides-lang="fr"`, "Histoire", "English story", "--bp-accent:#14532d", "Reveal.initialize")
			put(t, dir, "src/fr.html", `<section>Changed translation</section>`)
			c.run(t, false, "check", dir)
		})
	}
}

func TestArchiveAndBrokenLink(t *testing.T) {
	c := isolated(t)
	c.theme(t)
	dir := filepath.Join(c.root, "archive")
	put(t, dir, "src/archive.json", `{"title":"System docs","lang":"en"}`)
	put(t, dir, "src/docs/README.md", "# Welcome\n\nSee [setup](guides/setup.md).\n\n| Name | State |\n| --- | --- |\n| System | ~~old~~ |\n\n- [x] Ready\n")
	put(t, dir, "src/docs/guides/setup.md", "# Setup\n\nUse the [home](../README.md).\n")
	c.run(t, true, "create", "archive", dir)
	c.run(t, true, "check", dir)
	c.snapshot(t, dir)
	requireContains(t, read(t, dir, "index.html"), ":where(", "<table>", "<del>old</del>", `type="checkbox"`, "Setup")
	requireContains(t, read(t, dir, "llms.txt"), "Welcome", "Setup")
	requireContains(t, read(t, dir, "llms-full.txt"), "Use the", "Welcome")
	put(t, dir, "src/docs/guides/setup.md", "# Setup\n\n[Missing](absent.md)\n")
	c.run(t, false, "create", "archive", dir)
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
	for _, id := range []string{"html", "archive"} {
		t.Run(id, func(t *testing.T) {
			c := isolated(t)
			c.theme(t)
			dir := filepath.Join(c.root, id)
			if id == "archive" {
				put(t, dir, "src/archive.json", `{"title":"Preview docs","lang":"en"}`)
				put(t, dir, "src/docs/README.md", "# Preview Docs\n\nLive reload check.\n")
			}
			c.run(t, true, "create", id, dir)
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
		c.run(t, true, "create", "html", filepath.Join(tree, fmt.Sprintf("artifact-%02d", i)))
	}
	var projects []struct {
		Preset    string
		Path      string
		ProjectID string `json:"projectId"`
	}
	requireJSON(t, c.run(t, true, "list", "--root", tree, "--json"), &projects)
	if len(projects) != 21 {
		t.Fatalf("discovered %d Artifacts, want 21", len(projects))
	}
	seen := map[string]bool{}
	for _, p := range projects {
		if p.Preset != "html" || seen[p.Path] {
			t.Fatalf("invalid discovery: %+v", p)
		}
		seen[p.Path] = true
	}
}

func TestPresetPinnedDefaultSkippedAndArchiveWin98Flow(t *testing.T) {
	c := isolated(t)
	put(t, c.root, "config/themes/html-only/STYLE.md", "# HTML Only\nNeutral starter theme.\n")
	put(t, c.root, "config/themes/html-only/theme.json", `{"preset":"html"}`)
	c.run(t, true, "theme", "use", "html-only", "--json")

	htmlDir := filepath.Join(c.root, "html-page")
	c.run(t, true, "create", "html", htmlDir)
	htmlOut := read(t, htmlDir, "index.html")
	requireContains(t, htmlOut, "--bp-bg: #ffffff;", "--bp-accent: #111111;")
	if strings.Contains(htmlOut, "#326551") {
		t.Fatal("html starter still contains personal green accent")
	}

	archiveDir := filepath.Join(c.root, "archive-skip")
	put(t, archiveDir, "src/archive.json", `{"title":"Neutral Archive","lang":"en"}`)
	put(t, archiveDir, "src/docs/README.md", "# Hello\n\nBody.\n")
	outArchive, errArchive := c.runSplit(t, true, "create", "archive", archiveDir)
	requireContains(t, errArchive, "Skipped default theme html-only (does not apply to archive)")
	if strings.Contains(outArchive, "Skipped default theme") || strings.Contains(outArchive, "Using theme:") {
		t.Fatalf("unexpected stdout for skipped default theme:\n%s", outArchive)
	}
	if _, err := os.Stat(filepath.Join(archiveDir, ".blueprint/theme")); !os.IsNotExist(err) {
		t.Fatal("skipped default theme wrote snapshot to archive")
	}
	archiveHTML := read(t, archiveDir, "index.html")
	for _, forbidden := range []string{"#c0c0c0", "#00ff00", "2px outset", "data-blueprint-theme="} {
		if strings.Contains(archiveHTML, forbidden) {
			t.Fatalf("neutral archive contains %q", forbidden)
		}
	}
	c.run(t, false, "create", "archive", archiveDir, "--theme", "html-only")

	slidesDir := filepath.Join(c.root, "slides-skip")
	put(t, slidesDir, "src/slides.json", `{"title":"Neutral Slides","lang":"en"}`)
	put(t, slidesDir, "src/slides.html", `<section><h1>Hello</h1></section>`)
	outSlides, errSlides := c.runSplit(t, true, "create", "slides", slidesDir)
	requireContains(t, errSlides, "Skipped default theme html-only (does not apply to slides)")
	if strings.Contains(outSlides, "Skipped default theme") || strings.Contains(outSlides, "Using theme:") {
		t.Fatalf("unexpected stdout for skipped default theme:\n%s", outSlides)
	}
	c.run(t, false, "create", "slides", slidesDir, "--theme", "html-only")

	c.run(t, true, "create", "archive", archiveDir, "--theme", "win98-web")
	c.run(t, true, "check", archiveDir)
	requireContains(t, read(t, archiveDir, "index.html"), `data-blueprint-theme="win98-web"`, "#c0c0c0", "#00ff00", "2px outset")
	url := startPreview(t, c, archiveDir)
	res, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	previewRaw, err := io.ReadAll(res.Body)
	res.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	requireContains(t, string(previewRaw), `data-blueprint-theme="win98-web"`, "#c0c0c0", "#00ff00", "2px outset")

	c.run(t, true, "create", "archive", archiveDir, "--no-theme")
	clearedHTML := read(t, archiveDir, "index.html")
	for _, forbidden := range []string{"#c0c0c0", "#00ff00", "2px outset", "data-blueprint-theme="} {
		if strings.Contains(clearedHTML, forbidden) {
			t.Fatalf("archive after --no-theme still contains %q", forbidden)
		}
	}

	put(t, c.root, "config/themes/universal-theme/STYLE.md", "# Universal Theme\nNeutral editorial theme.\n")
	put(t, c.root, "config/themes/universal-theme/theme.json", `{"mode":"light","palettes":{"light":{"surfaces":{"bg":"#f3f2f1","surface":"#ffffff"},"text":{"fg":"#0b0c0c","muted":"#505a5f"},"marks":{"border":"#6f777b","accent":"#1d70b8"}}}}`)
	externalArchiveDir := filepath.Join(c.root, "archive-ext-src")
	put(t, externalArchiveDir, "src/archive.json", `{"title":"External Output Archive","lang":"en"}`)
	put(t, externalArchiveDir, "src/docs/README.md", "# Hello\n\nBody.\n")
	externalOut := filepath.Join(c.root, "archive-ext-out", "index.html")
	c.run(t, true, "create", "archive", externalArchiveDir, "--theme", "universal-theme", "--output", externalOut)
	requireContains(t, read(t, filepath.Dir(externalOut), "index.html"), `data-blueprint-theme="universal-theme"`, "--bp-bg:#f3f2f1;", "--bp-accent:#1d70b8;")
	if _, err := os.Stat(filepath.Join(externalArchiveDir, ".blueprint/theme")); !os.IsNotExist(err) {
		t.Fatal("external output left transient theme snapshot in source directory")
	}
}
