package themes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/testenv"
	"github.com/samzong/blueprint/internal/workspace"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.Run(m))
}

func put(t *testing.T, root, name, content string) {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func themeFixture(t *testing.T, metadata string) string {
	t.Helper()
	root := t.TempDir()
	put(t, root, "THEME.md", "# Calm\nUse clear typography and generous whitespace.\n")
	if metadata != "" {
		put(t, root, "theme.json", metadata)
	}
	return root
}

func themeStore(t *testing.T) string {
	t.Helper()
	config := t.TempDir()
	t.Setenv("BLUEPRINT_CONFIG_DIR", config)
	return config
}

func TestUniversalThemeSnapshots(t *testing.T) {
	source := themeFixture(t, "")
	put(t, source, "assets/logo.svg", "<svg></svg>")
	put(t, source, "assets/type.css", "body {font-size: 1rem;}")
	theme, err := ValidateTheme(source, "calm")
	if err != nil {
		t.Fatal(err)
	}
	if theme.HasThemeJSON || theme.Metadata.Kind != "" || len(theme.Files) != 3 {
		t.Fatal("THEME.md-only theme must be universal")
	}
	for _, kind := range catalog.AllIDs() {
		t.Run(string(kind), func(t *testing.T) {
			root := t.TempDir()
			ref, err := ApplySnapshot(root, theme)
			if err != nil {
				t.Fatal(err)
			}
			manifest := &workspace.Manifest{SchemaVersion: 1, ProjectID: "id", Name: "Artifact", Entry: "index.html", CreatedWith: "2.0.0", Kind: kind, Theme: ref}
			if err := workspace.WriteManifest(root, manifest); err != nil {
				t.Fatal(err)
			}
			if err := VerifySnapshot(root, ref); err != nil {
				t.Fatal(err)
			}
			plan, err := ResolveThemePlan(root, kind, "", false)
			if err != nil || plan.PreservedTheme == nil || !reflect.DeepEqual(plan.PreservedTheme, ref) {
				t.Fatalf("preservation failed: %v", err)
			}
			put(t, root, ".blueprint/theme/assets/type.css", "Tampered")
			if err := VerifySnapshot(root, ref); err == nil {
				t.Fatal("snapshot tampering was accepted")
			}
			if _, err := ResolveThemePlan(root, kind, "", false); err == nil {
				t.Fatal("preserved tampered snapshot was accepted")
			}
			if _, err := ApplySnapshot(root, theme); err != nil {
				t.Fatal(err)
			}
			if err := VerifySnapshot(root, ref); err != nil {
				t.Fatal(err)
			}
			if err := RemoveSnapshot(root); err != nil {
				t.Fatal(err)
			}
			if err := VerifySnapshot(root, nil); err != nil {
				t.Fatal(err)
			}
			if err := VerifySnapshot(root, ref); err == nil {
				t.Fatal("missing snapshot was accepted")
			}
		})
	}
	put(t, source, "THEME.md", "Changed after validation")
	root := t.TempDir()
	ref, err := ApplySnapshot(root, theme)
	if err != nil || VerifySnapshot(root, ref) != nil {
		t.Fatalf("captured bytes were not used: %v", err)
	}
	captured, _ := os.ReadFile(filepath.Join(root, ".blueprint/theme/THEME.md"))
	if string(captured) == "Changed after validation" {
		t.Fatal("snapshot reopened untrusted source")
	}
	theme.Files[0].Content = []byte("Mutated validated content")
	if _, err := ApplySnapshot(root, theme); err == nil {
		t.Fatal("mutated validated bytes were accepted")
	}
}

func TestThemeDigestIncludesAllFiles(t *testing.T) {
	root := themeFixture(t, `{ "description": "Calm theme" }`)
	put(t, root, "assets/z.svg", "z")
	put(t, root, "assets/a.svg", "a")
	first, err := ValidateTheme(root, "calm")
	if err != nil {
		t.Fatal(err)
	}
	reversed := append([]ThemeFile(nil), first.Files...)
	for i, j := 0, len(reversed)-1; i < j; i, j = i+1, j-1 {
		reversed[i], reversed[j] = reversed[j], reversed[i]
	}
	if themeDigest(reversed) != first.SHA256 {
		t.Fatal("digest depends on enumeration order")
	}
	put(t, root, "assets/z.svg", "changed")
	second, err := ValidateTheme(root, "calm")
	if err != nil || first.SHA256 == second.SHA256 {
		t.Fatal("extra file changes must change the digest")
	}
}

func TestThemeValidationFailures(t *testing.T) {
	for _, item := range []struct{ name, style, metadata, logo string }{
		{"empty-style", " \n", "", ""},
		{"invalid-utf8-style", string([]byte{255}), "", ""},
		{"large-style", strings.Repeat("x", maxMetadataBytes+1), "", ""},
		{"large-json", "style", strings.Repeat(" ", maxMetadataBytes) + "{}", ""},
		{"invalid-utf8-json", "style", "{\"description\":\"" + string([]byte{255}) + "\"}", ""},
		{"null-json", "style", "null", ""},
		{"unknown-key", "style", `{"layout":"grid"}`, ""},
		{"unknown-kind", "style", `{"kind":"unknown"}`, ""},
		{"empty-kind", "style", `{"kind":""}`, ""},
		{"empty-preset", "style", `{"preset":""}`, ""},
		{"null-mode", "style", `{"mode":null}`, ""},
		{"bad-mode", "style", `{"mode":"auto"}`, ""},
		{"empty-description", "style", `{"description":" "}`, ""},
		{"logo-escape", "style", `{"brand":{"logo":"../logo.svg"}}`, ""},
		{"logo-link-path", "style", `{"brand":{"logo":"assets/../logo.svg"}}`, ""},
		{"logo-hidden", "style", `{"brand":{"logo":".assets/logo.svg"}}`, ""},
		{"logo-extension", "style", `{"brand":{"logo":"logo.html"}}`, "logo.html"},
		{"logo-missing", "style", `{"brand":{"logo":"logo.svg"}}`, ""},
		{"empty-brand-name", "style", `{"brand":{"name":""}}`, ""},
		{"empty-palette", "style", `{"palettes":{}}`, ""},
		{"palette-mode", "style", `{"palettes":{"auto":{"surfaces":{"bg":"#fff"},"text":{"fg":"#000"}}}}`, ""},
		{"palette-color", "style", `{"palettes":{"light":{"surfaces":{"bg":"transparent"},"text":{"fg":"#000"}}}}`, ""},
		{"palette-text-missing", "style", `{"palettes":{"light":{"surfaces":{"bg":"#fff"}}}}`, ""},
		{"palette-dark-missing", "style", `{"mode":"both","palettes":{"light":{"surfaces":{"bg":"#fff"},"text":{"fg":"#000"}}}}`, ""},
	} {
		t.Run(item.name, func(t *testing.T) {
			root := themeFixture(t, item.metadata)
			put(t, root, "THEME.md", item.style)
			if item.logo != "" {
				put(t, root, item.logo, "asset")
			}
			if _, err := ValidateTheme(root, "calm"); err == nil {
				t.Fatal("invalid theme accepted")
			}
		})
	}
	for _, kind := range catalog.AllIDs() {
		root := themeFixture(t, `{"kind":"`+string(kind)+`","brand":{"name":"Calm","tagline":"Read clearly","logo":"assets/logo.svg"}}`)
		put(t, root, "assets/logo.svg", "<svg></svg>")
		theme, err := ValidateTheme(root, "calm")
		if err != nil || theme.Metadata.Kind != kind || !theme.HasBrandAssets {
			t.Fatalf("valid Kind rejected: %s %v", kind, err)
		}
	}
	legacyRoot := themeFixture(t, `{"preset":"html"}`)
	legacyTheme, err := ValidateTheme(legacyRoot, "legacy-html")
	if err != nil || legacyTheme.Metadata.Kind != catalog.KindPage {
		t.Fatalf("legacy preset metadata in theme.json should normalize to page: %+v err=%v", legacyTheme, err)
	}
}

func TestPaletteMetadataAgainstStyle(t *testing.T) {
	metadata := `{"mode":"both","palettes":{"light":{"surfaces":{"bg":"#fff"},"text":{"fg":"#000"},"marks":{"accent":"#000080"}},"dark":{"surfaces":{"bg":"#000"},"text":{"fg":"#fff"},"marks":{"accent":"#ffff00"}}}}`
	for _, item := range []struct {
		name, css string
		pass      bool
	}{
		{"selectors", ":root:not([data-theme=dark]) {--bg:#fff;--fg:#000;--accent:#000080;} [data-theme=dark] {--bg:#000;--fg:#fff;--accent:#ffff00;}", true},
		{"media", "@media(prefers-color-scheme:light){:root {--bg:#fff;--fg:#000;--accent:#000080;}} @media(prefers-color-scheme:dark){:root {--bg:#000;--fg:#fff;--accent:#ffff00;}}", true},
		{"nested-layer", "@layer tokens { .light {--bg:#fff;--fg:#000;} .dark {--bg:#000;--fg:#fff;} }", true},
		{"wrong-default", ":root {--bg:#fff;--fg:#888;}", false},
		{"wrong-dark", ".light {--bg:#fff;--fg:#000;} .dark {--bg:#000;--fg:#777;}", false},
		{"conflicting", ".light {--bg:#fff;--fg:#000;} .light {--fg:#111;}", false},
		{"comments-important", ".light {--bg: #fff !important;--fg: #000 /* ink */;} .dark {--bg:#000;--fg:#fff;}", true},
	} {
		t.Run(item.name, func(t *testing.T) {
			root := themeFixture(t, metadata)
			put(t, root, "THEME.md", "# Colors\n```css\n"+item.css+"\n```\n")
			result := EvaluateThemeDirectory(root, "calm")
			if result.Check.Valid != item.pass {
				t.Fatalf("valid=%v failures=%v", result.Check.Valid, result.Check.Failures)
			}
			if item.pass && (result.Validated.Contrast == nil || len(result.Validated.Contrast.Pairs) != 4) {
				t.Fatal("contrast pairs missing")
			}
		})
	}
	for _, color := range []string{"#888", "#fff"} {
		root := themeFixture(t, `{"palettes":{"light":{"surfaces":{"bg":"#fff"},"text":{"fg":"`+color+`"},"marks":{"accent":"#fff"}}}}`)
		evaluated := EvaluateThemeDirectory(root, "calm")
		if evaluated.Check.Valid || evaluated.Check.Contrast == nil || evaluated.Check.Contrast.Pass {
			t.Fatal("low contrast accepted")
		}
	}
}

func TestThemeIDsAndTrustedStore(t *testing.T) {
	for _, id := range []string{"", "Calm", "../calm", "-calm", "calm-", "a_b", "a.b", "default", "none", strings.Repeat("a", 65)} {
		if IsValidThemeID(id) || AssertValidThemeID(id) == nil {
			t.Errorf("invalid id accepted: %q", id)
		}
	}
	for _, id := range []string{"a", "0", "calm-1", "workbench", "html-workbench", "dify-x", strings.Repeat("a", 64)} {
		if !IsValidThemeID(id) {
			t.Errorf("valid id rejected: %s", id)
		}
	}
	config := themeStore(t)
	put(t, config, "themes/calm/THEME.md", "# Calm")
	if _, err := SetDefaultTheme("calm"); err != nil {
		t.Fatal(err)
	}
	settings, err := ReadUserConfig()
	if err != nil || settings.Defaults.HTML != "calm" {
		t.Fatalf("default not persisted: %v", err)
	}
	list, err := ListUserThemes()
	if err != nil || len(list) != 1 || !list[0].Default || !list[0].Valid || list[0].Kind != nil {
		t.Fatalf("list universal default: %v %+v", err, list)
	}
	put(t, config, "themes/broken/THEME.md", "")
	checks, err := CheckUserThemes()
	if err != nil || checks.Pass || len(checks.Themes) != 2 {
		t.Fatalf("invalid theme must remain visible: %v", err)
	}
	if err := ClearDefaultTheme(); err != nil {
		t.Fatal(err)
	}
	settings, err = ReadUserConfig()
	if err != nil || settings.Defaults != nil {
		t.Fatal("default was not cleared")
	}
	for _, raw := range []string{`{"defaults":null}`, `{"defaults":{"html":null}}`, `{"defaults":{"html":""}}`, `{"defaults":{"html":"../escape"}}`, `[]`, `{"unknown":1}`} {
		put(t, config, "config.json", raw)
		if _, err := ReadUserConfig(); err == nil {
			t.Errorf("invalid config accepted: %s", raw)
		}
	}
}

func TestSymlinksAcrossTrustBoundaries(t *testing.T) {
	for _, location := range []string{"config-root", "config-file", "themes-root", "theme-root", "style", "metadata", "nested-file", "nested-dir"} {
		t.Run(location, func(t *testing.T) {
			config := themeStore(t)
			outside := themeFixture(t, `{}`)
			put(t, config, "themes/calm/THEME.md", "# Calm")
			target, link := outside, ""
			switch location {
			case "config-root":
				link = config
			case "config-file":
				target = filepath.Join(outside, "theme.json")
				link = filepath.Join(config, "config.json")
			case "themes-root":
				link = filepath.Join(config, "themes")
			case "theme-root":
				link = filepath.Join(config, "themes/calm")
			case "style":
				target = filepath.Join(outside, "THEME.md")
				link = filepath.Join(config, "themes/calm/THEME.md")
			case "metadata":
				target = filepath.Join(outside, "theme.json")
				link = filepath.Join(config, "themes/calm/theme.json")
			case "nested-file":
				target = filepath.Join(outside, "THEME.md")
				link = filepath.Join(config, "themes/calm/leak.txt")
			case "nested-dir":
				link = filepath.Join(config, "themes/calm/assets")
			}
			if err := os.RemoveAll(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			if _, err := SetDefaultTheme("calm"); err == nil {
				t.Fatal("symlink accepted by default setter")
			}
			flag := "calm"
			if location == "config-file" {
				flag = ""
			}
			if _, err := ResolveThemePlan(t.TempDir(), catalog.KindPage, flag, false); err == nil {
				t.Fatal("symlink accepted by resolver")
			}
			if location == "config-file" || location == "config-root" {
				if _, err := ReadUserConfig(); err == nil {
					t.Fatal("symlink config accepted")
				}
			} else if report, err := CheckUserThemes(); err == nil && report.Pass {
				t.Fatal("symlink store passed checks")
			}
		})
	}
}

func TestSnapshotRejectsLinks(t *testing.T) {
	theme, err := ValidateTheme(themeFixture(t, ""), "calm")
	if err != nil {
		t.Fatal(err)
	}
	for _, location := range []string{"project", "blueprint", "theme", "file", "nested"} {
		t.Run(location, func(t *testing.T) {
			root, outside := t.TempDir(), t.TempDir()
			ref, err := ApplySnapshot(root, theme)
			if err != nil {
				t.Fatal(err)
			}
			var link string
			switch location {
			case "project":
				link = root
			case "blueprint":
				link = filepath.Join(root, ".blueprint")
			case "theme":
				link = filepath.Join(root, ".blueprint/theme")
			case "file":
				link = filepath.Join(root, ".blueprint/theme/THEME.md")
				put(t, outside, "THEME.md", "outside")
				outside = filepath.Join(outside, "THEME.md")
			case "nested":
				link = filepath.Join(root, ".blueprint/theme/assets")
			}
			if err := os.RemoveAll(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			if VerifySnapshot(root, ref) == nil {
				t.Fatal("verify accepted symlink")
			}
			if _, err := ApplySnapshot(root, theme); err == nil {
				t.Fatal("apply accepted symlink")
			}
			if RemoveSnapshot(root) == nil {
				t.Fatal("remove accepted symlink")
			}
		})
	}
}

func TestThemePlanResolution(t *testing.T) {
	config := themeStore(t)
	put(t, config, "themes/calm/THEME.md", "# Calm")
	put(t, config, "themes/pinned/THEME.md", "# Pinned")
	put(t, config, "themes/pinned/theme.json", `{"kind":"slides"}`)
	if _, err := SetDefaultTheme("calm"); err != nil {
		t.Fatal(err)
	}
	for _, kind := range catalog.AllIDs() {
		plan, err := ResolveThemePlan(t.TempDir(), kind, "", false)
		if err != nil || plan.ValidatedTheme == nil || plan.ThemeRecord.ID != "calm" {
			t.Fatalf("universal default %s: %v", kind, err)
		}
	}
	root := t.TempDir()
	plan, err := ResolveThemePlan(root, catalog.KindPage, "", true)
	if err != nil || !plan.RemoveSnapshot || plan.ThemeRecord != nil {
		t.Fatalf("no-theme failed: %v", err)
	}
	if _, err := ResolveThemePlan(root, catalog.KindPage, "calm", true); err == nil {
		t.Fatal("conflicting flags accepted")
	}
	if _, err := ResolveThemePlan(root, catalog.KindPage, "pinned", false); err == nil {
		t.Fatal("pinned Kind mismatch accepted")
	}
	if plan, err := ResolveThemePlan(root, catalog.KindSlides, "pinned", false); err != nil || plan.ValidatedTheme == nil {
		t.Fatalf("pinned theme failed: %v", err)
	}
	manifest := &workspace.Manifest{SchemaVersion: 1, ProjectID: "id", Name: "Existing", Entry: "index.html", CreatedWith: "2.0.0", Kind: catalog.KindPage}
	if err := workspace.WriteManifest(root, manifest); err != nil {
		t.Fatal(err)
	}
	if plan, err := ResolveThemePlan(root, catalog.KindPage, "", false); err != nil || !plan.ExistingProject || plan.ThemeRecord != nil {
		t.Fatalf("default applied to existing unthemed project: %v", err)
	}
	if _, err := ResolveThemePlan(root, catalog.KindPage, "unknown-theme", false); err == nil {
		t.Fatal("unknown theme accepted")
	}
	data, _ := json.Marshal(plan)
	if strings.Contains(string(data), "ValidatedTheme") {
		t.Fatal("validated bytes leaked to plan JSON")
	}
}

func TestDefaultThemeCompatibilityAndPaletteTokenCSS(t *testing.T) {
	config := themeStore(t)
	put(t, config, "themes/page-only/THEME.md", "# Page Only")
	put(t, config, "themes/page-only/theme.json", `{"preset":"html"}`)
	if _, err := SetDefaultTheme("page-only"); err != nil {
		t.Fatal(err)
	}
	pagePlan, err := ResolveThemePlan(t.TempDir(), catalog.KindPage, "", false)
	if err != nil || pagePlan.AnnouncedThemeID != "page-only" || pagePlan.ValidatedTheme == nil || pagePlan.SkippedDefaultID != "" {
		t.Fatalf("page-only default failed on page: %+v err=%v", pagePlan, err)
	}
	for _, kind := range []catalog.Kind{catalog.KindDocs, catalog.KindSlides} {
		plan, err := ResolveThemePlan(t.TempDir(), kind, "", false)
		if err != nil {
			t.Fatalf("page-only default failed on %s: %v", kind, err)
		}
		if plan.AnnouncedThemeID != "" || plan.ValidatedTheme != nil || plan.ThemeRecord != nil || plan.SkippedDefaultID != "page-only" {
			t.Fatalf("page-only default not skipped cleanly on %s: %+v", kind, plan)
		}
		if _, err := ResolveThemePlan(t.TempDir(), kind, "page-only", false); err == nil {
			t.Fatalf("explicit --theme page-only accepted on %s", kind)
		}
	}

	if got := PaletteTokenCSS(nil); got != "" {
		t.Fatalf("expected empty CSS for nil palettes, got %q", got)
	}
	css := PaletteTokenCSS(map[string]ModePalette{
		"light": {
			Surfaces: map[string]string{"bg": "#ffffff"},
			Text:     map[string]string{"fg": "#111111"},
			Marks:    map[string]string{"accent": "#0033ff"},
		},
		"dark": {
			Surfaces: map[string]string{"bg": "#0b0d12", "surface": "#161a24"},
			Text:     map[string]string{"fg": "#f5f7fa", "muted": "#9aa4b2"},
			Marks:    map[string]string{"accent": "#60a5fa"},
		},
	})
	for _, want := range []string{
		":where(:root){",
		"--bp-bg:#ffffff;",
		"--bp-surface:#ffffff;",
		"--bp-fg:#111111;",
		"--bp-muted:#111111;",
		"--bp-border:#111111;",
		"--bp-accent:#0033ff;",
		"@media(prefers-color-scheme:dark){:where(:root){",
		"--bp-bg:#0b0d12;",
		"--bp-surface:#161a24;",
		"--bp-muted:#9aa4b2;",
	} {
		if !strings.Contains(css, want) {
			t.Fatalf("PaletteTokenCSS missing %q in %s", want, css)
		}
	}

	darkOnly := PaletteTokenCSS(map[string]ModePalette{
		"dark": {
			Surfaces: map[string]string{"bg": "#0b0d12", "surface": "#161a24"},
			Text:     map[string]string{"fg": "#f5f7fa", "muted": "#9aa4b2"},
			Marks:    map[string]string{"accent": "#60a5fa"},
		},
	})
	if strings.Contains(darkOnly, "@media(prefers-color-scheme:dark)") {
		t.Fatalf("dark-only PaletteTokenCSS wrapped in media query: %s", darkOnly)
	}
	for _, want := range []string{":where(:root){", "--bp-bg:#0b0d12;", "--bp-fg:#f5f7fa;", "--bp-accent:#60a5fa;"} {
		if !strings.Contains(darkOnly, want) {
			t.Fatalf("dark-only PaletteTokenCSS missing %q in %s", want, darkOnly)
		}
	}
}
