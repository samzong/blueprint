package themes

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/workspace"
)

func TestKitMetadataFallback(t *testing.T) {
	markdown := []byte("---\r\nid: calm\r\nversion: '1.2.3-rc.1+build.2'\r\ndescription: >-\r\n  Readable type\r\n  and clear space.\r\n---\r\n# Calm\r\n")
	for _, data := range [][]byte{nil, []byte(`{}`), []byte(`{"description":""}`)} {
		metadata, err := ParseMetadata(data, markdown)
		if err != nil || metadata.ID != "calm" || metadata.Version != "1.2.3-rc.1+build.2" || metadata.Description != "Readable type and clear space." {
			t.Fatalf("fallback: %+v %v", metadata, err)
		}
	}
	metadata, err := ParseMetadata([]byte(`{"version":"2.0.0","description":"JSON wins"}`), markdown)
	if err != nil || metadata.Version != "2.0.0" || metadata.Description != "JSON wins" {
		t.Fatalf("JSON priority: %+v %v", metadata, err)
	}
	for _, version := range []string{"", "1.0", "01.2.3", "1.2.3-01", "1.2.3-", "1.2.3+", "v1.2.3", "1.2.3\n"} {
		if _, err := ParseMetadata([]byte(`{"version":"`+strings.ReplaceAll(version, "\n", `\n`)+`"}`), markdown); err == nil {
			t.Fatalf("invalid JSON version accepted: %q", version)
		}
		if _, err := ParseMetadata(nil, []byte("---\nversion: '"+version+"'\n---\nBody")); err == nil {
			t.Fatalf("invalid frontmatter version accepted: %q", version)
		}
	}
	if _, err := ParseMetadata(nil, []byte("---\ndescription: Only metadata\n---\n")); err == nil {
		t.Fatal("frontmatter-only Theme accepted")
	}
	root := themeFixture(t, `{"id":"other"}`)
	if _, err := ValidateTheme(root, "calm"); err == nil {
		t.Fatal("mismatched ID accepted")
	}
}

func TestKitAssetBoundary(t *testing.T) {
	for _, item := range []struct{ name, content string }{
		{"scripts/run.sh", "exit 0"},
		{"assets/scripts/run.js", "console.log(1)"},
		{"assets/run.py", "pass"},
		{"run.js", "console.log(1)"},
		{"assets/raw.html", "<h1>Unsafe</h1>"},
		{"assets/nested/a.css", "p {background:url(https://example.com/bg.png)}"},
		{"assets/nested/a.css", `@import "other.css";`},
		{"assets/nested/a.css", `@\69mport "other.css";`},
		{"assets/nested/a.css", "p{background:url(//example.com/a)}"},
		{"assets/nested/a.css", "p{background:url(data:image/png;base64,a)}"},
		{"assets/nested/a.css", "p{background:url(file:/tmp/a)}"},
		{"assets/nested/a.css", "p{background:url(javascript:alert)}"},
		{"assets/nested/a.css", "p{background:url(../../THEME.md)}"},
		{"assets/nested/a.css", "p{background:url(../.git/a.svg)}"},
		{"assets/nested/a.css", "p{background:url(../%2egit/a.svg)}"},
		{"assets/nested/a.css", "p{background:url(missing.svg)}"},
		{"assets/nested/a.css", "</StYlE><script>alert(1)</script>"},
		{"assets/nested/a.css", string([]byte{255})},
	} {
		t.Run(item.name+item.content, func(t *testing.T) {
			root := themeFixture(t, "")
			put(t, root, "assets/nested/other.css", "p{color:inherit}")
			put(t, root, item.name, item.content)
			if _, err := ValidateTheme(root, "calm"); err == nil {
				t.Fatal("unsafe asset accepted")
			}
		})
	}
	root := themeFixture(t, `{"brand":{"logo":"logo.svg"}}`)
	put(t, root, "logo.svg", "<svg/>")
	put(t, root, "assets/bg.SVG", "<svg/>")
	put(t, root, "assets/nested/a.CSS", "p{background:url(../bg.SVG#shape);filter:url(#shape)}")
	if _, err := ValidateTheme(root, "calm"); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(root, "unknown"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateTheme(root, "calm"); err == nil {
		t.Fatal("unknown empty directory accepted")
	}
}

func TestKitPaletteAssets(t *testing.T) {
	root := themeFixture(t, `{"palettes":{"light":{"surfaces":{"bg":"#fff"},"text":{"fg":"#000"}}}}`)
	put(t, root, "assets/theme.css", "@layer theme {:root{--bg:#fff;--fg:#777;}}")
	if _, err := ValidateTheme(root, "calm"); err == nil {
		t.Fatal("asset palette mismatch accepted")
	}
	put(t, root, "assets/theme.css", "@layer theme {:root{--bg:#fff;--fg:#000;}}")
	if _, err := ValidateTheme(root, "calm"); err != nil {
		t.Fatal(err)
	}
}

func TestThemeRefAssetPaths(t *testing.T) {
	for _, name := range []string{"../escape", "assets/theme/../custom.css", "assets/theme/.git/a.css", "assets/theme/a\\b.css", "assets/custom.css", "/assets/theme/a.css", "assets/theme/a.css:"} {
		ref := &workspace.ThemeRef{ID: "calm", SHA256: strings.Repeat("a", 64), Assets: map[string]string{name: strings.Repeat("b", 64)}}
		if workspace.ValidateThemeRef(ref) == nil {
			t.Fatalf("unsafe asset path accepted: %q", name)
		}
	}
}
