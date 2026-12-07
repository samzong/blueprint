package themes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/workspace"
)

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
	put(t, root, "STYLE.md", "# Calm\nUse clear typography and generous whitespace.\n")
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
	put(t, source, "references/type.md", "Use a readable type scale.")
	theme, err := ValidateTheme(source, "calm")
	if err != nil {
		t.Fatal(err)
	}
	if theme.HasThemeJSON || theme.Metadata.Preset != "" || len(theme.Files) != 3 {
		t.Fatal("STYLE.md-only theme must be universal")
	}
	for _, preset := range catalog.AllIDs() {
		if !workspace.IsVisualPreset(preset) {
			continue
		}
		t.Run(string(preset), func(t *testing.T) {
			root := t.TempDir()
			ref, err := ApplySnapshot(root, theme)
			if err != nil {
				t.Fatal(err)
			}
			manifest := &workspace.Manifest{SchemaVersion: 1, ProjectID: "id", Name: "Artifact", Entry: "index.html", CreatedWith: "2.0.0", Preset: preset, Theme: ref}
			if err := workspace.WriteManifest(root, manifest); err != nil {
				t.Fatal(err)
			}
			if err := VerifySnapshot(root, ref); err != nil {
				t.Fatal(err)
			}
			plan, err := ResolveThemePlan(root, preset, "", false)
			if err != nil || plan.PreservedTheme == nil || *plan.PreservedTheme != *ref {
				t.Fatalf("preservation failed: %v", err)
			}
			put(t, root, ".blueprint/theme/references/type.md", "Tampered")
			if err := VerifySnapshot(root, ref); err == nil {
				t.Fatal("snapshot tampering was accepted")
			}
			if _, err := ResolveThemePlan(root, preset, "", false); err == nil {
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
	put(t, source, "STYLE.md", "Changed after validation")
	root := t.TempDir()
	ref, err := ApplySnapshot(root, theme)
	if err != nil || VerifySnapshot(root, ref) != nil {
		t.Fatalf("captured bytes were not used: %v", err)
	}
	captured, _ := os.ReadFile(filepath.Join(root, ".blueprint/theme/STYLE.md"))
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
	put(t, root, "z.txt", "z")
	put(t, root, "assets/a.txt", "a")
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
	put(t, root, "z.txt", "changed")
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
		{"nonvisual", "style", `{"preset":"architecture"}`, ""},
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
			put(t, root, "STYLE.md", item.style)
			if item.logo != "" {
				put(t, root, item.logo, "asset")
			}
			if _, err := ValidateTheme(root, "calm"); err == nil {
				t.Fatal("invalid theme accepted")
			}
		})
	}
	for _, preset := range catalog.AllIDs() {
		if !workspace.IsVisualPreset(preset) {
			continue
		}
		root := themeFixture(t, `{"preset":"`+string(preset)+`","brand":{"name":"Calm","tagline":"Read clearly","logo":"assets/logo.svg"}}`)
		put(t, root, "assets/logo.svg", "<svg></svg>")
		theme, err := ValidateTheme(root, "calm")
		if err != nil || theme.Metadata.Preset != preset || !theme.HasBrandAssets {
			t.Fatalf("valid visual Preset rejected: %s %v", preset, err)
		}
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
			put(t, root, "STYLE.md", "# Colors\n```css\n"+item.css+"\n```\n")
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
	for _, id := range []string{"", "Calm", "../calm", "-calm", "calm-", "a_b", "a.b", "dify-x", "paper-mint", "briefing", "win98-web", "html-workbench", "default", "none", strings.Repeat("a", 65)} {
		if IsValidThemeID(id) || AssertValidThemeID(id) == nil {
			t.Errorf("invalid id accepted: %q", id)
		}
	}
	for _, id := range []string{"a", "0", "calm-1", strings.Repeat("a", 64)} {
		if !IsValidThemeID(id) {
			t.Errorf("valid id rejected: %s", id)
		}
	}
	config := themeStore(t)
	put(t, config, "themes/calm/STYLE.md", "# Calm")
	if _, err := SetDefaultTheme("calm"); err != nil {
		t.Fatal(err)
	}
	settings, err := ReadUserConfig()
	if err != nil || settings.Defaults.HTML != "calm" {
		t.Fatalf("default not persisted: %v", err)
	}
	list, err := ListUserThemes()
	if err != nil || len(list) != 1 || !list[0].Default || !list[0].Valid || list[0].Preset != nil {
		t.Fatalf("list universal default: %v %+v", err, list)
	}
	put(t, config, "themes/broken/STYLE.md", "")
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
			put(t, config, "themes/calm/STYLE.md", "# Calm")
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
				target = filepath.Join(outside, "STYLE.md")
				link = filepath.Join(config, "themes/calm/STYLE.md")
			case "metadata":
				target = filepath.Join(outside, "theme.json")
				link = filepath.Join(config, "themes/calm/theme.json")
			case "nested-file":
				target = filepath.Join(outside, "STYLE.md")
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
			if _, err := ResolveThemePlan(t.TempDir(), catalog.PresetHTML, flag, false); err == nil {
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
				link = filepath.Join(root, ".blueprint/theme/STYLE.md")
				put(t, outside, "STYLE.md", "outside")
				outside = filepath.Join(outside, "STYLE.md")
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
	put(t, config, "themes/calm/STYLE.md", "# Calm")
	put(t, config, "themes/pinned/STYLE.md", "# Pinned")
	put(t, config, "themes/pinned/theme.json", `{"preset":"slides"}`)
	if _, err := SetDefaultTheme("calm"); err != nil {
		t.Fatal(err)
	}
	for _, preset := range catalog.AllIDs() {
		if workspace.IsVisualPreset(preset) {
			plan, err := ResolveThemePlan(t.TempDir(), preset, "", false)
			if err != nil || plan.ValidatedTheme == nil || plan.ThemeRecord.ID != "calm" {
				t.Fatalf("universal default %s: %v", preset, err)
			}
		}
	}
	root := t.TempDir()
	plan, err := ResolveThemePlan(root, catalog.PresetHTML, "", true)
	if err != nil || !plan.RemoveSnapshot || plan.ThemeRecord != nil {
		t.Fatalf("no-theme failed: %v", err)
	}
	if _, err := ResolveThemePlan(root, catalog.PresetHTML, "calm", true); err == nil {
		t.Fatal("conflicting flags accepted")
	}
	if _, err := ResolveThemePlan(root, catalog.PresetArchitecture, "calm", false); err == nil {
		t.Fatal("nonvisual theme accepted")
	}
	if _, err := ResolveThemePlan(root, catalog.PresetHTML, "pinned", false); err == nil {
		t.Fatal("pinned Preset mismatch accepted")
	}
	if plan, err := ResolveThemePlan(root, catalog.PresetSlides, "pinned", false); err != nil || plan.ValidatedTheme == nil {
		t.Fatalf("pinned theme failed: %v", err)
	}
	manifest := &workspace.Manifest{SchemaVersion: 1, ProjectID: "id", Name: "Existing", Entry: "index.html", CreatedWith: "2.0.0", Preset: catalog.PresetHTML}
	if err := workspace.WriteManifest(root, manifest); err != nil {
		t.Fatal(err)
	}
	if plan, err := ResolveThemePlan(root, catalog.PresetHTML, "", false); err != nil || !plan.ExistingProject || plan.ThemeRecord != nil {
		t.Fatalf("default applied to existing unthemed project: %v", err)
	}
	for _, id := range []string{"dify-x", "paper-mint", "briefing", "win98-web"} {
		css, ok := LegacyTokenCSS(id)
		if !ok || !strings.HasPrefix(css, ":where(:root)") || !strings.Contains(css, "--bp-bg:") || strings.Contains(css, "!important") {
			t.Fatalf("invalid legacy CSS: %s", id)
		}
		plan, err := ResolveThemePlan(root, catalog.PresetHTML, id, false)
		if err != nil || plan.TokenCSS != css || !plan.RemoveSnapshot || plan.ThemeRecord != nil {
			t.Fatalf("legacy plan: %v", err)
		}
	}
	if css, ok := LegacyTokenCSS("calm"); ok || css != "" {
		t.Fatal("unknown built-in accepted")
	}
	data, _ := json.Marshal(plan)
	if strings.Contains(string(data), "ValidatedTheme") {
		t.Fatal("validated bytes leaked to plan JSON")
	}
}

func TestDefaultThemeCompatibilityAndPaletteTokenCSS(t *testing.T) {
	config := themeStore(t)
	put(t, config, "themes/html-only/STYLE.md", "# HTML Only")
	put(t, config, "themes/html-only/theme.json", `{"preset":"html"}`)
	if _, err := SetDefaultTheme("html-only"); err != nil {
		t.Fatal(err)
	}
	htmlPlan, err := ResolveThemePlan(t.TempDir(), catalog.PresetHTML, "", false)
	if err != nil || htmlPlan.AnnouncedThemeID != "html-only" || htmlPlan.ValidatedTheme == nil || htmlPlan.SkippedDefaultID != "" {
		t.Fatalf("html-only default failed on html: %+v err=%v", htmlPlan, err)
	}
	for _, preset := range []catalog.PresetID{catalog.PresetArchive, catalog.PresetSlides, catalog.PresetPitch, catalog.PresetBriefing} {
		plan, err := ResolveThemePlan(t.TempDir(), preset, "", false)
		if err != nil {
			t.Fatalf("html-only default failed on %s: %v", preset, err)
		}
		if plan.AnnouncedThemeID != "" || plan.ValidatedTheme != nil || plan.ThemeRecord != nil || plan.SkippedDefaultID != "html-only" {
			t.Fatalf("html-only default not skipped cleanly on %s: %+v", preset, plan)
		}
		if _, err := ResolveThemePlan(t.TempDir(), preset, "html-only", false); err == nil {
			t.Fatalf("explicit --theme html-only accepted on %s", preset)
		}
	}

	put(t, config, "config.json", `{"defaults":{"html":"win98-web"}}`)
	legacyHTML, err := ResolveThemePlan(t.TempDir(), catalog.PresetHTML, "", false)
	if err != nil || legacyHTML.AnnouncedThemeID != "win98-web" || legacyHTML.TokenCSS == "" || !legacyHTML.RemoveSnapshot || legacyHTML.SkippedDefaultID != "" {
		t.Fatalf("legacy default failed on html: %+v err=%v", legacyHTML, err)
	}
	for _, preset := range []catalog.PresetID{catalog.PresetArchive, catalog.PresetSlides} {
		plan, err := ResolveThemePlan(t.TempDir(), preset, "", false)
		if err != nil {
			t.Fatalf("legacy default failed on %s: %v", preset, err)
		}
		if plan.AnnouncedThemeID != "" || plan.TokenCSS != "" || plan.RemoveSnapshot || plan.SkippedDefaultID != "win98-web" {
			t.Fatalf("legacy default not skipped cleanly on %s: %+v", preset, plan)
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
