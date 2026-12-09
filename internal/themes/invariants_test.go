package themes_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/themes"
)

func TestThemeFrontmatterInvariantsValidationAndJSONCompatibility(t *testing.T) {
	dir := t.TempDir()
	themeMD := `---
id: editorial
version: 0.1.0
description: Editorial layout with measured gaps
invariants: |
  {
    "typography": { "bodyMinPx": 15, "bodyMaxPx": 18, "h1ToBodyMinRatio": 1.8, "maxDistinctSizes": 5 },
    "desktopGaps": [{ "from": "header", "to": "main", "minPx": 32, "maxPx": 80 }],
    "narrowGaps": [{ "from": "header", "to": "main", "minPx": 16, "maxPx": 48 }],
    "forbiddenSelectors": [".banned-pill"],
    "requiredSelectors": ["main"]
  }
---

# Editorial

Clean spacing and clear hierarchy.
`
	if err := os.WriteFile(filepath.Join(dir, "THEME.md"), []byte(themeMD), 0o644); err != nil {
		t.Fatal(err)
	}
	validated, err := themes.ValidateTheme(dir, "editorial")
	if err != nil {
		t.Fatalf("expected valid invariants theme, got %v", err)
	}
	if validated.Metadata.Invariants == nil || len(validated.Metadata.Invariants.DesktopGaps) != 1 {
		t.Fatalf("expected parsed desktopGaps, got %+v", validated.Metadata.Invariants)
	}
	if validated.Metadata.Invariants.Typography == nil || *validated.Metadata.Invariants.Typography.BodyMinPx != 15 {
		t.Fatalf("expected bodyMinPx=15, got %+v", validated.Metadata.Invariants.Typography)
	}

	pkgOut := filepath.Join(t.TempDir(), "editorial.bptheme")
	if _, err := themes.Pack(dir, pkgOut); err != nil {
		t.Fatalf("pack failed: %v", err)
	}
	zr, err := zip.OpenReader(pkgOut)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name == "theme.json" {
			rc, err := f.Open()
			if err != nil {
				t.Fatal(err)
			}
			var buf bytes.Buffer
			_, _ = buf.ReadFrom(rc)
			_ = rc.Close()
			var raw map[string]any
			if err := json.Unmarshal(buf.Bytes(), &raw); err != nil {
				t.Fatal(err)
			}
			if _, leaked := raw["invariants"]; leaked {
				t.Fatalf("invariants must not leak into theme.json: %s", buf.String())
			}
		}
	}

	invalidCases := []struct {
		name string
		raw  string
	}{
		{"unknown-field", `{"unknown": true}`},
		{"negative-min", `{"desktopGaps":[{"from":"header","to":"main","minPx":-4}]}`},
		{"max-below-min", `{"desktopGaps":[{"from":"header","to":"main","minPx":40,"maxPx":20}]}`},
		{"empty-selector", `{"forbiddenSelectors":["  "]}`},
		{"bad-axis", `{"desktopGaps":[{"from":"header","to":"main","axis":"diagonal","minPx":10}]}`},
	}
	for _, tc := range invalidCases {
		t.Run(tc.name, func(t *testing.T) {
			badDir := t.TempDir()
			md := "---\nid: bad\ninvariants: " + tc.raw + "\n---\n# Bad\nBody.\n"
			if err := os.WriteFile(filepath.Join(badDir, "THEME.md"), []byte(md), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := themes.ValidateTheme(badDir, "bad"); err == nil || !strings.Contains(err.Error(), "invariants") {
				t.Fatalf("expected invariants error for %s, got %v", tc.name, err)
			}
		})
	}

	initDir := filepath.Join(t.TempDir(), "fresh-kit")
	if _, err := themes.Init(initDir, catalog.KindPage, "light"); err != nil {
		t.Fatal(err)
	}
	rawJSON, err := os.ReadFile(filepath.Join(initDir, "theme.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawJSON), "invariants") {
		t.Fatalf("theme init must not write invariants to theme.json: %s", rawJSON)
	}
}
