package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/samzong/blueprint/internal/workspace"
)

const completeHTML = `<!doctype html><html><head><title>Test</title></head><body>Original</body></html>`

func TestH1ExternalStaging(t *testing.T) {
	root := isolated(t)
	for _, source := range []string{`<!doctype html><title>Optional</title><p>Valid`, strings.Replace(completeHTML, "Original", "{{ literal }}", 1)} {
		put(t, root, "loose.html", source)
		put(t, root, "llms.txt", "private sibling")
		o, _ := (Options{CWD: root}).defaults()
		target, err := o.selectTarget(context.Background(), actionCheck, []string{"loose.html"}, "")
		if err != nil {
			t.Fatal(err)
		}
		stage := t.TempDir()
		if _, err := stageTarget(context.Background(), target, stage); err != nil {
			t.Error(err)
			continue
		}
		if got := string(mustRead(t, filepath.Join(stage, "index.html"))); got != source {
			t.Error("external HTML changed")
		}
		if _, err := os.Stat(filepath.Join(stage, "llms.txt")); !os.IsNotExist(err) {
			t.Error("sibling llms.txt included")
		}
		if code, _, _ := runCLI(t, root, "check", "loose.html"); code == 0 {
			t.Error("explicit check lost document validation")
		}
	}
}

func TestH1BroadManagedDirectories(t *testing.T) {
	root := isolated(t)
	home := filepath.Join(root, "home")
	put(t, home, "index.html", completeHTML)
	if _, err := workspace.RecordProject(home, filepath.Join(home, "index.html"), "test", workspace.RecordOptions{}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	if code, _, _ := runCLI(t, root, "init", home); code == 0 {
		t.Error("init accepted home")
	}
	if code, _, _ := runCLI(t, root, "check", home); code == 0 {
		t.Error("check accepted managed home")
	}
	o, _ := (Options{CWD: root}).defaults()
	target, err := o.selectTarget(context.Background(), actionCheck, []string{home}, "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stageTarget(context.Background(), target, t.TempDir()); err == nil {
		t.Error("stage accepted managed home")
	}
}

func TestH1InitTransactions(t *testing.T) {
	root := isolated(t)
	put(t, root, "config/themes/calm/THEME.md", "# Calm\nReadable type.\n")
	succeed(t, root, "theme", "use", "calm")
	t.Run("adoption", func(t *testing.T) {
		dir := filepath.Join(root, "adopt")
		put(t, dir, "index.html", completeHTML)
		succeed(t, root, "init", dir)
		found, err := workspace.FindProject(dir)
		if err != nil || found.Manifest.Theme != nil {
			t.Fatal("default Theme applied during adoption")
		}
	})
	t.Run("existing-metadata-rollback", func(t *testing.T) {
		dir := filepath.Join(root, "rollback-page")
		succeed(t, root, "init", dir, "--theme", "calm")
		before := mustRead(t, filepath.Join(dir, ".blueprint.json"))
		theme := mustRead(t, filepath.Join(root, "config/themes/calm/THEME.md"))
		if code, _, _ := runCLI(t, root, "init", dir, "--theme", "nonexistent"); code == 0 {
			t.Fatal("unknown theme accepted")
		}
		if !bytes.Equal(before, mustRead(t, filepath.Join(dir, ".blueprint.json"))) {
			t.Error("manifest changed on failure")
		}
		if raw, err := os.ReadFile(filepath.Join(root, "config/themes/calm/THEME.md")); err != nil || !bytes.Equal(raw, theme) {
			t.Error("Theme lost on failure")
		}
	})
}

func TestH1ExportAndPalette(t *testing.T) {
	root := isolated(t)
	dir := fixture(t, root, "diagram")
	succeed(t, root, "export", dir, "--output", filepath.Join(root, "out.svg"))
	succeed(t, root, "palette", "check", " #000000 ", "--kind", "text", "--surface", "#ffffff")
}

func TestH1CredentialsFallbackAndURL(t *testing.T) {
	root := isolated(t)
	dir := fixture(t, root, "page")
	succeed(t, root, "init", dir)
	deployment := workspace.Deployment{Account: "Account Name", WorkerName: "legacy-site", URL: "https://legacy-site.test", Provider: "cloudflare-workers"}
	if err := workspace.RecordDeployment(dir, deployment); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.SaveCredentials("acc-test", "legacy-site", workspace.DeployCredentials{Username: "sample", Password: "example"}); err != nil {
		t.Fatal(err)
	}
	code, out, _ := runCLI(t, root, "credentials", dir, "--json")
	if code != 0 {
		t.Fatal("account name fallback failed")
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(out), &data); err != nil || data["url"] != deployment.URL {
		t.Error("deployment URL missing")
	}
	if text := succeed(t, root, "credentials", dir); !strings.Contains(text, "URL: "+deployment.URL) {
		t.Error("text URL missing")
	}
	if code, _, _ := runCLI(t, root, "credentials", dir, "--account", "Account Name"); code == 0 {
		t.Error("explicit account ignored")
	}
	if _, err := workspace.SaveCredentials("other", "legacy-site", workspace.DeployCredentials{Username: "sample", Password: "example"}); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCLI(t, root, "credentials", dir); code == 0 || !strings.Contains(errOut, "--account") {
		t.Error("ambiguous fallback accepted")
	}
}

func previewFixture(t *testing.T, root string, args ...string) (string, *outputLog) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	out := &outputLog{lines: make(chan string, 16)}
	errOut := &outputLog{}
	done := make(chan int, 1)
	go func() {
		done <- Execute(ctx, append([]string{"preview"}, args...), Options{CWD: root, In: strings.NewReader(""), Out: out, Err: errOut})
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("preview shutdown hung")
		}
	})
	select {
	case code := <-done:
		done <- code
		t.Fatalf("preview exited %d: %s", code, errOut.String())
	case line := <-out.lines:
		return strings.TrimSpace(strings.TrimPrefix(line, "Open ")), errOut
	case <-ctx.Done():
		t.Fatal("preview did not start")
	}
	return "", errOut
}
func fetchPreview(t *testing.T, u string) (int, string) {
	t.Helper()
	response, err := http.Get(u)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response.StatusCode, string(raw)
}
func TestH1PreviewIsolationAndRoots(t *testing.T) {
	root := isolated(t)
	t.Run("optional-tags", func(t *testing.T) {
		put(t, root, "optional.html", `<!doctype html><title>Optional</title><p>{{ literal }}`)
		u, _ := previewFixture(t, root, "optional.html")
		if code, body := fetchPreview(t, u); code != 200 || !strings.Contains(body, "{{ literal }}") {
			t.Fatal("optional HTML failed")
		}
	})
	t.Run("single-file", func(t *testing.T) {
		put(t, root, "loose.html", strings.Replace(completeHTML, "Original", `<link rel="stylesheet" href="asset.css">Original`, 1))
		put(t, root, "asset.css", "secret sibling")
		u, errOut := previewFixture(t, root, "loose.html")
		parsed, _ := url.Parse(u)
		if code, _ := fetchPreview(t, parsed.Scheme+"://"+parsed.Host+"/asset.css"); code != 404 {
			t.Error("single-file preview exposed sibling")
		}
		if !strings.Contains(errOut.String(), "--root") {
			t.Error("relative asset warning missing")
		}
		put(t, root, "loose.html", strings.Replace(completeHTML, "Original", "Updated", 1))
		deadline := time.Now().Add(3 * time.Second)
		for {
			_, body := fetchPreview(t, u)
			if strings.Contains(body, "Updated") {
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("single-file rebuild stale")
			}
			time.Sleep(20 * time.Millisecond)
		}
	})
	t.Run("nested-root", func(t *testing.T) {
		site := filepath.Join(root, "site")
		put(t, site, "sub/page.html", completeHTML)
		put(t, site, "asset.css", "body{color:red}")
		u, _ := previewFixture(t, root, filepath.Join(site, "sub/page.html"), "--root", site)
		parsed, _ := url.Parse(u)
		if parsed.Path != "/sub/page.html" {
			t.Error("entry URL lost root-relative location")
		}
		if code, _ := fetchPreview(t, parsed.ResolveReference(&url.URL{Path: "../asset.css"}).String()); code != 200 {
			t.Error("nested relative asset unavailable")
		}
	})
	t.Run("missing-index", func(t *testing.T) {
		dir := filepath.Join(root, "missing")
		put(t, dir, "only.html", completeHTML)
		if code, _, errOut := runCLI(t, root, "preview", dir); code == 0 || !strings.Contains(errOut, "directory preview requires index.html") || !strings.Contains(errOut, "only.html") {
			t.Error("directory diagnostic missing HTML candidates")
		}
	})
}

