package html

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
)

func TestCreateAndAdopt(t *testing.T) {
	root := t.TempDir()
	p := Preset{}
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(original, []byte(":where(:root)")) || bytes.Contains(original, []byte("__PROJECT_")) {
		t.Fatal("starter contract failed")
	}
	entry, err = p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	adopted, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(original, adopted) {
		t.Fatal("adoption changed the document")
	}
	if err := os.WriteFile(filepath.Join(root, ".git"), []byte("gitdir: elsewhere"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root}); err == nil {
		t.Fatal("adopted a Git root")
	}
}

func TestExternalAdoptionPreservesBytes(t *testing.T) {
	root := t.TempDir()
	data := []byte(`<!doctype html><html><head><title>Custom</title></head><body><h1>Existing</h1><img src="assets/image.svg"></body></html>`)
	if err := os.WriteFile(filepath.Join(root, "index.html"), data, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := (Preset{}).Create(catalog.BuildContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(root, "index.html"))
	if err != nil || !bytes.Equal(got, data) {
		t.Fatal("adoption changed authored HTML")
	}
}

func TestCheckRejectsBrokenDocuments(t *testing.T) {
	root := t.TempDir()
	for _, data := range []string{
		`<html><head></head><body><img src="file:///tmp/image.png"></body></html>`,
		`<html><head></head><body>__PROJECT_TITLE__</body></html>`,
		`<html><head></head><body><img src=".secret/image.png"></body></html>`,
		`<h1>Missing document</h1>`,
	} {
		if err := (Preset{}).Check(catalog.CheckContext{ProjectRoot: root, HTML: []byte(data)}); err == nil {
			t.Fatalf("accepted invalid input %q", data)
		}
	}
}

func TestStagePreservesAssetsAndRejectsLinks(t *testing.T) {
	root := t.TempDir()
	p := Preset{}
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"assets/image.svg", ".blueprint/theme/private", "node_modules/pkg/index.js", ".secret"} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(name), 0644); err != nil {
			t.Fatal(err)
		}
	}
	dst := filepath.Join(root, "staged")
	out, err := p.StageSite(catalog.BuildContext{ProjectRoot: root}, dst)
	if err != nil {
		t.Fatal(err)
	}
	if out.SingleFile {
		t.Fatal("static directory marked single file")
	}
	if _, err := os.Stat(filepath.Join(dst, "assets/image.svg")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{".blueprint", "node_modules", ".secret", "staged"} {
		if _, err := os.Stat(filepath.Join(dst, name)); !os.IsNotExist(err) {
			t.Fatalf("published excluded path %s", name)
		}
	}
	if err := os.Symlink(filepath.Join(root, ".secret"), filepath.Join(root, "linked.txt")); err != nil {
		t.Fatal(err)
	}
	if _, err := p.StageSite(catalog.BuildContext{ProjectRoot: root}, t.TempDir()); err == nil {
		t.Fatal("published a symlink")
	}
}

func TestWriteOutputRejectsSymlinkAndTraversal(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "alias")); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{"alias/index.html", filepath.Join(root, "alias/index.html")} {
		if _, err := WriteOutput(root, output, []byte("content")); err == nil {
			t.Fatal("followed output directory link")
		}
	}
	if _, err := WriteOutput(root, "../index.html", []byte("content")); err == nil {
		t.Fatal("accepted relative traversal")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := (Preset{}).Create(catalog.BuildContext{Context: ctx, ProjectRoot: root}); err == nil {
		t.Fatal("ignored cancellation")
	}
}

