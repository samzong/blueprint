package bundler

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/evanw/esbuild/pkg/api"
)

const counterEntry = `import {useState,useMemo} from "react";
import {createRoot} from "react-dom/client";
function Counter(){const [count,setCount]=useState(0);const label=useMemo(()=>"Count: "+count,[count]);return <button id="counter" className="bg-bp-accent text-white px-4 py-2 rounded-lg hover:bg-blue-700" onClick={()=>setCount(count+1)}>{label}</button>};
createRoot(document.getElementById("root")!).render(<Counter/>);`

func writeFixture(t testing.TB, root, name, content string) {
	t.Helper()
	path := filepath.Join(root, name)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatal(err)
	}
}

func TestInlineZeroNode(t *testing.T) {
	root := t.TempDir()
	html, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: root, SourceCode: []byte(counterEntry), Title: `A <title>`, Lang: `en" onload="bad`, Minify: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"<!doctype html>", `id="root"`, `type="module"`, `type="importmap"`, `https://esm.sh/react@19`, `https://esm.sh/react-dom@19/client?external=react`, `A &lt;title&gt;`, "--bp-accent", DefaultTailwindBrowserCDNURL, `type="text/tailwindcss"`, "--color-bp-accent: var(--bp-accent)", "Count:"} {
		if !bytes.Contains(html, []byte(want)) {
			t.Errorf("missing %q", want)
		}
	}
	for _, bad := range []string{"@babel/standalone", `N0("react")`, `require("react")`} {
		if bytes.Contains(html, []byte(bad)) {
			t.Errorf("unexpected runtime dependency %s", bad)
		}
	}
	if bytes.Index(html, []byte(`type="importmap"`)) > bytes.Index(html, []byte(`type="module"`)) {
		t.Fatal("importmap must appear before module script")
	}
	if _, err = os.Stat(filepath.Join(root, "node_modules")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("zero-node fixture acquired node_modules")
	}
}

func TestLocalPackageWithEmbeddedReact(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "node_modules/custom-pkg/package.json", `{"name":"custom-pkg","exports":"./index.js","type":"module"}`)
	writeFixture(t, root, "node_modules/custom-pkg/index.js", `export const greeting="local package works";`)
	source := `import {greeting} from "custom-pkg";` + counterEntry + `document.title=greeting;`
	html, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: root, SourceCode: []byte(source)})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(html, []byte("local package works")) {
		t.Fatal("local package was not bundled")
	}
}

func TestLocalReactWins(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "node_modules/react/package.json", `{"name":"react","main":"index.js"}`)
	writeFixture(t, root, "node_modules/react/index.js", `export const version="local-react-marker";`)
	html, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: root, SourceCode: []byte(`import {version} from "react";document.title=version;`)})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(html, []byte("local-react-marker")) {
		t.Fatal("embedded React displaced local React")
	}
}

func TestInlineClosingTags(t *testing.T) {
	html, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: t.TempDir(), SourceCode: []byte("document.title='<" + "/ScRiPt>demo';"), ExtraCSS: `body::after{content:"<` + `/STYLE>demo"}`})
	if err != nil {
		t.Fatal(err)
	}
	if n := bytes.Count(bytes.ToLower(html[bytes.Index(html, []byte(`<script type="module">`)):]), []byte("</script")); n != 1 {
		t.Fatalf("HTML contains %d script terminators", n)
	}
	if n := bytes.Count(bytes.ToLower(html), []byte("</style")); n != 2 {
		t.Fatalf("HTML contains %d style terminators", n)
	}
}

func TestDiagnosticsAndCancellation(t *testing.T) {
	for _, source := range []string{`const x = <div>`, `import "./missing-local";`, `import "missing-pkg/style.css";`} {
		_, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: t.TempDir(), EntryPath: "src/main.tsx", SourceCode: []byte(source)})
		var compilerError *CompileError
		if !errors.As(err, &compilerError) || len(compilerError.Diagnostics) == 0 || compilerError.Diagnostics[0].Line < 1 || compilerError.Diagnostics[0].Column < 1 {
			t.Fatalf("missing structured location for %q: %v", source, err)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := BundleInlineHTML(ctx, InlineBundleOptions{ProjectRoot: t.TempDir(), SourceCode: []byte(counterEntry)}); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancel: %v", err)
	}
}

