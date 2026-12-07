package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/samzong/blueprint/internal/delivery"
	"github.com/samzong/blueprint/internal/workspace"
)

func TestDeployRemoveAndUndeployClearsMetadataAndCredentials(t *testing.T) {
	root := isolated(t)
	site := filepath.Join(root, "demo")
	put(t, site, "index.html", completeHTML)
	succeed(t, root, "create", "html", site)

	isProtected := true
	if err := workspace.RecordDeployment(site, workspace.Deployment{
		Account:    "acc-1",
		WorkerName: "demo-worker",
		URL:        "https://demo-worker.example.workers.dev",
		Provider:   "cloudflare-workers",
		Protected:  &isProtected,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := workspace.SaveCredentials("acc-1", "demo-worker", workspace.DeployCredentials{Username: "u", Password: "p"}); err != nil {
		t.Fatal(err)
	}

	deleted := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  []map[string]any{{"id": "acc-1", "name": "Main"}},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/client/v4/accounts/acc-1/workers/scripts/demo-worker":
			deleted++
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	t.Setenv("CLOUDFLARE_API_TOKEN", "test-token")
	var out, errBuf bytes.Buffer
	code := Execute(context.Background(), []string{"deploy", "--rm", "--json", site}, Options{
		CWD:        root,
		In:         strings.NewReader(""),
		Out:        &out,
		Err:        &errBuf,
		APIBaseURL: api.URL + "/client/v4",
		HTTPClient: api.Client(),
	})
	if code != 0 {
		t.Fatalf("deploy --rm failed (%d): %s", code, errBuf.String())
	}
	if deleted != 1 {
		t.Fatalf("expected 1 remote delete, got %d", deleted)
	}
	var res undeployResult
	if err := json.Unmarshal(out.Bytes(), &res); err != nil || res.WorkerName != "demo-worker" || !res.Cleared {
		t.Fatalf("unexpected json output: %s err=%v", out.String(), err)
	}
	found, err := workspace.FindProject(site)
	if err != nil {
		t.Fatal(err)
	}
	if found.Manifest.Deployment != nil {
		t.Fatalf("expected deployment metadata cleared, got %+v", found.Manifest.Deployment)
	}
	stored, err := workspace.ReadCredentials("acc-1", "demo-worker")
	if err != nil || stored != nil {
		t.Fatalf("expected stored credentials deleted, got %+v err=%v", stored, err)
	}
}

func TestCloudflareOAuthTokenAutoRefreshAndEnvPrecedence(t *testing.T) {
	root := isolated(t)
	if err := workspace.SaveCloudflareOAuthToken(workspace.CloudflareOAuthToken{
		AccessToken:  "expired-access",
		RefreshToken: "refresh-abc",
		ExpiresAt:    time.Now().UTC().Add(-5 * time.Minute),
	}); err != nil {
		t.Fatal(err)
	}

	info, err := os.Stat(workspace.CloudflareOAuthTokenPath())
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" {
		if perm := info.Mode().Perm(); perm != 0600 {
			t.Fatalf("expected 0600 permissions on OAuth token file, got %o", perm)
		}
	}

	refreshCalls := 0
	oauthServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/oauth2/token" {
			refreshCalls++
			_ = json.NewEncoder(w).Encode(map[string]any{
				"access_token":  "fresh-oauth-token",
				"refresh_token": "refresh-def",
				"expires_in":    3600,
			})
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer oauthServer.Close()

	t.Setenv("CLOUDFLARE_API_TOKEN", "env-wins-token")
	o, _ := (Options{
		CWD: root,
		OAuthConfig: &delivery.CloudflareOAuthConfig{
			TokenURL:   oauthServer.URL + "/oauth2/token",
			RevokeURL:  oauthServer.URL + "/oauth2/revoke",
			HTTPClient: oauthServer.Client(),
		},
	}).defaults()
	tok, err := o.resolveCloudflareToken(context.Background())
	if err != nil || tok != "env-wins-token" || refreshCalls != 0 {
		t.Fatalf("expected CLOUDFLARE_API_TOKEN precedence, got tok=%q err=%v refreshes=%d", tok, err, refreshCalls)
	}

	t.Setenv("CLOUDFLARE_API_TOKEN", "")
	tok, err = o.resolveCloudflareToken(context.Background())
	if err != nil || tok != "fresh-oauth-token" || refreshCalls != 1 {
		t.Fatalf("expected OAuth auto-refresh, got tok=%q err=%v refreshes=%d", tok, err, refreshCalls)
	}

	var out, errBuf bytes.Buffer
	code := Execute(context.Background(), []string{"deploy", "status", "--json"}, Options{CWD: root, In: strings.NewReader(""), Out: &out, Err: &errBuf})
	if code != 0 || !strings.Contains(out.String(), `"source": "oauth"`) {
		t.Fatalf("unexpected deploy status: code=%d out=%s err=%s", code, out.String(), errBuf.String())
	}

	code, _, stderr := runCLI(t, root, "auth", "login")
	if code == 0 || !strings.Contains(stderr, "unknown command") {
		t.Fatalf("auth login must remain reserved for trybp.page, got code=%d stderr=%q", code, stderr)
	}
}

func TestCredentialsFallsBackToLegacyInlineManifestCredentials(t *testing.T) {
	root := isolated(t)
	site := filepath.Join(root, "legacy-auth")
	put(t, site, "index.html", completeHTML)
	put(t, site, ".blueprint.json", `{
  "schemaVersion": 1,
  "projectId": "11111111-1111-4111-a111-111111111111",
  "name": "legacy-auth",
  "entry": "index.html",
  "createdWith": "0.14.0",
  "preset": "html",
  "deployment": {
    "provider": "cloudflare-workers",
    "account": "samzong",
    "workerName": "legacy-auth-worker",
    "url": "https://legacy-auth-worker.example.workers.dev",
    "protected": true,
    "credentials": {
      "username": "bp",
      "password": "legacy-secret-value"
    }
  }
}`)
	out := succeed(t, root, "deploy", "credentials", site, "--json")
	if !strings.Contains(out, `"username": "bp"`) || !strings.Contains(out, `"password": "legacy-secret-value"`) {
		t.Fatalf("expected legacy inline credentials in output, got:\n%s", out)
	}
}

func TestRetiredPresetLegacyDeploymentManagement(t *testing.T) {
	root := isolated(t)
	legacyProjects := []struct {
		dir    string
		name   string
		preset string
		worker string
		theme  bool
	}{
		{dir: filepath.Join(root, "old-dossier"), name: "old-dossier", preset: "dossier", worker: "old-dossier-worker", theme: true},
		{dir: filepath.Join(root, "old-lite"), name: "old-lite", preset: "prototype-lite", worker: "old-lite-worker"},
		{dir: filepath.Join(root, "old-full"), name: "old-full", preset: "prototype-full", worker: "old-full-worker"},
		{dir: filepath.Join(root, "old-progress"), name: "old-progress", preset: "progress", worker: "old-progress-worker"},
	}

	for i, lp := range legacyProjects {
		put(t, lp.dir, "index.html", completeHTML)
		themeField := ""
		if lp.theme {
			themeField = `,"theme":{"id":"custom","sha256":"` + strings.Repeat("a", 64) + `"}`
		}
		put(t, lp.dir, ".blueprint.json", `{
  "schemaVersion": 1,
  "projectId": "22222222-2222-4222-a222-22222222222`+string(rune('1'+i))+`",
  "name": "`+lp.name+`",
  "entry": "index.html",
  "createdWith": "0.1.4",
  "preset": "`+lp.preset+`",
  "deployment": {
    "provider": "cloudflare-workers",
    "account": "acc-1",
    "workerName": "`+lp.worker+`",
    "url": "https://`+lp.worker+`.example.workers.dev",
    "protected": true
  }`+themeField+`
}`)
		if _, err := workspace.SaveCredentials("acc-1", lp.worker, workspace.DeployCredentials{Username: "viewer", Password: "pw-" + lp.name}); err != nil {
			t.Fatal(err)
		}
	}

	var deployed []workspace.ProjectSummary
	listRaw := succeed(t, root, "list", "--deployed", "--json")
	if err := json.Unmarshal([]byte(listRaw), &deployed); err != nil {
		t.Fatalf("invalid list JSON: %v\n%s", err, listRaw)
	}
	if len(deployed) != 4 {
		t.Fatalf("expected 4 legacy deployed projects, got %d:\n%s", len(deployed), listRaw)
	}
	for _, p := range deployed {
		if p.Error != "" || !p.Deployed {
			t.Fatalf("unexpected legacy project summary: %+v", p)
		}
	}

	credsByPath := succeed(t, root, "credentials", legacyProjects[0].dir, "--json")
	if !strings.Contains(credsByPath, `"password": "pw-old-dossier"`) {
		t.Fatalf("credentials by path failed: %s", credsByPath)
	}
	credsByProject := succeed(t, root, "credentials", "--project", "old-lite", "--json")
	if !strings.Contains(credsByProject, `"password": "pw-old-lite"`) {
		t.Fatalf("credentials by --project failed: %s", credsByProject)
	}

	for _, args := range [][]string{
		{"new", "dossier", filepath.Join(root, "new-dossier")},
		{"new", "app", filepath.Join(root, "new-app")},
		{"new", "progress", filepath.Join(root, "new-progress")},
		{"check", legacyProjects[0].dir},
		{"preview", legacyProjects[1].dir},
		{"deploy", legacyProjects[2].dir},
		{"check", legacyProjects[3].dir},
	} {
		code, _, stderr := runCLI(t, root, args...)
		if code == 0 || !strings.Contains(stderr, "retired") || !strings.Contains(stderr, `"html"`) {
			t.Fatalf("expected retirement error for %v, got code=%d stderr=%q", args, code, stderr)
		}
	}

	deleted := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  []map[string]any{{"id": "acc-1", "name": "Main"}},
			})
		case r.Method == http.MethodDelete && r.URL.Path == "/client/v4/accounts/acc-1/workers/scripts/old-dossier-worker":
			deleted++
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer api.Close()

	t.Setenv("CLOUDFLARE_API_TOKEN", "test-token")
	var out, errBuf bytes.Buffer
	code := Execute(context.Background(), []string{"deploy", "--rm", "--project", "old-dossier", "--json"}, Options{
		CWD:        root,
		In:         strings.NewReader(""),
		Out:        &out,
		Err:        &errBuf,
		APIBaseURL: api.URL + "/client/v4",
		HTTPClient: api.Client(),
	})
	if code != 0 || deleted != 1 {
		t.Fatalf("deploy --rm on retired preset failed: code=%d deleted=%d err=%s", code, deleted, errBuf.String())
	}
	found, err := workspace.FindProject(legacyProjects[0].dir)
	if err != nil || found.Manifest.Deployment != nil {
		t.Fatalf("expected retired project deployment cleared, found=%+v err=%v", found, err)
	}
	var remaining []workspace.ProjectSummary
	if err := json.Unmarshal([]byte(succeed(t, root, "list", "--deployed", "--json")), &remaining); err != nil || len(remaining) != 3 {
		t.Fatalf("expected 3 remaining legacy deployments, got %d err=%v", len(remaining), err)
	}
}
