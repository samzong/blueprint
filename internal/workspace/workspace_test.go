package workspace

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/testenv"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.Run(m))
}

func writeFixture(t testing.TB, filename, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filename), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filename, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func fixtureManifest() *Manifest {
	return &Manifest{SchemaVersion: 1, ProjectID: "project-id", Name: "Artifact", Entry: "index.html", CreatedWith: "0.3.0", Kind: catalog.KindPage}
}

func TestManifestLifecycle(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "index.html")
	writeFixture(t, entry, "<html></html>")
	first, err := RecordProject(dir, catalog.KindPage, entry, "0.3.0")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, ManifestFilename))
	if err != nil || !strings.Contains(string(data), `"deployment": null`) || !strings.Contains(string(data), `"kind": "page"`) || strings.Contains(string(data), `"preset"`) || strings.Contains(string(data), `"theme"`) {
		t.Fatalf("manifest JSON contract failed: %s err=%v", data, err)
	}
	before, _ := os.Stat(filepath.Join(dir, ManifestFilename))
	if err := WriteManifest(dir, first); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(filepath.Join(dir, ManifestFilename))
	if !os.SameFile(before, after) || !before.ModTime().Equal(after.ModTime()) {
		t.Fatal("unchanged manifest was rewritten")
	}
	protected := true
	if err := RecordDeployment(dir, Deployment{Account: "account", WorkerName: "worker", Provider: "cloudflare-workers", URL: "https://worker.example", Protected: &protected}); err != nil {
		t.Fatal(err)
	}
	updated, err := RecordProject(dir, catalog.KindPage, entry, "2.0.0")
	if err != nil || updated.ProjectID != first.ProjectID || updated.CreatedWith != "0.3.0" || updated.Deployment == nil {
		t.Fatalf("project identity or deployment was not preserved: %v", err)
	}
	found, err := FindProject(entry)
	if err != nil || found.Root != dir || found.Manifest.ProjectID != first.ProjectID {
		t.Fatalf("parent discovery failed: %v", err)
	}
	resolved, err := ResolveProjectTarget(entry)
	if err != nil || resolved != entry {
		t.Fatalf("entry resolution failed: %v", err)
	}
}

func TestLegacyPresetNormalizationAndEffectiveSite(t *testing.T) {
	cases := map[string]catalog.Kind{
		"html":           catalog.KindPage,
		"architecture":   catalog.KindPage,
		"pitch":          catalog.KindPage,
		"briefing":       catalog.KindPage,
		"dossier":        catalog.KindPage,
		"prototype-lite": catalog.KindPage,
		"progress":       catalog.KindPage,
		"slides":         catalog.KindSlides,
		"archive":        catalog.KindDocs,
	}
	for legacy, want := range cases {
		dir := t.TempDir()
		raw := fmt.Sprintf(`{"schemaVersion":1,"projectId":"p","name":"n","entry":"index.html","createdWith":"0.3.0","preset":%q,"deployment":null}`, legacy)
		writeFixture(t, filepath.Join(dir, ManifestFilename), raw)
		m, err := ReadManifest(dir)
		if err != nil || m.Kind != want || m.LegacyPreset != legacy {
			t.Fatalf("legacy %q: got kind=%q legacy=%q err=%v", legacy, m.Kind, m.LegacyPreset, err)
		}
	}

	viteDir := t.TempDir()
	writeFixture(t, filepath.Join(viteDir, "index.html"), `<!doctype html><html><body><div id="root"></div><script type="module" src="/src/main.tsx"></script></body></html>`)
	writeFixture(t, filepath.Join(viteDir, "dist", "index.html"), `<!doctype html><html><body>compiled</body></html>`)
	siteDir, entryRel, entryFile, err := ResolveEffectiveSite(viteDir, fixtureManifest())
	if err != nil || siteDir != filepath.Join(viteDir, "dist") || entryRel != "index.html" || entryFile != filepath.Join(viteDir, "dist", "index.html") {
		t.Fatalf("Vite stub resolution failed: siteDir=%q entryRel=%q entry=%q err=%v", siteDir, entryRel, entryFile, err)
	}

	normalDir := t.TempDir()
	writeFixture(t, filepath.Join(normalDir, "index.html"), `<!doctype html><html><body>standalone</body></html>`)
	writeFixture(t, filepath.Join(normalDir, "dist", "index.html"), `<!doctype html><html><body>other</body></html>`)
	siteDir, entryRel, entryFile, err = ResolveEffectiveSite(normalDir, fixtureManifest())
	if err != nil || siteDir != normalDir || entryRel != "index.html" || entryFile != filepath.Join(normalDir, "index.html") {
		t.Fatalf("normal root resolution failed: siteDir=%q entryRel=%q entry=%q err=%v", siteDir, entryRel, entryFile, err)
	}
}

