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

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/workspace"
)

func TestPreservedExistingIndexHTML(t *testing.T) {
	t.Run("legacy-slides-preserved", func(t *testing.T) {
		root := isolated(t)
		dir := fixture(t, root, "slides")
		legacyHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Legacy Deck</title><style>.legacy-dify-x{background:#0b1020}</style></head><body><section><h1>Preserved Dify-X Deck</h1></section></body></html>`
		put(t, dir, "index.html", legacyHTML)
		if _, err := workspace.RecordProject(dir, catalog.PresetSlides, filepath.Join(dir, "index.html"), "0.3.0", workspace.RecordOptions{}); err != nil {
			t.Fatal(err)
		}
		beforeManifest := mustRead(t, filepath.Join(dir, ".blueprint.json"))

		succeed(t, root, "check", dir)
		if got := string(mustRead(t, filepath.Join(dir, "index.html"))); got != legacyHTML {
			t.Fatal("check modified preserved index.html")
		}

		previewURL, errOut := previewFixture(t, root, dir)
		status, body := fetchPreview(t, previewURL)
		if status != 200 || !strings.Contains(body, ".legacy-dify-x{background:#0b1020}") || !strings.Contains(body, "Preserved Dify-X Deck") || !strings.Contains(body, "/__blueprint/events") {
			t.Fatalf("preview did not serve preserved legacy index.html: status=%d", status)
		}
		if strings.Contains(errOut.String(), "\x1b") || !strings.Contains(errOut.String(), "serving existing index.html as-is") {
			t.Fatalf("unexpected preview stderr: %q", errOut.String())
		}
		parsed, err := url.Parse(previewURL)
		if err != nil {
			t.Fatal(err)
		}
		if srcStatus, _ := fetchPreview(t, parsed.Scheme+"://"+parsed.Host+"/src/slides.html"); srcStatus != 404 {
			t.Fatalf("preview leaked src/slides.html: status=%d", srcStatus)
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
		code := Execute(context.Background(), []string{"deploy", dir, "--name", "legacy-deck", "--no-track"}, Options{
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
		if deployErr.Len() != 0 {
			t.Fatalf("expected silent non-interactive deploy stderr, got: %q", deployErr.String())
		}
		service.mu.Lock()
		indexMetaRaw, hasIndex := service.assets["/index.html"]
		for path := range service.assets {
			if strings.HasPrefix(path, "/src/") {
				t.Errorf("deploy leaked source path %s", path)
			}
		}
		service.mu.Unlock()
		if !hasIndex {
			t.Fatal("deploy missing /index.html")
		}
		var indexMeta struct {
			Size int `json:"size"`
		}
		if err := json.Unmarshal(indexMetaRaw, &indexMeta); err != nil || indexMeta.Size != len(legacyHTML) {
			t.Fatalf("deploy uploaded unexpected /index.html size: %s (want %d)", string(indexMetaRaw), len(legacyHTML))
		}

		code, _, createErr := runCLI(t, root, "create", "slides", dir)
		if code == 0 || !strings.Contains(createErr, "refusing to overwrite existing index.html") {
			t.Fatalf("create overwrote preserved index.html without --force: code=%d err=%q", code, createErr)
		}
		if got := string(mustRead(t, filepath.Join(dir, "index.html"))); got != legacyHTML {
			t.Fatal("failed create modified preserved index.html")
		}
		if !bytes.Equal(beforeManifest, mustRead(t, filepath.Join(dir, ".blueprint.json"))) {
			t.Fatal("failed create modified manifest")
		}

		succeed(t, root, "create", "slides", dir, "--force")
		rebuilt := mustRead(t, filepath.Join(dir, "index.html"))
		stamp := htmlkit.InspectBuildStamp(rebuilt)
		if !stamp.Present || !stamp.Intact || stamp.Preset != "slides" {
			t.Fatalf("forced rebuild missing intact slides stamp: %+v", stamp)
		}
		succeed(t, root, "create", "slides", dir)
	})

	t.Run("legacy-archive-preserved-without-src-leak", func(t *testing.T) {
		root := isolated(t)
		dir := fixture(t, root, "archive")
		legacyHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Legacy Archive</title><style>.legacy-dify-x{background:#0b1020}</style></head><body><main>Preserved Archive</main></body></html>`
		put(t, dir, "index.html", legacyHTML)
		put(t, dir, "llms.txt", "# Legacy Archive\n")
		put(t, dir, "llms-full.txt", "# Legacy Archive Full\n")
		if _, err := workspace.RecordProject(dir, catalog.PresetArchive, filepath.Join(dir, "index.html"), "0.2.0", workspace.RecordOptions{}); err != nil {
			t.Fatal(err)
		}

		succeed(t, root, "check", dir)

		previewURL, _ := previewFixture(t, root, dir)
		status, body := fetchPreview(t, previewURL)
		if status != 200 || !strings.Contains(body, "Preserved Archive") {
			t.Fatalf("archive preview did not serve preserved index.html: status=%d", status)
		}
		parsed, err := url.Parse(previewURL)
		if err != nil {
			t.Fatal(err)
		}
		if llmsStatus, llmsBody := fetchPreview(t, parsed.Scheme+"://"+parsed.Host+"/llms.txt"); llmsStatus != 200 || !strings.Contains(llmsBody, "Legacy Archive") {
			t.Fatalf("archive preview missing llms.txt: status=%d", llmsStatus)
		}
		if srcStatus, _ := fetchPreview(t, parsed.Scheme+"://"+parsed.Host+"/src/archive.json"); srcStatus != 404 {
			t.Fatalf("archive preview leaked src/archive.json: status=%d", srcStatus)
		}
	})

	t.Run("hand-edited-v04-output-preserved", func(t *testing.T) {
		root := isolated(t)
		dir := fixture(t, root, "slides")
		succeed(t, root, "create", "slides", dir)
		original := string(mustRead(t, filepath.Join(dir, "index.html")))
		handEdited := strings.Replace(original, "Original", "Hand-Edited Title", 1)
		put(t, dir, "index.html", handEdited)

		if code, _, _ := runCLI(t, root, "check", dir); code == 0 {
			t.Fatal("check accepted tampered 0.4+ build stamp")
		}
		if code, _, errOut := runCLI(t, root, "create", "slides", dir); code == 0 || !strings.Contains(errOut, "refusing to overwrite existing index.html") {
			t.Fatalf("create overwrote hand-edited 0.4+ output without --force: code=%d err=%q", code, errOut)
		}
		previewURL, _ := previewFixture(t, root, dir)
		status, body := fetchPreview(t, previewURL)
		if status != 200 || !strings.Contains(body, "Hand-Edited Title") {
			t.Fatalf("preview did not preserve hand-edited 0.4+ index.html: status=%d", status)
		}
	})

	t.Run("unmanaged-existing-index-and-output-protected", func(t *testing.T) {
		root := isolated(t)
		dir := fixture(t, root, "slides")
		existing := `<!doctype html><html><head><title>Keep</title></head><body>Keep Me</body></html>`
		put(t, dir, "index.html", existing)
		if code, _, errOut := runCLI(t, root, "create", "slides", dir); code == 0 || !strings.Contains(errOut, "refusing to overwrite existing index.html") {
			t.Fatalf("create overwrote pre-existing index.html: code=%d err=%q", code, errOut)
		}
		if got := string(mustRead(t, filepath.Join(dir, "index.html"))); got != existing {
			t.Fatal("pre-existing index.html modified")
		}

		dir2 := fixture(t, root, "pitch")
		existingOut := filepath.Join(root, "existing-out.html")
		put(t, root, "existing-out.html", existing)
		if code, _, errOut := runCLI(t, root, "create", "pitch", dir2, "--output", existingOut); code == 0 || !strings.Contains(errOut, "refusing to overwrite existing existing-out.html") {
			t.Fatalf("create --output overwrote existing file: code=%d err=%q", code, errOut)
		}
		if got := string(mustRead(t, existingOut)); got != existing {
			t.Fatal("existing --output file modified")
		}
		succeed(t, root, "create", "pitch", dir2, "--output", existingOut, "--force")
	})

	t.Run("in-project-output-cannot-shadow-preserved-entry", func(t *testing.T) {
		root := isolated(t)
		dir := fixture(t, root, "slides")
		legacyHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Legacy</title></head><body><h1>Keep Original</h1></body></html>`
		put(t, dir, "index.html", legacyHTML)
		if _, err := workspace.RecordProject(dir, catalog.PresetSlides, filepath.Join(dir, "index.html"), "0.3.0", workspace.RecordOptions{}); err != nil {
			t.Fatal(err)
		}
		beforeManifest := mustRead(t, filepath.Join(dir, ".blueprint.json"))
		inProjectOut := filepath.Join(dir, "rebuilt.html")
		if code, _, errOut := runCLI(t, root, "create", "slides", dir, "--output", inProjectOut); code == 0 || !strings.Contains(errOut, "refusing to overwrite existing index.html") {
			t.Fatalf("in-project --output shadowed preserved index.html: code=%d err=%q", code, errOut)
		}
		if !bytes.Equal(beforeManifest, mustRead(t, filepath.Join(dir, ".blueprint.json"))) {
			t.Fatal("manifest changed after refused in-project --output")
		}
	})

	t.Run("preserved-archive-custom-entry", func(t *testing.T) {
		root := isolated(t)
		dir := fixture(t, root, "archive")
		customHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Custom Archive</title></head><body><main>Custom Entry Body</main></body></html>`
		put(t, dir, "custom.html", customHTML)
		put(t, dir, "llms.txt", "# Custom Archive\n")
		put(t, dir, "llms-full.txt", "# Custom Archive Full\n")
		if _, err := workspace.RecordProject(dir, catalog.PresetArchive, filepath.Join(dir, "custom.html"), "0.3.0", workspace.RecordOptions{}); err != nil {
			t.Fatal(err)
		}
		succeed(t, root, "check", dir)
		previewURL, errOut := previewFixture(t, root, dir)
		status, body := fetchPreview(t, previewURL)
		if status != 200 || !strings.Contains(body, "Custom Entry Body") {
			t.Fatalf("custom entry archive preview failed: status=%d", status)
		}
		if !strings.Contains(errOut.String(), "serving existing custom.html as-is") {
			t.Fatalf("expected custom entry basename in preview note, got %q", errOut.String())
		}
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
			t.Fatal("staged custom-entry archive missing root index.html alias")
		}
	})

	t.Run("default-create-cannot-shadow-custom-entry-and-cleans-output-dir", func(t *testing.T) {
		root := isolated(t)
		dir := fixture(t, root, "slides")
		customHTML := `<!doctype html><html lang="en"><head><meta charset="utf-8"><title>Custom</title></head><body><h1>Keep Custom</h1></body></html>`
		put(t, dir, "custom.html", customHTML)
		if _, err := workspace.RecordProject(dir, catalog.PresetSlides, filepath.Join(dir, "custom.html"), "0.3.0", workspace.RecordOptions{}); err != nil {
			t.Fatal(err)
		}
		beforeManifest := mustRead(t, filepath.Join(dir, ".blueprint.json"))
		if code, _, errOut := runCLI(t, root, "create", "slides", dir); code == 0 || !strings.Contains(errOut, "refusing to overwrite existing custom.html") {
			t.Fatalf("default create shadowed preserved custom.html: code=%d err=%q", code, errOut)
		}
		if _, err := os.Stat(filepath.Join(dir, "index.html")); !os.IsNotExist(err) {
			t.Fatal("refused default create wrote index.html")
		}
		if !bytes.Equal(beforeManifest, mustRead(t, filepath.Join(dir, ".blueprint.json"))) {
			t.Fatal("refused default create modified manifest")
		}
		nestedOut := filepath.Join(dir, "newsub", "rebuilt.html")
		if code, _, errOut := runCLI(t, root, "create", "slides", dir, "--output", nestedOut); code == 0 || !strings.Contains(errOut, "refusing to overwrite existing custom.html") {
			t.Fatalf("nested in-project --output shadowed preserved custom.html: code=%d err=%q", code, errOut)
		}
		if _, err := os.Lstat(filepath.Join(dir, "newsub")); !os.IsNotExist(err) {
			t.Fatal("refused --output left orphan newsub directory")
		}
	})

	t.Run("intermediate-symlink-entry-rejected", func(t *testing.T) {
		root := isolated(t)
		outside := t.TempDir()
		stamped := htmlkit.InjectBuildStamp([]byte(`<!doctype html><html><head><title>Secret</title></head><body>Outside</body></html>`), "slides", "abc123")
		put(t, outside, "b/index.html", string(stamped))
		dir := fixture(t, root, "slides")
		if err := os.Symlink(outside, filepath.Join(dir, "a")); err != nil {
			t.Fatal(err)
		}
		if _, err := workspace.RecordProject(dir, catalog.PresetSlides, filepath.Join(dir, "index.html"), "0.3.0", workspace.RecordOptions{}); err != nil {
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
		if code, _, errOut := runCLI(t, root, "create", "slides", dir, "--output", filepath.Join(dir, "rebuilt.html")); code == 0 || strings.Contains(errOut, "refusing to overwrite") {
			t.Fatalf("create --output followed intermediate symlink in manifest.Entry: code=%d err=%q", code, errOut)
		}
		if _, err := os.Stat(filepath.Join(dir, "rebuilt.html")); !os.IsNotExist(err) {
			t.Fatal("create wrote rebuilt.html despite intermediate symlink in manifest.Entry")
		}
		if code, _, errOut := runCLI(t, root, "create", "slides", dir); code == 0 || strings.Contains(errOut, "refusing to overwrite") {
			t.Fatalf("create followed intermediate symlink in manifest.Entry: code=%d err=%q", code, errOut)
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
