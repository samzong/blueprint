package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/samzong/blueprint/internal/workspace"
)

type cfTransport struct {
	base   http.RoundTripper
	target *url.URL
}

func (r cfTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Hostname(), ".workers.dev") {
		req = req.Clone(req.Context())
		req.URL.Scheme = r.target.Scheme
		req.URL.Host = r.target.Host
		req.Host = r.target.Host
	}
	return r.base.RoundTrip(req)
}

type cfService struct {
	mu                 sync.Mutex
	username, password string
	uploads            int
	accountsCalls      int
	fail               bool
	assets             map[string]json.RawMessage
}

func (s *cfService) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := any(map[string]any{})
	switch {
	case r.URL.Path == "/client/v4/accounts":
		s.accountsCalls++
		result = []map[string]string{{"id": "acc-test", "name": "Test Account"}}
	case strings.HasSuffix(r.URL.Path, "/assets-upload-session"):
		if s.fail {
			w.WriteHeader(503)
			fmt.Fprint(w, `{"success":false}`)
			return
		}
		var body struct {
			Manifest map[string]json.RawMessage `json:"manifest"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, "invalid manifest", 400)
			return
		}
		s.assets = body.Manifest
		result = map[string]any{"jwt": "test-completion", "buckets": [][]string{}}
	case r.Method == http.MethodPut:
		reader, err := r.MultipartReader()
		if err != nil {
			http.Error(w, "invalid upload", 400)
			return
		}
		s.username, s.password = "", ""
		for {
			part, err := reader.NextPart()
			if err == io.EOF {
				break
			}
			if err != nil {
				http.Error(w, "invalid part", 400)
				return
			}
			if part.FormName() == "metadata" {
				var metadata struct{ Bindings []struct{ Name, Text string } }
				if err := json.NewDecoder(part).Decode(&metadata); err != nil {
					http.Error(w, "invalid metadata", 400)
					return
				}
				for _, b := range metadata.Bindings {
					if b.Name == "BASIC_AUTH_USER" {
						s.username = b.Text
					}
					if b.Name == "BASIC_AUTH_PASS" {
						s.password = b.Text
					}
				}
			}
		}
		s.uploads++
	case strings.HasSuffix(r.URL.Path, "/workers/subdomain"):
		result = map[string]string{"subdomain": "test-sub"}
	case strings.HasSuffix(r.URL.Path, "/subdomain"):
		result = map[string]bool{"enabled": true}
	case r.URL.Path == "/":
		if s.password != "" {
			user, password, ok := r.BasicAuth()
			if !ok || user != s.username || password != s.password {
				w.WriteHeader(401)
				return
			}
		}
		fmt.Fprint(w, "Published test site")
		return
	default:
		http.Error(w, "unexpected endpoint", 404)
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"success": true, "result": result})
}
func TestDeployCredentialLifecycleAndBundledStaging(t *testing.T) {
	root := isolated(t)
	t.Setenv("CLOUDFLARE_API_TOKEN", "test-api-token")
	service := &cfService{}
	server := httptest.NewServer(service)
	defer server.Close()
	targetURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: cfTransport{server.Client().Transport, targetURL}}
	run := func(args ...string) (int, string) {
		t.Helper()
		var out, stderr bytes.Buffer
		code := Execute(context.Background(), args, Options{CWD: root, In: strings.NewReader(""), Out: &out, Err: &stderr, HTTPClient: client, APIBaseURL: server.URL + "/client/v4"})
		if bytes.Contains(append(out.Bytes(), stderr.Bytes()...), []byte{27}) {
			t.Fatal("ANSI output")
		}
		return code, out.String()
	}
	deploy := func(args ...string) string {
		t.Helper()
		code, out := run(args...)
		if code != 0 {
			t.Fatalf("deploy failed for %v", args)
		}
		return out
	}
	dir := fixture(t, root, "page")
	succeed(t, root, "init", dir)
	deploy("deploy", dir, "--name", "test-site", "--protect")
	first, err := workspace.ReadCredentials("acc-test", "test-site")
	if err != nil || first == nil {
		t.Fatal("credentials missing")
	}
	info, err := os.Stat(workspace.CredentialsPath())
	if err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0600) {
		t.Fatal("credential file is not 0600")
	}
	manifestBytes, err := os.ReadFile(filepath.Join(dir, ".blueprint.json"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(manifestBytes, []byte(first.Password)) || bytes.Contains(manifestBytes, []byte("credentials")) {
		t.Fatal("credentials leaked to manifest")
	}
	output := deploy("deploy", dir)
	if strings.Contains(output, first.Password) || !strings.Contains(output, "reusing stored credentials") {
		t.Fatal("reused credentials leaked or were replaced")
	}
	second, err := workspace.ReadCredentials("acc-test", "test-site")
	if err != nil || second.Password != first.Password {
		t.Fatal("credentials not reused")
	}
	deploy("deploy", dir, "--rotate-credentials")
	rotated, err := workspace.ReadCredentials("acc-test", "test-site")
	if err != nil || rotated.Password == first.Password {
		t.Fatal("credentials did not rotate")
	}
	credentials := succeed(t, root, "credentials", dir, "--json")
	var stored workspace.StoredCredentialEntry
	if err := json.Unmarshal([]byte(credentials), &stored); err != nil || stored.Password != rotated.Password {
		t.Fatal("credential lookup failed")
	}
	succeed(t, root, "credentials", "--name", "test-site", "--account", "acc-test")
	deploy("deploy", dir, "--public")
	if credentials, err := workspace.ReadCredentials("acc-test", "test-site"); err != nil || credentials != nil {
		t.Fatal("public deployment retained credentials")
	}
	project, err := workspace.FindProject(dir)
	if err != nil || project.Manifest.Deployment == nil || *project.Manifest.Deployment.Protected {
		t.Fatal("public metadata not recorded")
	}
	mdDir := filepath.Join(root, "unmanaged-md")
	put(t, mdDir, "README.md", "# Docs\n\nDirect markdown deploy.\n")
	deploy("deploy", mdDir, "--name", "test-site")
	if _, err := os.Lstat(filepath.Join(mdDir, ".blueprint.json")); !os.IsNotExist(err) {
		t.Fatalf("deploying an unmanaged Markdown directory must not create .blueprint.json, err=%v", err)
	}
	service.mu.Lock()
	_, hasIndex := service.assets["/index.html"]
	_, hasLLMs := service.assets["/llms.txt"]
	service.mu.Unlock()
	if !hasIndex || !hasLLMs {
		t.Fatalf("staged markdown deploy missing index.html or llms.txt")
	}

	noTrackDir := filepath.Join(root, "no-track-page")
	succeed(t, root, "init", noTrackDir)
	deploy("deploy", noTrackDir, "--name", "test-site", "--no-track")
	noTrackProj, err := workspace.FindProject(noTrackDir)
	if err != nil || noTrackProj.Manifest.Deployment != nil {
		t.Fatal("--no-track wrote deployment")
	}
	service.mu.Lock()
	service.fail = true
	service.mu.Unlock()
	before := mustRead(t, filepath.Join(dir, ".blueprint.json"))
	code, _ := run("deploy", dir, "--name", "test-site", "--rotate-credentials")
	if code == 0 {
		t.Fatal("failed upload reported success")
	}
	recoverable, err := workspace.ReadCredentials("acc-test", "test-site")
	if err != nil || recoverable == nil {
		t.Fatal("new credentials lost after publish failure")
	}
	after, err := os.ReadFile(filepath.Join(dir, ".blueprint.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(after, before) {
		t.Fatal("manifest changed")
	}
	if bytes.Contains(after, []byte(recoverable.Password)) {
		t.Fatal("failed deploy leaked credentials")
	}
}
func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestDeployBoundariesBeforeNetwork(t *testing.T) {
	root := isolated(t)
	dir := fixture(t, root, "html")
	put(t, dir, "index.html", completeHTML)
	put(t, dir, ".git/HEAD", "ref: refs/heads/test")
	if code, _, _ := runCLI(t, root, "deploy", dir); code == 0 {
		t.Fatal("repository root accepted")
	}
	if code, _, _ := runCLI(t, root, "deploy", dir, "--protect", "--public"); code == 0 {
		t.Fatal("contradictory flags accepted")
	}
}

func TestDeployInteractiveEmitsProgressTransitions(t *testing.T) {
	root := isolated(t)
	t.Setenv("CLOUDFLARE_API_TOKEN", "test-api-token")
	service := &cfService{}
	server := httptest.NewServer(service)
	defer server.Close()
	targetURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: cfTransport{server.Client().Transport, targetURL}}

	dir := fixture(t, root, "page")
	succeed(t, root, "init", dir)

	var nonInteractiveOut, nonInteractiveErr bytes.Buffer
	code := Execute(context.Background(), []string{"deploy", dir, "--name", "quiet-site", "--no-track"}, Options{
		CWD:        root,
		In:         strings.NewReader(""),
		Out:        &nonInteractiveOut,
		Err:        &nonInteractiveErr,
		HTTPClient: client,
		APIBaseURL: server.URL + "/client/v4",
	})
	if code != 0 {
		t.Fatalf("non-interactive deploy failed: %s", nonInteractiveErr.String())
	}
	if nonInteractiveErr.Len() != 0 {
		t.Fatalf("expected silent stderr for non-interactive deploy, got: %q", nonInteractiveErr.String())
	}

	var out, stderr bytes.Buffer
	cmd := NewRoot(Options{
		CWD:         root,
		In:          strings.NewReader(""),
		Out:         &out,
		Err:         &stderr,
		Interactive: true,
		HTTPClient:  client,
		APIBaseURL:  server.URL + "/client/v4",
	})
	cmd.SetArgs([]string{"deploy", dir, "--name", "live-site", "--no-track"})
	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("interactive deploy failed: %v", err)
	}

	errText := stderr.String()
	for _, want := range []string{
		"Preparing live-site...",
		"Checking Cloudflare account...",
		"Deploying Worker live-site...",
		"Verifying https://live-site.test-sub.workers.dev...",
	} {
		if !strings.Contains(errText, want) {
			t.Fatalf("expected %q in interactive stderr, got:\n%s", want, errText)
		}
	}
	if !strings.Contains(ansi.Strip(out.String()), "Published https://live-site.test-sub.workers.dev") {
		t.Fatalf("expected published URL in stdout, got: %q", out.String())
	}
	service.mu.Lock()
	accountsCalls := service.accountsCalls
	service.mu.Unlock()
	if accountsCalls != 2 {
		t.Fatalf("expected 1 account resolution per deploy (2 total), got %d", accountsCalls)
	}
}

func TestDeployRequiresAPITokenWithoutWranglerFallback(t *testing.T) {
	root := isolated(t)
	t.Setenv("CLOUDFLARE_API_TOKEN", "")
	dir := fixture(t, root, "page")
	succeed(t, root, "init", dir)

	trapDir := t.TempDir()
	marker := filepath.Join(trapDir, "called")
	trap := filepath.Join(trapDir, "wrangler")
	if err := os.WriteFile(trap, []byte("#!/bin/sh\necho invoked > \""+marker+"\"\nexit 0\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", trapDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	var out, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"deploy", dir, "--name", "no-wrangler", "--no-track"}, Options{
		CWD: root,
		In:  strings.NewReader(""),
		Out: &out,
		Err: &stderr,
	})
	if code == 0 {
		t.Fatal("deploy succeeded without CLOUDFLARE_API_TOKEN")
	}
	errText := stderr.String()
	if !strings.Contains(errText, "CLOUDFLARE_API_TOKEN") || !strings.Contains(errText, "profile/api-tokens") {
		t.Fatalf("expected CLOUDFLARE_API_TOKEN guidance with template URL, got: %q", errText)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("wrangler binary on PATH was invoked")
	}
}

func TestDeployDryRunAssetsIgnoreAndViteDist(t *testing.T) {
	root := isolated(t)
	t.Setenv("CLOUDFLARE_API_TOKEN", "")

	single := filepath.Join(root, "single-deck")
	put(t, single, "index.html", completeHTML)
	put(t, single, "DECK.md", "private notes")
	put(t, single, "design-qa/shot.png", "png")
	succeed(t, root, "init", single)

	type dryRunFile struct {
		Path   string `json:"path"`
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
	}
	type dryRunPlan struct {
		SingleFile bool         `json:"singleFile"`
		Files      []dryRunFile `json:"files"`
	}
	filePaths := func(files []dryRunFile) string {
		var out []string
		for _, f := range files {
			out = append(out, f.Path)
		}
		return strings.Join(out, ",")
	}

	out := succeed(t, root, "deploy", single, "--dry-run", "--json")
	var singlePlan dryRunPlan
	if err := json.Unmarshal([]byte(out), &singlePlan); err != nil {
		t.Fatalf("invalid dry-run JSON: %v\n%s", err, out)
	}
	if !singlePlan.SingleFile || filePaths(singlePlan.Files) != "index.html" {
		t.Fatalf("expected single-file dry-run to stage only index.html, got %+v", singlePlan)
	}

	multi := filepath.Join(root, "multi-dossier")
	put(t, multi, "index.html", `<!doctype html><html><head><title>Dossier</title><script src="assets/app.js"></script></head><body>Hi</body></html>`)
	put(t, multi, "assets/app.js", "console.log(1);")
	put(t, multi, "notes/private.md", "secret")
	put(t, multi, ".assetsignore", "notes/\n")
	succeed(t, root, "init", multi)

	multiOut := succeed(t, root, "deploy", multi, "--dry-run", "--json")
	var multiPlan dryRunPlan
	if err := json.Unmarshal([]byte(multiOut), &multiPlan); err != nil {
		t.Fatal(err)
	}
	if filePaths(multiPlan.Files) != "assets/app.js,index.html" {
		t.Fatalf("expected assets/app.js and index.html, got %+v", multiPlan.Files)
	}

	vite := filepath.Join(root, "legacy-dossier")
	put(t, vite, "index.html", `<!doctype html><html><body><div id="root"></div><script type="module" src="/src/main.tsx"></script></body></html>`)
	put(t, vite, "dist/index.html", `<!doctype html><html><head><title>Built</title><script src="assets/index.js"></script></head><body>Built</body></html>`)
	put(t, vite, "dist/assets/index.js", "console.log('built');")
	put(t, vite, ".blueprint.json", `{"schemaVersion":1,"projectId":"p","name":"legacy-dossier","entry":"index.html","createdWith":"0.1.0","preset":"dossier","deployment":null}`)

	viteOut := succeed(t, root, "deploy", vite, "--dry-run", "--json")
	var vitePlan dryRunPlan
	if err := json.Unmarshal([]byte(viteOut), &vitePlan); err != nil {
		t.Fatal(err)
	}
	if filePaths(vitePlan.Files) != "assets/index.js,index.html" {
		t.Fatalf("expected Vite dist assets staged, got %+v", vitePlan.Files)
	}
}
