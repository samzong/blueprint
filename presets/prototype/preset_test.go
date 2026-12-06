package prototype

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/samzong/blueprint/internal/catalog"
)

func put(t *testing.T, root, name, data string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0644); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestLiteCreateRecompileAndFastCheck(t *testing.T) {
	root := t.TempDir()
	p := Lite{}
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	data := read(t, entry)
	for _, want := range []string{`type="module"`, "Count:", "19.", "blueprint:stamp"} {
		if !bytes.Contains(data, []byte(want)) {
			t.Fatalf("missing bundled runtime %q", want)
		}
	}
	for _, unwanted := range []string{"@babel/standalone", `src="https:`, `src="http:`, "esm.sh", "unpkg.com", "__PROJECT_"} {
		if bytes.Contains(data, []byte(unwanted)) {
			t.Fatalf("unexpected runtime dependency %q", unwanted)
		}
	}
	check := catalog.CheckContext{ProjectRoot: root, EntryPath: entry, HTML: data}
	start := time.Now()
	for range 20 {
		if err := p.Check(check); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("fast check mean: %s", time.Since(start)/20)
	put(t, root, "src/App.tsx", string(bytes.ReplaceAll(read(t, filepath.Join(root, "src/App.tsx")), []byte("Count:"), []byte("Updated count:"))))
	if err := p.Check(check); err == nil {
		t.Fatal("accepted stale output after source edit")
	}
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	updated := read(t, entry)
	if !bytes.Contains(updated, []byte("Updated count:")) {
		t.Fatal("did not recompile edited source")
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, HTML: append(updated, 'x')}); err == nil {
		t.Fatal("accepted modified output")
	}
	before := read(t, entry)
	put(t, root, "src/App.tsx", "export default <main")
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root}); err == nil {
		t.Fatal("compiled invalid TSX")
	}
	if !bytes.Equal(before, read(t, entry)) {
		t.Fatal("failed compile damaged previous output")
	}
}

func TestLiteOutputAndLegacyStage(t *testing.T) {
	root := t.TempDir()
	p := Lite{}
	output := filepath.Join(t.TempDir(), "page.html")
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root, OutputPath: output, ThemeID: "paper-mint"}); err != nil {
		t.Fatal(err)
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: output, HTML: read(t, output)}); err != nil {
		t.Fatal(err)
	}
	out, err := p.StageSite(catalog.BuildContext{ProjectRoot: root}, t.TempDir())
	if err != nil || !out.SingleFile {
		t.Fatalf("stage: %+v %v", out, err)
	}
	legacy := t.TempDir()
	put(t, legacy, "index.html", `<!doctype html><html><head><title>Legacy</title></head><body>Direct HTML</body></html>`)
	if err := p.Check(catalog.CheckContext{ProjectRoot: legacy}); err != nil {
		t.Fatal(err)
	}
	out, err = p.StageSite(catalog.BuildContext{ProjectRoot: legacy}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(read(t, out.EntryFile), read(t, filepath.Join(legacy, "index.html"))) {
		t.Fatal("legacy stage changed HTML")
	}
	put(t, legacy, "index.html", `<!doctype html><html><head><title>Legacy</title></head><body><img src="./image.png"></body></html>`)
	if _, err := p.StageSite(catalog.BuildContext{ProjectRoot: legacy}, t.TempDir()); err == nil {
		t.Fatal("accepted local assets in a single-file Artifact")
	}
	put(t, legacy, "index.html", `<html><head></head><body>__PROJECT_TITLE__</body></html>`)
	if err := p.Check(catalog.CheckContext{ProjectRoot: legacy}); err == nil {
		t.Fatal("accepted legacy scaffold tokens")
	}
}

func TestAppZeroNodeAndLocalPackages(t *testing.T) {
	root := t.TempDir()
	p := App{ID: catalog.PresetPrototypeFull}
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if entry != filepath.Join(root, "index.html") {
		t.Fatal(entry)
	}
	if _, err := os.Stat(filepath.Join(root, "node_modules")); !os.IsNotExist(err) {
		t.Fatal("starter requires node_modules")
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	put(t, root, "node_modules/local-demo/package.json", `{"name":"local-demo","main":"index.js"}`)
	put(t, root, "node_modules/local-demo/index.js", `export const label="local package resolved";`)
	put(t, root, "package.json", `{"name":"custom-app"}`)
	put(t, root, "src/App.tsx", `import {label} from "local-demo";export default function App(){return <h1>{label}</h1>}`)
	out, err := p.StageSite(catalog.BuildContext{ProjectRoot: root}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "assets/app.js", "assets/app.css"} {
		if len(read(t, filepath.Join(out.RootDir, name))) == 0 {
			t.Fatal("empty " + name)
		}
	}
	if !bytes.Contains(read(t, filepath.Join(out.RootDir, "assets/app.js")), []byte("local package resolved")) {
		t.Fatal("local module not resolved")
	}
	put(t, root, "src/App.tsx", "export default <main")
	if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err == nil {
		t.Fatal("accepted invalid TSX")
	}
	put(t, root, "src/App.tsx", `export default function App(){return <h1>__PROJECT_TITLE__</h1>}`)
	if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err == nil {
		t.Fatal("accepted unresolved source tokens")
	}
}

func TestLiteScaffoldTitleAsText(t *testing.T) {
	for _, title := range []string{"a{b", "x{1+2}y"} {
		root := filepath.Join(t.TempDir(), title)
		if err := os.Mkdir(root, 0755); err != nil {
			t.Fatal(err)
		}
		entry, err := (Lite{}).Create(catalog.BuildContext{ProjectRoot: root})
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Contains(read(t, entry), []byte(title)) {
			t.Fatal("title did not remain text")
		}
	}
}

func TestLiteIgnoresDependencyExecutables(t *testing.T) {
	root := t.TempDir()
	p := Lite{}
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	put(t, root, "node_modules/local-demo/package.json", `{"name":"local-demo","main":"index.js","bin":"cli.js"}`)
	put(t, root, "node_modules/local-demo/index.js", `export const label="local lite dependency";`)
	put(t, root, "node_modules/local-demo/cli.js", "executable content")
	if err := os.MkdirAll(filepath.Join(root, "node_modules/.bin"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../local-demo/cli.js", filepath.Join(root, "node_modules/.bin/local-demo")); err != nil {
		t.Fatal(err)
	}
	put(t, root, "src/App.tsx", `import {label} from "local-demo";document.getElementById("root").textContent=label;`)
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(read(t, entry), []byte("local lite dependency")) {
		t.Fatal("local dependency not bundled")
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	put(t, root, "node_modules/local-demo/index.js", `export const label="changed lite dependency";`)
	if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err == nil {
		t.Fatal("accepted changed dependency")
	}
}
