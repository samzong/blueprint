package delivery

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestCloudflareOAuthLoginRefreshRevokeAndDeleteWorker(t *testing.T) {
	var seenVerifier, seenRefresh, seenRevoked, deletedPath string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/oauth2/token":
			_ = r.ParseForm()
			switch r.Form.Get("grant_type") {
			case "authorization_code":
				seenVerifier = r.Form.Get("code_verifier")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "cf-access-1",
					"refresh_token": "cf-refresh-1",
					"token_type":    "bearer",
					"expires_in":    3600,
				})
			case "refresh_token":
				seenRefresh = r.Form.Get("refresh_token")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"access_token":  "cf-access-2",
					"refresh_token": "cf-refresh-2",
					"token_type":    "bearer",
					"expires_in":    3600,
				})
			default:
				http.Error(w, "bad grant", http.StatusBadRequest)
			}
		case r.Method == http.MethodPost && r.URL.Path == "/oauth2/revoke":
			_ = r.ParseForm()
			seenRevoked = r.Form.Get("token")
			w.WriteHeader(http.StatusOK)
		case r.Method == http.MethodDelete && strings.HasPrefix(r.URL.Path, "/client/v4/accounts/acc-1/workers/scripts/"):
			deletedPath = r.URL.Path
			if strings.HasSuffix(r.URL.Path, "/missing-worker") {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": map[string]any{}})
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	cfg := CloudflareOAuthConfig{
		AuthURL:      server.URL + "/oauth2/auth",
		TokenURL:     server.URL + "/oauth2/token",
		RevokeURL:    server.URL + "/oauth2/revoke",
		ClientID:     "test-client",
		RedirectAddr: "127.0.0.1:0",
		HTTPClient:   server.Client(),
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	tok, err := CloudflareOAuthLogin(ctx, cfg, func(authURL string) {
		parsed, err := url.Parse(authURL)
		if err != nil {
			t.Errorf("parse authURL: %v", err)
			return
		}
		q := parsed.Query()
		if q.Get("code_challenge_method") != "S256" || q.Get("code_challenge") == "" {
			t.Errorf("missing PKCE params in %s", authURL)
			return
		}
		cbURL := q.Get("redirect_uri") + "?code=auth-code-123&state=" + url.QueryEscape(q.Get("state"))
		go func() {
			resp, err := http.Get(cbURL)
			if err == nil {
				resp.Body.Close()
			}
		}()
	})
	if err != nil {
		t.Fatal(err)
	}
	if tok.AccessToken != "cf-access-1" || tok.RefreshToken != "cf-refresh-1" || seenVerifier == "" {
		t.Fatalf("unexpected token response: %+v verifier=%q", tok, seenVerifier)
	}

	refreshed, err := RefreshCloudflareOAuthToken(ctx, cfg, tok.RefreshToken)
	if err != nil || refreshed.AccessToken != "cf-access-2" || seenRefresh != "cf-refresh-1" {
		t.Fatalf("refresh failed: %+v err=%v", refreshed, err)
	}

	if err := RevokeCloudflareOAuthToken(ctx, cfg, refreshed.RefreshToken); err != nil || seenRevoked != "cf-refresh-2" {
		t.Fatalf("revoke failed: err=%v seen=%q", err, seenRevoked)
	}

	if err := DeleteWorker(ctx, DeleteWorkerOptions{
		WorkerName: "demo-site",
		AccountID:  "acc-1",
		APIToken:   "cf-access-2",
		APIBaseURL: server.URL + "/client/v4",
		HTTPClient: server.Client(),
	}); err != nil {
		t.Fatal(err)
	}
	if deletedPath != "/client/v4/accounts/acc-1/workers/scripts/demo-site" {
		t.Fatalf("unexpected delete path: %q", deletedPath)
	}

	if err := DeleteWorker(ctx, DeleteWorkerOptions{
		WorkerName: "missing-worker",
		AccountID:  "acc-1",
		APIToken:   "cf-access-2",
		APIBaseURL: server.URL + "/client/v4",
		HTTPClient: server.Client(),
	}); err != nil {
		t.Fatalf("expected 404 delete to be idempotent, got %v", err)
	}
}
