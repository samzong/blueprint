package archive

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/testenv"
	"github.com/samzong/blueprint/internal/workspace"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.Run(m))
}

func writeTestFile(t *testing.T, root string, rel string, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDocsRegistrationAndInit(t *testing.T) {
	h, ok := catalog.Lookup(catalog.KindDocs)
	if !ok {
		t.Fatal("docs kind not registered")
	}
	spec := h.Spec()
	if spec.ID != catalog.KindDocs || !spec.Compilable {
		t.Fatalf("unexpected spec: %+v", spec)
	}
	root := t.TempDir()
	res, err := h.Init(catalog.BuildContext{Context: context.Background(), ProjectRoot: root})
	if err != nil {
		t.Fatalf("Init failed: %v", err)
	}
	if !res.Scaffold || res.Adopted {
		t.Fatalf("unexpected Init result: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(root, "src/docs.json")); err != nil {
		t.Fatalf("missing src/docs.json: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "src/docs/index.md")); err != nil {
		t.Fatalf("missing src/docs/index.md: %v", err)
	}
}

func TestDocsCompileGFMMermaidLinksLLMsAndOutputsGuard(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "src/docs.json", `{
  "title": "System Docs",
  "lang": "en",
  "sourceUrl": "https://example.com/repo/blob/main/docs",
  "downloadName": "system-docs.zip"
}`)
	writeTestFile(t, root, "src/docs/README.md", "# Welcome Home\n\nSee [step two](guides/2-setup.md) and https://example.org/info.\n\n| Col | Val |\n| --- | --- |\n| A | ~~old~~ |\n\n- [x] Ready\n\n```mermaid\ngraph TD\nA-->B\n```\n")
	writeTestFile(t, root, "src/docs/guides/README.md", "# Guides Overview\n\nIntro paragraph for guides.\n")
	writeTestFile(t, root, "src/docs/guides/0-first.md", "# First Step\n\nStart here.\n")
	writeTestFile(t, root, "src/docs/guides/1-sub/deep.md", "# Deep Guide\n\nSubdir page: [slash](/guides/2-setup.md), [root](guides/2-setup.md), [space](../../my%20doc.md).\n")
	writeTestFile(t, root, "src/docs/my doc.md", "# My Doc\n\nSpace path.\n")
	writeTestFile(t, root, "src/docs/guides/10-advanced.md", "# Advanced\n\nBack to [overview](README.md).\n")
	writeTestFile(t, root, "src/docs/guides/2-setup.md", "# Setup Guide\n\n## Prerequisites\n\nInstall dependencies.\n")
	writeTestFile(t, root, "src/style.css", ":root { --bp-accent: #0f766e; }\n")

	h := New()
	entry, err := h.Build(catalog.BuildContext{
		Context:     context.Background(),
		ProjectRoot: root,
	})
	if err != nil {
		t.Fatalf("Build failed: %v", err)
	}
	if entry != filepath.Join(root, "index.html") {
		t.Fatalf("unexpected entry path: %s", entry)
	}

	if err := h.Check(catalog.CheckContext{
		Context:     context.Background(),
		ProjectRoot: root,
		EntryPath:   entry,
	}); err != nil {
		t.Fatalf("Check failed: %v", err)
	}

	htmlBytes, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	htmlStr := string(htmlBytes)

	for _, id := range requiredIDs {
		if !strings.Contains(htmlStr, `id="`+id+`"`) {
			t.Errorf("missing required DOM id %q", id)
		}
	}
	if !strings.Contains(htmlStr, "--bp-accent: #0f766e") {
		t.Error("custom src/style.css missing from output")
	}
	if !strings.Contains(htmlStr, "<table>") || !strings.Contains(htmlStr, "<del>old</del>") || !strings.Contains(htmlStr, `type="checkbox"`) {
		t.Error("expected GFM table, strikethrough, and tasklist in pre-rendered HTML")
	}
	if !strings.Contains(htmlStr, `<pre class="mermaid">`) {
		t.Error("expected mermaid fenced code block rendered as <pre class=\"mermaid\"> in Go")
	}
	if !strings.Contains(htmlStr, `href="#/guides/2-setup"`) {
		t.Error("expected relative markdown link rewritten in Go")
	}
	if !strings.Contains(htmlStr, `<h1 id="welcome-home">Welcome Home</h1>`) {
		t.Error("expected auto heading ID on H1")
	}

	outputs := htmlkit.InspectOutputsMeta(htmlBytes)
	if len(outputs) == 0 || outputs["llms.txt"] == "" || outputs["llms-full.txt"] == "" {
		t.Fatalf("missing blueprint:outputs meta hashes: outputs=%v", outputs)
	}

	start := strings.Index(htmlStr, "const ARCHIVE = ")
	if start < 0 {
		t.Fatal("missing ARCHIVE payload")
	}
	rest := htmlStr[start+len("const ARCHIVE = "):]
	end := strings.Index(rest, ";\n")
	if end < 0 {
		t.Fatal("missing payload terminator")
	}
	var payload archivePayload
	if err := json.Unmarshal([]byte(rest[:end]), &payload); err != nil {
		t.Fatalf("unmarshal payload: %v", err)
	}
	if len(payload.Documents) != 7 {
		t.Fatalf("expected 7 documents, got %d", len(payload.Documents))
	}
	wantOrder := []string{"README.md", "guides/README.md", "guides/0-first.md", "guides/1-sub/deep.md", "guides/2-setup.md", "guides/10-advanced.md", "my doc.md"}
	for i, want := range wantOrder {
		if payload.Documents[i].Path != want {
			t.Fatalf("order[%d] = %q, want %q", i, payload.Documents[i].Path, want)
		}
	}
	deepHTML := payload.Documents[3].HTML
	if strings.Contains(deepHTML, `.md"`) || strings.Count(deepHTML, `href="#/guides/2-setup"`) != 2 || !strings.Contains(deepHTML, `href="#/my%20doc"`) {
		t.Fatalf("expected leading-slash, archive-root, and percent-encoded links rewritten in deep.md, got: %s", deepHTML)
	}
	if len(payload.Documents[4].Headings) != 2 || payload.Documents[4].Headings[1].ID != "prerequisites" {
		t.Fatalf("unexpected headings metadata: %+v", payload.Documents[4].Headings)
	}
	if payload.Documents[1].Snippet == "" {
		t.Fatal("expected non-empty snippet")
	}

	llmsTxt, err := os.ReadFile(filepath.Join(root, "llms.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(llmsTxt), "`guides/2-setup.md`") || !strings.Contains(string(llmsTxt), "https://example.com/repo/blob/main/docs/README.md") {
		t.Fatalf("unexpected llms.txt:\n%s", string(llmsTxt))
	}

	llmsFull, err := os.ReadFile(filepath.Join(root, "llms-full.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(llmsFull), "=== guides/2-setup.md · Setup Guide ===") {
		t.Fatalf("unexpected llms-full.txt:\n%s", string(llmsFull))
	}

	hash1, err := h.SourceHash(root)
	if err != nil || len(hash1) != 64 {
		t.Fatalf("unexpected source hash: %q %v", hash1, err)
	}
	writeTestFile(t, root, "src/docs/guides/0-first.md", "# First Step\n\nUpdated.\n")
	hash2, err := h.SourceHash(root)
	if err != nil || hash1 == hash2 {
		t.Fatalf("source hash did not reflect markdown change")
	}
}

func TestDocsLegacyArchiveConfigFallback(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "src/archive.json", `{"title":"Legacy Config Docs"}`)
	writeTestFile(t, root, "src/docs/README.md", "# Legacy\n\nBody.\n")

	h := New()
	entry, err := h.Build(catalog.BuildContext{Context: context.Background(), ProjectRoot: root})
	if err != nil {
		t.Fatalf("Build with legacy src/archive.json failed: %v", err)
	}
	raw, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "Legacy Config Docs") {
		t.Fatal("missing legacy title")
	}
}

func TestDocsFailureModes(t *testing.T) {
	h := New()

	t.Run("broken-relative-md-link", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, root, "src/docs.json", `{"title":"Broken Link"}`)
		writeTestFile(t, root, "src/docs/README.md", "# Home\n\nSee [missing](docs/missing.md).\n")
		if _, err := h.Build(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil || !strings.Contains(err.Error(), "missing.md") {
			t.Fatalf("expected broken relative link error, got %v", err)
		}
	})

	t.Run("escaping-relative-md-link", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, root, "src/docs.json", `{"title":"Escape Link"}`)
		writeTestFile(t, root, "src/docs/README.md", "# Home\n\nSee [escape](../../secret.md).\n")
		if _, err := h.Build(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil {
			t.Fatal("expected escaping link rejection")
		}
	})

	t.Run("symlink-outside-root", func(t *testing.T) {
		root := t.TempDir()
		outside := t.TempDir()
		writeTestFile(t, root, "src/docs.json", `{"title":"Symlink"}`)
		writeTestFile(t, outside, "leak.md", "# Leak\n")
		if err := os.MkdirAll(filepath.Join(root, "src/docs"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(outside, "leak.md"), filepath.Join(root, "src/docs/leak.md")); err != nil {
			t.Fatal(err)
		}
		if _, err := h.Build(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil {
			t.Fatal("expected symlink containment error")
		}
	})

	t.Run("malformed-source-url", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, root, "src/docs.json", `{"title":"Bad URL","sourceUrl":"://bad"}`)
		writeTestFile(t, root, "src/docs/README.md", "# Home\n")
		if _, err := h.Build(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil {
			t.Fatal("expected malformed sourceUrl error")
		}
	})

	t.Run("missing-required-dom-id", func(t *testing.T) {
		badHTML := []byte(`<!doctype html><html><head><title>x</title></head><body><div id="docs"></div><script>const ARCHIVE = {"documents":[{"path":"README.md"}]};</script></body></html>`)
		if err := h.Check(catalog.CheckContext{Context: context.Background(), HTML: badHTML}); err == nil || !strings.Contains(err.Error(), "missing #") {
			t.Fatalf("expected missing DOM id error, got %v", err)
		}
	})
}

func TestDocsUserThemesAndStageMarkdown(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("BLUEPRINT_CONFIG_DIR", cfgDir)
	writeTestFile(t, cfgDir, "themes/editorial/THEME.md", "# Editorial\nCalm reading surface.\n")
	writeTestFile(t, cfgDir, "themes/editorial/theme.json", `{
  "mode": "both",
  "palettes": {
    "light": {
      "surfaces": {"bg": "#f6f3ee", "surface": "#ffffff"},
      "text": {"fg": "#18181b", "muted": "#52525b"},
      "marks": {"accent": "#1d4ed8"}
    },
    "dark": {
      "surfaces": {"bg": "#0f1117", "surface": "#181c24"},
      "text": {"fg": "#f4f4f5", "muted": "#a1a1aa"},
      "marks": {"accent": "#60a5fa"}
    }
  }
}`)

	h := New()
	root := t.TempDir()
	writeTestFile(t, root, "src/docs.json", `{"title":"Palette Docs"}`)
	writeTestFile(t, root, "src/docs/README.md", "# Hello\n\nBody.\n")
	entry, err := h.Build(catalog.BuildContext{Context: context.Background(), ProjectRoot: root, ThemeID: "editorial"})
	if err != nil {
		t.Fatalf("Build with editorial theme failed: %v", err)
	}
	htmlBytes, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`data-blueprint-theme="editorial"`, "--bp-bg:#f6f3ee;", "--bp-accent:#1d4ed8;", "@media(prefers-color-scheme:dark){:where(:root){", "--bp-bg:#0f1117;"} {
		if !strings.Contains(string(htmlBytes), want) {
			t.Fatalf("Build output missing %q", want)
		}
	}
	if _, err := os.Stat(filepath.Join(root, ".blueprint/theme/THEME.md")); err != nil {
		t.Fatalf("expected editorial theme snapshot written, err=%v", err)
	}
	if err := h.Check(catalog.CheckContext{Context: context.Background(), ProjectRoot: root, EntryPath: entry}); err != nil {
		t.Fatalf("Check failed: %v", err)
	}

	if _, err := workspace.RecordProject(root, catalog.KindDocs, entry, "0.4.0", workspace.RecordOptions{
		Theme: &workspace.ThemeRef{ID: "editorial", SHA256: strings.Repeat("a", 64)},
	}); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, root, "src/docs.json", `{"title":"Palette Docs","theme":"other"}`)
	if _, err := h.Build(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil || !strings.Contains(err.Error(), "conflicts with recorded Theme snapshot") {
		t.Fatalf("expected conflict with recorded snapshot, got %v", err)
	}

	mdDir := t.TempDir()
	writeTestFile(t, mdDir, "README.md", "# Direct Markdown\n\n```mermaid\ngraph TD\nA-->B\n```\n")
	stageDir := t.TempDir()
	staged, err := StageMarkdown(context.Background(), mdDir, stageDir)
	if err != nil {
		t.Fatalf("StageMarkdown failed: %v", err)
	}
	stagedBytes, err := os.ReadFile(staged.EntryFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(stagedBytes), `<pre class="mermaid">`) {
		t.Fatal("StageMarkdown missing rendered mermaid block")
	}
}

