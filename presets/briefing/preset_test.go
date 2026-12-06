package briefing_test

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/presets/briefing"
)

func TestOneFreeformSlideAndLocalizedRuntime(t *testing.T) {
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, "src"), 0755); err != nil {
		t.Fatal(err)
	}
	put := func(name, value string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, "src", name), []byte(value), 0644); err != nil {
			t.Fatal(err)
		}
	}
	put("briefing.json", `{"title":"Brief","lang":"zh-CN"}`)
	put("slides.html", `<section class="custom"><h1>Free composition</h1></section>`)
	p := briefing.New()
	entry, err := p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	content, _ := os.ReadFile(entry)
	for _, want := range []string{`class="custom slide"`, `id="slide-01"`, `class="slide-num"`, `data-deck-labels=`, `&#34;next&#34;:`} {
		if !bytes.Contains(content, []byte(want)) {
			t.Fatalf("missing %s", want)
		}
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, HTML: content}); err != nil {
		t.Fatal(err)
	}
	put("briefing.json", `{"title":"Brief","slideNumbers":false}`)
	entry, err = p.Create(catalog.BuildContext{ProjectRoot: root})
	if err != nil {
		t.Fatal(err)
	}
	content, _ = os.ReadFile(entry)
	if bytes.Contains(content, []byte(`<div class="slide-num">`)) {
		t.Fatal("disabled slide badge rendered")
	}
	site, err := p.StageSite(catalog.BuildContext{ProjectRoot: root}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Check(catalog.CheckContext{ProjectRoot: root, EntryPath: site.EntryFile}); err != nil {
		t.Fatal(err)
	}
	put("style.css", `body{background:url(file:///tmp/secret)}`)
	if _, err := p.Create(catalog.BuildContext{ProjectRoot: root}); err == nil {
		t.Fatal("unsafe CSS accepted")
	}
}
