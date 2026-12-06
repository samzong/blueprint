package html

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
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
	if _, err := WriteOutput(root, "alias/index.html", []byte("content")); err == nil {
		t.Fatal("followed output directory link")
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
