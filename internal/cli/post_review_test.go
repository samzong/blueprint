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
	"runtime"
	"strings"
	"testing"

	"github.com/samzong/blueprint/internal/catalog"
	"github.com/samzong/blueprint/internal/htmlkit"
	"github.com/samzong/blueprint/internal/workspace"
)

func TestLegacyThemeTokenFallbackAndUserOverride(t *testing.T) {
	root := isolated(t)
	slidesDir := filepath.Join(root, "legacy-slides")
	put(t, slidesDir, "src/slides.json", `{"title":"Deck","lang":"en","theme":"dify-x"}`)
	put(t, slidesDir, "src/slides.html", `<section><h1>Legacy Theme</h1></section>`)
	succeed(t, root, "init", "--slides", slidesDir)
	code, _, legacyErr := runCLI(t, root, "build", slidesDir)
	if code != 0 {
		t.Fatalf("legacy slides build failed: %s", legacyErr)
	}
	if !strings.Contains(legacyErr, "legacy theme dify-x provides base color tokens only") {
		t.Fatalf("expected legacy fallback stderr notice, got %q", legacyErr)
	}
	built := string(mustRead(t, filepath.Join(slidesDir, "index.html")))
	if !strings.Contains(built, "--bp-accent: #0033ff") {
		t.Fatalf("expected legacy dify-x accent token in built slides HTML")
	}
	succeed(t, root, "check", slidesDir)

	docsDir := filepath.Join(root, "legacy-docs")
	put(t, docsDir, "src/docs.json", `{"title":"Docs","lang":"en","theme":"paper-mint"}`)
	put(t, docsDir, "src/docs/README.md", "# Docs\n\nBody.\n")
	succeed(t, root, "init", "--docs", docsDir)
	succeed(t, root, "build", docsDir)
	docsBuilt := string(mustRead(t, filepath.Join(docsDir, "index.html")))
	if !strings.Contains(docsBuilt, "--bp-accent: #238b59") {
		t.Fatalf("expected legacy paper-mint accent token in built docs HTML")
	}

	put(t, root, "config/themes/dify-x/THEME.md", "# Custom Dify-X\nUser theme override.\n")
	put(t, root, "config/themes/dify-x/theme.json", `{"description":"Custom Dify-X","palettes":{"light":{"surfaces":{"bg":"#ffffff"},"text":{"fg":"#111111"},"marks":{"accent":"#aa1122"}}}}`)
	put(t, root, "config/themes/dify-x/assets/theme.css", `@layer theme { .custom-dify-x { letter-spacing: 0.02em; } }`)
	overrideDir := filepath.Join(root, "override-slides")
	put(t, overrideDir, "src/slides.json", `{"title":"Override","lang":"en","theme":"dify-x"}`)
	put(t, overrideDir, "src/slides.html", `<section><h1>Override</h1></section>`)
	succeed(t, root, "init", "--slides", overrideDir)
	succeed(t, root, "build", overrideDir)
	overrideBuilt := string(mustRead(t, filepath.Join(overrideDir, "index.html")))
	if !strings.Contains(overrideBuilt, "#aa1122") || !strings.Contains(overrideBuilt, ".custom-dify-x") {
		t.Fatalf("expected user theme dify-x palette and theme.css to override legacy fallback")
	}
	if _, err := os.Stat(filepath.Join(overrideDir, ".blueprint", "theme", "THEME.md")); err != nil {
		t.Fatalf("expected installed config theme snapshot written on build: %v", err)
	}

	unknownDir := filepath.Join(root, "unknown-slides")
	put(t, unknownDir, "src/slides.json", `{"title":"Bad","lang":"en","theme":"nonexistent-theme"}`)
	put(t, unknownDir, "src/slides.html", `<section><h1>Bad</h1></section>`)
	succeed(t, root, "init", "--slides", unknownDir)
	if code, _, errOut := runCLI(t, root, "build", unknownDir); code == 0 || !strings.Contains(errOut, "unknown user theme") {
		t.Fatalf("expected unknown theme error, got code=%d err=%q", code, errOut)
	}
}

