package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/render"
)

func TestPreviewBrowserBoundary(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("shell stub requires a Unix host")
	}
	root := t.TempDir()
	capture := filepath.Join(root, "args")
	command := "open"
	if runtime.GOOS == "linux" {
		command = "xdg-open"
	}
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$BLUEPRINT_BROWSER_CAPTURE\"\n"
	if err := os.WriteFile(filepath.Join(root, command), []byte(script), 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", root)
	t.Setenv("BLUEPRINT_BROWSER_CAPTURE", capture)
	for _, u := range []string{"https://example.com", "http://localhost:8000/", "file:///tmp/site.html"} {
		if err := openPreviewBrowser(u); err == nil {
			t.Error("non-preview URL accepted")
		}
	}
	if _, err := os.Stat(capture); !os.IsNotExist(err) {
		t.Fatal("unsafe URL reached opener")
	}
	if err := openPreviewBrowser("http://127.0.0.1:8000/page?a=1&b=2"); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(mustRead(t, capture))); got != "http://127.0.0.1:8000/page?a=1%26b=2" {
		t.Fatal("unsafe command argument")
	}
}

func TestBrowserCommandConfigureInspectClearAndPreserveThemesDir(t *testing.T) {
	root := isolated(t)
	t.Setenv("BLUEPRINT_BROWSER", "")
	t.Setenv("BLUEPRINT_NO_BROWSER", "")

	customThemes := filepath.Join(root, "custom-themes")
	if err := os.MkdirAll(customThemes, 0755); err != nil {
		t.Fatal(err)
	}
	succeed(t, root, "theme", "dir", customThemes)

	appDir := filepath.Join(root, "Ego Lite.app")
	appBin := filepath.Join(appDir, "Contents", "MacOS", "Ego Lite")
	if err := os.MkdirAll(filepath.Dir(appBin), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(appBin, []byte("#!/bin/sh\nexit 0\n"), 0755); err != nil {
		t.Fatal(err)
	}

	if code, _, errOut := runCLI(t, root, "browser", "ego-browser"); code == 0 || !strings.Contains(errOut, "automation CLI") {
		t.Fatalf("expected ego-browser wrapper to be rejected, code=%d err=%s", code, errOut)
	}

	setOut := succeed(t, root, "browser", appDir, "--json")
	var setInfo render.BrowserInfo
	if err := json.Unmarshal([]byte(setOut), &setInfo); err != nil {
		t.Fatalf("invalid browser set JSON: %v\n%s", err, setOut)
	}
	if !setInfo.Available || setInfo.Source != render.BrowserSourceConfig || setInfo.Browser != appBin || setInfo.Configured != appBin {
		t.Fatalf("unexpected browser set report: %+v", setInfo)
	}

	getOut := succeed(t, root, "browser", "--json")
	var getInfo render.BrowserInfo
	if err := json.Unmarshal([]byte(getOut), &getInfo); err != nil {
		t.Fatalf("invalid browser get JSON: %v\n%s", err, getOut)
	}
	if !getInfo.Available || getInfo.Source != render.BrowserSourceConfig || getInfo.Browser != appBin {
		t.Fatalf("unexpected browser get report: %+v", getInfo)
	}

	t.Setenv("BLUEPRINT_NO_BROWSER", "1")
	clearOut := succeed(t, root, "browser", "--clear", "--json")
	var clearInfo render.BrowserInfo
	if err := json.Unmarshal([]byte(clearOut), &clearInfo); err != nil {
		t.Fatalf("invalid browser clear JSON: %v\n%s", err, clearOut)
	}
	if clearInfo.Configured != "" {
		t.Fatalf("expected cleared browser config, got %+v", clearInfo)
	}

	gotThemes := strings.TrimSpace(succeed(t, root, "theme", "dir"))
	if gotThemes != customThemes {
		t.Fatalf("expected themesDir %q preserved after browser config edits, got %q", customThemes, gotThemes)
	}
}
