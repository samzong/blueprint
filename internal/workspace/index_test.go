package workspace

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestListProjectsIndexedInvalidatesOnExternalAdditions(t *testing.T) {
	t.Setenv("BLUEPRINT_STATE_DIR", t.TempDir())
	root := t.TempDir()

	firstDir := filepath.Join(root, ".local", "alpha")
	writeFixture(t, filepath.Join(firstDir, "index.html"), "<html></html>")
	m1 := fixtureManifest()
	m1.Name, m1.ProjectID = "alpha", "id-alpha"
	if err := WriteManifest(firstDir, m1); err != nil {
		t.Fatal(err)
	}

	initial, err := ListProjects(context.Background(), root, ListOptions{})
	if err != nil || len(initial) != 1 {
		t.Fatalf("initial scan: projects=%+v err=%v", initial, err)
	}

	cached, ok, err := ListProjectsIndexed(context.Background(), root, ListOptions{})
	if err != nil || !ok || len(cached) != 1 {
		t.Fatalf("expected warm index hit, got ok=%t len=%d err=%v", ok, len(cached), err)
	}

	time.Sleep(15 * time.Millisecond)
	secondDir := filepath.Join(root, ".local", "beta")
	writeFixture(t, filepath.Join(secondDir, "index.html"), "<html></html>")
	m2 := fixtureManifest()
	m2.Name, m2.ProjectID = "beta", "id-beta"
	if err := WriteManifest(secondDir, m2); err != nil {
		t.Fatal(err)
	}

	if _, ok, err := ListProjectsIndexed(context.Background(), root, ListOptions{}); err != nil || ok {
		t.Fatalf("expected index invalidation after external copy into .local, got ok=%t err=%v", ok, err)
	}

	refreshed, err := ListProjects(context.Background(), root, ListOptions{})
	if err != nil || len(refreshed) != 2 {
		t.Fatalf("refreshed scan: projects=%+v err=%v", refreshed, err)
	}

	legacy := projectIndex{Paths: []string{firstDir}, ScannedRoots: []string{root}}
	writeProjectIndexLocked(legacy)
	if _, ok, err := ListProjectsIndexed(context.Background(), root, ListOptions{}); err != nil || ok {
		t.Fatalf("expected legacy index without snapshots to miss cache, got ok=%t err=%v", ok, err)
	}
}

func TestPruneProjectIndexAndEphemeralFilter(t *testing.T) {
	t.Setenv("BLUEPRINT_STATE_DIR", t.TempDir())
	if !isEphemeralTempPath(filepath.Join(os.TempDir(), "bp-temp-proj")) {
		t.Fatal("expected os.TempDir() path to be filtered as ephemeral")
	}
	if runtime.GOOS != "windows" && !isEphemeralTempPath("/var/folders/ab/cd/T/TestXYZ/proj") {
		t.Fatal("expected /var/folders path to be filtered as ephemeral")
	}

	root := t.TempDir()
	kept := filepath.Join(root, "kept-proj")
	writeFixture(t, filepath.Join(kept, ManifestFilename), `{"schemaVersion":1,"projectId":"p","name":"kept","entry":"index.html","createdWith":"0.4.0","kind":"page","deployment":null}`)
	dead := filepath.Join(root, "deleted-proj")
	seed := []string{kept, dead}
	expected := []string{kept}
	if runtime.GOOS != "windows" {
		unmounted := "/Volumes/BlueprintUnmountedVolumeTest999/repo/art"
		seed = append(seed, unmounted, "/var/folders/xx/yy/T/TestFoo/art")
		expected = append(expected, unmounted)
	}

	raw, err := json.Marshal(projectIndex{Paths: seed})
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, ProjectIndexPath(), string(raw))
	PruneProjectIndex()
	after, err := readProjectIndex()
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Paths) != len(expected) {
		t.Fatalf("expected %v after prune, got %v", expected, after.Paths)
	}
	for _, want := range expected {
		found := false
		for _, got := range after.Paths {
			if got == want {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("expected %q in pruned paths, got %v", want, after.Paths)
		}
	}
}