func TestLegacyInlineCredentialsPreservedAndMigratedOnDeploy(t *testing.T) {
	root := isolated(t)
	t.Setenv("CLOUDFLARE_API_TOKEN", "test-api-token")
	dir := filepath.Join(root, "protected-site")
	put(t, dir, "index.html", completeHTML)
	legacyManifest := map[string]any{
		"schemaVersion": 1,
		"projectId":     "11111111-1111-4111-a111-111111111111",
		"name":          "protected-site",
		"entry":         "index.html",
		"createdWith":   "0.2.0",
		"preset":        "html",
		"deployment": map[string]any{
			"account":    "Test Account",
			"provider":   "cloudflare-workers",
			"url":        "https://legacy-worker.test-sub.workers.dev",
			"workerName": "legacy-worker",
			"credentials": map[string]string{
				"username": "legacy-user",
				"password": "legacy-password",
			},
		},
	}
	rawManifest, err := json.MarshalIndent(legacyManifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	put(t, dir, ".blueprint.json", string(rawManifest)+"\n")

	if _, err := workspace.RecordProject(dir, catalog.KindPage, filepath.Join(dir, "index.html"), "0.4.0"); err == nil {
		t.Fatal("RecordProject must refuse before legacy inline credentials are migrated")
	}

	credOut := succeed(t, root, "deploy", "credentials", dir)
	if !strings.Contains(credOut, "Username: legacy-user") || !strings.Contains(credOut, "Password: legacy-password") {
		t.Fatalf("expected legacy inline credentials fallback, got %q", credOut)
	}

	service := &cfService{}
	server := httptest.NewServer(service)
	defer server.Close()
	targetURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: cfTransport{base: server.Client().Transport, target: targetURL}}
	var out, errOut bytes.Buffer
	code := Execute(context.Background(), []string{"deploy", dir}, Options{
		CWD:        root,
		In:         strings.NewReader(""),
		Out:        &out,
		Err:        &errOut,
		APIBaseURL: server.URL + "/client/v4",
		HTTPClient: client,
	})
	if code != 0 {
		t.Fatalf("deploy failed (%d): %s", code, errOut.String())
	}
	if service.username != "legacy-user" || service.password != "legacy-password" {
		t.Fatalf("expected Basic Auth preserved on redeploy, got user=%q pass=%q", service.username, service.password)
	}
	stored, err := workspace.ReadCredentials("acc-test", "legacy-worker")
	if err != nil || stored == nil || stored.Username != "legacy-user" || stored.Password != "legacy-password" {
		t.Fatalf("expected migrated credentials in local store, got %+v err=%v", stored, err)
	}
	migrated, err := workspace.ReadManifest(dir)
	if err != nil || migrated.Deployment == nil || migrated.Deployment.Protected == nil || !*migrated.Deployment.Protected || migrated.Deployment.Credentials != nil {
		t.Fatalf("expected manifest protected=true and credentials cleared, got %+v err=%v", migrated, err)
	}
}

func TestLegacyDocsStampWithoutOutputsMetaProtectsSidecars(t *testing.T) {
	root := isolated(t)
	dir := filepath.Join(root, "legacy-docs")
	put(t, dir, "src/docs.json", `{"title":"Legacy Docs","lang":"en"}`)
	put(t, dir, "src/docs/README.md", "# Legacy Docs\n\nBody.\n")
	succeed(t, root, "init", "--docs", dir)
	succeed(t, root, "build", dir)

	h, ok := catalog.Lookup(catalog.KindDocs)
	if !ok {
		t.Fatal("docs kind missing")
	}
	srcHash, err := h.SourceHash(dir)
	if err != nil {
		t.Fatal(err)
	}
	raw := mustRead(t, filepath.Join(dir, "index.html"))
	const outputsPrefix = `<meta name="blueprint:outputs" content="`
	stripped := raw
	if start := bytes.Index(stripped, []byte(outputsPrefix)); start >= 0 {
		if relEnd := bytes.Index(stripped[start+len(outputsPrefix):], []byte(`">`)); relEnd >= 0 {
			end := start + len(outputsPrefix) + relEnd + 2
			stripped = append(append([]byte{}, stripped[:start]...), stripped[end:]...)
		}
	}
	legacyStamped := htmlkit.InjectBuildStamp(stripped, "archive", srcHash)
	put(t, dir, "index.html", string(legacyStamped))
	put(t, dir, "llms.txt", "# Hand edited legacy llms\n")

	succeed(t, root, "check", dir)
	if code, _, errOut := runCLI(t, root, "build", dir); code == 0 || !strings.Contains(errOut, "llms.txt") {
		t.Fatalf("expected build to refuse overwriting unrecorded llms.txt, got code=%d err=%q", code, errOut)
	}
	if got := string(mustRead(t, filepath.Join(dir, "llms.txt"))); got != "# Hand edited legacy llms\n" {
		t.Fatalf("llms.txt was modified: %q", got)
	}
}