func TestContainment(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	if err := os.Mkdir(root, 0755); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, parent, "outside.ts", `export const secret="outside-root-marker"`)
	if err := os.Symlink(filepath.Join(parent, "outside.ts"), filepath.Join(root, "linked.ts")); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, root, "tsconfig.json", `{"compilerOptions":{"baseUrl":".","paths":{"@outside":["../outside.ts"]}}}`)
	for _, path := range []string{"../outside.ts", "./linked.ts", "@outside", filepath.Join(parent, "outside.ts")} {
		t.Run(path, func(t *testing.T) {
			_, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: root, SourceCode: []byte(`import {secret} from "` + filepath.ToSlash(path) + `";document.title=secret;`)})
			if err == nil || !strings.Contains(err.Error(), "escapes ProjectRoot") {
				t.Fatalf("outside import accepted: %v", err)
			}
		})
	}
	if err := os.Symlink(parent, filepath.Join(root, "node_modules")); err != nil {
		t.Fatal(err)
	}
	_, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: root, SourceCode: []byte(`import "outside.ts";`)})
	if err == nil {
		t.Fatal("outside node_modules import accepted")
	}
}

func appFixture(t testing.TB) string {
	root := t.TempDir()
	writeFixture(t, root, "src/main.tsx", `import {createRoot} from "react-dom/client";import {App} from "./App";import "./style.css";createRoot(document.getElementById("root")!).render(<App/>);`)
	writeFixture(t, root, "src/App.tsx", `import data from "./data.json";import logo from "./logo.svg";export function App(){return <main className="grid md:grid-cols-2 p-6"><img src={logo}/><h1 className="text-2xl">{data.title}</h1></main>}`)
	writeFixture(t, root, "src/data.json", `{"title":"Bundled app"}`)
	writeFixture(t, root, "src/logo.svg", `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><path d="M0 0h1v1H0z"/></svg>`)
	writeFixture(t, root, "src/style.css", `main{padding:9px}.custom{color:red}`)
	writeFixture(t, root, "public/favicon.txt", "static-public")
	writeFixture(t, root, "index.html", `<!doctype html><html lang="fr"><head><title>Keep me</title><meta name="author" content="Blueprint"><link rel="stylesheet" href="/src/style.css"></head><body><div id="root"></div><script type="module" src="/src/main.tsx"></script></body></html>`)
	return root
}

func TestAppDirectory(t *testing.T) {
	root := appFixture(t)
	root, _ = filepath.EvalSymlinks(root)
	out := filepath.Join(t.TempDir(), "dist")
	result, err := BundleAppDir(context.Background(), AppBundleOptions{ProjectRoot: root, EntryPath: "src/main.tsx", OutDir: out, ThemeCSS: ":root{--bp-accent:purple}", ExtraCSS: "main{color:blue}", Minify: true})
	if err != nil {
		t.Fatal(err)
	}
	html, err := os.ReadFile(result.EntryHTML)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"Keep me", `lang="fr"`, `name="author"`, `type="importmap"`, `https://esm.sh/react-dom@19/client?external=react`, DefaultTailwindBrowserCDNURL, `type="text/tailwindcss"`, `href="./assets/app.css"`, `src="./assets/app.js"`} {
		if !bytes.Contains(html, []byte(want)) {
			t.Errorf("missing shell data: %s", want)
		}
	}
	if bytes.Contains(html, []byte("/src/")) {
		t.Fatal("development assets remain")
	}
	css, err := os.ReadFile(filepath.Join(out, result.CSSRelPath))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Index(css, []byte("@layer base")) > bytes.Index(css, []byte("--bp-accent:purple")) || bytes.Index(css, []byte("--bp-accent:purple")) > bytes.Index(css, []byte("padding:9px")) || !bytes.HasSuffix(css, []byte("main{color:blue}")) {
		t.Fatal("CSS cascade order changed")
	}
	js, err := os.ReadFile(filepath.Join(out, result.JSRelPath))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(js, []byte("data:image/svg+xml")) {
		t.Fatal("SVG import is not inline")
	}
	if data, err := os.ReadFile(filepath.Join(out, "favicon.txt")); err != nil || string(data) != "static-public" {
		t.Fatalf("public copy: %s %v", data, err)
	}
	for _, name := range []string{"src/main.tsx", "src/App.tsx", "src/data.json", "src/logo.svg", "src/style.css", "index.html", "public/favicon.txt"} {
		found := false
		for _, file := range result.SourceFiles {
			if file == filepath.Join(root, name) {
				found = true
			}
		}
		if !found {
			t.Errorf("untracked source: %s", name)
		}
	}
	parsed := api.Transform(string(js), api.TransformOptions{Loader: api.LoaderJS, Target: api.ES2022})
	if len(parsed.Errors) != 0 {
		t.Fatal(parsed.Errors)
	}
}