func TestStageRejectsAncestorWithTemporaryAlias(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	p := Preset{}
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	sentinel := []byte("parent content")
	path := filepath.Join(parent, "index.html")
	if err := os.WriteFile(path, sentinel, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := p.StageSite(catalog.BuildContext{ProjectRoot: root}, parent); err == nil {
		t.Error("published into project ancestor")
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, sentinel) {
		t.Error("changed ancestor content")
	}
}

func TestOutputsThroughAncestorAlias(t *testing.T) {
	parent := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(parent, alias); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(alias, "project")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	p := Preset{}
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{"build/page.html", filepath.Join(root, "absolute/page.html"), filepath.Join(alias, "external/nested/page.html")} {
		t.Run(output, func(t *testing.T) {
			entry, err := WriteOutput(root, output, []byte("content"))
			if err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(entry)
			if err != nil || string(data) != "content" {
				t.Fatalf("output: %q %v", data, err)
			}
		})
	}
	if _, err := p.StageSite(catalog.BuildContext{ProjectRoot: root}, filepath.Join(alias, "site/nested")); err != nil {
		t.Fatal(err)
	}
}

func TestOutputAliasesRejectProjectLinks(t *testing.T) {
	for _, mode := range []string{"alias project", "alias output", "nested alias output"} {
		t.Run(mode, func(t *testing.T) {
			project, err := filepath.EvalSymlinks(t.TempDir())
			if err != nil {
				t.Fatal(err)
			}
			alias := filepath.Join(t.TempDir(), "alias")
			if err := os.Symlink(project, alias); err != nil {
				t.Fatal(err)
			}
			p := Preset{}
			if _, err := p.Create(catalog.BuildContext{ProjectRoot: project}); err != nil {
				t.Fatal(err)
			}
			outside := t.TempDir()
			if err := os.Mkdir(filepath.Join(project, "nested"), 0755); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(project, "nested/zz")); err != nil {
				t.Fatal(err)
			}
			output := filepath.Join(project, "nested/zz")
			if mode == "alias project" {
				project = alias
			} else if mode == "alias output" {
				output = filepath.Join(alias, "nested/zz")
			} else {
				nestedAlias := filepath.Join(t.TempDir(), "alias")
				if err := os.Symlink(filepath.Join(project, "nested"), nestedAlias); err != nil {
					t.Fatal(err)
				}
				output = filepath.Join(nestedAlias, "zz")
			}
			if _, err := WriteOutput(project, filepath.Join(output, "build/page.html"), []byte("content")); err == nil {
				t.Error("followed project link through an alternate spelling")
			}
			if _, err := p.StageSite(catalog.BuildContext{ProjectRoot: project}, filepath.Join(output, "site")); err == nil {
				t.Error("staged through project link with an alternate spelling")
			}
			entries, err := os.ReadDir(outside)
			if err != nil || len(entries) != 0 {
				t.Fatalf("wrote outside project: %v %v", entries, err)
			}
		})
	}
}

func TestExternalAliasToProjectSymlink(t *testing.T) {
	for _, relative := range []bool{false, true} {
		name := "absolute target"
		if relative {
			name = "relative target"
		}
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			p := Preset{}
			if _, err := p.Create(catalog.BuildContext{ProjectRoot: project}); err != nil {
				t.Fatal(err)
			}
			outside := t.TempDir()
			link := filepath.Join(project, "linked")
			if err := os.Symlink(outside, link); err != nil {
				t.Fatal(err)
			}
			alias := filepath.Join(t.TempDir(), "alias")
			target := link
			if relative {
				var err error
				target, err = filepath.Rel(filepath.Dir(alias), link)
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(target, alias); err != nil {
				t.Fatal(err)
			}
			if _, err := WriteOutput(project, filepath.Join(alias, "build/page.html"), []byte("content")); err == nil {
				t.Error("followed a project symlink through an external alias")
			}
			if _, err := p.StageSite(catalog.BuildContext{ProjectRoot: project}, filepath.Join(alias, "site")); err == nil {
				t.Error("staged through a project symlink from an external alias")
			}
			entries, err := os.ReadDir(outside)
			if err != nil || len(entries) != 0 {
				t.Fatalf("changed the external directory: %v %v", entries, err)
			}
		})
	}
}

func TestStageRejectsAncestorByDirectoryIdentity(t *testing.T) {
	for _, spelling := range []string{"original", "case variant"} {
		t.Run(spelling, func(t *testing.T) {
			parent := filepath.Join(t.TempDir(), "Parent")
			project := filepath.Join(parent, "Project")
			if err := os.MkdirAll(project, 0755); err != nil {
				t.Fatal(err)
			}
			p := Preset{}
			if _, err := p.Create(catalog.BuildContext{ProjectRoot: project}); err != nil {
				t.Fatal(err)
			}
			destination := parent
			if spelling == "case variant" {
				destination = directoryCaseVariant(t, parent)
			}
			sentinel := filepath.Join(parent, "index.html")
			if err := os.WriteFile(sentinel, []byte("parent content"), 0644); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if _, err := p.StageSite(catalog.BuildContext{Context: ctx, ProjectRoot: project}, destination); err == nil {
				t.Error("staged into a project ancestor")
			}
			data, err := os.ReadFile(sentinel)
			if err != nil || string(data) != "parent content" {
				t.Fatalf("changed ancestor content: %q %v", data, err)
			}
		})
	}
}

