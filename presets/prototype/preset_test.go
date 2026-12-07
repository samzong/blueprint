package prototype

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/themes"
	"github.com/samzong/blueprint/internal/workspace"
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
	for _, want := range []string{`type="module"`, `type="importmap"`, "Count:", "https://esm.sh/react@19", "blueprint:stamp", "@tailwindcss/browser@4"} {
		if !bytes.Contains(data, []byte(want)) {
			t.Fatalf("missing bundled runtime %q", want)
		}
	}
	for _, unwanted := range []string{"@babel/standalone", `src="http:`, "unpkg.com", "__PROJECT_"} {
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

func TestLiteProjectMetadata(t *testing.T) {
	root := t.TempDir()
	p := Lite{}
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.RecordProject(root, catalog.PresetPrototypeLite, entry, "2.0.0-alpha.1"); err != nil {
		t.Fatal(err)
	}
	t.Run("project record", func(t *testing.T) {
		if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err != nil {
			t.Fatal(err)
		}
	})
	if err := workspace.RecordDeployment(root, workspace.Deployment{Account: "account", WorkerName: "worker", Provider: "cloudflare-workers", URL: "https://example.com"}); err != nil {
		t.Fatal(err)
	}
	t.Run("deployment record", func(t *testing.T) {
		if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err != nil {
			t.Fatal(err)
		}
	})
	put(t, root, "src/.DS_Store", "finder metadata")
	t.Run("finder metadata", func(t *testing.T) {
		if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err != nil {
			t.Fatal(err)
		}
	})
	put(t, root, ".blueprint/theme/style.css", ":root { --bp-bg: red; }")
	if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err == nil {
		t.Fatal("ignored changed theme snapshot")
	}
}

func TestLiteCreateThroughAncestorAlias(t *testing.T) {
	parent := t.TempDir()
	alias := filepath.Join(t.TempDir(), "alias")
	if err := os.Symlink(parent, alias); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(alias, "project")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	p := Lite{}
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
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

func TestStageRelativeProjectRoot(t *testing.T) {
	for _, p := range []catalog.Preset{Lite{}, App{ID: catalog.PresetPrototypeFull}} {
		t.Run(string(p.Spec().ID), func(t *testing.T) {
			project := filepath.Join(t.TempDir(), "project")
			if err := os.Mkdir(project, 0755); err != nil {
				t.Fatal(err)
			}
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
		})
	}
}

func TestAppRejectsCaseVariantDestinations(t *testing.T) {
	for _, route := range []string{"ancestor", "project link"} {
		t.Run(route, func(t *testing.T) {
			parent := filepath.Join(t.TempDir(), "Parent")
			project := filepath.Join(parent, "Project")
			if err := os.MkdirAll(project, 0755); err != nil {
				t.Fatal(err)
			}
			variant := filepath.Join(filepath.Dir(parent), "parent")
			info, err := os.Stat(variant)
			if os.IsNotExist(err) {
				t.Skip("filesystem is case-sensitive")
			}
			if err != nil {
				t.Fatal(err)
			}
			original, err := os.Stat(parent)
			if err != nil || !os.SameFile(info, original) {
				t.Fatalf("case variant directory identity: %v", err)
			}
			p := App{ID: catalog.PresetPrototypeFull}
			if _, err := p.Create(catalog.BuildContext{ProjectRoot: project}); err != nil {
				t.Fatal(err)
			}
			outside := t.TempDir()
			destination := variant
			if route == "project link" {
				if err := os.Symlink(outside, filepath.Join(project, ".dotlink")); err != nil {
					t.Fatal(err)
				}
				destination = variant + "/project/.dotlink/site"
			}
			if _, err := p.StageSite(catalog.BuildContext{ProjectRoot: project}, destination); err == nil {
				t.Error("accepted an unsafe destination with different letter casing")
			}
			entries, err := os.ReadDir(outside)
			if err != nil || len(entries) != 0 {
				t.Fatalf("changed the external directory: %v %v", entries, err)
			}
			if _, err := os.Stat(filepath.Join(parent, "index.html")); !os.IsNotExist(err) {
				t.Fatalf("changed the project ancestor: %v", err)
			}
		})
	}
}

func TestCreateAfterThemeSnapshot(t *testing.T) {
	for _, p := range []catalog.Preset{Lite{}, App{ID: catalog.PresetPrototypeFull}, App{ID: catalog.PresetDossier}} {
		t.Run(string(p.Spec().ID), func(t *testing.T) {
			root := t.TempDir()
			themeDir := t.TempDir()
			put(t, themeDir, "STYLE.md", "Use a quiet visual style.")
			theme := themes.EvaluateThemeDirectory(themeDir, "quiet")
			if theme.Validated == nil {
				t.Fatal(theme.Check.Failures)
			}
			ref, err := themes.ApplySnapshot(root, theme.Validated)
			if err != nil {
				t.Fatal(err)
			}
			entry, err := p.Create(catalog.BuildContext{ProjectRoot: root, ThemeID: "quiet"})
			if err != nil {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(root, "src/App.tsx")); err != nil {
				t.Fatal(err)
			}
			if _, err := workspace.RecordProject(root, p.Spec().ID, entry, "2.0.0-alpha.1", workspace.RecordOptions{Theme: ref}); err != nil {
				t.Fatal(err)
			}
			if err := p.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: entry}); err != nil {
				t.Fatal(err)
			}
			if string(read(t, filepath.Join(root, ".blueprint/theme/STYLE.md"))) != "Use a quiet visual style." {
				t.Fatal("changed theme snapshot")
			}
		})
	}
}

