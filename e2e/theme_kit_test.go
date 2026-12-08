package e2e_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThemeKitLifecycle(t *testing.T) {
	c := isolated(t)
	c.run(t, true, "theme", "init", "calm", "--mode", "both")
	c.run(t, true, "theme", "check", "calm", "--json")
	c.run(t, false, "theme", "init", "calm")
	for _, mode := range []string{"light", "dark", "both"} {
		dir := filepath.Join(c.root, mode)
		c.run(t, true, "theme", "init", dir, "--mode", mode, "--kind", "page")
		c.run(t, true, "theme", "check", dir)
	}
	c.run(t, false, "theme", "init", "bad-mode", "--mode", "auto")
	c.run(t, false, "theme", "init", "bad-kind", "--kind", "unknown")
	c.run(t, true, "theme", "init", filepath.Join(c.root, "config/themes/calm"), "--mode", "both")
	put(t, c.root, "config/themes/calm/assets/theme.js", "document.documentElement.dataset.themeKit = 'loaded';")
	put(t, c.root, "config/themes/calm/assets/old.svg", "<svg/>")
	var list []struct{ ID, Version, Description string }
	requireJSON(t, c.run(t, true, "theme", "list", "--json"), &list)
	if len(list) != 1 || list[0].Version != "0.1.0" || list[0].Description == "" {
		t.Fatalf("missing metadata: %+v", list)
	}
	c.run(t, true, "theme", "use", "calm")
	c.run(t, true, "init", "page")
	c.run(t, true, "check", "page")
	page := filepath.Join(c.root, "page")
	originalHTML := read(t, page, "index.html")
	cssLink, customLink := strings.Index(originalHTML, "./assets/theme/theme.css"), strings.Index(originalHTML, "./assets/custom.css")
	if cssLink < 0 || customLink <= cssLink || !strings.Contains(originalHTML, `<script src="./assets/theme/theme.js" defer></script>`) {
		t.Fatal("Theme links or browser script missing")
	}
	custom := ":root {--bp-bg: #abcdef;}"
	put(t, page, "assets/custom.css", custom)
	put(t, c.root, "config/themes/calm/theme.json", strings.ReplaceAll(read(t, c.root, "config/themes/calm/theme.json"), "0.1.0", "0.2.0"))
	if err := os.Remove(filepath.Join(c.root, "config/themes/calm/assets/old.svg")); err != nil {
		t.Fatal(err)
	}
	put(t, c.root, "config/themes/calm/assets/new.svg", "<svg/>")
	put(t, c.root, "config/themes/calm/assets/theme.css", read(t, c.root, "config/themes/calm/assets/theme.css")+"\n@layer theme { .calm-kit-marker { background-image: url(\"./new.svg\"); } }\n")
	c.run(t, true, "theme", "sync", "page")
	var manifest struct {
		Theme struct {
			Version string
			Assets  map[string]string
		}
	}
	if err := json.Unmarshal([]byte(read(t, page, ".blueprint.json")), &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Theme.Version != "0.2.0" || manifest.Theme.Assets["assets/theme/new.svg"] == "" {
		t.Fatalf("manifest did not update: %+v", manifest)
	}
	if _, err := os.Stat(filepath.Join(page, "assets/theme/old.svg")); !os.IsNotExist(err) {
		t.Fatal("old managed file remains")
	}
	if read(t, page, "index.html") != originalHTML || read(t, page, "assets/custom.css") != custom {
		t.Fatal("sync changed project-owned files")
	}
	for _, kind := range []string{"slides", "docs"} {
		c.run(t, true, "init", kind, "--"+kind, "--theme", "calm")
		put(t, c.root, kind+"/assets/theme/authored.svg", "<svg/>")
		c.run(t, true, "theme", "sync", kind)
		if read(t, c.root, kind+"/assets/theme/authored.svg") != "<svg/>" {
			t.Fatal("snapshot-only sync changed project-owned assets")
		}
		c.run(t, true, "build", kind)
		built := read(t, c.root, kind+"/index.html")
		for _, want := range []string{
			"@layer blueprint-runtime, theme;",
			".calm-kit-marker",
			"data:image/svg+xml;base64,",
			"document.documentElement.dataset.themeKit = 'loaded';",
		} {
			if !strings.Contains(built, want) {
				t.Fatalf("%s built HTML missing %q", kind, want)
			}
		}
		c.run(t, true, "check", kind)
	}
	c.run(t, true, "init", "bare", "--no-theme")
	c.run(t, true, "check", "bare")
	c.run(t, false, "theme", "sync", "bare")
	put(t, c.root, "bare/assets/theme/site.css", "body{color:navy}")
	c.run(t, true, "init", "bare", "--no-theme")
	if read(t, c.root, "bare/assets/theme/site.css") != "body{color:navy}" {
		t.Fatal("unthemed init changed project-owned assets")
	}
	if strings.Contains(read(t, c.root, "bare/index.html"), "assets/custom.css") {
		t.Fatal("unthemed scaffold includes Theme files")
	}
	adopted := filepath.Join(c.root, "adopted")
	put(t, adopted, "index.html", originalHTML)
	put(t, adopted, "assets/custom.css", custom)
	c.run(t, true, "init", adopted, "--theme", "calm")
	if read(t, adopted, "index.html") != originalHTML || read(t, adopted, "assets/custom.css") != custom {
		t.Fatal("adoption changed project-owned files")
	}
	c.run(t, true, "init", "page", "--no-theme")
	if read(t, page, "index.html") != originalHTML || read(t, page, "assets/custom.css") != custom {
		t.Fatal("no-theme changed project-owned files")
	}
}

func TestThemeSyncConflictClosure(t *testing.T) {
	for _, mutation := range []string{"edit", "delete", "symlink", "untracked"} {
		t.Run(mutation, func(t *testing.T) {
			c := isolated(t)
			c.run(t, true, "theme", "init", filepath.Join(c.root, "config/themes/calm"))
			c.run(t, true, "init", "page", "--theme", "calm")
			page := filepath.Join(c.root, "page")
			beforeManifest := read(t, page, ".blueprint.json")
			beforeSnapshot := read(t, page, ".blueprint/theme/theme.json")
			file := "assets/theme/theme.css"
			switch mutation {
			case "edit":
				put(t, page, file, "body{color:red}")
			case "delete", "symlink":
				if err := os.Remove(filepath.Join(page, file)); err != nil {
					t.Fatal(err)
				}
				if mutation == "symlink" {
					if err := os.Symlink(filepath.Join(c.root, "config/themes/calm/assets/theme.css"), filepath.Join(page, file)); err != nil {
						t.Fatal(err)
					}
				}
			case "untracked":
				file = "assets/theme/local.css"
				put(t, page, file, "body{color:red}")
			}
			out := c.run(t, false, "theme", "sync", "page")
			if !strings.Contains(out, file) || read(t, page, ".blueprint.json") != beforeManifest || read(t, page, ".blueprint/theme/theme.json") != beforeSnapshot {
				t.Fatal("conflict did not fail closed")
			}
			if mutation == "edit" || mutation == "untracked" {
				if read(t, page, file) != "body{color:red}" {
					t.Fatal("sync lost custom edits")
				}
			}
		})
	}
}

func TestThemeSyncPreservesLegacyCredentials(t *testing.T) {
	c := isolated(t)
	c.run(t, true, "theme", "init", filepath.Join(c.root, "config/themes/calm"))
	c.run(t, true, "init", "page", "--theme", "calm")
	page := filepath.Join(c.root, "page")
	var manifest map[string]any
	if err := json.Unmarshal([]byte(read(t, page, ".blueprint.json")), &manifest); err != nil {
		t.Fatal(err)
	}
	manifest["deployment"] = map[string]any{
		"provider": "cloudflare-workers", "account": "example", "workerName": "example", "url": "https://example.workers.dev",
		"credentials": map[string]string{"username": "viewer", "password": "example"},
	}
	data, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	put(t, page, ".blueprint.json", string(data))
	beforeCSS := read(t, page, "assets/theme/theme.css")
	c.run(t, false, "theme", "sync", "page")
	if read(t, page, ".blueprint.json") != string(data) || read(t, page, "assets/theme/theme.css") != beforeCSS {
		t.Fatal("sync changed a project before legacy credential migration")
	}
}