func TestPublicAndOutputSafety(t *testing.T) {
	for _, mode := range []string{"public-symlink", "public-collision", "output-symlink", "output-ancestor"} {
		t.Run(mode, func(t *testing.T) {
			root := appFixture(t)
			out := filepath.Join(t.TempDir(), "dist")
			switch mode {
			case "public-symlink":
				if err := os.Symlink(t.TempDir(), filepath.Join(root, "public", "escape")); err != nil {
					t.Fatal(err)
				}
			case "public-collision":
				writeFixture(t, root, "public/assets/app.js", "overwrite")
			case "output-symlink":
				if err := os.Symlink(t.TempDir(), out); err != nil {
					t.Fatal(err)
				}
			case "output-ancestor":
				out = filepath.Dir(root)
			}
			if _, err := BundleAppDir(context.Background(), AppBundleOptions{ProjectRoot: root, EntryPath: "src/main.tsx", OutDir: out}); err == nil {
				t.Fatal("unsafe staging accepted")
			}
		})
	}
}

func TestOutputDirectorySymlinkIsolation(t *testing.T) {
	for _, existing := range []bool{false, true} {
		t.Run(fmt.Sprint(existing), func(t *testing.T) {
			root := appFixture(t)
			outside := t.TempDir()
			if existing {
				writeFixture(t, outside, "dist/index.html", "outside-sentinel")
			}
			if err := os.Symlink(outside, filepath.Join(root, "symdir")); err != nil {
				t.Fatal(err)
			}
			_, err := BundleAppDir(context.Background(), AppBundleOptions{ProjectRoot: root, EntryPath: "src/main.tsx", OutDir: filepath.Join(root, "symdir", "dist")})
			if err == nil {
				t.Fatal("output traversed a directory symlink")
			}
			if existing {
				data, err := os.ReadFile(filepath.Join(outside, "dist/index.html"))
				if err != nil || string(data) != "outside-sentinel" {
					t.Fatalf("outside output changed: %v", err)
				}
			} else if _, err := os.Stat(filepath.Join(outside, "dist")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("outside output created: %v", err)
			}
		})
	}
}

func TestOutputHardlinkIsolation(t *testing.T) {
	root := appFixture(t)
	parent := t.TempDir()
	out := filepath.Join(parent, "dist")
	writeFixture(t, parent, "outside.txt", "outside-sentinel")
	if err := os.MkdirAll(filepath.Join(out, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(parent, "outside.txt"), filepath.Join(out, "assets/app.js")); err != nil {
		t.Fatal(err)
	}
	if _, err := BundleAppDir(context.Background(), AppBundleOptions{ProjectRoot: root, EntryPath: "src/main.tsx", OutDir: out}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(parent, "outside.txt"))
	if err != nil || string(data) != "outside-sentinel" {
		t.Fatalf("output changed another file: %v", err)
	}
}

func BenchmarkZeroNodeBundle(b *testing.B) {
	root := appFixture(b)
	for b.Loop() {
		if _, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: root, EntryPath: "src/main.tsx", Minify: true}); err != nil {
			b.Fatal(err)
		}
	}
}

