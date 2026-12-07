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
	for _, removed := range []string{"prototype-lite", "prototype-full", "dossier", "nonexistent"} {
		if IsValidPreset(removed) {
			t.Fatalf("expected %q preset to be invalid", removed)
		}
	}
	if _, ok := Lookup("app"); ok {
		t.Fatal("expected app alias to be unregistered")
	}
	if ResolveAlias("deck") != PresetSlides {
		t.Fatalf("expected deck alias to resolve to %q, got %q", PresetSlides, ResolveAlias("deck"))
	}
}
