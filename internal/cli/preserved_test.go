package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/workspace"
)

func TestManagedEntryStagingAndSecurityBoundaries(t *testing.T) {
	t.Run("self-contained-html-and-companions", func(t *testing.T) {
		root := isolated(t)
		dir := filepath.Join(root, "deck")
		htmlDoc := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Deck</title><style>.deck{background:#0b1020}</style></head><body><section><h1>Self Contained</h1></section></body></html>`
		put(t, dir, "index.html", htmlDoc)
		put(t, dir, "llms.txt", "# Deck\n")
		put(t, dir, "llms-full.txt", "# Deck Full\n")
		put(t, dir, "notes.txt", "ignored-by-self-contained-staging")
		if _, err := workspace.RecordProject(dir, filepath.Join(dir, "index.html"), "0.6.0", workspace.RecordOptions{}); err != nil {
			t.Fatal(err)
		}

		succeed(t, root, "check", dir)
		if got := string(mustRead(t, filepath.Join(dir, "index.html"))); got != htmlDoc {
			t.Fatal("check modified index.html")
		}

		previewURL, _ := previewFixture(t, root, dir)
		status, body := fetchPreview(t, previewURL)
		if status != 200 || !strings.Contains(body, "Self Contained") || !strings.Contains(body, "/__blueprint/events") {
			t.Fatalf("preview did not serve index.html: status=%d", status)
		}
		parsed, err := url.Parse(previewURL)
		if err != nil {
			t.Fatal(err)
		}
		if llmsStatus, llmsBody := fetchPreview(t, parsed.Scheme+"://"+parsed.Host+"/llms.txt"); llmsStatus != 200 || !strings.Contains(llmsBody, "Deck") {
			t.Fatalf("preview missing llms.txt: status=%d", llmsStatus)
		}
		if notesStatus, _ := fetchPreview(t, parsed.Scheme+"://"+parsed.Host+"/notes.txt"); notesStatus != 404 {
			t.Fatalf("self-contained preview exposed unrelated sibling file: status=%d", notesStatus)
		}

		t.Setenv("CLOUDFLARE_API_TOKEN", "test-api-token")
		service := &cfService{}
		server := httptest.NewServer(service)
		defer server.Close()
		targetURL, err := url.Parse(server.URL)
		if err != nil {
			t.Fatal(err)
		}
		client := &http.Client{Transport: cfTransport{server.Client().Transport, targetURL}}
		var deployOut, deployErr bytes.Buffer
		code := Execute(context.Background(), []string{"deploy", dir, "--name", "deck-site", "--no-track"}, Options{
			CWD:        root,
			In:         strings.NewReader(""),
			Out:        &deployOut,
			Err:        &deployErr,
			HTTPClient: client,
			APIBaseURL: server.URL + "/client/v4",
		})
		if code != 0 {
			t.Fatalf("deploy failed: %s", deployErr.String())
		}
		service.mu.Lock()
		indexMetaRaw, hasIndex := service.assets["/index.html"]
		service.mu.Unlock()
		if !hasIndex {
			t.Fatal("deploy missing /index.html")
		}
		var indexMeta struct {
			Size int `json:"size"`
		}
		if err := json.Unmarshal(indexMetaRaw, &indexMeta); err != nil || indexMeta.Size != len(htmlDoc) {
			t.Fatalf("deploy uploaded unexpected /index.html size: %s (want %d)", string(indexMetaRaw), len(htmlDoc))
		}
	})

	t.Run("custom-entry-alias", func(t *testing.T) {
		root := isolated(t)
		dir := filepath.Join(root, "custom-entry")
		customHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Custom</title></head><body><main>Custom Entry Body</main></body></html>`
		put(t, dir, "custom.html", customHTML)
		if _, err := workspace.RecordProject(dir, filepath.Join(dir, "custom.html"), "0.6.0", workspace.RecordOptions{}); err != nil {
			t.Fatal(err)
		}
		succeed(t, root, "check", dir)
		o, err := (Options{CWD: root}).defaults()
		if err != nil {
			t.Fatal(err)
		}
		target, err := o.selectTarget(context.Background(), actionDeploy, []string{dir}, "")
		if err != nil {
			t.Fatal(err)
		}
		stageDir := t.TempDir()
		if _, err := stageTarget(context.Background(), target, stageDir); err != nil {
			t.Fatal(err)
		}
		if got := string(mustRead(t, filepath.Join(stageDir, "index.html"))); got != customHTML {
			t.Fatal("staged custom-entry missing root index.html alias")
		}
	})

	t.Run("intermediate-symlink-entry-rejected", func(t *testing.T) {
		root := isolated(t)
		outside := t.TempDir()
		put(t, outside, "b/index.html", `<!doctype html><html><head><title>Secret</title></head><body>Outside</body></html>`)
		dir := filepath.Join(root, "sym-entry")
		put(t, dir, "index.html", completeHTML)
		if err := os.Symlink(outside, filepath.Join(dir, "a")); err != nil {
			t.Fatal(err)
		}
		if _, err := workspace.RecordProject(dir, filepath.Join(dir, "index.html"), "0.6.0", workspace.RecordOptions{}); err != nil {
			t.Fatal(err)
		}
		manifest, err := workspace.ReadManifest(dir)
		if err != nil {
			t.Fatal(err)
		}
		manifest.Entry = "a/b/index.html"
		if err := workspace.WriteManifest(dir, manifest); err != nil {
			t.Fatal(err)
		}
		if code, _, _ := runCLI(t, root, "check", dir); code == 0 {
			t.Fatal("check followed intermediate symlink in manifest.Entry")
		}
		o, err := (Options{CWD: root}).defaults()
		if err != nil {
			t.Fatal(err)
		}
		target, err := o.selectTarget(context.Background(), actionPreview, []string{dir}, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := stageTarget(context.Background(), target, t.TempDir()); err == nil {
			t.Fatal("stageTarget followed intermediate symlink in manifest.Entry")
		}
	})
}
