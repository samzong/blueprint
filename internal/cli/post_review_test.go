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

	"github.com/samzong/blueprint/internal/workspace"
)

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

	if _, err := workspace.RecordProject(dir, filepath.Join(dir, "index.html"), "0.4.0"); err == nil {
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
