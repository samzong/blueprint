package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/render"
)

func TestExportPDFRejectsLangOnOtherFormatsAndMissingBrowser(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "sample")
	succeed(t, root, "init", dir)

	code, _, errOut := runCLI(t, root, "export", dir, "--format", "llms", "--lang", "en")
	if code == 0 || !strings.Contains(errOut, "--lang") {
		t.Fatalf("expected --lang with --format llms to fail, code=%d stderr=%q", code, errOut)
	}

	t.Setenv("BLUEPRINT_NO_BROWSER", "1")
	code, _, errOut = runCLI(t, root, "export", dir, "--format", "pdf")
	if code == 0 {
		t.Fatalf("expected export --format pdf to fail when browser is disabled")
	}
	if strings.TrimSpace(errOut) == "" {
		t.Fatalf("expected descriptive error when browser is unavailable")
	}
}

func TestExportPDFEndToEndAcrossTargets(t *testing.T) {
	if _, err := render.DiscoverBrowser(os.Getenv); err != nil {
		t.Skipf("skipping live PDF export test: %v", err)
	}
	root := isolated(t)

	dir := filepath.Join(root, "bilingual-deck")
	succeed(t, root, "init", dir)
	put(t, dir, "style.css", "body { margin: 0; font-family: system-ui, sans-serif; background: #fff; color: #0f172a; }\n")
	put(t, dir, "index.html", `<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <link rel="icon" href="data:,">
  <link rel="stylesheet" href="./style.css">
  <title>Bilingual Deck</title>
  <style>
    @page { size: 15in 9.375in; margin: 0; }
    body { margin: 0; font-family: system-ui, sans-serif; background: #fff; color: #0f172a; }
    section { min-height: 100vh; padding: 48px; break-before: page; }
    section:first-child { break-before: auto; background: #154c79; color: #fff; }
  </style>
</head>
<body>
  <main>
    <section><h1 id="headline">English Cover</h1></section>
    <section><h2>Second Chapter</h2><p>Printable body copy.</p></section>
  </main>
  <script>
    const q = new URLSearchParams(location.search);
    if ((q.get("lang") || "").toLowerCase() === "fr") {
      document.documentElement.lang = "fr";
      document.getElementById("headline").textContent = "Couverture Francaise";
    }
  </script>
</body>
</html>`)

	succeed(t, root, "export", dir, "--format", "pdf")
	enPDFPath := filepath.Join(dir, "bilingual-deck.pdf")
	enBytes := mustRead(t, enPDFPath)
	if !bytes.HasPrefix(enBytes, []byte("%PDF-")) {
		t.Fatalf("expected %%PDF- header in %s", enPDFPath)
	}
	if pages := bytes.Count(enBytes, []byte("/Type /Page")); pages < 2 {
		t.Fatalf("expected at least 2 PDF pages in %s, got %d", enPDFPath, pages)
	}

	frPDFPath := filepath.Join(dir, "deck-fr.pdf")
	succeed(t, root, "export", dir, "--format", "pdf", "--lang", "fr", "--output", frPDFPath)
	frBytes := mustRead(t, frPDFPath)
	if !bytes.HasPrefix(frBytes, []byte("%PDF-")) {
		t.Fatalf("expected %%PDF- header in %s", frPDFPath)
	}

	dryOut := succeed(t, root, "deploy", dir, "--dry-run", "--json")
	var dryReport struct {
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(dryOut), &dryReport); err != nil {
		t.Fatalf("invalid deploy dry-run JSON: %v\n%s", err, dryOut)
	}
	hasEnPDF := false
	hasFrPDF := false
	for _, f := range dryReport.Files {
		if f.Path == "bilingual-deck.pdf" {
			hasEnPDF = true
		}
		if f.Path == "deck-fr.pdf" {
			hasFrPDF = true
		}
	}
	if !hasEnPDF || !hasFrPDF {
		t.Fatalf("expected deploy dry-run to stage exported PDFs, got %v", dryReport.Files)
	}

	code, _, errOut := runCLI(t, root, "export", dir, "--format", "pdf", "--output", filepath.Join(dir, "index.html"))
	if code == 0 || !strings.Contains(errOut, "refusing to overwrite") {
		t.Fatalf("expected refusal to overwrite index.html, code=%d stderr=%q", code, errOut)
	}

	mdDir := filepath.Join(root, "notes")
	put(t, mdDir, "README.md", "# Notes\n\nMarkdown PDF export test.\n")
	succeed(t, root, "export", mdDir, "--format", "pdf")
	mdPDF := mustRead(t, filepath.Join(mdDir, "notes.pdf"))
	if !bytes.HasPrefix(mdPDF, []byte("%PDF-")) {
		t.Fatalf("expected valid PDF from markdown directory")
	}
	if !bytes.Contains(mdPDF, []byte("/MediaBox [0 0 1080 675")) {
		t.Fatalf("expected 15in x 9.375in landscape MediaBox in markdown PDF")
	}

	svgPath := filepath.Join(root, "arch.svg")
	put(t, root, "arch.svg", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 600 300"><title>Arch</title><desc>Simple architecture diagram</desc><rect width="600" height="300" fill="#fff"/><text x="40" y="140" fill="#0f172a" font-size="24">Diagram</text></svg>`)
	succeed(t, root, "export", svgPath, "--format", "pdf")
	if !bytes.HasPrefix(mustRead(t, filepath.Join(root, "arch.pdf")), []byte("%PDF-")) {
		t.Fatalf("expected valid PDF from standalone SVG")
	}

	unsafeDir := filepath.Join(root, "unsafe")
	succeed(t, root, "init", unsafeDir)
	put(t, unsafeDir, "index.html", `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Unsafe</title></head><body><main><img src="http://127.0.0.1:9/secret.png" alt="blocked"></main></body></html>`)
	code, _, errOut = runCLI(t, root, "export", unsafeDir, "--format", "pdf")
	if code == 0 || !strings.Contains(errOut, "blocked unsafe request") {
		t.Fatalf("expected unsafe local request to fail PDF export, code=%d stderr=%q", code, errOut)
	}

	unsafePrintDir := filepath.Join(root, "unsafe-print")
	succeed(t, root, "init", unsafePrintDir)
	put(t, unsafePrintDir, "index.html", `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Unsafe Print</title></head><body><main><p>Print probe</p></main><script>window.addEventListener("beforeprint", () => { fetch("http://127.0.0.1:9/secret-print").catch(() => {}); });</script></body></html>`)
	code, _, errOut = runCLI(t, root, "export", unsafePrintDir, "--format", "pdf")
	if code == 0 || !strings.Contains(errOut, "blocked unsafe request") {
		t.Fatalf("expected unsafe beforeprint request to fail PDF export, code=%d stderr=%q", code, errOut)
	}
}