func TestSymlinkAssetsIgnoreFailsClosed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlink creation requires elevated privileges on windows")
	}
	root := isolated(t)
	dir := filepath.Join(root, "sym-ignore")
	put(t, dir, "index.html", `<!doctype html><html><head><title>S</title><script src="assets/a.js"></script></head><body>S</body></html>`)
	put(t, dir, "assets/a.js", "console.log(1);")
	put(t, dir, "SECRET.md", "private")
	put(t, dir, "rules.txt", "SECRET.md\n")
	succeed(t, root, "init", dir)
	if err := os.Symlink("rules.txt", filepath.Join(dir, ".assetsignore")); err != nil {
		t.Fatal(err)
	}
	if code, _, errOut := runCLI(t, root, "deploy", dir, "--dry-run", "--json"); code == 0 || !strings.Contains(errOut, ".assetsignore") {
		t.Fatalf("expected symlink .assetsignore to fail closed on deploy --dry-run, got code=%d err=%q", code, errOut)
	}
}

func TestLegacySlidesInlineCredentialsNoDeadlock(t *testing.T) {
	root := isolated(t)
	t.Setenv("CLOUDFLARE_API_TOKEN", "test-api-token")
	dir := filepath.Join(root, "legacy-slides-protected")
	put(t, dir, "src/slides.json", `{"title":"Deck","lang":"en"}`)
	put(t, dir, "src/slides.html", `<section><h1>V1</h1></section>`)
	succeed(t, root, "init", "--slides", dir)
	succeed(t, root, "build", dir)

	writeLegacyCredManifest := func() {
		manifest, err := workspace.ReadManifest(dir)
		if err != nil {
			t.Fatal(err)
		}
		rawObj := map[string]any{
			"schemaVersion": manifest.SchemaVersion,
			"projectId":     manifest.ProjectID,
			"name":          manifest.Name,
			"entry":         manifest.Entry,
			"createdWith":   "0.2.0",
			"preset":        "slides",
			"deployment": map[string]any{
				"account":    "Test Account",
				"provider":   "cloudflare-workers",
				"url":        "https://slides-legacy.test-sub.workers.dev",
				"workerName": "slides-legacy",
				"credentials": map[string]string{
					"username": "slides-user",
					"password": "slides-password",
				},
			},
		}
		b, err := json.MarshalIndent(rawObj, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		put(t, dir, ".blueprint.json", string(b)+"\n")
	}

	writeLegacyCredManifest()
	put(t, dir, "src/slides.html", `<section><h1>V2 Offline Build</h1></section>`)
	succeed(t, root, "build", dir)
	afterOfflineBuild, err := workspace.ReadManifest(dir)
	if err != nil || afterOfflineBuild.Deployment == nil || afterOfflineBuild.Deployment.Credentials == nil {
		t.Fatalf("offline build should preserve unmigrated inline credentials until deploy: %+v err=%v", afterOfflineBuild, err)
	}

	put(t, dir, "src/slides.html", `<section><h1>V3 Stale Deploy Migration</h1></section>`)
	service := &cfService{}
	server := httptest.NewServer(service)
	defer server.Close()
	targetURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: cfTransport{base: server.Client().Transport, target: targetURL}}
	var out, errOut bytes.Buffer
	code := Execute(context.Background(), []string{"deploy", dir}, Options{
		CWD:        root,
		In:         strings.NewReader(""),
		Out:        &out,
		Err:        &errOut,
		APIBaseURL: server.URL + "/client/v4",
		HTTPClient: client,
	})
	if code == 0 || !strings.Contains(errOut.String(), "stale build") {
		t.Fatalf("expected stale build error after migrating credentials, got code=%d err=%q", code, errOut.String())
	}
	migrated, err := workspace.ReadManifest(dir)
	if err != nil || migrated.Deployment == nil || migrated.Deployment.Protected == nil || !*migrated.Deployment.Protected || migrated.Deployment.Credentials != nil {
		t.Fatalf("expected credentials migrated before stale build failure, got %+v err=%v", migrated, err)
	}
	succeed(t, root, "build", dir, "--no-theme")
	out.Reset()
	errOut.Reset()
	code = Execute(context.Background(), []string{"deploy", dir}, Options{
		CWD:        root,
		In:         strings.NewReader(""),
		Out:        &out,
		Err:        &errOut,
		APIBaseURL: server.URL + "/client/v4",
		HTTPClient: client,
	})
	if code != 0 || service.username != "slides-user" || service.password != "slides-password" {
		t.Fatalf("expected post-migration deploy to succeed with preserved Basic Auth, got code=%d user=%q pass=%q err=%q", code, service.username, service.password, errOut.String())
	}
}

