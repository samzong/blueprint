package bundler

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMetadataContainment(t *testing.T) {
	for _, mode := range []string{"relative", "absolute", "nested", "symlink", "package", "ancestor"} {
		t.Run(mode, func(t *testing.T) {
			parent := t.TempDir()
			root := filepath.Join(parent, "project")
			writeFixture(t, root, "main.ts", `document.title="ok";`)
			outside := filepath.Join(parent, "outside.json")
			if err := os.WriteFile(outside, []byte("OUTSIDE_FIXTURE_MARKER"), 0600); err != nil {
				t.Fatal(err)
			}
			switch mode {
			case "relative":
				writeFixture(t, root, "tsconfig.json", `{"extends":"../outside.json"}`)
			case "absolute":
				writeFixture(t, root, "tsconfig.json", `{"extends":"`+outside+`"}`)
			case "nested":
				writeFixture(t, root, "tsconfig.json", `{"extends":"./config/base"}`)
				writeFixture(t, root, "config/base.json", `{"extends":"../../outside.json"}`)
			case "symlink":
				writeFixture(t, root, "tsconfig.json", `{"extends":"./base.json"}`)
				if err := os.Symlink(outside, filepath.Join(root, "base.json")); err != nil {
					t.Fatal(err)
				}
			case "package":
				writeFixture(t, root, "main.ts", `import "custom";`)
				if err := os.MkdirAll(filepath.Join(root, "node_modules/custom"), 0755); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(outside, filepath.Join(root, "node_modules/custom/package.json")); err != nil {
					t.Fatal(err)
				}
			case "ancestor":
				writeFixture(t, parent, "package.json", "OUTSIDE_FIXTURE_MARKER")
			}
			_, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: root, EntryPath: "main.ts"})
			if (err == nil && mode != "ancestor") || (err != nil && strings.Contains(err.Error(), "OUTSIDE_FIXTURE_MARKER")) {
				t.Fatalf("metadata boundary failed: %v", err)
			}
		})
	}
}

func TestConfigInheritanceDependencies(t *testing.T) {
	root := t.TempDir()
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, "tsconfig.json", "{\n// local configuration\n\"extends\":[\"./config/base\",\"@local/config\"],\n\"compilerOptions\":{\"strict\":true,},\n}")
	writeFixture(t, root, "config/base.json", `{"compilerOptions":{"paths":{"@value":["../src/value.ts"]}}}`)
	writeFixture(t, root, "node_modules/@local/config/package.json", `{"tsconfig":"base.json"}`)
	writeFixture(t, root, "node_modules/@local/config/base.json", `{"compilerOptions":{"jsx":"react-jsx"}}`)
	writeFixture(t, root, "src/main.ts", `import {value} from "@value";document.title=value;`)
	writeFixture(t, root, "src/value.ts", `export const value="inherited-alias";`)
	result, err := BundleAppDir(context.Background(), AppBundleOptions{ProjectRoot: root, EntryPath: "src/main.ts", OutDir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	js, err := os.ReadFile(filepath.Join(result.OutDir, result.JSRelPath))
	if err != nil || !bytes.Contains(js, []byte("inherited-alias")) {
		t.Fatalf("inherited alias was not bundled: %v", err)
	}
	for _, dependency := range []string{"tsconfig.json", "config/base.json", "node_modules/@local/config/package.json", "node_modules/@local/config/base.json"} {
		found := false
		for _, name := range result.SourceFiles {
			found = found || name == filepath.Join(root, dependency)
		}
		if !found {
			t.Errorf("missing configuration dependency: %s", dependency)
		}
	}
}