func TestThirdPartyBarePackagesMapToESMImportMap(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "package.json", `{"dependencies":{"lucide-react":"^0.511.0","recharts":"2.15.3"}}`)
	source := `import { useState } from "react";
import { createRoot } from "react-dom/client";
import { ArrowRight } from "lucide-react";
import { AreaChart } from "recharts";
function Demo(){ const [n] = useState(1); return <div><ArrowRight /><AreaChart data={[]} />{n}</div>; }
createRoot(document.getElementById("root")!).render(<Demo />);`
	html, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: root, EntryPath: "src/App.tsx", SourceCode: []byte(source), Minify: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`"react":"https://esm.sh/react@19"`,
		`"react-dom":"https://esm.sh/react-dom@19?external=react"`,
		`"react-dom/client":"https://esm.sh/react-dom@19/client?external=react"`,
		`"react/jsx-runtime":"https://esm.sh/react@19/jsx-runtime?external=react"`,
		`"lucide-react":"https://esm.sh/lucide-react@^0.511.0?external=react,react-dom"`,
		`"recharts":"https://esm.sh/recharts@2.15.3?external=react,react-dom"`,
	} {
		if !bytes.Contains(html, []byte(want)) {
			t.Fatalf("missing importmap entry %s in:\n%s", want, html)
		}
	}
}

func TestTailwindCSSImportShimWithoutNodeModules(t *testing.T) {
	root := t.TempDir()
	writeFixture(t, root, "src/index.css", `@import "tailwindcss";`+"\n"+`.custom-card{border-radius:12px}`)
	writeFixture(t, root, "src/main.tsx", `import "./index.css";`+"\n"+counterEntry)
	out := t.TempDir()
	result, err := BundleAppDir(context.Background(), AppBundleOptions{ProjectRoot: root, EntryPath: "src/main.tsx", OutDir: out, Minify: true})
	if err != nil {
		t.Fatalf("expected tailwindcss import shim to succeed without node_modules: %v", err)
	}
	html, err := os.ReadFile(result.EntryHTML)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(html, []byte(DefaultTailwindBrowserCDNURL)) || !bytes.Contains(html, []byte(`type="text/tailwindcss"`)) {
		t.Fatalf("missing Tailwind browser CDN runtime in %s", result.EntryHTML)
	}
	css, err := os.ReadFile(filepath.Join(out, "assets", "app.css"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(css, []byte("custom-card")) {
		t.Fatalf("missing custom CSS in %s: %s", result.EntryHTML, css)
	}
}

func TestAppHTMLMergesExistingImportMapAndAvoidsDuplicateTailwind(t *testing.T) {
	root := appFixture(t)
	writeFixture(t, root, "index.html", `<!doctype html><html><head><title>Custom</title><script type="importmap">{"imports":{"react":"https://custom.cdn/react"}}</script><script src="https://cdn.jsdelivr.net/npm/@tailwindcss/browser@4"></script></head><body><div id="root"></div><script type="module" src="/src/main.tsx"></script></body></html>`)
	out := filepath.Join(t.TempDir(), "dist")
	result, err := BundleAppDir(context.Background(), AppBundleOptions{ProjectRoot: root, EntryPath: "src/main.tsx", OutDir: out, Minify: true})
	if err != nil {
		t.Fatal(err)
	}
	html, err := os.ReadFile(result.EntryHTML)
	if err != nil {
		t.Fatal(err)
	}
	if count := bytes.Count(html, []byte("@tailwindcss/browser")); count != 1 {
		t.Fatalf("expected 1 Tailwind browser script, got %d", count)
	}
	if count := bytes.Count(html, []byte(`type="importmap"`)); count != 1 {
		t.Fatalf("expected 1 merged importmap, got %d", count)
	}
	if !bytes.Contains(html, []byte(`"react":"https://custom.cdn/react"`)) {
		t.Fatalf("existing user importmap override was lost:\n%s", html)
	}
	if !bytes.Contains(html, []byte(`"react-dom/client":"https://esm.sh/react-dom@19/client?external=react"`)) {
		t.Fatalf("missing merged default importmap entry:\n%s", html)
	}
}

func TestCustomCDNEnvironmentOverrides(t *testing.T) {
	t.Setenv("BLUEPRINT_TAILWIND_CDN", "https://mirror.example/tailwind.js")
	t.Setenv("BLUEPRINT_ESM_CDN", "https://mirror.example/esm/")
	html, err := BundleInlineHTML(context.Background(), InlineBundleOptions{ProjectRoot: t.TempDir(), SourceCode: []byte(counterEntry), Minify: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`src="https://mirror.example/tailwind.js"`, `"react":"https://mirror.example/esm/react@19"`} {
		if !bytes.Contains(html, []byte(want)) {
			t.Fatalf("missing custom CDN override %s", want)
		}
	}
}
