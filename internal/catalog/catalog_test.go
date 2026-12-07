package catalog

import "testing"

func TestCanonicalPresetIDs(t *testing.T) {
	ids := AllIDs()
	if len(ids) != 6 {
		t.Fatalf("expected 6 canonical presets, got %d", len(ids))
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
	for _, retired := range []string{"prototype-lite", "prototype-full", "dossier", "progress"} {
		if !IsRetiredPreset(retired) || IsValidPreset(retired) {
			t.Fatalf("expected %q to be retired and not active", retired)
		}
	}
	if IsRetiredPreset(string(PresetHTML)) || IsRetiredPreset("nonexistent") {
		t.Fatal("active or unknown preset must not be marked retired")
	}
}