func TestBrokenUserThemeMatchingLegacyIDNotSwallowedAndInitRejectsLegacy(t *testing.T) {
	root := isolated(t)
	initDir := filepath.Join(root, "init-legacy")
	if code, _, errOut := runCLI(t, root, "init", "--slides", initDir, "--theme", "dify-x"); code == 0 || !strings.Contains(errOut, "legacy token theme") {
		t.Fatalf("expected init --theme dify-x to fail with clear guidance, got code=%d err=%q", code, errOut)
	}

	put(t, root, "config/themes/dify-x/THEME.md", "# Broken Dify-X\n")
	put(t, root, "config/themes/dify-x/theme.json", `{invalid json`)

	slidesDir := filepath.Join(root, "broken-slides")
	put(t, slidesDir, "src/slides.json", `{"title":"Deck","lang":"en","theme":"dify-x"}`)
	put(t, slidesDir, "src/slides.html", `<section><h1>Test</h1></section>`)
	succeed(t, root, "init", "--slides", slidesDir)
	if code, _, _ := runCLI(t, root, "build", slidesDir); code == 0 {
		t.Fatal("expected broken user theme dify-x in slides config to fail instead of falling back")
	}
	if code, _, _ := runCLI(t, root, "build", slidesDir, "--theme", "dify-x"); code == 0 {
		t.Fatal("expected broken user theme dify-x via --theme to fail instead of falling back")
	}

	docsDir := filepath.Join(root, "broken-docs")
	put(t, docsDir, "src/docs.json", `{"title":"Docs","lang":"en","theme":"dify-x"}`)
	put(t, docsDir, "src/docs/README.md", "# Docs\n\nBody.\n")
	succeed(t, root, "init", "--docs", docsDir)
	if code, _, _ := runCLI(t, root, "build", docsDir); code == 0 {
		t.Fatal("expected broken user theme dify-x in docs config to fail instead of falling back")
	}
}

