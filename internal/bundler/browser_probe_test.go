package bundler

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestBrowserProbe(t *testing.T) {
	destination := os.Getenv("BLUEPRINT_BUNDLER_PROBE_DIR")
	if destination == "" {
		t.Skip("browser probe output was not requested")
	}
	root := t.TempDir()
	html, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: root, SourceCode: []byte(counterEntry), Title: "Bundler runtime probe", ExtraCSS: "#counter{margin:24px;padding:13px}"})
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Join(destination, "inline"), 0755); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(destination, "inline", "index.html"), html, 0644); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, "src/main.tsx", counterEntry)
	if _, err = BundleAppDir(context.Background(), AppBundleOptions{ProjectRoot: root, EntryPath: "src/main.tsx", OutDir: filepath.Join(destination, "app"), ExtraCSS: "#counter{margin:24px;padding:13px}"}); err != nil {
		t.Fatal(err)
	}
}
