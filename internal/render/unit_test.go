package render

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/themes"
)

func TestDiscoverBrowserRejectsOpenersAndHonorsNoBrowser(t *testing.T) {
	if _, err := DiscoverBrowser(func(k string) string {
		if k == "BLUEPRINT_NO_BROWSER" {
			return "1"
		}
		return ""
	}); err == nil {
		t.Fatal("expected error when BLUEPRINT_NO_BROWSER=1")
	}

	if _, err := DiscoverBrowser(func(k string) string {
		if k == "BLUEPRINT_BROWSER" {
			return "open"
		}
		return ""
	}); err == nil {
		t.Fatal("expected system opener to be rejected")
	}

	if _, err := DiscoverBrowser(func(k string) string {
		if k == "BLUEPRINT_BROWSER" {
			return "ego-browser"
		}
		return ""
	}); err == nil || !strings.Contains(err.Error(), "automation CLI") {
		t.Fatalf("expected automation CLI rejection for bare ego-browser, got %v", err)
	}

	stubDir := t.TempDir()
	wrapperStub := filepath.Join(stubDir, "ego-browser")
	if err := os.WriteFile(wrapperStub, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := DiscoverBrowser(func(k string) string {
		if k == "BLUEPRINT_BROWSER" {
			return wrapperStub
		}
		return ""
	}); err == nil || !strings.Contains(err.Error(), "automation CLI") {
		t.Fatalf("expected automation CLI rejection for ego-browser path, got %v", err)
	}

	if _, err := DiscoverBrowser(func(k string) string {
		if k == "BLUEPRINT_BROWSER" {
			return "/nonexistent/path/to/chrome"
		}
		return ""
	}); err == nil {
		t.Fatal("expected missing explicit browser path to fail")
	}
}

func TestResolveBrowserAppBundleAndConfigPriority(t *testing.T) {
	root := t.TempDir()
	cfgDir := filepath.Join(root, "cfg")
	themesDir := filepath.Join(root, "my-themes")
	if err := os.MkdirAll(themesDir, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BLUEPRINT_CONFIG_DIR", cfgDir)

	directApp := filepath.Join(root, "ego lite.app")
	directBin := filepath.Join(directApp, "Contents", "MacOS", "ego lite")
	if err := os.MkdirAll(filepath.Dir(directBin), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(directBin, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}

	plistApp := filepath.Join(root, "CustomBrowser.app")
	plistBin := filepath.Join(plistApp, "Contents", "MacOS", "custom-engine")
	if err := os.MkdirAll(filepath.Dir(plistBin), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(plistBin, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}
	plistXML := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>custom-engine</string></dict></plist>`
	if err := os.WriteFile(filepath.Join(plistApp, "Contents", "Info.plist"), []byte(plistXML), 0644); err != nil {
		t.Fatal(err)
	}

	gotDirect, err := ValidateBrowserPath(directApp, root)
	if err != nil || gotDirect != directBin {
		t.Fatalf("expected direct .app unwrap to %q, got %q err=%v", directBin, gotDirect, err)
	}
	gotPlist, err := ValidateBrowserPath(plistApp, root)
	if err != nil || gotPlist != plistBin {
		t.Fatalf("expected Info.plist .app unwrap to %q, got %q err=%v", plistBin, gotPlist, err)
	}

	if _, err := themes.SetThemesDir(themesDir); err != nil {
		t.Fatal(err)
	}
	if err := themes.SetConfiguredBrowser(directBin); err != nil {
		t.Fatal(err)
	}

	fromCfg := ResolveBrowserInfo(func(k string) string {
		if k == "BLUEPRINT_CONFIG_DIR" {
			return cfgDir
		}
		return ""
	})
	if !fromCfg.Available || fromCfg.Source != BrowserSourceConfig || fromCfg.Browser != directBin || fromCfg.Configured != directBin {
		t.Fatalf("expected config browser %q, got %+v", directBin, fromCfg)
	}

	fromEnv := ResolveBrowserInfo(func(k string) string {
		switch k {
		case "BLUEPRINT_CONFIG_DIR":
			return cfgDir
		case "BLUEPRINT_BROWSER":
			return plistApp
		default:
			return ""
		}
	})
	if !fromEnv.Available || fromEnv.Source != BrowserSourceEnv || fromEnv.Browser != plistBin || fromEnv.Configured != directBin {
		t.Fatalf("expected env override %q preserving configured %q, got %+v", plistBin, directBin, fromEnv)
	}

	if err := os.Remove(directBin); err != nil {
		t.Fatal(err)
	}
	brokenCfg := ResolveBrowserInfo(func(k string) string {
		if k == "BLUEPRINT_CONFIG_DIR" {
			return cfgDir
		}
		return ""
	})
	if brokenCfg.Available || brokenCfg.Source != BrowserSourceConfig || !strings.Contains(brokenCfg.Error, "blueprint browser --clear") {
		t.Fatalf("expected broken configured browser to fail closed, got %+v", brokenCfg)
	}

	if err := themes.ClearConfiguredBrowser(); err != nil {
		t.Fatal(err)
	}
	keptThemesDir, err := themes.ResolveThemesDir()
	if err != nil || keptThemesDir != themesDir {
		t.Fatalf("expected themesDir %q to remain intact after clearing browser, got %q err=%v", themesDir, keptThemesDir, err)
	}
}

func TestClassifyRequestURL(t *testing.T) {
	allowed := "127.0.0.1:45678"
	cases := []struct {
		url    string
		method string
		want   urlDisposition
	}{
		{"http://127.0.0.1:45678/index.html", "GET", urlAllow},
		{"http://127.0.0.1:45678/app.css", "HEAD", urlAllow},
		{"http://127.0.0.1:45678/mutate", "POST", urlBlockUnsafe},
		{"data:image/png;base64,AAAA", "GET", urlAllow},
		{"blob:http://127.0.0.1:45678/1234", "GET", urlAllow},
		{"file:///etc/passwd", "GET", urlBlockUnsafe},
		{"chrome://settings", "GET", urlBlockUnsafe},
		{"http://127.0.0.1:9999/secret", "GET", urlBlockUnsafe},
		{"http://localhost:8080/api", "GET", urlBlockUnsafe},
		{"http://169.254.169.254/latest/meta-data/", "GET", urlBlockUnsafe},
		{"http://10.0.0.1/internal", "GET", urlBlockUnsafe},
		{"http://[::1]:8000/", "GET", urlBlockUnsafe},
		{"https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs", "GET", urlSkipExternal},
		{"https://fonts.googleapis.com/css2?family=Inter", "GET", urlSkipExternal},
	}
	for _, tc := range cases {
		got, _ := classifyRequestURL(tc.url, tc.method, allowed)
		if got != tc.want {
			t.Errorf("classifyRequestURL(%q, %q) = %v, want %v", tc.url, tc.method, got, tc.want)
		}
	}
}

func TestEvaluateContrastPairs(t *testing.T) {
	bad := evaluateContrastPairs([]colorPair{
		{Foreground: "#bdbdbd", Background: "#ffffff", Role: "text", Selector: "p", Sample: "faint"},
		{Foreground: "#cccccc", Background: "#ffffff", Role: "mark", Selector: "path", Sample: "stroke"},
	}, "1280x900", "light", "", "", "")
	if len(bad) != 2 {
		t.Fatalf("expected 2 low-contrast diagnostics, got %+v", bad)
	}
	good := evaluateContrastPairs([]colorPair{
		{Foreground: "#222222", Background: "#ffffff", Role: "text", Selector: "p", Sample: "crisp"},
		{Foreground: "#555555", Background: "#ffffff", Role: "mark", Selector: "path", Sample: "stroke"},
	}, "1280x900", "light", "", "", "")
	if len(good) != 0 {
		t.Fatalf("expected 0 diagnostics for accessible colors, got %+v", good)
	}
}
