package workspace

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestRetiredProgressManifest(t *testing.T) {
	dir := t.TempDir()
	plain := fixtureManifest()
	plain.Preset = "progress"
	if err := WriteManifest(dir, plain); err != nil {
		t.Fatalf("plain retired progress manifest failed: %v", err)
	}
	if _, err := ReadManifest(dir); err != nil {
		t.Fatalf("plain retired progress manifest unreadable: %v", err)
	}
	if _, err := RecordProject(dir, "progress", filepath.Join(dir, "index.html"), "2.0.0"); err == nil {
		t.Fatal("RecordProject accepted retired progress preset")
	}
	themed := fixtureManifest()
	themed.Preset = "progress"
	themed.Theme = &ThemeRef{ID: "custom", SHA256: strings.Repeat("a", 64)}
	if err := WriteManifest(dir, themed); err == nil {
		t.Fatal("retired progress manifest accepted theme metadata")
	}
	raw, _ := json.Marshal(themed)
	writeFixture(t, filepath.Join(dir, ManifestFilename), string(raw))
	if _, err := ReadManifest(dir); err == nil {
		t.Fatal("ReadManifest accepted theme metadata on retired progress preset")
	}
}