func TestH1DeployGuardsAndMigration(t *testing.T) {
	root := isolated(t)
	t.Setenv("CLOUDFLARE_API_TOKEN", "test-api-token")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "")
	service := &cfService{}
	server := httptest.NewServer(service)
	defer server.Close()
	u, _ := url.Parse(server.URL)
	client := &http.Client{Transport: cfTransport{server.Client().Transport, u}}
	run := func(args ...string) (int, string) {
		var errOut bytes.Buffer
		code := Execute(context.Background(), args, Options{CWD: root, In: strings.NewReader(""), Out: io.Discard, Err: &errOut, HTTPClient: client, APIBaseURL: server.URL + "/client/v4"})
		return code, errOut.String()
	}
	dir := filepath.Join(root, "repo")
	put(t, dir, "index.html", completeHTML)
	put(t, dir, ".git/HEAD", "test")
	if code, errOut := run("deploy", dir, "--name", "site"); code == 0 || !strings.Contains(errOut, "--allow-repo") {
		t.Error("unmanaged repository guard missing")
	}
	for _, args := range [][]string{{"deploy", dir, "--name", "site", "--no-track"}, {"deploy", filepath.Join(dir, "index.html"), "--name", "site"}} {
		if code, errOut := run(args...); code != 0 {
			t.Error(errOut)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, ".blueprint.json")); !os.IsNotExist(err) {
		t.Error("untracked deploy created manifest")
	}
	if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
		t.Fatal(err)
	}
	succeed(t, root, "init", dir)
	put(t, dir, ".git/HEAD", "test")
	if code, errOut := run("deploy", dir, "--name", "site"); code != 0 {
		t.Error(errOut)
	}
	put(t, dir, "other.html", completeHTML)
	if code, errOut := run("deploy", filepath.Join(dir, "other.html"), "--name", "site"); code == 0 || !strings.Contains(errOut, "non-entry") {
		t.Error("managed non-entry deployed")
	}

}

