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
		c.run(t, true, "theme", "init", dir, "--mode", mode)
		c.run(t, true, "theme", "check", dir)
	}
	c.run(t, false, "theme", "init", "bad-mode", "--mode", "auto")
	c.run(t, false, "theme", "init", "bad-kind", "--kind", "page")
	c.run(t, true, "theme", "init", filepath.Join(c.root, "config/themes/calm"), "--mode", "both")
	put(t, c.root, "config/themes/calm/assets/theme.js", "document.documentElement.dataset.themeKit = 'loaded';")
	put(t, c.root, "config/themes/calm/assets/old.svg", "<svg/>")
	var list []struct{ ID, Version, Description string }
	requireJSON(t, c.run(t, true, "theme", "list", "--json"), &list)
	if len(list) != 2 || list[0].Version != "0.1.0" || list[0].Description == "" {
		t.Fatalf("missing metadata: %+v", list)
	}
	c.run(t, true, "theme", "use", "calm")
	c.run(t, true, "init", "page")
	c.run(t, true, "check", "page")
	page := filepath.Join(c.root, "page")
	if _, err := os.Lstat(filepath.Join(page, ".blueprint")); !os.IsNotExist(err) {
		t.Fatal("new Artifact contains a Theme snapshot directory")
	}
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
			if !strings.Contains(out, file) || read(t, page, ".blueprint.json") != beforeManifest {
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

func TestThemeLibraryMigration(t *testing.T) {
	for _, variant := range []string{"clean", "no-digests", "modified", "extra-file", "empty-parent", "no-public-assets"} {
		t.Run(variant, func(t *testing.T) {
			c := isolated(t)
			source := filepath.Join(c.root, "config/themes/calm")
			c.run(t, true, "theme", "init", source)
			c.run(t, true, "init", "page", "--theme", "calm")
			page := filepath.Join(c.root, "page")
			if err := os.CopyFS(filepath.Join(page, ".blueprint/theme"), os.DirFS(source)); err != nil {
				t.Fatal(err)
			}
			var manifest map[string]any
			requireJSON(t, read(t, page, ".blueprint.json"), &manifest)
			ref := manifest["theme"].(map[string]any)
			delete(ref, "source")
			if variant == "no-digests" || variant == "no-public-assets" {
				delete(ref, "assets")
			}
			data, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			put(t, page, ".blueprint.json", string(data))
			if variant != "empty-parent" {
				put(t, page, ".blueprint/themes/keep/THEME.md", "# Keep\nProject library.\n")
			}
			if variant == "modified" {
				put(t, page, ".blueprint/theme/THEME.md", "# Local\nKeep the author changes.\n")
			}
			if variant == "extra-file" {
				put(t, page, ".blueprint/theme/notes.txt", "Keep the author notes.")
			}
			beforeHTML := read(t, page, "index.html")
			beforeCSS := read(t, page, "assets/theme/theme.css")
			c.run(t, true, "check", "page")
			if variant == "no-public-assets" {
				if err := os.RemoveAll(filepath.Join(page, "assets/theme")); err != nil {
					t.Fatal(err)
				}
			}
			clean := variant != "modified" && variant != "extra-file"
			c.run(t, clean, "theme", "sync", "page")
			if read(t, page, "index.html") != beforeHTML || read(t, page, "assets/theme/theme.css") != beforeCSS {
				t.Fatal("migration changed authored HTML or unchanged Theme resources")
			}
			if clean {
				if _, err := os.Lstat(filepath.Join(page, ".blueprint/theme")); !os.IsNotExist(err) {
					t.Fatal("legacy Theme snapshot remains")
				}
				if variant == "empty-parent" {
					if _, err := os.Lstat(filepath.Join(page, ".blueprint")); !os.IsNotExist(err) {
						t.Fatal("empty metadata directory remains")
					}
				}
				c.run(t, true, "theme", "sync", "page")
			} else if read(t, page, ".blueprint.json") != string(data) {
				t.Fatal("conflicted migration changed the manifest")
			}
			if variant != "empty-parent" && read(t, page, ".blueprint/themes/keep/THEME.md") != "# Keep\nProject library.\n" {
				t.Fatal("migration changed the project Theme library")
			}
			if variant == "modified" && read(t, page, ".blueprint/theme/THEME.md") != "# Local\nKeep the author changes.\n" {
				t.Fatal("migration lost the author changes")
			}
			if variant == "extra-file" && read(t, page, ".blueprint/theme/notes.txt") != "Keep the author notes." {
				t.Fatal("migration lost the author notes")
			}
		})
	}
}

func TestThemeSourceStaysPinned(t *testing.T) {
	c := isolated(t)
	c.run(t, true, "theme", "use", "technical-report")
	c.run(t, true, "init", "builtin-page")
	builtinCSS := read(t, c.root, "builtin-page/assets/theme/theme.css")
	userTheme := filepath.Join(c.root, "config/themes/technical-report")
	c.run(t, true, "theme", "init", userTheme)
	c.run(t, true, "init", "user-page", "--theme", "technical-report")
	c.run(t, true, "theme", "install", userTheme, "--project")
	projectTheme := filepath.Join(c.root, ".blueprint/themes/technical-report")
	put(t, projectTheme, "theme.json", strings.ReplaceAll(read(t, projectTheme, "theme.json"), "0.1.0", "2.0.0"))
	put(t, userTheme, "theme.json", strings.ReplaceAll(read(t, userTheme, "theme.json"), "0.1.0", "0.2.0"))
	c.run(t, true, "theme", "sync", "builtin-page")
	if read(t, c.root, "builtin-page/assets/theme/theme.css") != builtinCSS {
		t.Fatal("sync replaced the built-in Theme with an installed copy")
	}
	c.run(t, true, "theme", "sync", "user-page")
	var manifest struct {
		Theme struct{ Source, SourceRoot, Version string }
	}
	requireJSON(t, read(t, c.root, "builtin-page/.blueprint.json"), &manifest)
	if manifest.Theme.Source != "builtin" || manifest.Theme.SourceRoot != "" {
		t.Fatalf("unexpected built-in source: %+v", manifest)
	}
	requireJSON(t, read(t, c.root, "user-page/.blueprint.json"), &manifest)
	if manifest.Theme.Source != "user" || manifest.Theme.Version != "0.2.0" {
		t.Fatalf("user Theme source changed: %+v", manifest)
	}
	c.run(t, true, "init", "project-page", "--theme", "technical-report")
	elsewhere := t.TempDir()
	other := cli{root: elsewhere, env: c.env}
	other.run(t, true, "theme", "sync", filepath.Join(c.root, "project-page"))
	requireJSON(t, read(t, c.root, "project-page/.blueprint.json"), &manifest)
	if manifest.Theme.Source != "project" || manifest.Theme.SourceRoot != ".." || manifest.Theme.Version != "2.0.0" {
		t.Fatalf("project Theme source changed: %+v", manifest)
	}
	before := read(t, c.root, "project-page/.blueprint.json")
	if err := os.Rename(projectTheme, filepath.Join(c.root, "removed-project-theme")); err != nil {
		t.Fatal(err)
	}
	other.run(t, false, "theme", "sync", filepath.Join(c.root, "project-page"))
	other.run(t, true, "check", filepath.Join(c.root, "project-page"))
	if read(t, c.root, "project-page/.blueprint.json") != before {
		t.Fatal("missing project Theme fell back to the user library")
	}
	if err := os.Rename(userTheme, filepath.Join(c.root, "removed-user-theme")); err != nil {
		t.Fatal(err)
	}
	c.run(t, false, "theme", "sync", "user-page")
}
