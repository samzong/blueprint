package delivery

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type workersDevRoutingTransport struct {
	base   http.RoundTripper
	server *httptest.Server
}

func (rt *workersDevRoutingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if strings.HasSuffix(req.URL.Hostname(), ".workers.dev") {
		targetURL, err := url.Parse(rt.server.URL)
		if err != nil {
			return nil, err
		}
		cloned := req.Clone(req.Context())
		cloned.URL.Scheme = targetURL.Scheme
		cloned.URL.Host = targetURL.Host
		cloned.Host = targetURL.Host
		return rt.base.RoundTrip(cloned)
	}
	return rt.base.RoundTrip(req)
}

func TestDeployDirectFullProtocolPublicAndZeroBucketFastPath(t *testing.T) {
	for _, tc := range []struct {
		name       string
		cachedOnly bool
	}{
		{name: "with_delta_buckets", cachedOnly: false},
		{name: "zero_bucket_cached_fast_path", cachedOnly: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			siteDir := t.TempDir()
			if err := os.WriteFile(filepath.Join(siteDir, "index.html"), []byte("<html><body>hello cf</body></html>"), 0o644); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(siteDir, "app.js"), []byte("console.log(1);"), 0o644); err != nil {
				t.Fatal(err)
			}

			var (
				mu             sync.Mutex
				uploadedHashes = map[string]string{}
				putMetadata    map[string]any
				subdomainPost  bool
				bucketCalls    int
			)

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts":
					_ = json.NewEncoder(w).Encode(map[string]any{
						"success": true,
						"result":  []Account{{ID: "acc-123", Name: "Test Account"}},
					})

				case r.Method == http.MethodPost && r.URL.Path == "/client/v4/accounts/acc-123/workers/scripts/my-site/assets-upload-session":
					var body struct {
						Manifest map[string]cfManifestEntry `json:"manifest"`
					}
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
						t.Fatal(err)
					}
					if len(body.Manifest) != 2 {
						t.Fatalf("expected 2 manifest entries, got %d", len(body.Manifest))
					}
					if tc.cachedOnly {
						_ = json.NewEncoder(w).Encode(map[string]any{
							"success": true,
							"result": map[string]any{
								"jwt":     "completion-jwt-cached",
								"buckets": [][]string{},
							},
						})
						return
					}
					_ = json.NewEncoder(w).Encode(map[string]any{
						"success": true,
						"result": map[string]any{
							"jwt": "upload-session-jwt",
							"buckets": [][]string{
								{body.Manifest["/index.html"].Hash},
								{body.Manifest["/app.js"].Hash},
							},
						},
					})

				case r.Method == http.MethodPost && r.URL.Path == "/client/v4/accounts/acc-123/workers/assets/upload":
					if r.URL.Query().Get("base64") != "true" {
						t.Fatalf("expected base64=true query param")
					}
					if r.Header.Get("Authorization") != "Bearer upload-session-jwt" {
						t.Fatalf("unexpected bucket auth header: %q", r.Header.Get("Authorization"))
					}
					_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
					if err != nil {
						t.Fatal(err)
					}
					mr := multipart.NewReader(r.Body, params["boundary"])
					for {
						part, err := mr.NextPart()
						if err == io.EOF {
							break
						}
						if err != nil {
							t.Fatal(err)
						}
						raw, _ := io.ReadAll(part)
						decoded, decErr := base64.StdEncoding.DecodeString(string(raw))
						if decErr != nil {
							t.Fatalf("expected base64 part body: %v", decErr)
						}
						mu.Lock()
						uploadedHashes[part.FormName()] = string(decoded)
						mu.Unlock()
					}
					mu.Lock()
					bucketCalls++
					callNum := bucketCalls
					mu.Unlock()
					jwtOut := ""
					if callNum == 2 {
						jwtOut = "completion-jwt-uploaded"
					}
					_ = json.NewEncoder(w).Encode(map[string]any{
						"success": true,
						"result":  map[string]any{"jwt": jwtOut},
					})

				case r.Method == http.MethodPut && r.URL.Path == "/client/v4/accounts/acc-123/workers/scripts/my-site":
					_, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
					if err != nil {
						t.Fatal(err)
					}
					mr := multipart.NewReader(r.Body, params["boundary"])
					for {
						part, err := mr.NextPart()
						if err == io.EOF {
							break
						}
						if err != nil {
							t.Fatal(err)
						}
						if part.FormName() == "metadata" {
							raw, _ := io.ReadAll(part)
							mu.Lock()
							_ = json.Unmarshal(raw, &putMetadata)
							mu.Unlock()
						}
					}
					_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{}})

				case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts/acc-123/workers/subdomain":
					_ = json.NewEncoder(w).Encode(map[string]any{
						"success": true,
						"result":  map[string]any{"subdomain": "example-sub"},
					})

				case r.Method == http.MethodPost && r.URL.Path == "/client/v4/accounts/acc-123/workers/scripts/my-site/subdomain":
					mu.Lock()
					subdomainPost = true
					mu.Unlock()
					_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"enabled": true}})

				case r.Method == http.MethodGet && r.URL.Path == "/":
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write([]byte("live"))

				default:
					t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
				}
			}))
			defer srv.Close()

			client := &http.Client{
				Transport: &workersDevRoutingTransport{
					base:   srv.Client().Transport,
					server: srv,
				},
			}

			res, err := DeployDirect(context.Background(), DeployOptions{
				Target:           siteDir,
				WorkerName:       "my-site",
				APIToken:         "cf-token-test",
				APIBaseURL:       srv.URL + "/client/v4",
				HTTPClient:       client,
				VerifyRetryDelay: 5 * time.Millisecond,
			})
			if err != nil {
				t.Fatalf("DeployDirect failed: %v", err)
			}

			if res.URL != "https://my-site.example-sub.workers.dev" {
				t.Fatalf("unexpected URL: %s", res.URL)
			}
			if !subdomainPost {
				t.Fatal("expected subdomain enablement POST")
			}
			assetsMeta, ok := putMetadata["assets"].(map[string]any)
			if !ok {
				t.Fatalf("missing assets metadata: %+v", putMetadata)
			}
			wantJWT := "completion-jwt-uploaded"
			if tc.cachedOnly {
				wantJWT = "completion-jwt-cached"
			}
			if assetsMeta["jwt"] != wantJWT {
				t.Fatalf("expected completion jwt %q, got %v", wantJWT, assetsMeta["jwt"])
			}
			if !tc.cachedOnly && len(uploadedHashes) != 2 {
				t.Fatalf("expected 2 uploaded bucket assets, got %d", len(uploadedHashes))
			}
			if tc.cachedOnly && bucketCalls != 0 {
				t.Fatalf("expected 0 bucket uploads on cached fast path, got %d", bucketCalls)
			}
		})
	}
}

