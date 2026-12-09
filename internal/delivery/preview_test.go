package delivery

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestAvailablePortIsLoopbackPort(t *testing.T) {
	port, err := AvailablePort()
	if err != nil {
		t.Fatalf("AvailablePort failed: %v", err)
	}
	if port <= 0 || port > 65535 {
		t.Fatalf("unexpected port: %d", port)
	}
}

func TestPreviewLoopbackSecurityAndInjection(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	extraRoot := t.TempDir()

	origHTML := "<!doctype html><html><body><h1>Slide</h1></body></html>"
	if err := os.WriteFile(filepath.Join(root, "index.html"), []byte(origHTML), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "index.html"), []byte("<html><body>Sub</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "app.js"), []byte("console.log('ok');"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "style.css"), []byte("body{margin:0}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".env"), []byte("SECRET=123"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("junk"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".git", "HEAD"), []byte("ref: refs/heads/main"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, ".blueprint"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".blueprint", "state.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "node_modules", "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "node_modules", "pkg", "index.js"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "secret.txt"), []byte("outside"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(root, "escape.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, ".env"), filepath.Join(root, "public.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(extraRoot, "extra.json"), []byte(`{"ok":true}`), 0o644); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := StartPreview(ctx, PreviewOptions{
		RootDir:        root,
		AdditionalRoot: extraRoot,
		EntryPath:      filepath.Join(root, "index.html"),
		TargetLabel:    `.local/demo/"quoted"<index.html>`,
	})
	if err != nil {
		t.Fatalf("StartPreview failed: %v", err)
	}
	defer srv.Close()

	if !strings.HasPrefix(srv.Addr(), "127.0.0.1:") {
		t.Fatalf("expected 127.0.0.1 binding, got %s", srv.Addr())
	}
	if !strings.HasPrefix(srv.URL(), "http://127.0.0.1:") {
		t.Fatalf("expected 127.0.0.1 URL, got %s", srv.URL())
	}

	client := &http.Client{
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}

	resp, err := client.Get(srv.URL())
	if err != nil {
		t.Fatal(err)
	}
	bodyBytes, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for index, got %d", resp.StatusCode)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "text/html") {
		t.Fatalf("expected text/html content-type, got %q", ct)
	}
	if cc := resp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control: no-store, got %q", cc)
	}
	body := string(bodyBytes)
	if !strings.Contains(body, "/__blueprint/events") || !strings.Contains(body, "__bp_scroll") {
		t.Fatalf("expected live-reload script in HTML response, got %s", body)
	}
	if !strings.Contains(body, `src="/__blueprint/annotate.js"`) || !strings.Contains(body, `data-bp-target=".local/demo/&#34;quoted&#34;&lt;index.html&gt;"`) {
		t.Fatalf("expected escaped annotate script tag in HTML response, got %s", body)
	}
	diskBytes, err := os.ReadFile(filepath.Join(root, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if string(diskBytes) != origHTML {
		t.Fatalf("disk HTML mutated: %s", string(diskBytes))
	}

	annotateResp, err := client.Get("http://" + srv.Addr() + "/__blueprint/annotate.js")
	if err != nil {
		t.Fatal(err)
	}
	annotateBytes, _ := io.ReadAll(annotateResp.Body)
	annotateResp.Body.Close()
	if annotateResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 for annotate.js, got %d", annotateResp.StatusCode)
	}
	if ct := annotateResp.Header.Get("Content-Type"); ct != "application/javascript; charset=utf-8" {
		t.Fatalf("unexpected annotate.js content-type: %q", ct)
	}
	if cc := annotateResp.Header.Get("Cache-Control"); cc != "no-store" {
		t.Fatalf("expected Cache-Control: no-store for annotate.js, got %q", cc)
	}
	if nosniff := annotateResp.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Fatalf("expected X-Content-Type-Options: nosniff, got %q", nosniff)
	}
	if !strings.Contains(string(annotateBytes), "data-blueprint-preview-ui") || !strings.Contains(string(annotateBytes), `attachShadow({ mode: "closed" })`) {
		t.Fatalf("unexpected annotate.js content")
	}

	headReq, err := http.NewRequest(http.MethodHead, "http://"+srv.Addr()+"/__blueprint/annotate.js", nil)
	if err != nil {
		t.Fatal(err)
	}
	headResp, err := client.Do(headReq)
	if err != nil {
		t.Fatal(err)
	}
	headBody, _ := io.ReadAll(headResp.Body)
	headResp.Body.Close()
	if headResp.StatusCode != http.StatusOK || len(headBody) != 0 {
		t.Fatalf("expected 200 with empty HEAD body, got %d len=%d", headResp.StatusCode, len(headBody))
	}

	postResp, err := client.Post("http://"+srv.Addr()+"/__blueprint/annotate.js", "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	postResp.Body.Close()
	if postResp.StatusCode != http.StatusMethodNotAllowed || postResp.Header.Get("Allow") != "GET, HEAD" {
		t.Fatalf("expected 405 Allow GET, HEAD for POST annotate.js, got %d Allow=%q", postResp.StatusCode, postResp.Header.Get("Allow"))
	}

	jsResp, err := client.Get("http://" + srv.Addr() + "/app.js")
	if err != nil {
		t.Fatal(err)
	}
	jsBody, _ := io.ReadAll(jsResp.Body)
	jsResp.Body.Close()
	if string(jsBody) != "console.log('ok');" {
		t.Fatalf("expected non-HTML asset untouched, got %q", string(jsBody))
	}

	subResp, err := client.Get("http://" + srv.Addr() + "/sub/")
	if err != nil {
		t.Fatal(err)
	}
	subBody, _ := io.ReadAll(subResp.Body)
	subResp.Body.Close()
	if subResp.StatusCode != http.StatusOK || !strings.Contains(string(subBody), "Sub") {
		t.Fatalf("expected directory index.html resolution, got %d %s", subResp.StatusCode, string(subBody))
	}

	extraResp, err := client.Get("http://" + srv.Addr() + "/extra.json")
	if err != nil {
		t.Fatal(err)
	}
	extraResp.Body.Close()
	if extraResp.StatusCode != http.StatusOK || !strings.Contains(extraResp.Header.Get("Content-Type"), "application/json") {
		t.Fatalf("expected additional root asset with json content type, got %d %q", extraResp.StatusCode, extraResp.Header.Get("Content-Type"))
	}

	blockedPaths := []struct {
		path string
		want []int
	}{
		{path: "/.env", want: []int{http.StatusNotFound, http.StatusForbidden}},
		{path: "/.DS_Store", want: []int{http.StatusNotFound, http.StatusForbidden}},
		{path: "/.git/HEAD", want: []int{http.StatusNotFound, http.StatusForbidden}},
		{path: "/.blueprint/state.json", want: []int{http.StatusNotFound, http.StatusForbidden}},
		{path: "/node_modules/pkg/index.js", want: []int{http.StatusNotFound, http.StatusForbidden}},
		{path: "/../secret.txt", want: []int{http.StatusForbidden}},
		{path: "/%2e%2e/secret.txt", want: []int{http.StatusForbidden}},
		{path: "/escape.txt", want: []int{http.StatusForbidden}},
		{path: "/public.txt", want: []int{http.StatusNotFound, http.StatusForbidden}},
	}
	for _, tc := range blockedPaths {
		r, err := client.Get("http://" + srv.Addr() + tc.path)
		if err != nil {
			t.Fatalf("GET %s failed: %v", tc.path, err)
		}
		r.Body.Close()
		matched := false
		for _, code := range tc.want {
			if r.StatusCode == code {
				matched = true
				break
			}
		}
		if !matched {
			t.Fatalf("GET %s returned %d, expected one of %v", tc.path, r.StatusCode, tc.want)
		}
	}

	rebindReq, err := http.NewRequest(http.MethodGet, "http://"+srv.Addr()+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	rebindReq.Host = "evil.example:8080"
	rebindResp, err := client.Do(rebindReq)
	if err != nil {
		t.Fatal(err)
	}
	rebindResp.Body.Close()
	if rebindResp.StatusCode != http.StatusMisdirectedRequest {
		t.Fatalf("expected 421 for disallowed Host header, got %d", rebindResp.StatusCode)
	}
}

func TestPreviewWatcherTriggersRebuildAndSSE(t *testing.T) {
	srcDir := t.TempDir()
	outDir1 := t.TempDir()
	outDir2 := t.TempDir()

	if err := os.WriteFile(filepath.Join(srcDir, "slide.md"), []byte("# v1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir1, "index.html"), []byte("<html><body>v1</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outDir2, "index.html"), []byte("<html><body>v2</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	rebuiltCh := make(chan struct{}, 4)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := StartPreview(ctx, PreviewOptions{
		RootDir:    outDir1,
		WatchPaths: []string{srcDir},
		Rebuild: func(ctx context.Context) (string, error) {
			select {
			case rebuiltCh <- struct{}{}:
			default:
			}
			return outDir2, nil
		},
	})
	if err != nil {
		t.Fatalf("StartPreview failed: %v", err)
	}
	defer srv.Close()

	sseReq, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+srv.Addr()+"/__blueprint/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	sseResp, err := http.DefaultClient.Do(sseReq)
	if err != nil {
		t.Fatalf("SSE connect failed: %v", err)
	}
	defer sseResp.Body.Close()
	if sseResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 SSE, got %d", sseResp.StatusCode)
	}
	if ct := sseResp.Header.Get("Content-Type"); !strings.Contains(ct, "text/event-stream") {
		t.Fatalf("expected text/event-stream, got %q", ct)
	}

	eventCh := make(chan string, 8)
	go func() {
		scanner := bufio.NewScanner(sseResp.Body)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "event: reload") {
				eventCh <- line
				return
			}
		}
	}()

	time.Sleep(50 * time.Millisecond)

	subDir := filepath.Join(srcDir, "nested")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(subDir, "note.md"), []byte("# v2"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case <-rebuiltCh:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for rebuild callback")
	}

	select {
	case ev := <-eventCh:
		if ev != "event: reload" {
			t.Fatalf("unexpected SSE event line: %q", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for SSE reload event")
	}

	resp, err := http.Get("http://" + srv.Addr() + "/")
	if err != nil {
		t.Fatal(err)
	}
	updatedBody, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if !strings.Contains(string(updatedBody), "v2") {
		t.Fatalf("expected swapped root content v2, got %s", string(updatedBody))
	}
}

func TestPreviewWatcherIgnoresSwapFilesAndReportsRebuildError(t *testing.T) {
	srcDir := t.TempDir()
	outDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(outDir, "index.html"), []byte("<html><body>ok</body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	errCh := make(chan error, 4)
	var rebuildCount atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	srv, err := StartPreview(ctx, PreviewOptions{
		RootDir:    outDir,
		WatchPaths: []string{srcDir},
		Rebuild: func(ctx context.Context) (string, error) {
			rebuildCount.Add(1)
			return "", context.DeadlineExceeded
		},
		OnError: func(err error) {
			errCh <- err
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	time.Sleep(50 * time.Millisecond)

	if err := os.WriteFile(filepath.Join(srcDir, "index.html.swp"), []byte("swap"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "draft.tmp"), []byte("tmp"), 0o644); err != nil {
		t.Fatal(err)
	}
	time.Sleep(150 * time.Millisecond)
	if got := rebuildCount.Load(); got != 0 {
		t.Fatalf("expected swap files to be ignored, got %d rebuilds", got)
	}

	if err := os.WriteFile(filepath.Join(srcDir, "real.md"), []byte("change"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case gotErr := <-errCh:
		if gotErr != context.DeadlineExceeded {
			t.Fatalf("unexpected OnError: %v", gotErr)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for OnError callback")
	}
}

func TestPreviewSkipsAnnotatorForReceiverAndPrintPDF(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte("<!doctype html><html><body><h1>Slide</h1></body></html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	srv, err := StartPreview(ctx, PreviewOptions{RootDir: dir, TargetLabel: "deck"})
	if err != nil {
		t.Fatal(err)
	}
	defer srv.Close()

	fetch := func(query string) string {
		t.Helper()
		resp, err := http.Get("http://" + srv.Addr() + "/" + query)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}

	normal := fetch("")
	if !strings.Contains(normal, "/__blueprint/events") || !strings.Contains(normal, "/__blueprint/annotate.js") {
		t.Fatalf("normal preview missing reload or annotator:\n%s", normal)
	}
	receiver := fetch("?receiver")
	if !strings.Contains(receiver, "/__blueprint/events") || strings.Contains(receiver, "/__blueprint/annotate.js") {
		t.Fatalf("receiver preview should keep reload and omit annotator:\n%s", receiver)
	}
	printPDF := fetch("?print-pdf")
	if strings.Contains(printPDF, "/__blueprint/events") || strings.Contains(printPDF, "/__blueprint/annotate.js") {
		t.Fatalf("print-pdf preview should omit reload and annotator:\n%s", printPDF)
	}
}
