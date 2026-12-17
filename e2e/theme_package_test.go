package e2e_test

import (
	"net/http"
	"net/http/httptest"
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
	if len(listed) != 2 || listed[0].ID != "studio" || !listed[0].Default || !listed[0].Valid {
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
	if len(listed) != 1 || listed[0].ID != "technical-report" {
		t.Fatalf("expected only the built-in Theme after reset: %+v", listed)
	}
}

func TestProjectScopedThemesLifecycle(t *testing.T) {
	c := isolated(t)
	put(t, c.root, "config/themes/global-theme/THEME.md", "# Global Theme\nUser scoped.\n")
	put(t, c.root, "config/themes/shared/THEME.md", "# Shared Global\nUser scoped.\n")
	put(t, c.root, "config/themes/shared/theme.json", `{"version":"1.0.0","description":"Global version"}`)

	c.run(t, true, "theme", "init", "draft-project")
	draft := filepath.Join(c.root, "draft-project")
	put(t, draft, "theme.json", strings.ReplaceAll(read(t, draft, "theme.json"), `"id": "draft-project"`, `"id": "shared"`))
	put(t, draft, "theme.json", strings.ReplaceAll(read(t, draft, "theme.json"), `"version": "0.1.0"`, `"version": "2.0.0"`))
	wantRoot, err := filepath.EvalSymlinks(c.root)
	if err != nil {
		wantRoot = c.root
	}
	var installed struct{ ID, Version, Directory string }
	requireJSON(t, c.run(t, true, "theme", "install", draft, "--project", "--json"), &installed)
	if installed.ID != "shared" || installed.Version != "2.0.0" || installed.Directory != filepath.Join(wantRoot, ".blueprint", "themes", "shared") {
		t.Fatalf("unexpected project install: %+v", installed)
	}

	put(t, c.root, ".blueprint/themes/repo-brand/THEME.md", "# Repo Brand\nProject-only theme.\n")
	put(t, c.root, ".blueprint/themes/repo-brand/theme.json", `{"version":"0.1.0","description":"Repository brand","mode":"light","palettes":{"light":{"surfaces":{"bg":"#ffffff"},"text":{"fg":"#111111"},"marks":{"accent":"#003399"}}}}`)
	put(t, c.root, ".blueprint/themes/repo-brand/assets/theme.css", "@layer theme {:where(:root){--bg:#ffffff;--fg:#111111;--accent:#003399;}}\n")

	var listed []struct {
		ID      string `json:"id"`
		Scope   string `json:"scope"`
		Version string `json:"version"`
		Valid   bool   `json:"valid"`
	}
	requireJSON(t, c.run(t, true, "theme", "list", "--json"), &listed)
	byID := map[string]struct {
		ID      string `json:"id"`
		Scope   string `json:"scope"`
		Version string `json:"version"`
		Valid   bool   `json:"valid"`
	}{}
	for _, entry := range listed {
		byID[entry.ID] = entry
	}
	if len(listed) != 4 || byID["technical-report"].Scope != "builtin" || byID["global-theme"].Scope != "user" || byID["repo-brand"].Scope != "project" || byID["shared"].Scope != "project" || byID["shared"].Version != "2.0.0" {
		t.Fatalf("unexpected scoped list: %+v", listed)
	}

	plainList := c.run(t, true, "theme", "list")
	requireContains(t, plainList, "repo-brand (project)", "shared (project)", "global-theme")

	var checkReport struct {
		Pass   bool `json:"pass"`
		Themes []struct {
			ID    string `json:"id"`
			Scope string `json:"scope"`
			Valid bool   `json:"valid"`
		} `json:"themes"`
	}
	requireJSON(t, c.run(t, true, "theme", "check", "--json"), &checkReport)
	if !checkReport.Pass || len(checkReport.Themes) != 4 {
		t.Fatalf("unexpected scoped check: %+v", checkReport)
	}
	requireJSON(t, c.run(t, true, "theme", "check", "repo-brand", "--json"), &checkReport)
	if !checkReport.Pass || len(checkReport.Themes) != 1 || checkReport.Themes[0].Scope != "project" {
		t.Fatalf("unexpected bare project theme check: %+v", checkReport)
	}
	requireJSON(t, c.run(t, true, "theme", "check", ".blueprint/themes/repo-brand", "--json"), &checkReport)
	if !checkReport.Pass || len(checkReport.Themes) != 1 || checkReport.Themes[0].Scope != "project" {
		t.Fatalf("unexpected path project theme check: %+v", checkReport)
	}
	c.run(t, false, "theme", "check", ".blueprint/themes/global-theme")

	externalPage := filepath.Join(t.TempDir(), "external-page")
	c.run(t, true, "init", externalPage, "--theme", "shared")
	if !strings.Contains(read(t, externalPage, ".blueprint.json"), `"version": "1.0.0"`) {
		t.Fatal("external init should use user scope, not CWD project override")
	}
	c.run(t, true, "theme", "sync", externalPage)
	if !strings.Contains(read(t, externalPage, ".blueprint.json"), `"version": "1.0.0"`) {
		t.Fatal("external sync should not read CWD project override")
	}

	useErr := c.run(t, false, "theme", "use", "repo-brand")
	requireContains(t, useErr, "project-scoped")

	c.run(t, true, "init", "page", "--theme", "repo-brand")
	if !strings.Contains(read(t, c.root, "page/.blueprint.json"), `"id": "repo-brand"`) {
		t.Fatal("project-scoped theme was not applied on init")
	}
	put(t, c.root, ".blueprint/themes/repo-brand/theme.json", strings.ReplaceAll(read(t, c.root, ".blueprint/themes/repo-brand/theme.json"), "0.1.0", "0.2.0"))
	put(t, c.root, ".blueprint/themes/repo-brand/assets/theme.css", read(t, c.root, ".blueprint/themes/repo-brand/assets/theme.css")+"@layer theme {body{line-height:1.65}}\n")
	c.run(t, true, "theme", "sync", "page")
	if !strings.Contains(read(t, c.root, "page/assets/theme/theme.css"), "line-height:1.65") || !strings.Contains(read(t, c.root, "page/.blueprint.json"), "0.2.0") {
		t.Fatal("theme sync did not update from .blueprint/themes")
	}
	c.run(t, true, "check", "page")
}

func TestThemeRemoteURLInstall(t *testing.T) {
	c := isolated(t)
	c.run(t, true, "theme", "init", "remote-pitch")
	source := filepath.Join(c.root, "remote-pitch")
	archivePath := filepath.Join(c.root, "remote-pitch.bptheme")
	c.run(t, true, "theme", "pack", source, "-o", archivePath)
	archiveBytes, err := os.ReadFile(archivePath)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/themes/pitch.bptheme":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(archiveBytes)
		case "/releases/latest/pitch.bptheme":
			http.Redirect(w, r, "/cdn/object-12345?sig=ok", http.StatusFound)
		case "/cdn/object-12345":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(archiveBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	var installed struct{ ID, Version, SHA256, Directory string }
	requireJSON(t, c.run(t, true, "theme", "install", server.URL+"/themes/pitch.bptheme", "--json"), &installed)
	if installed.ID != "remote-pitch" || installed.Version != "0.1.0" || installed.SHA256 == "" || installed.Directory != filepath.Join(c.root, "config", "themes", "remote-pitch") {
		t.Fatalf("unexpected remote user install: %+v", installed)
	}

	wantRoot, err := filepath.EvalSymlinks(c.root)
	if err != nil {
		wantRoot = c.root
	}
	var projectInstalled struct{ ID, Version, SHA256, Directory string }
	requireJSON(t, c.run(t, true, "theme", "install", server.URL+"/releases/latest/pitch.bptheme", "--project", "--json"), &projectInstalled)
	if projectInstalled.ID != "remote-pitch" || projectInstalled.Directory != filepath.Join(wantRoot, ".blueprint", "themes", "remote-pitch") {
		t.Fatalf("unexpected remote project install: %+v", projectInstalled)
	}

	c.run(t, true, "init", "remote-page", "--theme", "remote-pitch")
	c.run(t, true, "check", "remote-page")

	insecureErr := c.run(t, false, "theme", "install", "http://example.com/themes/pitch.bptheme")
	requireContains(t, insecureErr, "https://")

	notFoundErr := c.run(t, false, "theme", "install", server.URL+"/themes/missing.bptheme")
	requireContains(t, notFoundErr, "404")
}
