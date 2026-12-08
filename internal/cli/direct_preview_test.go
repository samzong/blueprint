package cli

import (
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

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestDirectZeroManifestStagingMarkdown(t *testing.T) {
	root := isolated(t)
	o, err := (Options{CWD: root, Out: io.Discard, Err: io.Discard}).defaults()
	if err != nil {
		t.Fatal(err)
	}

	docsDir := filepath.Join(root, "notes")
	put(t, docsDir, "README.md", "# Direct Notes\n\nHello from Markdown.\n")
	mdTarget, err := o.selectTarget(context.Background(), actionPreview, []string{docsDir}, "")
	if err != nil {
		t.Fatal(err)
	}
	if mdTarget.Project != nil || mdTarget.Kind != kindMarkdown {
		t.Fatalf("expected unmanaged kindMarkdown target, got %+v", mdTarget)
	}
	mdStage := t.TempDir()
	mdSite, err := stageTarget(context.Background(), mdTarget, mdStage, true)
	if err != nil {
		t.Fatal(err)
	}
	mdHTML, err := os.ReadFile(mdSite.EntryFile)
	if err != nil || !strings.Contains(string(mdHTML), "Direct Notes") || !strings.Contains(string(mdHTML), "Hello from Markdown.") {
		t.Fatalf("expected rendered Markdown HTML, err=%v", err)
	}

	singleMD := filepath.Join(docsDir, "README.md")
	fileMDTarget, err := o.selectTarget(context.Background(), actionPreview, []string{singleMD}, "")
	if err != nil || fileMDTarget.Kind != kindMarkdown {
		t.Fatalf("expected single markdown target, err=%v target=%+v", err, fileMDTarget)
	}
	fileMDStage := t.TempDir()
	if _, err := stageTarget(context.Background(), fileMDTarget, fileMDStage, true); err != nil {
		t.Fatal(err)
	}
}

func TestRootDirectTargetPreviewAndUnknownCommand(t *testing.T) {
	root := isolated(t)
	page := filepath.Join(root, "index.html")
	put(t, root, "index.html", completeHTML)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var out, errBuf syncBuffer
	done := make(chan int, 1)
	go func() {
		done <- Execute(ctx, []string{page}, Options{CWD: root, In: strings.NewReader(""), Out: &out, Err: &errBuf})
	}()

	var previewURL string
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if text := out.String(); strings.Contains(text, "Open http://127.0.0.1:") {
			for _, line := range strings.Split(text, "\n") {
				if strings.HasPrefix(line, "Open http://") {
					previewURL = strings.TrimPrefix(line, "Open ")
					break
				}
			}
			break
		}
		time.Sleep(25 * time.Millisecond)
	}
	if previewURL == "" {
		cancel()
		t.Fatalf("root direct target did not start preview; out=%q err=%q", out.String(), errBuf.String())
	}
	resp, err := http.Get(previewURL)
	if err != nil {
		cancel()
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || !strings.Contains(string(body), "<title>Test</title>") {
		cancel()
		t.Fatalf("unexpected preview response: %d %s", resp.StatusCode, string(body))
	}
	cancel()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("preview did not exit after cancel")
	}

	code, _, stderr := runCLI(t, root, "nonexistent-command")
	if code == 0 || !strings.Contains(stderr, "unknown command") {
		t.Fatalf("expected unknown command error, got code=%d stderr=%q", code, stderr)
	}
}

func TestRetiredTSXAndJSXTargetsRejected(t *testing.T) {
	root := isolated(t)
	tsxFile := filepath.Join(root, "source.tsx")
	jsxFile := filepath.Join(root, "widget.jsx")
	put(t, root, "source.tsx", "// comment\nexport default function App() { return <main>Hi</main>; }\n")
	put(t, root, "widget.jsx", "export default function Widget() { return <p>Hi</p>; }\n")

	for _, args := range [][]string{
		{tsxFile},
		{"preview", tsxFile},
		{"deploy", tsxFile},
		{"check", tsxFile},
		{"preview", jsxFile},
		{"deploy", jsxFile},
	} {
		code, _, stderr := runCLI(t, root, args...)
		if code == 0 || !strings.Contains(stderr, "not supported") || !strings.Contains(stderr, "HTML") {
			t.Fatalf("expected HTML guidance for %v, got code=%d stderr=%q", args, code, stderr)
		}
	}

	bareTSXDir := filepath.Join(root, "bare-tsx")
	put(t, bareTSXDir, "src/main.tsx", "export default function Main() { return <div/>; }\n")
	if code, _, stderr := runCLI(t, root, "preview", bareTSXDir); code == 0 || !strings.Contains(stderr, "not supported") {
		t.Fatalf("expected bare TSX dir rejection, got code=%d stderr=%q", code, stderr)
	}

	htmlWithRefTSX := filepath.Join(root, "static-site")
	put(t, htmlWithRefTSX, "index.html", completeHTML)
	put(t, htmlWithRefTSX, "src/reference.tsx", "export const x = 1;\n")
	o, err := (Options{CWD: root, Out: io.Discard, Err: io.Discard}).defaults()
	if err != nil {
		t.Fatal(err)
	}
	wantEntry, err := filepath.EvalSymlinks(filepath.Join(htmlWithRefTSX, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	resolved, err := o.selectTarget(context.Background(), actionPreview, []string{htmlWithRefTSX}, "")
	if err != nil || resolved.Kind != kindHTML || resolved.Entry != wantEntry {
		t.Fatalf("expected HTML dir with reference TSX to remain valid HTML target, target=%+v err=%v", resolved, err)
	}
}
