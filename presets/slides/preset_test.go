package slides_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/testenv"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
	"github.com/samzong/blueprint/presets/slides"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.Run(m))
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

func fixture(t *testing.T, configuration, content string) string {
	t.Helper()
	root := t.TempDir()
	put(t, root, "src/slides.json", configuration)
	put(t, root, "src/slides.html", content)
	return root
}

func TestSlidesInitBuildAndPortableOutput(t *testing.T) {
	initRoot := t.TempDir()
	h := slides.Handler{}
	res, err := h.Init(catalog.BuildContext{ProjectRoot: initRoot})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Scaffold || res.Adopted {
		t.Fatalf("unexpected init result: %+v", res)
	}
	if _, err := os.Stat(filepath.Join(initRoot, "src/slides.json")); err != nil {
		t.Fatalf("missing scaffolded src/slides.json: %v", err)
	}

	root := fixture(t, `{"title":"A <title>","lang":"en"}`, `<section><h1>Open composition</h1><img src="logo.svg"><div data-background-image="logo.svg"></div></section>`)
	put(t, root, "src/logo.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20"><rect width="20" height="20" fill="red"/></svg>`)
	put(t, root, "src/style.css", `:root{--bp-bg:#121212;--bp-fg:#eeeeee}.reveal h1{font-size:120px}`)

	entry, err := h.Build(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"data:image/svg+xml;base64,", `data-blueprint-kind="slides"`, "Reveal.initialize", "RevealNotes", "--bp-bg:#121212", "A &lt;title&gt;"} {
		if !bytes.Contains(content, []byte(want)) {
			t.Fatalf("missing %s", want)
		}
	}
	if err := h.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: entry}); err != nil {
		t.Fatal(err)
	}
	if err := h.Check(catalog.CheckContext{ProjectRoot: root, HTML: content}); err != nil {
		t.Fatal(err)
	}
	hash1, err := h.SourceHash(root)
	if err != nil || len(hash1) != 64 {
		t.Fatalf("unexpected source hash: %q %v", hash1, err)
	}
	put(t, root, "src/slides.html", `<section>Changed source</section>`)
	hash2, err := h.SourceHash(root)
	if err != nil || hash2 == hash1 {
		t.Fatalf("source hash did not change: %q %q %v", hash1, hash2, err)
	}
}

func TestLocalesAndThemeSnapshot(t *testing.T) {
	root := fixture(t, `{"title":"Deck","lang":"en","locales":[{"lang":"en","label":"English"},{"lang":"zh-CN","source":"translated.html","title":"Translated"}]}`, `<section>English</section>`)
	put(t, root, "src/translated.html", `<section><section><h1>Translated</h1></section><section>Second vertical slide</section></section>`)
	themeRoot := t.TempDir()
	put(t, themeRoot, "THEME.md", "Use project CSS for the visual direction.")
	theme, err := themes.ValidateTheme(themeRoot, "atelier")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := themes.ApplySnapshot(root, theme)
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.WriteManifest(root, &workspace.Manifest{SchemaVersion: 1, ProjectID: "test", Name: "Deck", Entry: "index.html", CreatedWith: "2.0.0", Kind: catalog.KindSlides, Theme: ref}); err != nil {
		t.Fatal(err)
	}
	h := slides.Handler{}
	entry, err := h.Build(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(entry)
	if !bytes.Contains(content, []byte(`<template data-slides-lang="zh-CN"`)) || !bytes.Contains(content, []byte(`data-blueprint-theme="atelier"`)) {
		t.Fatal("locale or theme metadata missing")
	}
	if err := h.Check(catalog.CheckContext{ProjectRoot: root, HTML: content}); err != nil {
		t.Fatal(err)
	}
	hash1, err := h.SourceHash(root)
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, "src/translated.html", `<section>Changed translation</section>`)
	hash2, err := h.SourceHash(root)
	if err != nil || hash1 == hash2 {
		t.Fatal("translation change did not affect source hash")
	}
}