func TestStageSkipsDestinationByDirectoryIdentity(t *testing.T) {
	for _, spelling := range []string{"original", "case variant"} {
		t.Run(spelling, func(t *testing.T) {
			project := t.TempDir()
			p := Preset{}
			if _, err := p.Create(catalog.BuildContext{ProjectRoot: project}); err != nil {
				t.Fatal(err)
			}
			destination := filepath.Join(project, "Staged")
			if err := os.Mkdir(destination, 0755); err != nil {
				t.Fatal(err)
			}
			if spelling == "case variant" {
				destination = directoryCaseVariant(t, destination)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			if _, err := p.StageSite(catalog.BuildContext{Context: ctx, ProjectRoot: project}, destination); err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"Staged", "staged"} {
				if _, err := os.Stat(filepath.Join(destination, name)); !os.IsNotExist(err) {
					t.Fatalf("copied the staging directory into itself: %s %v", name, err)
				}
			}
			data, err := os.ReadFile(filepath.Join(destination, "index.html"))
			if err != nil || len(data) == 0 {
				t.Fatalf("missing staged document: %v", err)
			}
		})
	}
}

func directoryCaseVariant(t *testing.T, path string) string {
	t.Helper()
	variant := filepath.Join(filepath.Dir(path), strings.ToLower(filepath.Base(path)))
	originalInfo, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	variantInfo, err := os.Stat(variant)
	if os.IsNotExist(err) {
		t.Skip("filesystem is case-sensitive")
	}
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(originalInfo, variantInfo) {
		t.Fatal("case variant refers to a different directory")
	}
	return variant
}

func TestRawDotSegmentsRejectProjectLinks(t *testing.T) {
	for _, route := range []string{"direct", "absolute alias", "relative alias"} {
		t.Run(route, func(t *testing.T) {
			base := t.TempDir()
			project := filepath.Join(base, "project")
			outside := filepath.Join(base, "external", "nested")
			for _, path := range []string{project, outside} {
				if err := os.MkdirAll(path, 0755); err != nil {
					t.Fatal(err)
				}
			}
			p := Preset{}
			if _, err := p.Create(catalog.BuildContext{ProjectRoot: project}); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(outside, filepath.Join(project, ".dotlink")); err != nil {
				t.Fatal(err)
			}
			raw := project + "/.dotlink/../.."
			if route != "direct" {
				alias := filepath.Join(t.TempDir(), "alias")
				target := raw
				if route == "relative alias" {
					relative, err := filepath.Rel(filepath.Dir(alias), project)
					if err != nil {
						t.Fatal(err)
					}
					target = relative + "/.dotlink/../.."
				}
				if err := os.Symlink(target, alias); err != nil {
					t.Fatal(err)
				}
				if stored, err := os.Readlink(alias); err == nil && !strings.Contains(stored, ".dotlink") {
					t.Skipf("OS normalized symlink target on creation: %s", stored)
				}
				raw = alias
			}
			if _, err := WriteOutput(project, raw+"/build/page.html", []byte("content")); err == nil {
				t.Error("wrote through a hidden project link and parent segments")
			}
			if _, err := p.StageSite(catalog.BuildContext{ProjectRoot: project}, raw+"/stage"); err == nil {
				t.Error("staged through a hidden project link and parent segments")
			}
			entries, err := os.ReadDir(base)
			if err != nil || len(entries) != 2 {
				t.Fatalf("changed the external parent directory: %v %v", entries, err)
			}
			entries, err = os.ReadDir(outside)
			if err != nil || len(entries) != 0 {
				t.Fatalf("changed the external nested directory: %v %v", entries, err)
			}
		})
	}
}

func TestStageWithRelativeProjectRoot(t *testing.T) {
	project := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(project, 0755); err != nil {
		t.Fatal(err)
	}
	p := Preset{}
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: project})
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	if err := p.Check(catalog.CheckContext{ProjectRoot: ".", EntryPath: entry}); err != nil {
		t.Error(err)
	}
	if _, err := p.StageSite(catalog.BuildContext{ProjectRoot: "."}, ".."); err == nil || !strings.Contains(err.Error(), "destination must not contain the project") {
		t.Errorf("ancestor destination: %v", err)
	}
	out, err := p.StageSite(catalog.BuildContext{ProjectRoot: "."}, "../staged-sibling")
	if err != nil {
		t.Fatal(err)
	}
	expected, err := filepath.EvalSymlinks(filepath.Join(project, "../staged-sibling"))
	if err != nil {
		t.Fatal(err)
	}
	if out.RootDir != expected || out.EntryFile != filepath.Join(expected, "index.html") {
		t.Fatalf("noncanonical stage output: %+v, expected %s", out, expected)
	}
}

func TestCanonicalOutputPaths(t *testing.T) {
	project := t.TempDir()
	p := Preset{}
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: project}); err != nil {
		t.Fatal(err)
	}
	outside, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(outside, alias); err != nil {
		t.Fatal(err)
	}
	entry, err := WriteOutput(project, alias+"/build/page.html", []byte("content"))
	if err != nil || entry != filepath.Join(outside, "build/page.html") {
		t.Errorf("noncanonical write output: %s %v", entry, err)
	}
	out, err := p.StageSite(catalog.BuildContext{ProjectRoot: project}, alias+"/site")
	if err != nil || out.RootDir != filepath.Join(outside, "site") || out.EntryFile != filepath.Join(outside, "site/index.html") {
		t.Fatalf("noncanonical stage output: %+v %v", out, err)
	}
}