func TestThemeManifestAllKinds(t *testing.T) {
	for _, kind := range catalog.AllIDs() {
		t.Run(string(kind), func(t *testing.T) {
			dir := t.TempDir()
			manifest := fixtureManifest()
			manifest.Kind = kind
			manifest.Theme = &ThemeRef{ID: "custom", SHA256: strings.Repeat("a", 64)}
			if err := WriteManifest(dir, manifest); err != nil {
				t.Fatalf("theme support for %s: %v", kind, err)
			}
			read, err := ReadManifest(dir)
			if err != nil || read.Theme == nil || *read.Theme != *manifest.Theme {
				t.Fatalf("theme did not round-trip: %v", err)
			}
		})
	}
}

func TestManifestRejectsInvalid(t *testing.T) {
	cases := map[string]func(*Manifest){
		"schema":       func(m *Manifest) { m.SchemaVersion = 2 },
		"kind":         func(m *Manifest) { m.Kind = "unknown" },
		"entry escape": func(m *Manifest) { m.Entry = "../private" },
		"digest":       func(m *Manifest) { m.Theme = &ThemeRef{ID: "custom", SHA256: strings.Repeat("A", 64)} },
		"deployment": func(m *Manifest) {
			m.Deployment = &Deployment{Account: "a", WorkerName: "w", Provider: "cloudflare-workers", URL: "http://example.com"}
		},
	}
	for name, change := range cases {
		t.Run(name, func(t *testing.T) {
			manifest := fixtureManifest()
			change(manifest)
			dir := t.TempDir()
			if err := WriteManifest(dir, manifest); err == nil {
				t.Fatal("invalid manifest was written")
			}
			data, _ := json.Marshal(manifest)
			writeFixture(t, filepath.Join(dir, ManifestFilename), string(data))
			if _, err := ReadManifest(dir); err == nil {
				t.Fatal("invalid manifest was read")
			}
		})
	}
	dir := t.TempDir()
	writeFixture(t, filepath.Join(dir, ManifestFilename), `{"schemaVersion":1,"projectId":"p","name":"n","entry":"index.html","createdWith":"0.3.0","kind":"page"}`)
	if _, err := ReadManifest(dir); err == nil {
		t.Fatal("missing deployment field was accepted")
	}
}

func TestBoundaryRejectsLinksAndEscape(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	writeFixture(t, filepath.Join(outside, "private.txt"), "private fixture")
	link := filepath.Join(dir, "linked")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	if root, err := OpenSafeRoot(link + string(filepath.Separator)); err == nil {
		root.Close()
		t.Fatal("symlink root was accepted")
	}
	root, err := OpenSafeRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	for _, name := range []string{"../private.txt", "linked/private.txt"} {
		if _, err := ReadRegularFile(root, name, 0); err == nil {
			t.Fatalf("escaped through %s", name)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "private.txt"), filepath.Join(dir, ManifestFilename)); err != nil {
		t.Fatal(err)
	}
	if err := WriteManifest(dir, fixtureManifest()); err == nil {
		t.Fatal("symlink manifest was overwritten")
	}
	data, _ := os.ReadFile(filepath.Join(outside, "private.txt"))
	if string(data) != "private fixture" {
		t.Fatal("external file changed")
	}
}

