package archive

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/workspace"
)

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

func TestArchiveRegistrationAndSpec(t *testing.T) {
	p, ok := catalog.Lookup(catalog.PresetArchive)
	if !ok {
		t.Fatal("archive preset not registered")
	}
	spec := p.Spec()
	if spec.ID != catalog.PresetArchive || spec.Delivery != catalog.KindStaticDir || !spec.SupportsUserTheme || !spec.SupportsOutputFlag {
		t.Fatalf("unexpected spec: %+v", spec)
	}
}

func TestArchiveCompileGFMSortingLLMsAndCheck(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, root, "src/archive.json", `{
  "title": "System Docs",
  "lang": "en",
  "sourceUrl": "https://example.com/repo/blob/main/docs",
  "downloadName": "system-docs.zip"
}`)
	writeTestFile(t, root, "src/docs/README.md", "# Welcome Home\n\nSee [step two](guides/2-setup.md) and https://example.org/info.\n\n| Col | Val |\n| --- | --- |\n| A | ~~old~~ |\n\n- [x] Ready\n")
	writeTestFile(t, root, "src/docs/guides/README.md", "# Guides Overview\n\nIntro paragraph for guides.\n")
	writeTestFile(t, root, "src/docs/guides/0-first.md", "# First Step\n\nStart here.\n")
	writeTestFile(t, root, "src/docs/guides/1-sub/deep.md", "# Deep Guide\n\nSubdir page.\n")
	writeTestFile(t, root, "src/docs/guides/10-advanced.md", "# Advanced\n\nBack to [overview](README.md).\n")
	writeTestFile(t, root, "src/docs/guides/2-setup.md", "# Setup Guide\n\n## Prerequisites\n\nInstall dependencies.\n")
	writeTestFile(t, root, "src/style.css", ":root { --bp-accent: #0f766e; }\n")

	p := New()
	entry, err := p.Create(catalog.BuildContext{
		Context:     context.Background(),
		ProjectRoot: root,
	})
	if err != nil {
		t.Fatalf("Create failed: %v", err)
	}
	if entry != filepath.Join(root, "index.html") {
		t.Fatalf("unexpected entry path: %s", entry)
	}

	if err := p.Check(catalog.CheckContext{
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
	if !strings.Contains(htmlStr, `<h1 id="welcome-home">Welcome Home</h1>`) {
		t.Error("expected auto heading ID on H1")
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
	if len(payload.Documents) != 6 {
		t.Fatalf("expected 6 documents, got %d", len(payload.Documents))
	}
	wantOrder := []string{"README.md", "guides/README.md", "guides/0-first.md", "guides/1-sub/deep.md", "guides/2-setup.md", "guides/10-advanced.md"}
	for i, want := range wantOrder {
		if payload.Documents[i].Path != want {
			t.Fatalf("order[%d] = %q, want %q", i, payload.Documents[i].Path, want)
		}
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

	stageDir := t.TempDir()
	out, err := p.StageSite(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}, stageDir)
	if err != nil {
		t.Fatalf("StageSite failed: %v", err)
	}
	if out.SingleFile || out.RootDir != stageDir {
		t.Fatalf("unexpected StageSite output: %+v", out)
	}
	for _, f := range []string{"index.html", "llms.txt", "llms-full.txt"} {
		if _, err := os.Stat(filepath.Join(stageDir, f)); err != nil {
			t.Fatalf("missing staged file %s: %v", f, err)
		}
	}

	tampered := strings.Replace(htmlStr, "System Docs", "Tampered Docs", 1)
	if err := os.WriteFile(entry, []byte(tampered), 0o644); err == nil {
		if err := p.Check(catalog.CheckContext{Context: context.Background(), ProjectRoot: root, EntryPath: entry}); err == nil {
			t.Fatal("Check accepted tampered archive HTML")
		}
	}
}

func TestArchiveFailureModes(t *testing.T) {
	p := New()

	t.Run("broken-relative-md-link", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, root, "src/archive.json", `{"title":"Broken Link"}`)
		writeTestFile(t, root, "src/docs/README.md", "# Home\n\nSee [missing](docs/missing.md).\n")
		if _, err := p.Create(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil || !strings.Contains(err.Error(), "missing.md") {
			t.Fatalf("expected broken relative link error, got %v", err)
		}
	})

	t.Run("escaping-relative-md-link", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, root, "src/archive.json", `{"title":"Escape Link"}`)
		writeTestFile(t, root, "src/docs/README.md", "# Home\n\nSee [escape](../../secret.md).\n")
		if _, err := p.Create(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil {
			t.Fatal("expected escaping link rejection")
		}
	})

	t.Run("symlink-outside-root", func(t *testing.T) {
		root := t.TempDir()
		outside := t.TempDir()
		writeTestFile(t, root, "src/archive.json", `{"title":"Symlink"}`)
		writeTestFile(t, outside, "leak.md", "# Leak\n")
		if err := os.MkdirAll(filepath.Join(root, "src/docs"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join(outside, "leak.md"), filepath.Join(root, "src/docs/leak.md")); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Create(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil {
			t.Fatal("expected symlink containment error")
		}
	})

	t.Run("malformed-source-url", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, root, "src/archive.json", `{"title":"Bad URL","sourceUrl":"://bad"}`)
		writeTestFile(t, root, "src/docs/README.md", "# Home\n")
		if _, err := p.Create(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil {
			t.Fatal("expected malformed sourceUrl error")
		}
	})

	t.Run("missing-required-dom-id", func(t *testing.T) {
		badHTML := []byte(`<!doctype html><html><head><title>x</title></head><body><div id="docs"></div><script>const ARCHIVE = {"documents":[{"path":"README.md"}]};</script></body></html>`)
		if err := p.Check(catalog.CheckContext{Context: context.Background(), HTML: badHTML}); err == nil || !strings.Contains(err.Error(), "missing #") {
			t.Fatalf("expected missing DOM id error, got %v", err)
		}
	})
}

func TestArchiveThemesAndManifest(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("BLUEPRINT_CONFIG_DIR", cfgDir)
	writeTestFile(t, cfgDir, "themes/editorial/STYLE.md", "# Editorial\nCalm serif headlines and generous margins.\n")

	root := t.TempDir()
	writeTestFile(t, root, "src/archive.json", `{"title":"Themed Archive"}`)
	writeTestFile(t, root, "src/docs/README.md", "# Hello\n\nBody.\n")

	p := New()
	entry, err := p.Create(catalog.BuildContext{
		Context:     context.Background(),
		ProjectRoot: root,
		ThemeID:     "editorial",
	})
	if err != nil {
		t.Fatalf("Create with user theme failed: %v", err)
	}
	manifest, err := workspace.ReadManifest(root)
	if err != nil || manifest.Theme == nil || manifest.Theme.ID != "editorial" {
		t.Fatalf("expected editorial theme recorded in manifest, got %+v, err=%v", manifest, err)
	}
	if err := p.Check(catalog.CheckContext{Context: context.Background(), ProjectRoot: root, EntryPath: entry}); err != nil {
		t.Fatalf("Check with user theme failed: %v", err)
	}

	entry2, err := p.Create(catalog.BuildContext{
		Context:     context.Background(),
		ProjectRoot: root,
		ThemeID:     "win98-web",
	})
	if err != nil {
		t.Fatalf("Create with legacy win98-web theme failed: %v", err)
	}
	htmlBytes, err := os.ReadFile(entry2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(htmlBytes), "--bp-bg: #c0c0c0;") {
		t.Fatal("expected win98-web legacy token CSS")
	}
	manifest2, err := workspace.ReadManifest(root)
	if err != nil || manifest2.Theme != nil {
		t.Fatalf("expected theme snapshot cleared on legacy theme, got %+v", manifest2)
	}
}
