package catalog

import "testing"

func TestCanonicalPresetIDs(t *testing.T) {
	ids := AllIDs()
	if len(ids) != 7 {
		t.Fatalf("expected 7 canonical presets, got %d", len(ids))
	}
	for _, id := range ids {
		if !IsValidPreset(string(id)) {
			t.Fatalf("expected %q to be valid", id)
		}
	}
	if IsValidPreset("nonexistent") {
		t.Fatal("expected unknown preset to be invalid")
	}
	if ResolveAlias("deck") != PresetSlides {
		t.Fatalf("expected deck alias to resolve to %q, got %q", PresetSlides, ResolveAlias("deck"))
	}
}
