package themes

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
)

func TestConfigurableThemesDirectory(t *testing.T) {
	config := themeStore(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	info, err := ResolveThemesDirInfo()
	if err != nil {
		t.Fatal(err)
	}
	if info.Source != ThemeDirSourceDefault || info.Directory != filepath.Join(config, "themes") || info.Configured != "" {
		t.Fatalf("unexpected default themes dir: %+v", info)
	}

	custom := filepath.Join(t.TempDir(), "nested", "my-themes")
	saved, err := SetThemesDir(custom)
	if err != nil || saved != custom {
		t.Fatalf("SetThemesDir failed: saved=%q err=%v", saved, err)
	}
	if _, err := os.Stat(UserConfigFile()); err != nil {
		t.Fatalf("config.json missing in config root: %v", err)
	}
	info, err = ResolveThemesDirInfo()
	if err != nil || info.Source != ThemeDirSourceConfig || info.Directory != custom || info.Configured != custom {
		t.Fatalf("unexpected configured themes dir: %+v err=%v", info, err)
	}
	list, err := ListUserThemes()
	if err != nil || len(list) != 0 {
		t.Fatalf("missing custom dir should list empty cleanly: %v %+v", err, list)
	}

	source := filepath.Join(t.TempDir(), "calm")
	if _, err := Init(source, "", ThemeMode("light")); err != nil {
		t.Fatal(err)
	}
	installed, err := Install(source, false)
	if err != nil {
		t.Fatal(err)
	}
	if installed.Directory != filepath.Join(custom, "calm") {
		t.Fatalf("installed into wrong dir: %+v", installed)
	}
	if _, err := os.Stat(filepath.Join(config, "themes")); !os.IsNotExist(err) {
		t.Fatalf("default themes dir should remain untouched: %v", err)
	}
	if _, err := SetDefaultTheme("calm"); err != nil {
		t.Fatal(err)
	}
	cfg, err := ReadUserConfig()
	if err != nil || cfg.ThemesDir != custom || cfg.Defaults == nil || cfg.Defaults.HTML != "calm" {
		t.Fatalf("config did not preserve both themesDir and defaults: %+v err=%v", cfg, err)
	}
	plan, err := ResolveThemePlan(t.TempDir(), catalog.KindPage, "", false)
	if err != nil || plan.ValidatedTheme == nil || plan.ValidatedTheme.ID != "calm" {
		t.Fatalf("plan resolution from custom dir failed: %+v err=%v", plan, err)
	}
	list, err = ListUserThemes()
	if err != nil || len(list) != 1 || list[0].ID != "calm" || !list[0].Default || !list[0].Valid {
		t.Fatalf("list from custom dir failed: %+v err=%v", list, err)
	}

	envDir := filepath.Join(t.TempDir(), "env-themes")
	put(t, envDir, "envonly/THEME.md", "# Env Only\nTemporary override.\n")
	t.Setenv("BLUEPRINT_THEMES_DIR", envDir)
	info, err = ResolveThemesDirInfo()
	if err != nil || info.Source != ThemeDirSourceEnv || info.Directory != envDir || info.Configured != custom {
		t.Fatalf("unexpected env override info: %+v err=%v", info, err)
	}
	list, err = ListUserThemes()
	if err != nil || len(list) != 1 || list[0].ID != "envonly" {
		t.Fatalf("env override did not shadow config dir: %+v err=%v", list, err)
	}
	t.Setenv("BLUEPRINT_THEMES_DIR", "")

	put(t, config, "config.json", "{\"themesDir\":\"~/portable-themes\"}\n")
	put(t, home, "portable-themes/home-theme/THEME.md", "# Home Theme\nReadable.\n")
	info, err = ResolveThemesDirInfo()
	if err != nil || info.Source != ThemeDirSourceConfig || info.Directory != filepath.Join(home, "portable-themes") {
		t.Fatalf("tilde expansion failed: %+v err=%v", info, err)
	}
	if _, err := SetDefaultTheme("home-theme"); err != nil {
		t.Fatal(err)
	}
	cfg, err = ReadUserConfig()
	if err != nil || cfg.ThemesDir != "~/portable-themes" || cfg.Defaults == nil || cfg.Defaults.HTML != "home-theme" {
		t.Fatalf("SetDefaultTheme should preserve tilde themesDir: %+v err=%v", cfg, err)
	}

	if err := ClearThemesDir(); err != nil {
		t.Fatal(err)
	}
	cfg, err = ReadUserConfig()
	if err != nil || cfg.ThemesDir != "" || cfg.Defaults == nil || cfg.Defaults.HTML != "home-theme" {
		t.Fatalf("ClearThemesDir should clear only themesDir: %+v err=%v", cfg, err)
	}
	info, err = ResolveThemesDirInfo()
	if err != nil || info.Source != ThemeDirSourceDefault || info.Directory != filepath.Join(config, "themes") {
		t.Fatalf("expected default after clear: %+v err=%v", info, err)
	}

	for _, raw := range []string{
		`{"themesDir":null}`,
		`{"themesDir":""}`,
		`{"themesDir":"   "}`,
		`{"themesDir":"relative/themes"}`,
		`{"themesDir":"./themes"}`,
		`{"themesDir":"~other/themes"}`,
		`{"themesDir":"~"}`,
		`{"themesDir":123}`,
		`{"ThemesDir":"/tmp"}`,
		`{"ThemesDir":null}`,
	} {
		put(t, config, "config.json", raw)
		if _, err := ReadUserConfig(); err == nil {
			t.Errorf("invalid themesDir config accepted: %s", raw)
		}
	}
	put(t, config, "config.json", `{"themesDir":"./relative-oops","defaults":{"html":"home-theme"}}`)
	if err := ClearThemesDir(); err != nil {
		t.Fatalf("ClearThemesDir should recover from invalid themesDir string: %v", err)
	}
	cfg, err = ReadUserConfig()
	if err != nil || cfg.ThemesDir != "" || cfg.Defaults == nil || cfg.Defaults.HTML != "home-theme" {
		t.Fatalf("recovery clear failed: %+v err=%v", cfg, err)
	}

	for _, bad := range []string{
		filepath.VolumeName(config) + string(filepath.Separator),
		config,
		home,
		os.TempDir(),
		filepath.Join(home, "Desktop"),
		filepath.Join(home, "Documents"),
		filepath.Join(home, "Downloads"),
	} {
		if _, err := SetThemesDir(bad); err == nil {
			t.Errorf("unsafe themes dir accepted: %s", bad)
		}
	}
	if err := os.MkdirAll(filepath.Join(home, "Downloads"), 0755); err != nil {
		t.Fatal(err)
	}
	if infoUpper, err1 := os.Stat(filepath.Join(home, "Downloads")); err1 == nil {
		if infoLower, err2 := os.Stat(filepath.Join(home, "downloads")); err2 == nil && os.SameFile(infoUpper, infoLower) {
			if _, err := SetThemesDir(filepath.Join(home, "downloads")); err == nil {
				t.Fatal("case-variant Downloads directory accepted on case-insensitive filesystem")
			}
		}
	}
	missingConfig := filepath.Join(t.TempDir(), "not-created-yet")
	t.Setenv("BLUEPRINT_CONFIG_DIR", missingConfig)
	if resolvedParent, err := filepath.EvalSymlinks(filepath.Dir(missingConfig)); err == nil {
		aliasConfig := filepath.Join(resolvedParent, filepath.Base(missingConfig))
		if _, err := SetThemesDir(aliasConfig); err == nil {
			t.Fatalf("symlink-aliased nonexistent ConfigRootDir accepted: %s vs %s", aliasConfig, missingConfig)
		}
	}
	t.Setenv("BLUEPRINT_CONFIG_DIR", config)

	regularFile := filepath.Join(t.TempDir(), "file.txt")
	if err := os.WriteFile(regularFile, []byte("x"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := SetThemesDir(regularFile); err == nil {
		t.Fatal("regular file accepted as themes dir")
	}
	if _, err := SetThemesDir(filepath.Join(regularFile, "child")); err == nil {
		t.Fatal("child of regular file accepted as themes dir")
	}

	outside := t.TempDir()
	put(t, outside, "calm/THEME.md", "# Calm\nOutside.\n")
	linkedLeaf := filepath.Join(t.TempDir(), "linked-themes")
	if err := os.Symlink(outside, linkedLeaf); err != nil {
		t.Fatal(err)
	}
	if _, err := SetThemesDir(linkedLeaf); err == nil {
		t.Fatal("symlink leaf accepted by SetThemesDir")
	}
	if _, err := SetThemesDir(filepath.Join(linkedLeaf, "missing-child")); err == nil {
		t.Fatal("child under symlink ancestor accepted by SetThemesDir")
	}
	t.Setenv("BLUEPRINT_THEMES_DIR", linkedLeaf)
	if _, err := LoadTrustedTheme("calm"); err == nil {
		t.Fatal("symlink custom themes dir accepted by LoadTrustedTheme")
	}
	if report, err := CheckUserThemes(); err == nil && report.Pass {
		t.Fatal("symlink custom themes dir accepted by CheckUserThemes")
	}
	if _, err := Install(source, true); err == nil {
		t.Fatal("symlink custom themes dir accepted by Install")
	}
	t.Setenv("BLUEPRINT_THEMES_DIR", filepath.Join(linkedLeaf, "missing-child"))
	if _, err := Install(source, true); err == nil {
		t.Fatal("missing child under symlink ancestor accepted by Install")
	}
}
