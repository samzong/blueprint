package dossier

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
)

func TestDossierZeroNodeAndLocalPackages(t *testing.T) {
	p, ok := catalog.Lookup(catalog.PresetDossier)
	if !ok || p.Spec().Delivery != catalog.KindBundledApp {
		t.Fatal("dossier registration missing")
	}
	root := t.TempDir()
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "node_modules")); !os.IsNotExist(err) {
		t.Fatal("starter requires node_modules")
	}
	packageDir := filepath.Join(root, "node_modules/local-evidence")
	if err := os.MkdirAll(packageDir, 0755); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{
		"node_modules/local-evidence/package.json": `{"name":"local-evidence","main":"index.js"}`,
		"node_modules/local-evidence/index.js":     `export const evidence="local evidence package";`,
		"src/App.tsx":                              `import {evidence} from "local-evidence";export default function App(){return <h1>{evidence}</h1>}`,
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(data), 0644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := p.StageSite(catalog.BuildContext{ProjectRoot: root}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"index.html", "assets/app.js", "assets/app.css"} {
		data, err := os.ReadFile(filepath.Join(out.RootDir, name))
		if err != nil || len(data) == 0 {
			t.Fatalf("%s: %v", name, err)
		}
		if name == "assets/app.js" && !bytes.Contains(data, []byte("local evidence package")) {
			t.Fatal("local package not bundled")
		}
	}
	if err := os.WriteFile(filepath.Join(root, "src/App.tsx"), []byte("export default <main"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root}); err == nil {
		t.Fatal("accepted invalid dossier source")
	}
}