func TestUnsafeSiteDirectories(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	for _, suffix := range []string{"Downloads", "Desktop", "Documents"} {
		if err := os.Mkdir(filepath.Join(home, suffix), 0755); err != nil {
			t.Fatal(err)
		}
	}
	fsRoot := filepath.VolumeName(home) + string(filepath.Separator)
	for _, dir := range []string{fsRoot, home, os.TempDir(), filepath.Join(home, "Downloads"), filepath.Join(home, "Desktop"), filepath.Join(home, "Documents")} {
		if err := AssertSafeSiteDirectory(dir); err == nil {
			t.Fatalf("unsafe site root accepted: %s", dir)
		}
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(filepath.Join(home, "Downloads"), alias); err != nil {
		t.Fatal(err)
	}
	if err := AssertSafeSiteDirectory(alias); err == nil {
		t.Fatal("unsafe root alias accepted")
	}
	if err := AssertSafeSiteDirectory(t.TempDir()); err != nil {
		t.Fatal(err)
	}
}

func TestCredentialLifecycleAndPermissions(t *testing.T) {
	t.Setenv("BLUEPRINT_STATE_DIR", filepath.Join(t.TempDir(), "state"))
	credential := DeployCredentials{Username: "fixture-user", Password: "fixture-password"}
	var group sync.WaitGroup
	for i := range 8 {
		group.Go(func() {
			if _, err := SaveCredentials("account", fmt.Sprintf("worker-%d", i), credential); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if runtime.GOOS != "windows" {
		for path, mode := range map[string]fs.FileMode{CredentialsPath(): 0600, filepath.Dir(CredentialsPath()): 0700} {
			info, err := os.Stat(path)
			if err != nil || info.Mode().Perm() != mode {
				t.Fatalf("credential permissions: got %v, expected %o, error %v", info, mode, err)
			}
		}
	}
	entries, err := ListCredentials()
	if err != nil || len(entries) != 8 || entries[0].WorkerName != "worker-0" {
		t.Fatalf("concurrent writes lost a record: count %d, error %v", len(entries), err)
	}
	read, err := ReadCredentials("account", "worker-0")
	if err != nil || read == nil || *read != credential {
		t.Fatalf("credential read failed: %v", err)
	}
	if err := DeleteCredentials("account", "worker-0"); err != nil {
		t.Fatal(err)
	}
	if read, err := ReadCredentials("account", "worker-0"); err != nil || read != nil {
		t.Fatalf("credential deletion failed: %v", err)
	}
	for _, invalid := range []string{"", " padded", "padded ", "a:b", "a\nb", "a\rb", "a\x00b"} {
		if _, err := CredentialKey(invalid, "worker"); err == nil {
			t.Fatal("invalid account accepted")
		}
		if _, err := CredentialKey("account", invalid); err == nil {
			t.Fatal("invalid Worker accepted")
		}
	}
}

func TestCredentialStoreRejectsLinks(t *testing.T) {
	for _, target := range []string{"directory", "file"} {
		t.Run(target, func(t *testing.T) {
			base, outside := t.TempDir(), t.TempDir()
			state := filepath.Join(base, "state")
			if target == "directory" {
				if err := os.Symlink(outside, state); err != nil {
					t.Fatal(err)
				}
			} else {
				writeFixture(t, filepath.Join(outside, "target"), "{}")
				if err := os.Mkdir(state, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(outside, "target"), filepath.Join(state, "credentials.json")); err != nil {
					t.Fatal(err)
				}
			}
			t.Setenv("BLUEPRINT_STATE_DIR", state)
			if _, err := ReadCredentials("account", "worker"); err == nil {
				t.Fatal("credential link was read")
			}
			if _, err := SaveCredentials("account", "worker", DeployCredentials{Username: "u", Password: "p"}); err == nil {
				t.Fatal("credential link was written")
			}
			if err := DeleteCredentials("account", "worker"); err == nil {
				t.Fatal("credential link was accepted for deletion")
			}
		})
	}
}

func seedProjects(t testing.TB, count int) string {
	t.Helper()
	root := t.TempDir()
	for i := range count {
		dir := filepath.Join(root, fmt.Sprintf("group-%d", i/8), fmt.Sprintf("artifact-%02d", i))
		writeFixture(t, filepath.Join(dir, "index.html"), "<html></html>")
		manifest := fixtureManifest()
		manifest.ProjectID = fmt.Sprintf("id-%d", i)
		if i%2 == 0 {
			manifest.Deployment = &Deployment{Account: "account", WorkerName: "worker", Provider: "cloudflare-workers", URL: "https://worker.example"}
		}
		if err := WriteManifest(dir, manifest); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestListProjectsAccuracyAndCancellation(t *testing.T) {
	root := seedProjects(t, 32)
	for _, ignored := range []string{".git", ".cache", ".Trash", "Library", "node_modules", ".blueprint"} {
		writeFixture(t, filepath.Join(root, ignored, ManifestFilename), "invalid")
	}
	if err := os.Symlink(filepath.Join(root, "group-0"), filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, filepath.Join(root, "invalid", ManifestFilename), "invalid")
	for _, workers := range []int{1, 4, 64} {
		projects, err := ListProjects(context.Background(), root, ListOptions{Workers: workers})
		if err != nil || len(projects) != 33 {
			t.Fatalf("scan lost projects: got %d, error %v", len(projects), err)
		}
		for i := 1; i < len(projects); i++ {
			if projects[i-1].Path >= projects[i].Path {
				t.Fatal("projects are not sorted or a symlink was followed")
			}
		}
		if projects[len(projects)-1].Error == "" {
			t.Fatal("invalid manifest was not reported")
		}
		deployed, err := ListProjects(context.Background(), root, ListOptions{Workers: workers, Deployed: true})
		if err != nil || len(deployed) != 16 {
			t.Fatalf("deployed filter failed: %v", err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := ListProjects(ctx, root, ListOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancellation did not reach caller: %v", err)
	}
	started := time.Now()
	projects, err := ListProjects(context.Background(), root, ListOptions{})
	t.Logf("scan of 33 Artifacts: %s", time.Since(started))
	if err != nil || len(projects) != 33 {
		t.Fatal(err)
	}
}

func TestListProjectsDetectsSourceAndHTMLTheme(t *testing.T) {
	root := t.TempDir()
	slidesDir := filepath.Join(root, "slides-demo")
	writeFixture(t, filepath.Join(slidesDir, "index.html"), `<!doctype html><html data-blueprint-preset="slides"></html>`)
	writeFixture(t, filepath.Join(slidesDir, "src", "slides.json"), `{"title":"Demo","theme":"dify-x"}`)
	writeFixture(t, filepath.Join(slidesDir, "src", "style.css"), `body{}`)
	m1 := fixtureManifest()
	m1.Name, m1.Kind, m1.ProjectID = "slides-demo", catalog.KindSlides, "id-slides"
	if err := WriteManifest(slidesDir, m1); err != nil {
		t.Fatal(err)
	}

	archiveDir := filepath.Join(root, "archive-demo")
	writeFixture(t, filepath.Join(archiveDir, "index.html"), `<!doctype html><html lang="en" data-blueprint-preset="archive" data-blueprint-theme="win98-web"></html>`)
	m2 := fixtureManifest()
	m2.Name, m2.Kind, m2.ProjectID = "archive-demo", catalog.KindDocs, "id-archive"
	if err := WriteManifest(archiveDir, m2); err != nil {
		t.Fatal(err)
	}

	projects, err := ListProjects(context.Background(), root, ListOptions{})
	if err != nil || len(projects) != 2 {
		t.Fatalf("projects=%+v err=%v", projects, err)
	}
	byName := map[string]ProjectSummary{}
	for _, p := range projects {
		byName[p.Name] = p
	}
	if byName["slides-demo"].Theme == nil || *byName["slides-demo"].Theme != "dify-x" || !byName["slides-demo"].CustomStyle {
		t.Fatalf("unexpected slides-demo summary: %+v", byName["slides-demo"])
	}
	if byName["archive-demo"].Theme == nil || *byName["archive-demo"].Theme != "win98-web" {
		t.Fatalf("unexpected archive-demo summary: %+v", byName["archive-demo"])
	}
}

func BenchmarkListProjects(b *testing.B) {
	root := seedProjects(b, 32)
	b.ResetTimer()
	for b.Loop() {
		projects, err := ListProjects(context.Background(), root, ListOptions{})
		if err != nil || len(projects) != 32 {
			b.Fatal(err)
		}
	}
}

func TestAtomicWriteRepairsPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("POSIX permission bits do not apply on Windows")
	}
	dir := t.TempDir()
	root, err := OpenSafeRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	writeFixture(t, filepath.Join(dir, "credentials.json"), "{}\n")
	if err := os.Chmod(filepath.Join(dir, "credentials.json"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := AtomicWrite(root, "credentials.json", []byte("{}\n"), 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "credentials.json"))
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatalf("unchanged private data retained unsafe permissions: %v", err)
	}
}

func TestProjectSummaryJSONShape(t *testing.T) {
	for _, item := range []struct {
		summary    ProjectSummary
		keys       int
		nullFields []string
	}{
		{ProjectSummary{Path: "/invalid", Error: "invalid metadata"}, 4, []string{"url"}},
		{ProjectSummary{Path: "/valid", Name: "Valid", Kind: "page", ProjectID: "id", Entry: "index.html", CreatedWith: "0.3.0", Protected: new(bool)}, 11, []string{"url", "theme", "updatedAt"}},
	} {
		data, err := json.Marshal(item.summary)
		if err != nil {
			t.Fatal(err)
		}
		var fields map[string]any
		if err := json.Unmarshal(data, &fields); err != nil {
			t.Fatal(err)
		}
		if len(fields) != item.keys {
			t.Fatalf("unexpected JSON fields: %s", data)
		}
		for _, key := range item.nullFields {
			value, exists := fields[key]
			if !exists || value != nil {
				t.Fatalf("%s must be explicit null: %s", key, data)
			}
		}
	}
}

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
	if !isEphemeralTempPath("/var/folders/ab/cd/T/TestXYZ/proj") {
		t.Fatal("expected /var/folders path to be filtered as ephemeral")
	}

	unmounted := "/Volumes/BlueprintUnmountedVolumeTest999/repo/art"
	dead := "/Users/nonexistent-blueprint-test-user-999/deleted-proj"
	ephemeral := "/var/folders/xx/yy/T/TestFoo/art"

	raw, err := json.Marshal(projectIndex{
		Paths: []string{unmounted, dead, ephemeral},
	})
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, ProjectIndexPath(), string(raw))
	PruneProjectIndex()
	after, err := readProjectIndex()
	if err != nil {
		t.Fatal(err)
	}
	if len(after.Paths) != 1 || after.Paths[0] != unmounted {
		t.Fatalf("expected only unmounted /Volumes path to remain, got %v", after.Paths)
	}
}