func TestH1TerminalWriters(t *testing.T) {
	root := isolated(t)
	var out bytes.Buffer
	_, _ = (plainWriter{&out}).Write([]byte("\x1b[31mred\x1b[0m\a\r\u0085\n\tend"))
	if out.String() != "red\n\tend" {
		t.Error("plain writer retained controls")
	}
	dir := fixture(t, root, "page")
	succeed(t, root, "init", dir)
	manifest, err := workspace.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	manifest.Name = "bad\nFORGED\r\a\u0085"
	if err := workspace.WriteManifest(dir, manifest); err != nil {
		t.Fatal(err)
	}
	output := succeed(t, root, "list")
	if strings.Contains(output, "bad\n") || strings.ContainsAny(output, "\r\a\u0085") {
		t.Error("manifest controls reached table")
	}
}

func TestH2OutputBoundaries(t *testing.T) {
	root := isolated(t)
	outside := t.TempDir()
	dir := fixture(t, root, "diagram")
	put(t, outside, "target", "unchanged")
	if err := os.Symlink(filepath.Join(outside, "target"), filepath.Join(dir, "leaf")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	for _, output := range []string{filepath.Join(dir, "leaf"), filepath.Join(dir, "out", "out.svg"), dir + "/out/../out.svg"} {
		if code, _, _ := runCLI(t, root, "export", dir, "--output", output); code == 0 {
			t.Error("output crossed a symbolic link:", output)
		}
	}
	if string(mustRead(t, filepath.Join(outside, "target"))) != "unchanged" {
		t.Error("output changed the symbolic link target")
	}
}

func TestH2JSONTTY(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("PTY probe requires a Unix host")
	}
	if os.Getenv("BLUEPRINT_JSON_TTY_TEST") == "1" {
		ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
		defer cancel()
		if code := Execute(ctx, []string{"credentials", "--json"}, Options{CWD: os.Getenv("BLUEPRINT_JSON_TTY_ROOT"), In: os.Stdin, Out: os.Stdout, Err: io.Discard}); code != 1 {
			t.Fatal("credentials without a target did not fail")
		}
		if ctx.Err() != nil {
			t.Fatal("JSON waited for an interactive response")
		}
		return
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("Python is unavailable for the PTY probe")
	}
	root := isolated(t)
	succeed(t, root, "init", filepath.Join(root, "artifact"))
	t.Setenv("BLUEPRINT_JSON_TTY_TEST", "1")
	t.Setenv("BLUEPRINT_JSON_TTY_ROOT", root)
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("CI", "")
	t.Setenv("NO_COLOR", "1")
	script := `import os, pty, sys
pid, master = pty.fork()
if pid == 0:
    os.execv(sys.argv[1], [sys.argv[1], "-test.run=^TestH2JSONTTY$", "-test.timeout=5s"])
output = bytearray()
while True:
    try:
        chunk = os.read(master, 4096)
        if not chunk:
            break
        output.extend(chunk)
    except OSError:
        break
os.close(master)
_, status = os.waitpid(pid, 0)
sys.stdout.buffer.write(output)
sys.exit(os.waitstatus_to_exitcode(status))
`
	probe := exec.Command(python, "-c", script, os.Args[0])
	out, err := probe.CombinedOutput()
	if err != nil || bytes.ContainsAny(out, "\x1b") || bytes.Contains(out, []byte("Blueprint ·")) {
		t.Fatalf("JSON launched an interactive form: %v: %q", err, out)
	}
}