func TestCreateWithProjectMetadata(t *testing.T) {
	root := t.TempDir()
	themeDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(themeDir, "STYLE.md"), []byte("Use a quiet visual style."), 0644); err != nil {
		t.Fatal(err)
	}
	theme := themes.EvaluateThemeDirectory(themeDir, "quiet")
	if theme.Validated == nil {
		t.Fatal(theme.Check.Failures)
	}
	if _, err := themes.ApplySnapshot(root, theme.Validated); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{workspace.ManifestFilename, ".DS_Store"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("metadata"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	p := Preset{}
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: entry}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, ".blueprint/theme/STYLE.md"))
	if err != nil || string(data) != "Use a quiet visual style." {
		t.Fatalf("changed theme snapshot: %s %v", data, err)
	}
}

func TestScaffoldPreservesNonemptyDirectories(t *testing.T) {
	for _, name := range []string{".git", "authored.txt", "assets"} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			if name == "assets" {
				if err := os.Mkdir(filepath.Join(root, name), 0755); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(filepath.Join(root, name), []byte("existing"), 0644); err != nil {
				t.Fatal(err)
			}
			if err := Scaffold(root, "html"); err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(root, "index.html")); !os.IsNotExist(err) {
				t.Fatalf("scaffolded a nonempty directory: %v", err)
			}
		})
	}
}

func TestCheckExternalEntry(t *testing.T) {
	root := t.TempDir()
	p := Preset{}
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(entry)
	if err != nil {
		t.Fatal(err)
	}
	external, err := WriteOutput(root, filepath.Join(t.TempDir(), "page.html"), data)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: external}); err != nil {
		t.Fatal(err)
	}
}

func TestReadEntryRejectsProjectLinks(t *testing.T) {
	project, outside := t.TempDir(), t.TempDir()
	file := filepath.Join(outside, "page.html")
	if err := os.WriteFile(file, []byte("external content"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(project, ".dotlink")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("page.html", filepath.Join(outside, "alias.html")); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []string{project + "/.dotlink/page.html", project + "/.dotlink/../page.html", filepath.Join(outside, "alias.html")} {
		if _, err := ReadEntry(project, entry); err == nil {
			t.Errorf("read through a symbolic link: %s", entry)
		}
	}
}

func TestReadEntryIsReadOnlyAndLocal(t *testing.T) {
	readers := map[string]func(string, string) error{
		"ReadEntry": func(project, entry string) error { _, err := ReadEntry(project, entry); return err },
		"Check": func(project, entry string) error {
			return (Preset{}).Check(catalog.CheckContext{ProjectRoot: project, EntryPath: entry})
		},
	}
	for name, read := range readers {
		t.Run(name, func(t *testing.T) {
			for _, route := range []string{"relative missing", "absolute missing", "external missing", "relative parent", "relative link"} {
				t.Run(route, func(t *testing.T) {
					base := t.TempDir()
					project, outside := filepath.Join(base, "project"), filepath.Join(base, "outside")
					for _, dir := range []string{project, outside} {
						if err := os.Mkdir(dir, 0755); err != nil {
							t.Fatal(err)
						}
					}
					entry, err := (Preset{}).Create(catalog.BuildContext{ProjectRoot: project})
					if err != nil {
						t.Fatal(err)
					}
					data, err := os.ReadFile(entry)
					if err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(filepath.Join(base, "outside.html"), data, 0644); err != nil {
						t.Fatal(err)
					}
					if err := os.Symlink(outside, filepath.Join(project, ".dotlink")); err != nil {
						t.Fatal(err)
					}
					t.Chdir(project)
					switch route {
					case "relative missing":
						entry = "missing/nested/page.html"
					case "absolute missing":
						entry = project + "/missing/nested/page.html"
					case "external missing":
						entry = outside + "/missing/nested/page.html"
					case "relative parent":
						entry = "../outside.html"
					case "relative link":
						entry = ".dotlink/../index.html"
					}
					if err := read(project, entry); err == nil {
						t.Error("accepted an unsafe or missing entry")
					}
					for _, dir := range []string{project, outside} {
						if _, err := os.Lstat(filepath.Join(dir, "missing")); !os.IsNotExist(err) {
							t.Errorf("read created a missing directory under %s: %v", dir, err)
						}
					}
				})
			}
		})
	}
}
