package cli

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type outputLog struct {
	mu    sync.Mutex
	data  bytes.Buffer
	lines chan string
}

func (w *outputLog) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n, err := w.data.Write(p)
	if w.lines != nil {
		select {
		case w.lines <- string(p):
		default:
		}
	}
	return n, err
}
func (w *outputLog) String() string { w.mu.Lock(); defer w.mu.Unlock(); return w.data.String() }
func awaitLine(t *testing.T, ctx context.Context, lines <-chan string, contains string) string {
	t.Helper()
	for {
		select {
		case line := <-lines:
			if strings.Contains(line, contains) {
				return line
			}
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", contains, ctx.Err())
			return ""
		}
	}
}
func TestPreviewRebuildAndShutdown(t *testing.T) {
	root := isolated(t)
	dir := fixture(t, root, "slides")
	put(t, root, "config/themes/calm/THEME.md", "# Calm\nReadable type.\n")
	succeed(t, root, "init", "--slides", dir, "--theme", "calm")
	succeed(t, root, "build", dir)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out := &outputLog{lines: make(chan string, 16)}
	errOut := &outputLog{lines: make(chan string, 16)}
	done := make(chan int, 1)
	go func() {
		done <- Execute(ctx, []string{"preview", dir}, Options{CWD: root, In: strings.NewReader(""), Out: out, Err: errOut})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("preview did not stop")
		}
	})
	line := awaitLine(t, ctx, out.lines, "Open ")
	url := strings.TrimSpace(strings.TrimPrefix(line, "Open "))
	get := func() string {
		t.Helper()
		response, err := http.Get(url)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		if response.StatusCode != 200 {
			t.Fatal(response.StatusCode)
		}
		return string(body)
	}
	if body := get(); !strings.Contains(body, "Original") || !strings.Contains(body, "/__blueprint/events") {
		t.Fatal("preview content or live reload missing")
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimSuffix(url, "index.html")+"__blueprint/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	stream, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer stream.Body.Close()
	events := make(chan string, 16)
	go func() {
		scanner := bufio.NewScanner(stream.Body)
		for scanner.Scan() {
			events <- scanner.Text()
		}
	}()
	awaitLine(t, ctx, events, ": connected")
	beforeDisk := string(mustRead(t, filepath.Join(dir, "index.html")))
	put(t, dir, "src/slides.html", `<section><h1>Rebuilt content</h1></section>`)
	awaitLine(t, ctx, events, "event: reload")
	if afterDisk := string(mustRead(t, filepath.Join(dir, "index.html"))); afterDisk != beforeDisk {
		t.Fatal("preview mutated on-disk index.html after src edit")
	}
	if strings.Contains(get(), "Rebuilt content") {
		t.Fatal("preview compiled src/ instead of serving on-disk index.html")
	}
	succeed(t, root, "build", dir)
	awaitLine(t, ctx, events, "event: reload")
	if !strings.Contains(get(), "Rebuilt content") {
		t.Fatal("served stale content after explicit build and reload")
	}
	put(t, dir, "index.html", `<!doctype html><html><head><title>Broken</title><script src="file:///etc/passwd"></script></head><body>Broken</body></html>`)
	awaitLine(t, ctx, errOut.lines, "Preview:")
	if !strings.Contains(get(), "Rebuilt content") {
		t.Fatal("failed restage replaced last good site")
	}
	stream.Body.Close()
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit %d: %s", code, errOut.String())
		}
		done <- code
	case <-time.After(3 * time.Second):
		t.Fatal("shutdown hung")
	}
	if strings.Contains(out.String()+errOut.String(), "\x1b") {
		t.Fatal("ANSI in preview output")
	}
}

func TestPreviewUnmanagedDirectoryBoundary(t *testing.T) {
	root := isolated(t)
	put(t, root, "index.html", `<!doctype html><html><head><title>Safe</title></head><body>Safe</body></html>`)
	ctx, cancel := context.WithCancel(context.Background())
	out := &outputLog{lines: make(chan string, 8)}
	done := make(chan int, 1)
	go func() {
		done <- Execute(ctx, []string{"preview", root}, Options{CWD: root, In: strings.NewReader(""), Out: out, Err: io.Discard})
	}()
	waitCtx, stop := context.WithTimeout(context.Background(), 3*time.Second)
	defer stop()
	t.Cleanup(func() { cancel(); <-done })
	awaitLine(t, waitCtx, out.lines, "Open ")
	broadRoot := filepath.VolumeName(root) + string(filepath.Separator)
	if code, _, _ := runCLI(t, root, "preview", root, "--root", broadRoot); code == 0 {
		t.Fatal("broad root allowed")
	}
	if _, err := os.Stat(filepath.Join(root, ".blueprint.json")); !os.IsNotExist(err) {
		t.Fatal("preview registered unmanaged directory")
	}
}

func TestPreviewStandaloneSVGIsolation(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "mixed")
	put(t, dir, "index.html", completeHTML)
	put(t, dir, "diagram.svg", `<svg xmlns="http://www.w3.org/2000/svg" data-blueprint-diagram="true" viewBox="0 0 640 360"><title>Flow Diagram</title><desc>Standalone SVG</desc><rect width="640" height="360" fill="#ffffff"/></svg>`)
	u, _ := previewFixture(t, root, filepath.Join(dir, "diagram.svg"))
	status, body := fetchPreview(t, u)
	if status != 200 || !strings.Contains(body, "Flow Diagram") || !strings.Contains(body, "#4a515c") {
		t.Fatalf("unexpected SVG preview response: status=%d", status)
	}
	if got := string(mustRead(t, filepath.Join(dir, "index.html"))); got != completeHTML {
		t.Fatal("SVG preview modified sibling index.html")
	}
}

func TestPreviewAnnotateOverlayIsolatedFromDiskAndDeploy(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "demo")
	succeed(t, root, "init", dir, "--no-theme")
	origDisk := string(mustRead(t, filepath.Join(dir, "index.html")))

	u, _ := previewFixture(t, root, dir)
	status, body := fetchPreview(t, u)
	if status != 200 || !strings.Contains(body, `src="/__blueprint/annotate.js"`) || !strings.Contains(body, `data-bp-target="demo/index.html"`) {
		t.Fatalf("expected preview annotate script tag with target label, status=%d body=%s", status, body)
	}
	scriptURL := strings.TrimSuffix(u, "index.html") + "__blueprint/annotate.js"
	scriptStatus, scriptBody := fetchPreview(t, scriptURL)
	if scriptStatus != 200 || !strings.Contains(scriptBody, "data-blueprint-preview-ui") {
		t.Fatalf("expected annotate.js asset, status=%d", scriptStatus)
	}
	afterDisk := string(mustRead(t, filepath.Join(dir, "index.html")))
	if afterDisk != origDisk || strings.Contains(afterDisk, "/__blueprint/annotate.js") {
		t.Fatal("preview mutated on-disk index.html")
	}
	dryRunOut := succeed(t, root, "deploy", dir, "--dry-run", "--json")
	if strings.Contains(dryRunOut, "annotate") {
		t.Fatalf("deploy dry-run must not stage preview annotator: %s", dryRunOut)
	}
}