func TestDocsCompilesThemeKitAssetsAndRejectsWrongKind(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("BLUEPRINT_CONFIG_DIR", cfgDir)
	writeTestFile(t, cfgDir, "themes/docs-kit/THEME.md", "# Docs Kit\n\nReusable docs kit.\n")
	writeTestFile(t, cfgDir, "themes/docs-kit/theme.json", `{"id":"docs-kit","version":"0.1.0","kind":"docs","palettes":{"light":{"surfaces":{"bg":"#f8fafc"},"text":{"fg":"#0f172a"},"marks":{"accent":"#0033ff"}}}}`)
	writeTestFile(t, cfgDir, "themes/docs-kit/assets/icon.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"/>`)
	writeTestFile(t, cfgDir, "themes/docs-kit/assets/theme.css", `@layer theme { .docs-banner { background-image: url("./icon.svg"); } }`)
	writeTestFile(t, cfgDir, "themes/docs-kit/assets/theme.js", `document.documentElement.dataset.docsKit = "ok";`)

	writeTestFile(t, cfgDir, "themes/page-only/THEME.md", "# Page Only\n\nPage theme.\n")
	writeTestFile(t, cfgDir, "themes/page-only/theme.json", `{"id":"page-only","version":"0.1.0","kind":"page"}`)

	root := t.TempDir()
	writeTestFile(t, root, "src/docs.json", `{"title":"Kit Docs","theme":"docs-kit"}`)
	writeTestFile(t, root, "src/docs/README.md", "# Kit Docs\n\nBody.\n")

	h := New()
	entry, err := h.Build(catalog.BuildContext{Context: context.Background(), ProjectRoot: root})
	if err != nil {
		t.Fatalf("docs build with docs-kit failed: %v", err)
	}
	htmlBytes, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"@layer blueprint-runtime, theme;",
		".docs-banner",
		"data:image/svg+xml;base64,",
		`document.documentElement.dataset.docsKit = "ok";`,
	} {
		if !strings.Contains(string(htmlBytes), want) {
			t.Fatalf("built docs HTML missing %q", want)
		}
	}

	wrongRoot := t.TempDir()
	writeTestFile(t, wrongRoot, "src/docs.json", `{"title":"Wrong Kind","theme":"page-only"}`)
	writeTestFile(t, wrongRoot, "src/docs/README.md", "# Wrong\n\nBody.\n")
	if _, err := h.Build(catalog.BuildContext{Context: context.Background(), ProjectRoot: wrongRoot}); err == nil || !strings.Contains(err.Error(), "targets page, not docs") {
		t.Fatalf("expected docs kind mismatch error, got %v", err)
	}
}
