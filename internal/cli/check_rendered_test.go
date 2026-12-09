package cli

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/render"
)

func TestCheckDefaultSkippedAndRenderedUnverifiedWithoutBrowser(t *testing.T) {
	root := isolated(t)
	t.Setenv("BLUEPRINT_NO_BROWSER", "1")
	dir := filepath.Join(root, "sample")
	succeed(t, root, "init", dir)

	staticOut := succeed(t, root, "check", dir, "--json")
	var staticReport checkReport
	if err := json.Unmarshal([]byte(staticOut), &staticReport); err != nil {
		t.Fatalf("invalid static check JSON: %v\n%s", err, staticOut)
	}
	if !staticReport.Pass || staticReport.Rendered != "skipped" {
		t.Fatalf("expected default check to skip rendered pass, got %+v", staticReport)
	}

	code, renderedOut, _ := runCLI(t, root, "check", dir, "--rendered", "--json")
	if code == 0 {
		t.Fatalf("expected non-zero exit when browser is unavailable, stdout=%s", renderedOut)
	}
	var renderedReport checkReport
	if err := json.Unmarshal([]byte(renderedOut), &renderedReport); err != nil {
		t.Fatalf("invalid rendered check JSON: %v\n%s", err, renderedOut)
	}
	if renderedReport.Pass || renderedReport.Rendered != "unverified" || len(renderedReport.Unverified) == 0 {
		t.Fatalf("expected pass=false rendered=unverified, got %+v", renderedReport)
	}
}

func TestSlidesBuildReportsAllCapacityIssues(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "dense-slides")
	put(t, dir, "src/slides.json", `{"title":"Dense","lang":"en"}`)
	put(t, dir, "src/slides.html", `<section><ul><li>1</li><li>2</li><li>3</li><li>4</li><li>5</li><li>6</li><li>7</li><li>8</li><li>9</li></ul><p>`+strings.Repeat("a", 1605)+`</p></section>`)
	succeed(t, root, "init", "--slides", dir)
	code, _, errOut := runCLI(t, root, "build", dir)
	if code == 0 {
		t.Fatal("expected build failure for dense slide")
	}
	if !strings.Contains(errOut, "top-level list items") || !strings.Contains(errOut, "visible characters") {
		t.Fatalf("expected all capacity issues in build error, got: %s", errOut)
	}
}

func TestDocsFilterAriaLabelAndSearchRuntime(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "docs-a11y")
	put(t, dir, "src/docs.json", `{"title":"A11y Docs","lang":"en"}`)
	put(t, dir, "src/docs/README.md", "# Home\n\n## Install\n\nRead [Guide](guide.md#details).\n")
	put(t, dir, "src/docs/guide.md", "# Guide\n\n## Details\n\nRanked search body.\n")
	succeed(t, root, "init", "--docs", dir)
	succeed(t, root, "build", dir)
	built := string(mustRead(t, filepath.Join(dir, "index.html")))
	if !strings.Contains(built, `id="filter" type="search" aria-label="Search documents"`) {
		t.Fatalf("expected aria-label on docs #filter input")
	}
	if !strings.Contains(built, "searchDocuments") || !strings.Contains(built, "scrollToAnchor") {
		t.Fatalf("expected upgraded search and anchor runtime in docs output")
	}
}

func TestCheckRenderedCLIEndToEndWithBrowser(t *testing.T) {
	if _, err := render.DiscoverBrowser(os.Getenv); err != nil {
		t.Skipf("skipping live CLI rendered test: %v", err)
	}
	root := isolated(t)
	dir := filepath.Join(root, "starter-page")
	succeed(t, root, "init", dir)

	out := succeed(t, root, "check", dir, "--rendered", "--json")
	var rep checkReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("invalid rendered JSON: %v\n%s", err, out)
	}
	if !rep.Pass || rep.Rendered != "passed" || rep.Browser == "" {
		t.Fatalf("expected starter page to pass check --rendered, got %+v", rep)
	}

	put(t, dir, "index.html", `<!doctype html><html lang="en"><head><meta charset="utf-8"><link rel="icon" href="data:,"><title>Broken</title><style>body{background:#fff;color:#ddd}</style></head><body><main><p>Low contrast</p></main></body></html>`)
	code, failOut, _ := runCLI(t, root, "check", dir, "--rendered", "--json")
	if code == 0 {
		t.Fatalf("expected non-zero exit on low-contrast page, stdout=%s", failOut)
	}
	var failRep checkReport
	if err := json.Unmarshal([]byte(failOut), &failRep); err != nil {
		t.Fatalf("invalid failed rendered JSON: %v\n%s", err, failOut)
	}
	if failRep.Pass || failRep.Rendered != "failed" || len(failRep.Diagnostics) == 0 {
		t.Fatalf("expected pass=false rendered=failed with diagnostics, got %+v", failRep)
	}
}

func TestPrepareRenderedTargetRejectsUnsafeParentDirForStandaloneAssets(t *testing.T) {
	f, err := os.CreateTemp(os.TempDir(), "blueprint-unsafe-*.html")
	if err != nil {
		t.Fatal(err)
	}
	htmlPath := f.Name()
	defer os.Remove(htmlPath)
	if _, err := f.WriteString(`<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Unsafe</title><link rel="stylesheet" href="./app.css"></head><body><main><p>Hi</p></main></body></html>`); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()

	_, cleanup, prepErr := prepareRenderedTarget(t.Context(), &target{
		Kind:      kindHTML,
		Directory: false,
		Path:      htmlPath,
		Entry:     htmlPath,
	}, 0)
	if cleanup != nil {
		cleanup()
	}
	if prepErr == nil {
		t.Fatalf("expected unsafe temp root parent directory to be rejected for standalone HTML with local assets")
	}
}

func TestCheckStaticFailureEmitsJSONReport(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "broken-slides")
	put(t, dir, "src/slides.json", `{"title":"Broken","lang":"en"}`)
	put(t, dir, "src/slides.html", `<section><h1>Slide</h1><p>Content</p></section>`)
	succeed(t, root, "init", "--slides", dir)
	succeed(t, root, "build", dir)
	if err := os.Remove(filepath.Join(dir, "llms.txt")); err != nil {
		t.Fatal(err)
	}

	code, out, _ := runCLI(t, root, "check", dir, "--json")
	if code == 0 {
		t.Fatalf("expected non-zero exit when slides llms.txt is missing, stdout=%s", out)
	}
	var rep checkReport
	if err := json.Unmarshal([]byte(out), &rep); err != nil {
		t.Fatalf("expected valid JSON report on static check failure: %v\nstdout=%s", err, out)
	}
	if rep.Pass || rep.Status != "static-error" || rep.Rendered != "skipped" || len(rep.Diagnostics) != 1 || rep.Diagnostics[0].Code != "static-check-failed" {
		t.Fatalf("unexpected static failure checkReport: %+v", rep)
	}
}
