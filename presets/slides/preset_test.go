package slides_test

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/samzong/blueprint/presets/slides"
)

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

func fixture(t *testing.T, configuration, content string) string {
	t.Helper()
	root := t.TempDir()
	put(t, root, "src/slides.json", configuration)
	put(t, root, "src/slides.html", content)
	return root
}

func TestOpenThemesAndPortableOutput(t *testing.T) {
	for _, theme := range []string{"", "atelier", "dify-x", "paper-mint", "briefing", "win98-web"} {
		t.Run(theme, func(t *testing.T) {
			cfg := map[string]any{"title": "A <title>", "lang": "en"}
			if theme != "" {
				cfg["theme"] = theme
			}
			raw, _ := json.Marshal(cfg)
			root := fixture(t, string(raw), `<section><h1>Open composition</h1><img src="logo.svg"><div data-background-image="logo.svg"></div></section>`)
			put(t, root, "src/logo.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"><rect width="20" height="20" fill="red"/></svg>`)
			put(t, root, "src/style.css", `:root{--bp-bg:#121212;--bp-fg:#eeeeee}.reveal h1{font-size:120px}`)
			p := slides.New()
			entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
			if err != nil {
				t.Fatal(err)
			}
			content, err := os.ReadFile(entry)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range []string{"data:image/svg+xml;base64,", "data-blueprint-preset=\"slides\"", "Reveal.initialize", "RevealNotes", "--bp-bg:#121212", "A &lt;title&gt;"} {
				if !bytes.Contains(content, []byte(want)) {
					t.Fatalf("missing %s", want)
				}
			}
			if theme == "dify-x" && !bytes.Contains(content, []byte("--bp-accent: #0033ff")) {
				t.Fatal("legacy tokens missing")
			}
			if err := p.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: entry}); err != nil {
				t.Fatal(err)
			}
			if err := p.Check(catalog.CheckContext{ProjectRoot: root, HTML: content}); err != nil {
				t.Fatal(err)
			}
			modified := bytes.Replace(content, []byte("Open composition"), []byte("Tampered composition"), 1)
			if err := p.Check(catalog.CheckContext{ProjectRoot: root, HTML: modified}); err == nil {
				t.Fatal("tampered output accepted")
			}
			put(t, root, "src/slides.html", `<section>Changed source</section>`)
			if err := p.Check(catalog.CheckContext{ProjectRoot: root, HTML: content}); err == nil {
				t.Fatal("stale output accepted")
			}
			staged, err := p.StageSite(catalog.BuildContext{ProjectRoot: root}, t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			if !staged.SingleFile || staged.EntryFile != filepath.Join(staged.RootDir, "index.html") {
				t.Fatalf("site: %+v", staged)
			}
			if err := p.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: staged.EntryFile}); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestLocalesAndThemeSnapshot(t *testing.T) {
	root := fixture(t, `{"title":"Deck","lang":"en","locales":[{"lang":"en","label":"English"},{"lang":"zh-CN","source":"translated.html","title":"Translated"}]}`, `<section>English</section>`)
	put(t, root, "src/translated.html", `<section><section><h1>Translated</h1></section><section>Second vertical slide</section></section>`)
	themeRoot := t.TempDir()
	put(t, themeRoot, "STYLE.md", "Use project CSS for the visual direction.")
	theme, err := themes.ValidateTheme(themeRoot, "atelier")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := themes.ApplySnapshot(root, theme)
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.WriteManifest(root, &workspace.Manifest{SchemaVersion: 1, ProjectID: "test", Name: "Deck", Entry: "index.html", CreatedWith: "2.0.0", Preset: catalog.PresetSlides, Theme: ref}); err != nil {
		t.Fatal(err)
	}
	p := slides.New()
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(entry)
	if !bytes.Contains(content, []byte(`<template data-slides-lang="zh-CN"`)) || !bytes.Contains(content, []byte(`data-blueprint-theme="atelier"`)) {
		t.Fatal("locale or theme metadata missing")
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, HTML: content}); err != nil {
		t.Fatal(err)
	}
	put(t, root, "src/translated.html", `<section>Changed translation</section>`)
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, HTML: content}); err == nil {
		t.Fatal("stale translation accepted")
	}
}

func TestRejectInvalidSource(t *testing.T) {
	cases := []string{`<div>No sections</div>`, `<section><div><section>Deep</section></div></section>`, `<section>Mixed<section>Vertical</section></section>`, `<section><img data-src="a.png"></section>`, `<section data-preview-any="a">Unsupported</section>`, `<section data-notes="a">Notes</section>`, `<section><img src="../../secret.png"></section>`, `<section style="background:url(file:///tmp/secret)">Unsafe</section>`, `<section>` + strings.Repeat("x", 1601) + `</section>`}
	for _, source := range cases {
		t.Run(source[:min(35, len(source))], func(t *testing.T) {
			root := fixture(t, `{"title":"Deck"}`, source)
			if _, err := slides.New().Create(catalog.BuildContext{ProjectRoot: root}); err == nil {
				t.Fatal("invalid source accepted")
			}
		})
	}
	root := fixture(t, `{"title":"Deck"}`, `<section><img src="logo.svg"></section>`)
	outside := t.TempDir()
	put(t, outside, "secret.svg", "<svg/>")
	if err := os.Symlink(filepath.Join(outside, "secret.svg"), filepath.Join(root, "src/logo.svg")); err != nil {
		t.Fatal(err)
	}
	if _, err := slides.New().Create(catalog.BuildContext{ProjectRoot: root}); err == nil {
		t.Fatal("escaping image symlink accepted")
	}
}