func TestLiteRelativeCustomOutput(t *testing.T) {
	project := filepath.Join(t.TempDir(), "custom-project")
	if err := os.Mkdir(project, 0755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(project)
	p := Lite{}
	ctx := catalog.BuildContext{ProjectRoot: ".", OutputPath: "build/page.html"}
	for range 2 {
		entry, err := p.Create(ctx)
		if err != nil {
			t.Fatal(err)
		}
		data := read(t, entry)
		if !bytes.Contains(data, []byte("<title>custom-project</title>")) {
			t.Errorf("project title missing from %s", entry)
		}
		for _, name := range []string{entry, ctx.OutputPath} {
			if err := p.Check(catalog.CheckContext{ProjectRoot: ".", EntryPath: name}); err != nil {
				t.Errorf("check %s: %v", name, err)
			}
		}
	}
}

func TestLiteExternalEntryWithoutHTML(t *testing.T) {
	root := t.TempDir()
	p := Lite{}
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root, OutputPath: filepath.Join(t.TempDir(), "page.html")})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: entry}); err != nil {
		t.Fatal(err)
	}
	out, err := p.StageSite(catalog.BuildContext{ProjectRoot: root}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: out.EntryFile}); err != nil {
		t.Fatal(err)
	}
}

func TestLiteOutputDirectoryIdentity(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "build"), 0755); err != nil {
		t.Fatal(err)
	}
	original, err := os.Stat(filepath.Join(root, "build"))
	if err != nil {
		t.Fatal(err)
	}
	variant, err := os.Stat(filepath.Join(root, "BUILD"))
	if os.IsNotExist(err) {
		t.Skip("filesystem is case-sensitive")
	}
	if err != nil || !os.SameFile(original, variant) {
		t.Fatalf("directory identity: %v", err)
	}
	if err := os.Remove(filepath.Join(root, "build")); err != nil {
		t.Fatal(err)
	}
	p := Lite{}
	ctx := catalog.BuildContext{ProjectRoot: root}
	if _, err := p.Create(ctx); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "build"), 0755); err != nil {
		t.Fatal(err)
	}
	ctx.OutputPath = filepath.Join(root, "BUILD/page.html")
	for range 2 {
		entry, err := p.Create(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: entry}); err != nil {
			t.Fatal(err)
		}
	}
}
