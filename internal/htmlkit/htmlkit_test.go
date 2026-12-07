package htmlkit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestInspectCSS_EscapesCommentsAndImageSet(t *testing.T) {
	cssInput := []byte(`
		/* url(file:///ignored/in-comment.png) @import "ignored.css"; */
		@import "styles/theme.css";
		.hero {
			background: url("assets/hero.png");
			mask: \75rl('assets/mask.svg');
			list-style-image: url(\2e /assets/bullet\2e png);
			border-image: image-set("assets/border-1x.webp" type("image/webp") 1x, url(assets/border-2x.png) 2x);
			cursor: -webkit-image-set('assets/cur.png' 1x, 'https://cdn.example.com/cur2.png' 2x);
		}
		.evil1 { background: url("fi\6c e:///etc/passwd"); }
		.evil2 { background: url(.blueprint/secret.png); }
		.evil3 { background: url(sub/%2egit/config); }
	`)

	ins := InspectCSS(cssInput)
	if !ins.HasFileURL {
		t.Fatalf("expected HasFileURL=true for escaped file URL")
	}
	if !ins.HasImport {
		t.Fatalf("expected HasImport=true")
	}

	wantContains := []string{
		"styles/theme.css",
		"assets/hero.png",
		"assets/mask.svg",
		"./assets/bullet.png",
		"assets/border-1x.webp",
		"assets/border-2x.png",
		"assets/cur.png",
		"https://cdn.example.com/cur2.png",
		"file:///etc/passwd",
		".blueprint/secret.png",
		"sub/%2egit/config",
	}
	gotSet := make(map[string]bool, len(ins.URLs))
	for _, u := range ins.URLs {
		gotSet[u] = true
	}
	for _, want := range wantContains {
		if !gotSet[want] {
			t.Errorf("missing extracted CSS URL %q in %v", want, ins.URLs)
		}
	}
	for _, unexpected := range []string{"ignored.css", "file:///ignored/in-comment.png", "image/webp"} {
		if gotSet[unexpected] {
			t.Errorf("unexpected CSS URL %q extracted from comment or type()", unexpected)
		}
	}
	if len(ins.HiddenPaths) != 2 {
		t.Fatalf("expected 2 hidden paths, got %v", ins.HiddenPaths)
	}
}

func TestInspectHTML_SrcsetDataCommasAndMarkers(t *testing.T) {
	htmlInput := []byte(`<!DOCTYPE html>
<html>
<head>
	<title>  Blueprint V2   </title>
	<style>
		.bg { background-image: url("assets/bg.webp"); }
	</style>
</head>
<body data-background-image="assets/slide-bg.png">
	<!-- {{ignored_comment}} -->
	<img srcset="data:image/png;base64,iVBORw0KGgo= 1x, assets/hero-2x.png 2x">
	<img srcset="data:image/png;base64,AAAA, assets/comma-next.png 2x">
	<link rel="preload" as="image" imagesrcset="assets/pre1.png 1x, https://cdn.example.com/pre2.png 2x">
	<video poster="assets/poster.jpg"></video>
	<svg><title>Diagram Title</title><image xlink:href="assets/icon.svg"/></svg>
	<script>const ok = "{{not_an_unresolved_marker}}";</script>
	<p>Hello {{unresolved_name}}</p>
</body>
</html>`)

	ins := InspectHTML(htmlInput)
	if !ins.HasDoctype {
		t.Errorf("expected HasDoctype=true")
	}
	if ins.Title != "Blueprint V2" {
		t.Errorf("expected Title=%q, got %q", "Blueprint V2", ins.Title)
	}
	if !ins.HasUnresolvedMarker {
		t.Errorf("expected HasUnresolvedMarker=true")
	}
	if ins.HasFileURL {
		t.Errorf("expected HasFileURL=false")
	}

	wantLocal := []string{
		"assets/bg.webp",
		"assets/slide-bg.png",
		"assets/hero-2x.png",
		"assets/comma-next.png",
		"assets/pre1.png",
		"assets/poster.jpg",
		"assets/icon.svg",
	}
	if len(ins.LocalAssets) != len(wantLocal) {
		t.Fatalf("local assets mismatch: got %v, want %v", ins.LocalAssets, wantLocal)
	}
	for i := range wantLocal {
		if ins.LocalAssets[i] != wantLocal[i] {
			t.Errorf("local asset[%d] = %q, want %q", i, ins.LocalAssets[i], wantLocal[i])
		}
	}

	scriptOnlyHTML := []byte(`<!DOCTYPE html><html><head><title>OK</title></head><body><!-- {{c}} --><script>var x="{{a}}";</script><p>clean</p></body></html>`)
	if err := CheckDocumentBasics("index.html", scriptOnlyHTML); err != nil {
		t.Fatalf("unexpected error for clean document: %v", err)
	}
}

