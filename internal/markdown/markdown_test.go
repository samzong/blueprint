package markdown

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestStageMarkdownDirectoryAndSingleFile(t *testing.T) {
	src := t.TempDir()
	if err := os.MkdirAll(filepath.Join(src, "guides"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "README.md"), []byte("# Home\n\nSee [Guide](guides/setup.md).\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(src, "guides", "setup.md"), []byte("# Setup\n\nBack to [Home](../README.md).\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !HasMarkdownFiles(src) {
		t.Fatal("expected HasMarkdownFiles to detect markdown directory")
	}

	dst := t.TempDir()
	site, err := StageMarkdown(context.Background(), src, dst)
	if err != nil {
		t.Fatalf("StageMarkdown directory failed: %v", err)
	}
	htmlBytes, err := os.ReadFile(site.EntryFile)
	if err != nil {
		t.Fatalf("read staged index.html: %v", err)
	}
	text := string(htmlBytes)
	if !strings.Contains(text, "const ARCHIVE = ") || !strings.Contains(text, "guides/setup.md") {
		t.Fatalf("staged HTML missing ARCHIVE payload or guide link")
	}
	if strings.Contains(text, "blueprint:stamp") {
		t.Fatalf("staged Markdown HTML should not contain build stamp")
	}
	for _, companion := range []string{"llms.txt", "llms-full.txt"} {
		if _, err := os.Stat(filepath.Join(dst, companion)); err != nil {
			t.Fatalf("missing %s companion: %v", companion, err)
		}
	}

	singleSrc := filepath.Join(t.TempDir(), "README.md")
	if err := os.WriteFile(singleSrc, []byte("# Home\n\nStandalone markdown note.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	singleDst := t.TempDir()
	singleSite, err := StageMarkdown(context.Background(), singleSrc, singleDst)
	if err != nil {
		t.Fatalf("StageMarkdown single file failed: %v", err)
	}
	singleHTML, err := os.ReadFile(singleSite.EntryFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(singleHTML), "<title>Home</title>") {
		t.Fatalf("expected single file title Home")
	}
}