func TestRejectOutputAncestorSymlink(t *testing.T) {
	root := fixture(t, `{"title":"Deck"}`, `<section>Output safety</section>`)
	outside := t.TempDir()
	put(t, outside, "subdir/index.html", "keep")
	if err := os.Symlink(outside, filepath.Join(root, "build")); err != nil {
		t.Fatal(err)
	}
	canonicalRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{"build/subdir/index.html", filepath.Join(root, "build/subdir/index.html"), filepath.Join(canonicalRoot, "build/subdir/index.html")} {
		if _, err := slides.New().Create(catalog.BuildContext{ProjectRoot: root, OutputPath: output}); err == nil {
			t.Fatal("output ancestor symlink accepted")
		}
	}
	if _, err := slides.New().StageSite(catalog.BuildContext{ProjectRoot: root}, filepath.Join(root, "build/subdir")); err == nil {
		t.Fatal("stage ancestor symlink accepted")
	}
	if _, err := slides.New().StageSite(catalog.BuildContext{ProjectRoot: canonicalRoot}, filepath.Join(root, "build/subdir")); err == nil {
		t.Fatal("stage alias ancestor symlink accepted")
	}
	content, err := os.ReadFile(filepath.Join(outside, "subdir/index.html"))
	if err != nil || string(content) != "keep" {
		t.Fatalf("outside output changed: %q, %v", content, err)
	}
}

func TestSlidesThemeNoGlobalBypassAndConflicts(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("BLUEPRINT_CONFIG_DIR", cfgDir)
	put(t, cfgDir, "themes/dynamic/STYLE.md", "# Dynamic\nGlobal theme that must never be read without snapshot.\n")
	put(t, cfgDir, "themes/dynamic/theme.json", `{"description":"Global dynamic","palettes":{"light":{"surfaces":{"bg":"#f4f1ea"},"text":{"fg":"#1a1a1a"},"marks":{"accent":"#123456"}}}}`)

	root := fixture(t, `{"title":"Deck","theme":"dynamic"}`, `<section><h1>Open deck</h1></section>`)
	p := slides.New()
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatalf("open label dynamic failed: %v", err)
	}
	content, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(content, []byte(`data-blueprint-theme="dynamic"`)) {
		t.Fatal("missing open theme attribute")
	}
	for _, leaked := range []string{"#123456", "Global dynamic", `name="blueprint:theme"`} {
		if bytes.Contains(content, []byte(leaked)) {
			t.Fatalf("unsnapshotted global theme leaked %q", leaked)
		}
	}

	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root, ThemeID: "dynamic"}); err == nil || !strings.Contains(err.Error(), "verified project snapshot") {
		t.Fatalf("expected missing snapshot error for explicit user theme, got %v", err)
	}

	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root, ThemeID: "atelier"}); err == nil || !strings.Contains(err.Error(), "conflicts with src/slides.json theme") {
		t.Fatalf("expected flag vs slides.json conflict, got %v", err)
	}

	snapRoot := fixture(t, `{"title":"Deck"}`, `<section><h1>Snapshotted</h1></section>`)
	themeDir := t.TempDir()
	put(t, themeDir, "STYLE.md", "# Atelier")
	put(t, themeDir, "theme.json", `{"palettes":{"light":{"surfaces":{"bg":"#ffffff"},"text":{"fg":"#111111"},"marks":{"accent":"#2244cc"}}}}`)
	validated, err := themes.ValidateTheme(themeDir, "atelier")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := themes.ApplySnapshot(snapRoot, validated)
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.WriteManifest(snapRoot, &workspace.Manifest{SchemaVersion: 1, ProjectID: "id", Name: "Deck", Entry: "index.html", CreatedWith: "2.0.0", Preset: catalog.PresetSlides, Theme: ref}); err != nil {
		t.Fatal(err)
	}
	put(t, snapRoot, "src/slides.json", `{"title":"Deck","theme":"other"}`)
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: snapRoot}); err == nil || !strings.Contains(err.Error(), "conflicts with recorded Theme snapshot") {
		t.Fatalf("expected slides.json vs snapshot conflict, got %v", err)
	}
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: snapRoot, NoTheme: true}); err != nil {
		t.Fatalf("NoTheme should clear conflict: %v", err)
	}
}
