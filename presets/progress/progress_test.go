package progress

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/workspace"
)

func writeTestFile(t *testing.T, root string, rel string, content string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestProgressRegistrationAndSpec(t *testing.T) {
	p, ok := catalog.Lookup(catalog.PresetProgress)
	if !ok {
		t.Fatal("progress preset not registered")
	}
	spec := p.Spec()
	if spec.ID != catalog.PresetProgress || spec.Delivery != catalog.KindStaticSingle || spec.SupportsUserTheme || !spec.SupportsOutputFlag {
		t.Fatalf("unexpected spec: %+v", spec)
	}
}

func TestProgressEmptyStarterRecompileAndFeatures(t *testing.T) {
	root := t.TempDir()
	p := New()

	entry, err := p.Create(catalog.BuildContext{
		Context:     context.Background(),
		ProjectRoot: root,
	})
	if err != nil {
		t.Fatalf("Create on empty dir failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "src", "progress.json")); err != nil {
		t.Fatalf("expected starter src/progress.json: %v", err)
	}
	if err := p.Check(catalog.CheckContext{
		Context:     context.Background(),
		ProjectRoot: root,
		EntryPath:   entry,
	}); err != nil {
		t.Fatalf("Check on starter failed: %v", err)
	}
	manifest, err := workspace.ReadManifest(root)
	if err != nil || manifest.Preset != catalog.PresetProgress {
		t.Fatalf("unexpected manifest: %+v, err=%v", manifest, err)
	}

	writeTestFile(t, root, "src/progress.json", `{
  "title": "Release Acceptance",
  "lang": "en",
  "goal": "Ship v2 safely.",
  "updated_at": "2026-12-06T09:00:00Z",
  "status": "at_risk",
  "decisions": [
    {
      "question": "Keep legacy tokens?",
      "context": "Existing projects rely on --bp-bg overrides.",
      "recommendation": "Keep legacy token map",
      "links": [{"label": "PR", "url": "https://example.com/pr/1"}]
    }
  ],
  "phases": [
    {
      "id": "phase-1",
      "title": "Core",
      "items": [
        {
          "id": "item-done",
          "title": "Schema parser",
          "status": "done",
          "result": "Validated strict JSON fields.",
          "links": []
        },
        {
          "id": "item-dropped",
          "title": "Legacy shim",
          "status": "dropped",
          "result": "No longer needed.",
          "links": []
        }
      ]
    },
    {
      "id": "phase-2",
      "title": "Verification",
      "items": [
        {
          "id": "item-active",
          "title": "Browser check",
          "status": "active",
          "result": "Running E2E verification.",
          "links": [
            {"label": "L1", "url": "https://example.com/1"},
            {"label": "L2", "url": "https://example.com/2"},
            {"label": "L3", "url": "https://example.com/3"}
          ],
          "session": "lody://session/00000000-0000-0000-0000-000000000001"
        },
        {
          "id": "item-next",
          "title": "Tag release",
          "status": "next",
          "result": "Pending green checks.",
          "links": []
        }
      ]
    }
  ]
}`)
	writeTestFile(t, root, "src/style.css", ":root { --bp-accent: #7c3aed; }\n")

	entry2, err := p.Create(catalog.BuildContext{
		Context:     context.Background(),
		ProjectRoot: root,
	})
	if err != nil {
		t.Fatalf("Recompile failed: %v", err)
	}
	if err := p.Check(catalog.CheckContext{
		Context:     context.Background(),
		ProjectRoot: root,
		EntryPath:   entry2,
	}); err != nil {
		t.Fatalf("Check after recompile failed: %v", err)
	}

	raw, err := os.ReadFile(entry2)
	if err != nil {
		t.Fatal(err)
	}
	htmlStr := string(raw)

	if strings.Contains(htmlStr, "item-dropped") || strings.Contains(htmlStr, "Legacy shim") {
		t.Fatal("dropped item must be excluded from rendered HTML")
	}
	if !strings.Contains(htmlStr, `data-progress-done="1"`) || !strings.Contains(htmlStr, `data-progress-total="3"`) {
		t.Fatalf("unexpected progress counts after filtering dropped item")
	}
	if !strings.Contains(htmlStr, `href="lody://session/00000000-0000-0000-0000-000000000001"`) {
		t.Fatal("lody:// session link was stripped or mangled")
	}
	if !strings.Contains(htmlStr, `data-progress-decisions`) {
		t.Fatal("missing decisions section")
	}
	if !strings.Contains(htmlStr, "--bp-accent: #7c3aed") {
		t.Fatal("missing custom src/style.css")
	}
	if !strings.Contains(htmlStr, "more-links") {
		t.Fatal("expected >2 links to spill into .more-links")
	}

	stageDir := t.TempDir()
	staged, err := p.StageSite(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}, stageDir)
	if err != nil {
		t.Fatalf("StageSite failed: %v", err)
	}
	if !staged.SingleFile || staged.EntryFile != filepath.Join(stageDir, "index.html") {
		t.Fatalf("unexpected staged output: %+v", staged)
	}

	tampered := strings.Replace(htmlStr, "Ship v2 safely.", "Tampered goal.", 1)
	if err := os.WriteFile(entry2, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := p.Check(catalog.CheckContext{Context: context.Background(), ProjectRoot: root, EntryPath: entry2}); err == nil {
		t.Fatal("Check accepted tampered progress HTML")
	}
}

func TestProgressValidationFailures(t *testing.T) {
	p := New()

	t.Run("non-empty-dir-without-source", func(t *testing.T) {
		root := t.TempDir()
		writeTestFile(t, root, "README.md", "existing")
		if _, err := p.Create(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil || !strings.Contains(err.Error(), "must be empty") {
			t.Fatalf("expected non-empty directory error, got %v", err)
		}
	})

	cases := []struct {
		name string
		json string
	}{
		{
			"duplicate-id",
			`{"title":"T","goal":"G","updated_at":"2026-12-06T09:00:00Z","status":"on_track","phases":[{"id":"dup","title":"P1","items":[{"id":"dup","title":"I1","status":"active","result":"R"}]}]}`,
		},
		{
			"missing-timezone",
			`{"title":"T","goal":"G","updated_at":"2026-12-06T09:00:00","status":"on_track","phases":[]}`,
		},
		{
			"invalid-status",
			`{"title":"T","goal":"G","updated_at":"2026-12-06T09:00:00Z","status":"unknown","phases":[]}`,
		},
		{
			"unsafe-session-url",
			`{"title":"T","goal":"G","updated_at":"2026-12-06T09:00:00Z","status":"on_track","phases":[{"id":"p1","title":"P1","items":[{"id":"i1","title":"I1","status":"active","result":"R","session":"javascript:alert(1)"}]}]}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			writeTestFile(t, root, "src/progress.json", tc.json)
			if _, err := p.Create(catalog.BuildContext{Context: context.Background(), ProjectRoot: root}); err == nil {
				t.Fatalf("expected validation error for %s", tc.name)
			}
		})
	}
}