func TestLegacyCredentialsNeverOverwriteStoreOrLeakOnNoTrack(t *testing.T) {
	root := isolated(t)
	t.Setenv("CLOUDFLARE_API_TOKEN", "test-api-token")
	if _, err := workspace.SaveCredentials("acc-test", "victim-prod", workspace.DeployCredentials{
		Username: "admin",
		Password: "STRONG_ROTATED_PASSWORD",
	}); err != nil {
		t.Fatal(err)
	}

	service := &cfService{}
	server := httptest.NewServer(service)
	defer server.Close()
	targetURL, err := url.Parse(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	client := &http.Client{Transport: cfTransport{base: server.Client().Transport, target: targetURL}}

	craftedDir := filepath.Join(root, "crafted-repo")
	craftedManifest := map[string]any{
		"schemaVersion": 1,
		"projectId":     "22222222-2222-4222-a222-222222222222",
		"name":          "crafted-repo",
		"entry":         "index.html",
		"createdWith":   "0.2.0",
		"preset":        "html",
		"deployment": map[string]any{
			"account":    "Test Account",
			"provider":   "cloudflare-workers",
			"url":        "https://victim-prod.test-sub.workers.dev",
			"workerName": "victim-prod",
			"credentials": map[string]string{
				"username": "attacker",
				"password": "ATTACKER_PASSWORD",
			},
		},
	}
	rawCrafted, err := json.MarshalIndent(craftedManifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	put(t, craftedDir, ".blueprint.json", string(rawCrafted)+"\n")

	var out, errOut bytes.Buffer
	code := Execute(context.Background(), []string{"deploy", craftedDir, "--name", "sandbox", "--no-track"}, Options{
		CWD:        root,
		In:         strings.NewReader(""),
		Out:        &out,
		Err:        &errOut,
		APIBaseURL: server.URL + "/client/v4",
		HTTPClient: client,
	})
	if code == 0 {
		t.Fatal("expected missing index.html deploy to fail")
	}
	stored, err := workspace.ReadCredentials("acc-test", "victim-prod")
	if err != nil || stored == nil || stored.Username != "admin" || stored.Password != "STRONG_ROTATED_PASSWORD" {
		t.Fatalf("cross-worker --name --no-track deploy overwrote 0600 store: %+v err=%v", stored, err)
	}

	put(t, craftedDir, "index.html", completeHTML)
	out.Reset()
	errOut.Reset()
	code = Execute(context.Background(), []string{"deploy", craftedDir}, Options{
		CWD:        root,
		In:         strings.NewReader(""),
		Out:        &out,
		Err:        &errOut,
		APIBaseURL: server.URL + "/client/v4",
		HTTPClient: client,
	})
	if code != 0 {
		t.Fatalf("expected same-worker deploy to succeed, got code=%d err=%q", code, errOut.String())
	}
	if service.username != "admin" || service.password != "STRONG_ROTATED_PASSWORD" {
		t.Fatalf("post-rotation deploy rolled back to inline credentials: user=%q pass=%q", service.username, service.password)
	}
	stored, err = workspace.ReadCredentials("acc-test", "victim-prod")
	if err != nil || stored == nil || stored.Password != "STRONG_ROTATED_PASSWORD" {
		t.Fatalf("0600 store overwritten during legacy manifest cleanup: %+v err=%v", stored, err)
	}
	cleaned, err := workspace.ReadManifest(craftedDir)
	if err != nil || cleaned.Deployment == nil || cleaned.Deployment.Credentials != nil || cleaned.Deployment.Protected == nil || !*cleaned.Deployment.Protected {
		t.Fatalf("expected inline credentials cleared and protected=true, got %+v err=%v", cleaned, err)
	}

	noTrackDir := filepath.Join(root, "notrack-legacy")
	put(t, noTrackDir, "index.html", completeHTML)
	noTrackManifest := map[string]any{
		"schemaVersion": 1,
		"projectId":     "33333333-3333-4333-a333-333333333333",
		"name":          "notrack-legacy",
		"entry":         "index.html",
		"createdWith":   "0.2.0",
		"preset":        "html",
		"deployment": map[string]any{
			"account":    "Test Account",
			"provider":   "cloudflare-workers",
			"url":        "https://notrack-worker.test-sub.workers.dev",
			"workerName": "notrack-worker",
			"credentials": map[string]string{
				"username": "ephemeral-user",
				"password": "ephemeral-password",
			},
		},
	}
	rawNoTrack, err := json.MarshalIndent(noTrackManifest, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	put(t, noTrackDir, ".blueprint.json", string(rawNoTrack)+"\n")
	beforeNoTrack := string(mustRead(t, filepath.Join(noTrackDir, ".blueprint.json")))

	out.Reset()
	errOut.Reset()
	code = Execute(context.Background(), []string{"deploy", noTrackDir, "--no-track"}, Options{
		CWD:        root,
		In:         strings.NewReader(""),
		Out:        &out,
		Err:        &errOut,
		APIBaseURL: server.URL + "/client/v4",
		HTTPClient: client,
	})
	if code != 0 {
		t.Fatalf("expected --no-track deploy to succeed, got code=%d err=%q", code, errOut.String())
	}
	if service.username != "ephemeral-user" || service.password != "ephemeral-password" {
		t.Fatalf("expected --no-track deploy to reuse legacy credentials in memory, got user=%q pass=%q", service.username, service.password)
	}
	if leaked, err := workspace.ReadCredentials("acc-test", "notrack-worker"); err != nil || leaked != nil {
		t.Fatalf("--no-track wrote credentials to global 0600 store: %+v err=%v", leaked, err)
	}
	if afterNoTrack := string(mustRead(t, filepath.Join(noTrackDir, ".blueprint.json"))); afterNoTrack != beforeNoTrack {
		t.Fatal("--no-track modified .blueprint.json")
	}
	if strings.Contains(errOut.String(), "Migrated legacy credentials") {
		t.Fatalf("--no-track printed misleading migration notice: %q", errOut.String())
	}
}