func TestRejectInvalidSource(t *testing.T) {
	cases := []string{`<div>No sections</div>`, `<section><div><section>Deep</section></div></section>`, `<section>Mixed<section>Vertical</section></section>`, `<section><img data-src="a.png"></section>`, `<section data-preview-any="a">Unsupported</section>`, `<section data-notes="a">Notes</section>`, `<section><img src="../../secret.png"></section>`, `<section style="background:url(file:///tmp/secret)">Unsafe</section>`, `<section>` + strings.Repeat("x", 1601) + `</section>`}
	for _, source := range cases {
		t.Run(source[:min(35, len(source))], func(t *testing.T) {
			root := fixture(t, `{"title":"Deck"}`, source)
			if _, err := (slides.Handler{}).Build(catalog.BuildContext{ProjectRoot: root}); err == nil {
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
	if _, err := (slides.Handler{}).Build(catalog.BuildContext{ProjectRoot: root}); err == nil {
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
		if _, err := (slides.Handler{}).Build(catalog.BuildContext{ProjectRoot: root, OutputPath: output}); err == nil {
			t.Fatal("output ancestor symlink accepted")
		}
	}
	content, err := os.ReadFile(filepath.Join(outside, "subdir/index.html"))
	if err != nil || string(content) != "keep" {
		t.Fatalf("outside output changed: %q, %v", content, err)
	}
}

func TestSlidesThemeErrorsAndConflicts(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("BLUEPRINT_CONFIG_DIR", cfgDir)
	put(t, cfgDir, "themes/dynamic/THEME.md", "# Dynamic\n")
	put(t, cfgDir, "themes/dynamic/theme.json", `{"description":"Global dynamic","palettes":{"light":{"surfaces":{"bg":"#f4f1ea"},"text":{"fg":"#1a1a1a"},"marks":{"accent":"#123456"}}}}`)

	h := slides.Handler{}

	unknownRoot := fixture(t, `{"title":"Deck","theme":"nonexistent-theme"}`, `<section><h1>Unknown theme</h1></section>`)
	if _, err := h.Build(catalog.BuildContext{ProjectRoot: unknownRoot}); err == nil || !strings.Contains(err.Error(), "unknown user theme") {
		t.Fatalf("expected unknown theme error for nonexistent-theme, got %v", err)
	}

	legacyRoot := fixture(t, `{"title":"Deck","theme":"dify-x"}`, `<section><h1>Legacy theme</h1></section>`)
	legacyEntry, err := h.Build(catalog.BuildContext{ProjectRoot: legacyRoot})
	if err != nil {
		t.Fatalf("legacy token theme dify-x failed: %v", err)
	}
	legacyContent, err := os.ReadFile(legacyEntry)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(legacyContent, []byte(`data-blueprint-theme="dify-x"`)) || !bytes.Contains(legacyContent, []byte("#0033ff")) {
		t.Fatal("missing legacy dify-x token CSS")
	}

	root := fixture(t, `{"title":"Deck","theme":"dynamic"}`, `<section><h1>Trusted user theme</h1></section>`)
	entry, err := h.Build(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatalf("trusted user theme dynamic failed: %v", err)
	}
	content, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(content, []byte(`data-blueprint-theme="dynamic"`)) || !bytes.Contains(content, []byte("#123456")) {
		t.Fatal("missing trusted user theme palette tokens")
	}

	if _, err := h.Build(catalog.BuildContext{ProjectRoot: root, ThemeID: "dynamic"}); err == nil || !strings.Contains(err.Error(), "verified project snapshot") {
		t.Fatalf("expected missing snapshot error for explicit user theme, got %v", err)
	}
	if _, err := h.Build(catalog.BuildContext{ProjectRoot: root, ThemeID: "atelier"}); err == nil || !strings.Contains(err.Error(), "conflicts with src/slides.json theme") {
		t.Fatalf("expected flag vs slides.json conflict, got %v", err)
	}

	snapRoot := fixture(t, `{"title":"Deck"}`, `<section><h1>Snapshotted</h1></section>`)
	themeDir := t.TempDir()
	put(t, themeDir, "THEME.md", "# Atelier")
	put(t, themeDir, "theme.json", `{"palettes":{"light":{"surfaces":{"bg":"#ffffff"},"text":{"fg":"#111111"},"marks":{"accent":"#2244cc"}}}}`)
	validated, err := themes.ValidateTheme(themeDir, "atelier")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := themes.ApplySnapshot(snapRoot, validated)
	if err != nil {
		t.Fatal(err)
	}
	if err := workspace.WriteManifest(snapRoot, &workspace.Manifest{SchemaVersion: 1, ProjectID: "id", Name: "Deck", Entry: "index.html", CreatedWith: "2.0.0", Kind: catalog.KindSlides, Theme: ref}); err != nil {
		t.Fatal(err)
	}
	put(t, snapRoot, "src/slides.json", `{"title":"Deck","theme":"other"}`)
	if _, err := h.Build(catalog.BuildContext{ProjectRoot: snapRoot}); err == nil || !strings.Contains(err.Error(), "conflicts with recorded Theme snapshot") {
		t.Fatalf("expected slides.json vs snapshot conflict, got %v", err)
	}
	if _, err := h.Build(catalog.BuildContext{ProjectRoot: snapRoot, NoTheme: true}); err != nil {
		t.Fatalf("NoTheme should clear conflict: %v", err)
	}
}

func TestSlidesCompilesThemeKitAssetsAndRejectsWrongKind(t *testing.T) {
	cfgDir := t.TempDir()
	t.Setenv("BLUEPRINT_CONFIG_DIR", cfgDir)
	put(t, cfgDir, "themes/stage-kit/THEME.md", "# Stage Kit\n\nReusable slides kit.\n")
	put(t, cfgDir, "themes/stage-kit/theme.json", `{"id":"stage-kit","version":"0.1.0","kind":"slides","palettes":{"light":{"surfaces":{"bg":"#f7f8fb"},"text":{"fg":"#10131a"},"marks":{"accent":"#0033ff"}}}}`)
	put(t, cfgDir, "themes/stage-kit/assets/mark.svg", `<svg xmlns="http://www.w3.org/2000/svg" width="8" height="8"/>`)
	put(t, cfgDir, "themes/stage-kit/assets/theme.css", `@layer theme { .stage-shell { background-image: url("./mark.svg"); } }`)
	put(t, cfgDir, "themes/stage-kit/assets/theme.js", `document.documentElement.dataset.stageKit = "ok";`)

	put(t, cfgDir, "themes/page-only/THEME.md", "# Page Only\n\nPage theme.\n")
	put(t, cfgDir, "themes/page-only/theme.json", `{"id":"page-only","version":"0.1.0","kind":"page"}`)

	h := slides.Handler{}
	root := fixture(t, `{"title":"Stage Deck","theme":"stage-kit"}`, `<section><div class="stage-shell"><h1>Hello</h1></div></section>`)
	entry, err := h.Build(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatalf("slides build with stage-kit failed: %v", err)
	}
	content, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"@layer blueprint-runtime, theme;",
		".stage-shell",
		"data:image/svg+xml;base64,",
		`document.documentElement.dataset.stageKit = "ok";`,
	} {
		if !bytes.Contains(content, []byte(want)) {
			t.Fatalf("built slides HTML missing %q", want)
		}
	}
	if bytes.Contains(content, []byte(`./mark.svg`)) {
		t.Fatal("built slides HTML left relative theme asset URL un-inlined")
	}

	wrongKindRoot := fixture(t, `{"title":"Wrong Kind","theme":"page-only"}`, `<section><h1>Hello</h1></section>`)
	if _, err := h.Build(catalog.BuildContext{ProjectRoot: wrongKindRoot}); err == nil || !strings.Contains(err.Error(), "targets page, not slides") {
		t.Fatalf("expected kind mismatch error, got %v", err)
	}
}
