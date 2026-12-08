package themes

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
)

func TestProjectScopedThemes(t *testing.T) {
	config := themeStore(t)
	workspaceDir := t.TempDir()

	put(t, config, "themes/shared/THEME.md", "# Shared User\nUser version.\n")
	put(t, config, "themes/shared/theme.json", `{"version":"1.0.0","description":"User shared theme"}`)
	put(t, config, "themes/user-only/THEME.md", "# User Only\nGlobal theme.\n")

	put(t, workspaceDir, ".blueprint/themes/shared/THEME.md", "# Shared Project\nProject override.\n")
	put(t, workspaceDir, ".blueprint/themes/shared/theme.json", `{"version":"2.0.0","description":"Project shared theme"}`)
	put(t, workspaceDir, ".blueprint/themes/repo-only/THEME.md", "# Repo Only\nProject local theme.\n")
	put(t, workspaceDir, ".blueprint/themes/repo-only/theme.json", `{"version":"0.1.0","description":"Project only theme"}`)

	list, err := ListThemes(workspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 scoped themes, got %d: %+v", len(list), list)
	}
	byID := map[string]ThemeListEntry{}
	for _, entry := range list {
		byID[entry.ID] = entry
	}
	if byID["repo-only"].Scope != ThemeScopeProject || !byID["repo-only"].Valid {
		t.Fatalf("repo-only should be valid project scope: %+v", byID["repo-only"])
	}
	if byID["user-only"].Scope != ThemeScopeUser || !byID["user-only"].Valid {
		t.Fatalf("user-only should be valid user scope: %+v", byID["user-only"])
	}
	if byID["shared"].Scope != ThemeScopeProject || byID["shared"].Version == nil || *byID["shared"].Version != "2.0.0" {
		t.Fatalf("project theme should override user theme: %+v", byID["shared"])
	}

	loaded, scope, err := LoadTheme(workspaceDir, "shared")
	if err != nil || scope != ThemeScopeProject || loaded.Metadata.Version != "2.0.0" {
		t.Fatalf("LoadTheme did not prefer project override: %+v scope=%s err=%v", loaded, scope, err)
	}
	loadedUser, scope, err := LoadTheme(workspaceDir, "user-only")
	if err != nil || scope != ThemeScopeUser || loadedUser.ID != "user-only" {
		t.Fatalf("LoadTheme failed for user theme: %+v scope=%s err=%v", loadedUser, scope, err)
	}

	otherDir := t.TempDir()
	outsideList, err := ListThemes(otherDir)
	if err != nil || len(outsideList) != 2 {
		t.Fatalf("outside dir should not see project themes: %+v err=%v", outsideList, err)
	}
	if _, err := LoadScopedTheme(otherDir, "repo-only"); err == nil {
		t.Fatal("project-only theme leaked outside working directory")
	}

	if _, err := SetDefaultThemeIn(workspaceDir, "shared"); err != nil {
		t.Fatalf("SetDefaultThemeIn failed for user shared theme: %v", err)
	}
	defaultPlan, err := ResolveThemePlanIn(workspaceDir, filepath.Join(workspaceDir, "default-page"), catalog.KindPage, "", false)
	if err != nil || defaultPlan.ValidatedTheme == nil || defaultPlan.ValidatedTheme.Metadata.Version != "1.0.0" {
		t.Fatalf("user default theme was hijacked by project override: %+v err=%v", defaultPlan, err)
	}
	listWithDefault, err := ListThemes(workspaceDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range listWithDefault {
		if entry.ID == "shared" && entry.Default {
			t.Fatalf("project override should not be marked as global default: %+v", entry)
		}
	}

	externalRoot := filepath.Join(t.TempDir(), "external-page")
	if _, err := ResolveThemePlanIn(workspaceDir, externalRoot, catalog.KindPage, "repo-only", false); err == nil {
		t.Fatal("project-scoped theme leaked to target outside working directory")
	}
	externalSharedPlan, err := ResolveThemePlanIn(workspaceDir, externalRoot, catalog.KindPage, "shared", false)
	if err != nil || externalSharedPlan.ValidatedTheme == nil || externalSharedPlan.ValidatedTheme.Metadata.Version != "1.0.0" {
		t.Fatalf("external target should resolve user scope, not CWD project override: %+v err=%v", externalSharedPlan, err)
	}
	if err := ClearDefaultTheme(); err != nil {
		t.Fatal(err)
	}

	if _, err := SetDefaultThemeIn(workspaceDir, "repo-only"); err == nil || !strings.Contains(err.Error(), "project-scoped") {
		t.Fatalf("expected clear error setting project-only theme as global default, got %v", err)
	}
	if _, err := SetDefaultThemeIn(workspaceDir, "user-only"); err != nil {
		t.Fatalf("SetDefaultThemeIn failed for user theme: %v", err)
	}

	pageRoot := filepath.Join(workspaceDir, "artifact")
	plan, err := ResolveThemePlanIn(workspaceDir, pageRoot, catalog.KindPage, "repo-only", false)
	if err != nil || plan.ValidatedTheme == nil || plan.ValidatedTheme.ID != "repo-only" {
		t.Fatalf("ResolveThemePlanIn failed for project theme: %+v err=%v", plan, err)
	}

	put(t, workspaceDir, ".blueprint/themes/shared/theme.json", `{invalid json`)
	if _, _, err := LoadTheme(workspaceDir, "shared"); err == nil {
		t.Fatal("broken project override silently fell back to user theme")
	}
	report, err := CheckThemes(workspaceDir, "shared")
	if err != nil || report.Pass || len(report.Themes) != 1 || report.Themes[0].Scope != ThemeScopeProject {
		t.Fatalf("broken project override must fail check in project scope: %+v err=%v", report, err)
	}

	source := filepath.Join(t.TempDir(), "kit-local")
	if _, err := Init(source, catalog.KindPage, ThemeMode("light")); err != nil {
		t.Fatal(err)
	}
	installWorkspace := t.TempDir()
	installed, err := InstallProject(installWorkspace, source, false)
	if err != nil {
		t.Fatal(err)
	}
	if installed.Directory != filepath.Join(installWorkspace, ".blueprint", "themes", "kit-local") {
		t.Fatalf("unexpected project install directory: %+v", installed)
	}
	if _, err := os.Stat(filepath.Join(config, "themes", "kit-local")); !os.IsNotExist(err) {
		t.Fatalf("project install should not write to user store: %v", err)
	}

	snapshotArtifact := t.TempDir()
	kitTheme, err := LoadScopedTheme(installWorkspace, "kit-local")
	if err != nil {
		t.Fatal(err)
	}
	ref, err := ApplySnapshot(snapshotArtifact, kitTheme)
	if err != nil {
		t.Fatal(err)
	}
	if err := VerifySnapshot(snapshotArtifact, ref); err != nil {
		t.Fatal(err)
	}
	snapCheck, err := CheckThemes(snapshotArtifact)
	if err != nil || !snapCheck.Pass {
		t.Fatalf("artifact snapshot without .blueprint/themes should pass: %+v err=%v", snapCheck, err)
	}
	put(t, snapshotArtifact, ".blueprint/themes/coexist/THEME.md", "# Coexist\nBeside snapshot.\n")
	if err := RemoveSnapshot(snapshotArtifact); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadScopedTheme(snapshotArtifact, "coexist"); err != nil {
		t.Fatalf("RemoveSnapshot affected .blueprint/themes: %v", err)
	}
}

func TestProjectScopedThemesTrustBoundariesAndLimits(t *testing.T) {
	themeStore(t)
	outside := themeFixture(t, `{}`)

	for _, kind := range []string{"blueprint-dir", "themes-dir", "theme-entry", "theme-file"} {
		t.Run(kind, func(t *testing.T) {
			workspaceDir := t.TempDir()
			put(t, workspaceDir, ".blueprint/themes/local/THEME.md", "# Local\nText.\n")
			target, link := outside, ""
			switch kind {
			case "blueprint-dir":
				link = filepath.Join(workspaceDir, ".blueprint")
			case "themes-dir":
				link = filepath.Join(workspaceDir, ".blueprint", "themes")
			case "theme-entry":
				link = filepath.Join(workspaceDir, ".blueprint", "themes", "local")
			case "theme-file":
				target = filepath.Join(outside, "THEME.md")
				link = filepath.Join(workspaceDir, ".blueprint", "themes", "local", "THEME.md")
			}
			if err := os.RemoveAll(link); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			if _, _, err := LoadTheme(workspaceDir, "local"); err == nil {
				t.Fatalf("symlink %s accepted by LoadTheme", kind)
			}
			if report, err := CheckThemes(workspaceDir); err == nil && report.Pass {
				t.Fatalf("symlink %s passed CheckThemes", kind)
			}
		})
	}

	manyDir := t.TempDir()
	put(t, manyDir, ".blueprint/themes/too-many/THEME.md", "# Too Many\nText.\n")
	for i := 0; i < maxThemeFiles; i++ {
		put(t, manyDir, fmt.Sprintf(".blueprint/themes/too-many/assets/f%02d.svg", i), "<svg/>")
	}
	if _, _, err := LoadTheme(manyDir, "too-many"); err == nil {
		t.Fatal("theme exceeding file count limit was accepted")
	}

	largeDir := t.TempDir()
	put(t, largeDir, ".blueprint/themes/too-big/THEME.md", "# Too Big\nText.\n")
	bigFile := filepath.Join(largeDir, ".blueprint", "themes", "too-big", "assets", "big.png")
	if err := os.MkdirAll(filepath.Dir(bigFile), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bigFile, bytes.Repeat([]byte{'a'}, maxThemeBytes+1), 0600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadTheme(largeDir, "too-big"); err == nil {
		t.Fatal("theme exceeding byte limit was accepted")
	}

	deepDir := t.TempDir()
	put(t, deepDir, ".blueprint/themes/too-deep/THEME.md", "# Too Deep\nText.\n")
	nested := filepath.Join(deepDir, ".blueprint", "themes", "too-deep", "assets")
	for i := 0; i <= maxThemeDepth; i++ {
		nested = filepath.Join(nested, fmt.Sprintf("d%d", i))
	}
	if err := os.MkdirAll(nested, 0755); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadTheme(deepDir, "too-deep"); err == nil {
		t.Fatal("theme exceeding directory depth limit was accepted")
	}

	wideDir := t.TempDir()
	put(t, wideDir, ".blueprint/themes/too-wide/THEME.md", "# Too Wide\nText.\n")
	for i := 0; i <= maxThemeDirs; i++ {
		if err := os.MkdirAll(filepath.Join(wideDir, ".blueprint", "themes", "too-wide", "assets", fmt.Sprintf("dir-%02d", i)), 0755); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := LoadTheme(wideDir, "too-wide"); err == nil {
		t.Fatal("theme exceeding directory count limit was accepted")
	}
}
