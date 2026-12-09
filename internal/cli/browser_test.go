package cli

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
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
