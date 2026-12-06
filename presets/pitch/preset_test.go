package pitch_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/presets/pitch"
)

func TestOpenSectionsAndOptionalChrome(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	put := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	put("src/pitch.json", `{"title":"Free pitch","lang":"en"}`)
	put("src/sections.html", `<section><h1>Any story</h1><img src="logo.svg"></section><section id="section-01"><h2>Evidence</h2></section>`)
	put("logo.svg", `<svg xmlns="http://www.w3.org/2000/svg"></svg>`)
	p := pitch.New()
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(entry)
	if !bytes.Contains(content, []byte(`id="section-01-auto"`)) || !bytes.Contains(content, []byte("data:image/svg+xml;base64,")) {
		t.Fatal("section IDs or image inlining missing")
	}
	if bytes.Contains(content, []byte(`<header class="bp-brand">`)) || bytes.Contains(content, []byte(`<footer class="bp-footer">`)) {
		t.Fatal("empty chrome rendered")
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, HTML: content}); err != nil {
		t.Fatal(err)
	}
	put("src/pitch.json", `{"title":"Free pitch","brand":"Example","brandLogo":"logo.svg","brandTagline":"A tagline","brandUrl":"https://example.com","date":"2026-12-06","footer":"A footer"}`)
	entry, err = p.Create(catalog.BuildContext{ProjectRoot: root, OutputPath: "build/pitch.html"})
	if err != nil {
		t.Fatal(err)
	}
	content, _ = os.ReadFile(entry)
	for _, want := range []string{`<header class="bp-brand">`, `<footer class="bp-footer">`, "A tagline", "A footer", "2026-12-06"} {
		if !bytes.Contains(content, []byte(want)) {
			t.Fatalf("missing %s", want)
		}
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: entry}); err != nil {
		t.Fatal(err)
	}
	put("logo.svg", "<svg>Changed brand asset</svg>")
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, HTML: content}); err == nil {
		t.Fatal("stale root image accepted")
	}
	if _, err := p.StageSite(catalog.BuildContext{ProjectRoot: root}, t.TempDir()); err != nil {
		t.Fatal(err)
	}
	put("src/sections.html", `<article>Missing sections</article>`)
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root}); err == nil {
		t.Fatal("empty pitch accepted")
	}
}