func TestCheckDocumentBasics_Errors(t *testing.T) {
	bad := []byte(`<div data-x="{{token}}"><img src="fi&#x6c;e:///etc/passwd"></div>`)
	err := CheckDocumentBasics("bad.html", bad)
	if err == nil {
		t.Fatal("expected error for incomplete document with marker and file URL")
	}
	msg := err.Error()
	for _, want := range []string{"missing <html>", "missing <head>", "missing <body>", "contains unresolved template markers", "contains file:// URLs"} {
		if !strings.Contains(msg, want) {
			t.Errorf("expected %q in error %q", want, msg)
		}
	}
}

func TestCheckExternalHTML(t *testing.T) {
	withLocal := []byte(`<html><head></head><body><img src="assets/logo.png"></body></html>`)
	if _, err := CheckExternalHTML("index.html", withLocal, false); err == nil {
		t.Fatal("expected error when allowLocalAssets=false")
	}
	assets, err := CheckExternalHTML("index.html", withLocal, true)
	if err != nil {
		t.Fatalf("unexpected error when allowLocalAssets=true: %v", err)
	}
	if len(assets) != 1 || assets[0] != "assets/logo.png" {
		t.Fatalf("unexpected assets: %v", assets)
	}

	withHidden := []byte(`<html><head></head><body><img src=".blueprint/theme/logo.png"></body></html>`)
	if _, err := CheckExternalHTML("index.html", withHidden, true); err == nil {
		t.Fatal("expected error for .blueprint hidden asset")
	}

	withFileCSS := []byte(`<html><head><style>.a{background:url("file:///tmp/a.png")}</style></head><body></body></html>`)
	if _, err := CheckExternalHTML("index.html", withFileCSS, true); err == nil {
		t.Fatal("expected error for file:// URL in style")
	}
}

func TestInlineLocalImages_SuccessAndContainment(t *testing.T) {
	tmp := t.TempDir()
	srcRoot := filepath.Join(tmp, "src")
	projRoot := tmp
	outsideDir := t.TempDir()

	if err := os.MkdirAll(filepath.Join(srcRoot, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n', 0x00}
	svgBytes := []byte(`<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10"><rect width="10" height="10"/></svg>`)
	icoBytes := []byte{0x00, 0x00, 0x01, 0x00}

	if err := os.WriteFile(filepath.Join(srcRoot, "assets", "pic.png"), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projRoot, "brand.svg"), svgBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcRoot, "assets", "fav.ico"), icoBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outsideDir, "secret.png"), pngBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outsideDir, "secret.png"), filepath.Join(srcRoot, "assets", "escape.png")); err != nil {
		t.Fatal(err)
	}

	fragment := []byte(`<section data-background-image="assets/pic.png"><img src="brand.svg"><video poster="assets/fav.ico"></video><svg><image xlink:href="assets/pic.png"/></svg><img src="https://example.com/remote.png"></section>`)
	inlined, refs, err := InlineLocalImages(fragment, []string{srcRoot, projRoot})
	if err != nil {
		t.Fatalf("InlineLocalImages failed: %v", err)
	}
	outStr := string(inlined)
	if !strings.Contains(outStr, "data:image/png;base64,") {
		t.Errorf("expected inlined png data URI in %s", outStr)
	}
	if !strings.Contains(outStr, "data:image/svg+xml;base64,") {
		t.Errorf("expected inlined svg data URI in %s", outStr)
	}
	if !strings.Contains(outStr, "data:image/x-icon;base64,") {
		t.Errorf("expected inlined ico data URI in %s", outStr)
	}
	if !strings.Contains(outStr, "https://example.com/remote.png") {
		t.Errorf("expected remote URL preserved in %s", outStr)
	}
	if len(refs) != 3 {
		t.Fatalf("expected 3 unique referenced files, got %v", refs)
	}

	if _, _, err := InlineLocalImages([]byte(`<img src="assets/escape.png">`), []string{srcRoot}); err == nil {
		t.Fatal("expected symlink escape error")
	}
	if _, _, err := InlineLocalImages([]byte(`<img src="../outside.png">`), []string{srcRoot}); err == nil {
		t.Fatal("expected parent traversal error")
	}
	if _, _, err := InlineLocalImages([]byte(`<img src="file:///etc/passwd">`), []string{srcRoot}); err == nil {
		t.Fatal("expected file:// URL error")
	}
}

