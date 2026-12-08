package e2e_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThemePackageLifecycle(t *testing.T) {
	c := isolated(t)
	c.run(t, true, "theme", "init", "pitch")
	source := filepath.Join(c.root, "pitch")
	put(t, source, "scripts/dev.sh", "exit 1")
	put(t, source, "examples/demo.html", "<p>Demo</p>")
	c.run(t, true, "theme", "check", source)
	c.run(t, true, "theme", "pack", source, "-o", filepath.Join(c.root, "first.bptheme"), "--json")
	c.run(t, true, "theme", "pack", source, "--output", filepath.Join(source, "second.bptheme"))
	if read(t, c.root, "first.bptheme") != read(t, source, "second.bptheme") {
		t.Fatal("packages differ")
	}
	renamed := filepath.Join(c.root, "my theme (1).bptheme")
	if err := os.Rename(filepath.Join(c.root, "first.bptheme"), renamed); err != nil {
		t.Fatal(err)
	}
	var installed struct{ ID, Version, SHA256, Directory string }
	requireJSON(t, c.run(t, true, "theme", "install", renamed, "--json"), &installed)
	if installed.ID != "pitch" || installed.Version != "0.1.0" || installed.SHA256 == "" || installed.Directory != filepath.Join(c.root, "config/themes/pitch") {
		t.Fatalf("wrong installation: %+v", installed)
	}
	c.run(t, false, "theme", "install", source)
	c.run(t, true, "init", "page", "--theme", "pitch")
	put(t, source, "assets/theme.css", read(t, source, "assets/theme.css")+"\n@layer theme {body{font-weight:500}}\n")
	put(t, source, "theme.json", strings.ReplaceAll(read(t, source, "theme.json"), "0.1.0", "0.2.0"))
	c.run(t, true, "theme", "install", source, "--force")
	c.run(t, true, "theme", "sync", "page")
	if !strings.Contains(read(t, c.root, "page/assets/theme/theme.css"), "font-weight:500") || !strings.Contains(read(t, c.root, "page/.blueprint.json"), "0.2.0") {
		t.Fatal("sync did not apply installed update")
	}
	c.run(t, true, "check", "page")
}

func TestCustomThemesDirectoryLifecycle(t *testing.T) {
	c := isolated(t)
	var dirInfo struct {
		Directory  string `json:"directory"`
		Source     string `json:"source"`
		Configured string `json:"configured"`
	}
	requireJSON(t, c.run(t, true, "theme", "dir", "--json"), &dirInfo)
	if dirInfo.Source != "default" || dirInfo.Directory != filepath.Join(c.root, "config", "themes") || dirInfo.Configured != "" {
		t.Fatalf("unexpected default theme dir: %+v", dirInfo)
	}
	if got := strings.TrimSpace(c.run(t, true, "theme", "dir")); got != filepath.Join(c.root, "config", "themes") {
		t.Fatalf("unexpected plain theme dir: %q", got)
	}

	custom := filepath.Join(c.root, "shared-themes")
	requireJSON(t, c.run(t, true, "theme", "dir", custom, "--json"), &dirInfo)
	if dirInfo.Source != "config" || dirInfo.Directory != custom || dirInfo.Configured != custom {
		t.Fatalf("unexpected configured theme dir: %+v", dirInfo)
	}

	c.run(t, true, "theme", "init", "studio")
	source := filepath.Join(c.root, "studio")
	var installed struct{ ID, Version, SHA256, Directory string }
	requireJSON(t, c.run(t, true, "theme", "install", source, "--json"), &installed)
	if installed.ID != "studio" || installed.Directory != filepath.Join(custom, "studio") {
		t.Fatalf("installed into wrong dir: %+v", installed)
	}
	if _, err := os.Stat(filepath.Join(c.root, "config", "themes")); !os.IsNotExist(err) {
		t.Fatalf("default themes dir should remain absent: %v", err)
	}

	c.run(t, true, "theme", "check", "studio")
	c.run(t, true, "theme", "use", "studio")
	var listed []struct {
		ID      string `json:"id"`
		Default bool   `json:"default"`
		Valid   bool   `json:"valid"`
	}
	requireJSON(t, c.run(t, true, "theme", "list", "--json"), &listed)
	if len(listed) != 1 || listed[0].ID != "studio" || !listed[0].Default || !listed[0].Valid {
		t.Fatalf("unexpected theme list: %+v", listed)
	}

	c.run(t, true, "init", "page")
	if !strings.Contains(read(t, c.root, "page/.blueprint.json"), `"id": "studio"`) {
		t.Fatal("default theme from custom dir was not applied on init")
	}

	put(t, source, "assets/theme.css", read(t, source, "assets/theme.css")+"\n@layer theme {body{letter-spacing:0.01em}}\n")
	put(t, source, "theme.json", strings.ReplaceAll(read(t, source, "theme.json"), "0.1.0", "0.2.0"))
	c.run(t, true, "theme", "install", source, "--force")
	c.run(t, true, "theme", "sync", "page")
	if !strings.Contains(read(t, c.root, "page/assets/theme/theme.css"), "letter-spacing:0.01em") {
		t.Fatal("theme sync did not read updated custom dir")
	}
	c.run(t, true, "check", "page")

	c.run(t, false, "theme", "dir", "--clear", custom)
	var resetInfo struct {
		Directory  string `json:"directory"`
		Source     string `json:"source"`
		Configured string `json:"configured"`
	}
	requireJSON(t, c.run(t, true, "theme", "dir", "--clear", "--json"), &resetInfo)
	if resetInfo.Source != "default" || resetInfo.Directory != filepath.Join(c.root, "config", "themes") || resetInfo.Configured != "" {
		t.Fatalf("unexpected reset theme dir: %+v", resetInfo)
	}
	requireJSON(t, c.run(t, true, "theme", "list", "--json"), &listed)
	if len(listed) != 0 {
		t.Fatalf("expected empty default store after reset: %+v", listed)
	}
}
