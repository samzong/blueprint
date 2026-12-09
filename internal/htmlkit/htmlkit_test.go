package htmlkit

import (
	"strings"
	"testing"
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

func BenchmarkInspectCSS(b *testing.B) {
	cssInput := []byte(strings.Repeat(`.card { background: url("assets/bg.png"); color: #111; border-radius: 8px; } `, 100))
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = InspectCSS(cssInput)
	}
}