func TestSourceHashAndFastStamp(t *testing.T) {
	tmp := t.TempDir()
	f1 := filepath.Join(tmp, "src", "slides.html")
	f2 := filepath.Join(tmp, "src", "style.css")
	if err := os.MkdirAll(filepath.Dir(f1), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f1, []byte("<section><h1>Hi</h1></section>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(f2, []byte("body { color: #111; }"), 0o644); err != nil {
		t.Fatal(err)
	}

	h1, err := ComputeSourceHash(tmp, []string{f2, f1})
	if err != nil {
		t.Fatal(err)
	}
	h2, err := ComputeSourceHash(tmp, []string{"src/slides.html", "src/style.css"})
	if err != nil {
		t.Fatal(err)
	}
	if h1 != h2 || len(h1) != 64 {
		t.Fatalf("expected deterministic 64-hex hash, got %q vs %q", h1, h2)
	}

	entry := filepath.Join(tmp, "index.html")
	if err := os.WriteFile(entry, []byte("<html></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	oldTime := time.Now().Add(-2 * time.Minute)
	newTime := time.Now().Add(2 * time.Minute)
	_ = os.Chtimes(f1, oldTime, oldTime)
	_ = os.Chtimes(f2, oldTime, oldTime)
	newer, err := SourceNewerThanEntry([]string{f1, f2}, entry)
	if err != nil || newer {
		t.Fatalf("expected SourceNewerThanEntry=false, got %v, %v", newer, err)
	}
	_ = os.Chtimes(f2, newTime, newTime)
	newer, err = SourceNewerThanEntry([]string{f1, f2}, entry)
	if err != nil || !newer {
		t.Fatalf("expected SourceNewerThanEntry=true, got %v, %v", newer, err)
	}

	doc := []byte("<!DOCTYPE html><html><head><title>Deck</title></head><body>" + strings.Repeat("<p>Fast stamp verification payload line.</p>", 12000) + "</body></html>")
	stamped := InjectBuildStamp(doc, "slides", h1)
	if !VerifyFastCheck(stamped, "slides", h1) {
		t.Fatal("expected VerifyFastCheck=true on freshly stamped document")
	}

	reStamped := InjectBuildStamp(stamped, "slides", h1)
	if string(reStamped) != string(stamped) {
		t.Fatal("expected InjectBuildStamp to be idempotent")
	}

	start := time.Now()
	ok := VerifyFastCheck(stamped, "slides", h1)
	elapsed := time.Since(start)
	if !ok {
		t.Fatal("expected VerifyFastCheck=true")
	}
	if elapsed >= 3*time.Millisecond {
		t.Fatalf("expected VerifyFastCheck under 3ms on ~500KB HTML, took %v", elapsed)
	}

	tampered := append([]byte(nil), stamped...)
	tampered[len(tampered)-10] ^= 0x01
	if VerifyFastCheck(tampered, "slides", h1) {
		t.Fatal("expected tampered HTML to fail VerifyFastCheck")
	}
	if VerifyFastCheck(stamped, "pitch", h1) {
		t.Fatal("expected wrong preset to fail VerifyFastCheck")
	}
	if VerifyFastCheck(stamped, "slides", strings.Repeat("0", 64)) {
		t.Fatal("expected wrong source hash to fail VerifyFastCheck")
	}

	fragment := []byte(`<section><h2>Fragment</h2></section>`)
	stampedFrag := InjectBuildStamp(fragment, "pitch", h1)
	if !VerifyFastCheck(stampedFrag, "pitch", h1) {
		t.Fatal("expected fragment stamp to verify")
	}
	tamperedFrag := append(stampedFrag, ' ')
	if VerifyFastCheck(tamperedFrag, "pitch", h1) {
		t.Fatal("expected tampered fragment to fail VerifyFastCheck")
	}
}

func TestCheckPresentationCapacity_OpenAesthetics(t *testing.T) {
	cleanOpen := []byte(`<!DOCTYPE html><html><body>
		<section class="custom-cover" id="opening"><h1>Arbitrary Structure</h1><p>No #hero, #solution, #cta, .slide-tag, or .slide-inner required.</p><aside class="notes">` + strings.Repeat("speaker note ", 150) + `</aside></section>
		<section><ul><li>1</li><li>2</li><li>3</li><li>4</li><li>5</li><li>6</li><li>7</li><li>8</li></ul></section>
		<section data-density="allow"><p>` + strings.Repeat("word ", 250) + `</p></section>
	</body></html>`)
	if issues := CheckPresentationCapacity(cleanOpen); len(issues) != 0 {
		t.Fatalf("expected 0 issues for valid open-aesthetics slides, got %v", issues)
	}

	overflow := []byte(`
		<section>
			<ul><li>1</li><li>2</li><li>3</li><li>4</li><li>5</li><li>6</li><li>7</li><li>8</li><li>9</li></ul>
		</section>
		<section>
			<p>` + strings.Repeat("a", 1601) + `</p>
		</section>
		<section>
			<ul><li>L1<ul><li>L2<ul><li>L3<ul><li>L4</li></ul></li></ul></li></ul></li></ul>
		</section>
		<section class="notes">
			<p>` + strings.Repeat("b", 1601) + `</p>
		</section>
		<section>
			<div class="notes">` + strings.Repeat("c", 1601) + `</div>
		</section>
	`)
	issues := CheckPresentationCapacity(overflow)
	if len(issues) != 5 {
		t.Fatalf("expected 5 capacity issues, got %v", issues)
	}
	if issues[3].Index != 3 || issues[3].Code != "text-overflow" {
		t.Errorf("unexpected issue[3]: %+v", issues[3])
	}
	if issues[4].Index != 4 || issues[4].Code != "text-overflow" {
		t.Errorf("unexpected issue[4]: %+v", issues[4])
	}
	if issues[0].Index != 0 || issues[0].Code != "too-many-list-items" {
		t.Errorf("unexpected issue[0]: %+v", issues[0])
	}
	if issues[1].Index != 1 || issues[1].Code != "text-overflow" {
		t.Errorf("unexpected issue[1]: %+v", issues[1])
	}
	if issues[2].Index != 2 || issues[2].Code != "deep-list-nesting" {
		t.Errorf("unexpected issue[2]: %+v", issues[2])
	}
}

func BenchmarkVerifyFastCheck512KB(b *testing.B) {
	doc := []byte("<!DOCTYPE html><html><head><title>Bench</title></head><body>" + strings.Repeat("<p>Blueprint v2 zero-alloc fast check payload.</p>", 10500) + "</body></html>")
	hash := strings.Repeat("a", 64)
	stamped := InjectBuildStamp(doc, "slides", hash)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if !VerifyFastCheck(stamped, "slides", hash) {
			b.Fatal("VerifyFastCheck failed")
		}
	}
}

func BenchmarkInspectCSS(b *testing.B) {
	cssInput := []byte(strings.Repeat(`.card { background: url("assets/bg.png"); color: #111; border-radius: 8px; } `, 100))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = InspectCSS(cssInput)
	}
}
