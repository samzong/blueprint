package workspace

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
)

func buildBenchWorkspace(tb testing.TB) string {
	tb.Helper()
	root := tb.TempDir()
	for repo := range 20 {
		repoDir := filepath.Join(root, fmt.Sprintf("repo-%02d", repo))
		for _, noise := range []string{".build", "vendor", "target", ".venv"} {
			for i := range 25 {
				d := filepath.Join(repoDir, noise, fmt.Sprintf("pkg-%02d", i), "sub", "leaf")
				if err := os.MkdirAll(d, 0755); err != nil {
					tb.Fatal(err)
				}
			}
		}
		for i := range 15 {
			d := filepath.Join(repoDir, "src", fmt.Sprintf("mod-%02d", i), "internal", "sub")
			if err := os.MkdirAll(d, 0755); err != nil {
				tb.Fatal(err)
			}
		}
		artDir := filepath.Join(repoDir, ".local", fmt.Sprintf("demo-%02d", repo))
		if err := os.MkdirAll(artDir, 0755); err != nil {
			tb.Fatal(err)
		}
		entry := filepath.Join(artDir, "index.html")
		if err := os.WriteFile(entry, []byte("<!doctype html><title>Demo</title>"), 0644); err != nil {
			tb.Fatal(err)
		}
		if _, err := RecordProject(artDir, catalog.PresetHTML, entry, "2.0.0"); err != nil {
			tb.Fatal(err)
		}
	}
	return root
}

func BenchmarkListProjectsRealisticWorkspace(b *testing.B) {
	b.Setenv("BLUEPRINT_STATE_DIR", b.TempDir())
	root := buildBenchWorkspace(b)
	ctx := context.Background()
	b.ResetTimer()
	for b.Loop() {
		projects, err := ListProjects(ctx, root, ListOptions{})
		if err != nil {
			b.Fatal(err)
		}
		if len(projects) != 20 {
			b.Fatalf("expected 20 projects, got %d", len(projects))
		}
	}
}

func BenchmarkListProjectsIndexedRealisticWorkspace(b *testing.B) {
	b.Setenv("BLUEPRINT_STATE_DIR", b.TempDir())
	root := buildBenchWorkspace(b)
	ctx := context.Background()
	if _, err := ListProjects(ctx, root, ListOptions{}); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for b.Loop() {
		projects, ok, err := ListProjectsIndexed(ctx, root, ListOptions{})
		if err != nil || !ok {
			b.Fatalf("indexed lookup failed: ok=%v err=%v", ok, err)
		}
		if len(projects) != 20 {
			b.Fatalf("expected 20 projects, got %d", len(projects))
		}
	}
}
