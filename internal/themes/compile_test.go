package themes

import (
	"strings"
	"testing"
)

func TestCompileAssetsInlinesThemeCSSAndScript(t *testing.T) {
	theme := &ValidatedTheme{
		ID: "stage",
		Metadata: ThemeMetadata{
			ID:      "stage",
			Version: "0.1.0",
			Kind:    "slides",
			Palettes: map[string]ModePalette{
				"light": {
					Surfaces: map[string]string{"bg": "#f7f8fb"},
					Text:     map[string]string{"fg": "#10131a"},
					Marks:    map[string]string{"accent": "#0033ff"},
				},
			},
		},
		Files: []ThemeFile{
			{RelativePath: "THEME.md", Content: []byte("# Stage\n\nStage deck theme.\n")},
			{RelativePath: "assets/badge.svg", Content: []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="4" height="4"/>`)},
			{RelativePath: "assets/theme.css", Content: []byte(`@layer theme { .stage-badge { background-image: url("./badge.svg"); mask-image: url("#local-mask"); } }`)},
			{RelativePath: "assets/theme.js", Content: []byte(`document.documentElement.dataset.stage = "ready";`)},
		},
	}

	cssOut, jsOut, err := CompileAssets(theme)
	if err != nil {
		t.Fatalf("CompileAssets failed: %v", err)
	}
	for _, want := range []string{
		"@layer theme {",
		"--bp-accent:#0033ff;",
		".stage-badge",
		"data:image/svg+xml;base64,",
		`url("#local-mask")`,
	} {
		if !strings.Contains(cssOut, want) {
			t.Fatalf("compiled CSS missing %q:\n%s", want, cssOut)
		}
	}
	if strings.Contains(cssOut, "./badge.svg") {
		t.Fatalf("compiled CSS did not inline relative asset:\n%s", cssOut)
	}
	if jsOut != `document.documentElement.dataset.stage = "ready";` {
		t.Fatalf("unexpected compiled JS: %q", jsOut)
	}
}

func TestCompileAssetsRejectsUnsafeThemeScript(t *testing.T) {
	theme := &ValidatedTheme{
		ID: "unsafe",
		Files: []ThemeFile{
			{RelativePath: "assets/theme.js", Content: []byte(`console.log("</script>")`)},
		},
	}
	if _, _, err := CompileAssets(theme); err == nil || !strings.Contains(err.Error(), "</script") {
		t.Fatalf("expected </script rejection, got %v", err)
	}
}
