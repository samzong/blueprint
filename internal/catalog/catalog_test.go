package catalog

import "testing"

func TestCanonicalPresetIDs(t *testing.T) {
	ids := AllIDs()
	if len(ids) != 10 {
		t.Fatalf("expected 10 canonical presets, got %d", len(ids))
	}
	for _, id := range ids {
		if !IsValidPreset(string(id)) {
			t.Fatalf("expected %q to be valid", id)
		}
	}
	if IsValidPreset("nonexistent") {
		t.Fatal("expected unknown preset to be invalid")
	}
}