func TestDeployDirectProtectedBasicAuth(t *testing.T) {
	siteDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(siteDir, "index.html"), []byte("<html>secret</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	var (
		mu         sync.Mutex
		gateScript string
		putMeta    map[string]any
		creds      = Credentials{Username: "viewer", Password: "super-secret-password"}
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  []Account{{ID: "acc-1", Name: "Org"}},
			})
		case strings.HasSuffix(r.URL.Path, "/assets-upload-session"):
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  map[string]any{"jwt": "fast-jwt", "buckets": [][]string{}},
			})
		case r.Method == http.MethodPut && strings.HasSuffix(r.URL.Path, "/workers/scripts/protected-deck"):
			_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			mr := multipart.NewReader(r.Body, params["boundary"])
			for {
				part, err := mr.NextPart()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				raw, _ := io.ReadAll(part)
				mu.Lock()
				if part.FormName() == "metadata" {
					_ = json.Unmarshal(raw, &putMeta)
				} else if part.FormName() == "gate.mjs" {
					gateScript = string(raw)
				}
				mu.Unlock()
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{}})
		case r.Method == http.MethodGet && r.URL.Path == "/client/v4/accounts/acc-1/workers/subdomain":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": true,
				"result":  map[string]any{"subdomain": "team"},
			})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/subdomain"):
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{"enabled": true}})
		case r.Method == http.MethodGet && r.URL.Path == "/":
			u, p, ok := r.BasicAuth()
			if !ok || u != creds.Username || p != creds.Password {
				w.Header().Set("WWW-Authenticate", `Basic realm="blueprint"`)
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("ok"))
		default:
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL.String())
		}
	}))
	defer srv.Close()

	client := &http.Client{
		Transport: &workersDevRoutingTransport{
			base:   srv.Client().Transport,
			server: srv,
		},
	}

	res, err := DeployDirect(context.Background(), DeployOptions{
		Target:           siteDir,
		WorkerName:       "protected-deck",
		Protected:        true,
		Credentials:      &creds,
		APIToken:         "token",
		APIBaseURL:       srv.URL + "/client/v4",
		HTTPClient:       client,
		VerifyRetryDelay: 5 * time.Millisecond,
	})
	if err != nil {
		t.Fatalf("DeployDirect protected failed: %v", err)
	}
	if res.Credentials == nil || res.Credentials.Password != creds.Password {
		t.Fatalf("expected credentials in result, got %+v", res.Credentials)
	}
	if putMeta["main_module"] != "gate.mjs" {
		t.Fatalf("expected main_module=gate.mjs, got %v", putMeta["main_module"])
	}
	if !strings.Contains(gateScript, "env.ASSETS.fetch(request)") || !strings.Contains(gateScript, "BASIC_AUTH_USER") {
		t.Fatalf("unexpected gate.mjs payload: %s", gateScript)
	}
}

func TestVerifyDeploymentRejectsMissing401ForProtected(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	err := verifyDeploymentWithDelay(
		context.Background(),
		srv.Client(),
		srv.URL,
		&Credentials{Username: "viewer", Password: "pw"},
		2*time.Millisecond,
	)
	if err == nil {
		t.Fatal("expected VerifyDeployment to fail when protected site returns 200 without auth")
	}
}
