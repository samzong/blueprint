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
