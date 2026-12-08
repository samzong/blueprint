package catalog

import "testing"

func TestCanonicalKindsAndLegacyNormalization(t *testing.T) {
	kinds := AllIDs()
	if len(kinds) != 3 {
		t.Fatalf("expected 3 canonical kinds, got %d", len(kinds))
	}
	for _, kind := range kinds {
		if !IsValidKind(string(kind)) {
			t.Fatalf("expected %q to be valid", kind)
		}
	}
	if IsValidKind("nonexistent") || IsValidKind("html") || IsValidKind("pitch") {
		t.Fatal("expected unknown or legacy preset name not to be a canonical kind")
	}

	legacyCases := map[string]Kind{
		"html":           KindPage,
		"architecture":   KindPage,
		"pitch":          KindPage,
		"briefing":       KindPage,
		"dossier":        KindPage,
		"prototype-lite": KindPage,
		"prototype-full": KindPage,
		"progress":       KindPage,
		"slides":         KindSlides,
		"archive":        KindDocs,
	}
	for raw, want := range legacyCases {
		got, ok := NormalizeLegacyPreset(raw)
		if !ok || got != want {
			t.Fatalf("NormalizeLegacyPreset(%q) = (%q, %v), want (%q, true)", raw, got, ok, want)
		}
	}
	if _, ok := NormalizeLegacyPreset("nonexistent"); ok {
		t.Fatal("expected unknown legacy preset to fail normalization")
	}
	if !MatchesStampKind("archive", KindDocs) || !MatchesStampKind("docs", KindDocs) {
		t.Fatal("expected docs to match both docs and legacy archive stamps")
	}
	if !MatchesStampKind("slides", KindSlides) || MatchesStampKind("docs", KindSlides) {
		t.Fatal("unexpected slides stamp kind match")
	}
}
