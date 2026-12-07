package delivery

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	DefaultCloudflareOAuthAuthURL   = "https://dash.cloudflare.com/oauth2/auth"
	DefaultCloudflareOAuthTokenURL  = "https://dash.cloudflare.com/oauth2/token"
	DefaultCloudflareOAuthRevokeURL = "https://dash.cloudflare.com/oauth2/revoke"
	DefaultCloudflareOAuthClientID  = "54d11594-84e4-41aa-b438-e81b8fa78ee7"
	DefaultCloudflareOAuthAddr      = "127.0.0.1:8976"
	DefaultCloudflareOAuthPath      = "/oauth/callback"
)

var DefaultCloudflareOAuthScopes = []string{
	"account:read",
	"user:read",
	"workers:write",
	"workers_scripts:write",
	"offline_access",
}

type CloudflareOAuthConfig struct {
	AuthURL      string
	TokenURL     string
	RevokeURL    string
	ClientID     string
	RedirectAddr string
	RedirectURI  string
	Scopes       []string
	HTTPClient   *http.Client
	OpenBrowser  func(string) error
}

type OAuthTokenResponse struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	TokenType    string    `json:"token_type"`
	Scope        string    `json:"scope"`
	ExpiresIn    int64     `json:"expires_in"`
	ExpiresAt    time.Time `json:"-"`
}

func (c CloudflareOAuthConfig) withDefaults() CloudflareOAuthConfig {
	if strings.TrimSpace(c.AuthURL) == "" {
		c.AuthURL = DefaultCloudflareOAuthAuthURL
	}
	if strings.TrimSpace(c.TokenURL) == "" {
		c.TokenURL = DefaultCloudflareOAuthTokenURL
	}
	if strings.TrimSpace(c.RevokeURL) == "" {
		c.RevokeURL = DefaultCloudflareOAuthRevokeURL
	}
	if strings.TrimSpace(c.ClientID) == "" {
		if envID := strings.TrimSpace(os.Getenv("BLUEPRINT_CLOUDFLARE_OAUTH_CLIENT_ID")); envID != "" {
			c.ClientID = envID
		} else {
			c.ClientID = DefaultCloudflareOAuthClientID
		}
	}
	if strings.TrimSpace(c.RedirectAddr) == "" {
		c.RedirectAddr = DefaultCloudflareOAuthAddr
	}
	if len(c.Scopes) == 0 {
		c.Scopes = append([]string(nil), DefaultCloudflareOAuthScopes...)
	}
	c.HTTPClient = resolveHTTPClient(c.HTTPClient)
	return c
}

func randomURLSafe(n int) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

func GeneratePKCE() (string, string, error) {
	verifier, err := randomURLSafe(32)
	if err != nil {
		return "", "", err
	}
	sum := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	return verifier, challenge, nil
}

func CloudflareOAuthLogin(ctx context.Context, cfg CloudflareOAuthConfig, onPrompt func(authURL string)) (OAuthTokenResponse, error) {
	cfg = cfg.withDefaults()
	verifier, challenge, err := GeneratePKCE()
	if err != nil {
		return OAuthTokenResponse{}, err
	}
	state, err := randomURLSafe(24)
	if err != nil {
		return OAuthTokenResponse{}, err
	}

	listener, err := net.Listen("tcp", cfg.RedirectAddr)
	if err != nil {
		return OAuthTokenResponse{}, fmt.Errorf("listen for Cloudflare OAuth callback on %s: %w", cfg.RedirectAddr, err)
	}
	defer listener.Close()

	redirectURI := cfg.RedirectURI
	if strings.TrimSpace(redirectURI) == "" {
		_, port, _ := net.SplitHostPort(listener.Addr().String())
		redirectURI = fmt.Sprintf("http://localhost:%s%s", port, DefaultCloudflareOAuthPath)
	}

	params := url.Values{
		"response_type":         {"code"},
		"client_id":             {cfg.ClientID},
		"redirect_uri":          {redirectURI},
		"scope":                 {strings.Join(cfg.Scopes, " ")},
		"state":                 {state},
		"code_challenge":        {challenge},
		"code_challenge_method": {"S256"},
	}
	authURL := cfg.AuthURL + "?" + params.Encode()

	type callbackResult struct {
		code string
		err  error
	}
	resultCh := make(chan callbackResult, 1)
	mux := http.NewServeMux()
	mux.HandleFunc(DefaultCloudflareOAuthPath, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if errCode := q.Get("error"); errCode != "" {
			desc := q.Get("error_description")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><title>Blueprint Login Failed</title><p>Cloudflare login was denied. You can close this tab.</p>")
			select {
			case resultCh <- callbackResult{err: fmt.Errorf("Cloudflare OAuth denied: %s %s", errCode, desc)}:
			default:
			}
			return
		}
		if q.Get("state") != state {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><title>Blueprint Login Failed</title><p>Invalid OAuth state. You can close this tab.</p>")
			select {
			case resultCh <- callbackResult{err: errors.New("Cloudflare OAuth state mismatch")}:
			default:
			}
			return
		}
		code := q.Get("code")
		if code == "" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><title>Blueprint Login Failed</title><p>Missing authorization code. You can close this tab.</p>")
			select {
			case resultCh <- callbackResult{err: errors.New("Cloudflare OAuth callback missing code")}:
			default:
			}
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, "<!doctype html><meta charset=utf-8><title>Blueprint Logged In</title><p>Cloudflare login succeeded. You can close this tab and return to your terminal.</p>")
		select {
		case resultCh <- callbackResult{code: code}:
		default:
		}
	})

	server := &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
	go func() { _ = server.Serve(listener) }()
	defer func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	if onPrompt != nil {
		onPrompt(authURL)
	}
	if cfg.OpenBrowser != nil {
		_ = cfg.OpenBrowser(authURL)
	}

	select {
	case <-ctx.Done():
		return OAuthTokenResponse{}, ctx.Err()
	case res := <-resultCh:
		if res.err != nil {
			return OAuthTokenResponse{}, res.err
		}
		return exchangeOAuthToken(ctx, cfg, url.Values{
			"grant_type":    {"authorization_code"},
			"client_id":     {cfg.ClientID},
			"code":          {res.code},
			"redirect_uri":  {redirectURI},
			"code_verifier": {verifier},
		})
	}
}

func RefreshCloudflareOAuthToken(ctx context.Context, cfg CloudflareOAuthConfig, refreshToken string) (OAuthTokenResponse, error) {
	cfg = cfg.withDefaults()
	if strings.TrimSpace(refreshToken) == "" {
		return OAuthTokenResponse{}, errors.New("missing Cloudflare OAuth refresh token")
	}
	return exchangeOAuthToken(ctx, cfg, url.Values{
		"grant_type":    {"refresh_token"},
		"client_id":     {cfg.ClientID},
		"refresh_token": {refreshToken},
	})
}

func RevokeCloudflareOAuthToken(ctx context.Context, cfg CloudflareOAuthConfig, token string) error {
	cfg = cfg.withDefaults()
	if strings.TrimSpace(token) == "" {
		return nil
	}
	form := url.Values{
		"client_id": {cfg.ClientID},
		"token":     {token},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.RevokeURL, strings.NewReader(form.Encode()))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := cfg.HTTPClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 400 {
		return fmt.Errorf("revoke Cloudflare OAuth token failed (%d)", resp.StatusCode)
	}
	return nil
}

func exchangeOAuthToken(ctx context.Context, cfg CloudflareOAuthConfig, form url.Values) (OAuthTokenResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, cfg.TokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return OAuthTokenResponse{}, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Accept", "application/json")
	resp, err := cfg.HTTPClient.Do(req)
	if err != nil {
		return OAuthTokenResponse{}, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return OAuthTokenResponse{}, err
	}
	if resp.StatusCode >= 400 {
		return OAuthTokenResponse{}, fmt.Errorf("Cloudflare OAuth token request failed (%d): %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var tok OAuthTokenResponse
	if err := json.Unmarshal(raw, &tok); err != nil {
		return OAuthTokenResponse{}, fmt.Errorf("decode Cloudflare OAuth token response: %w", err)
	}
	if tok.AccessToken == "" {
		return OAuthTokenResponse{}, errors.New("Cloudflare OAuth token response missing access_token")
	}
	if tok.ExpiresIn > 0 {
		tok.ExpiresAt = time.Now().UTC().Add(time.Duration(tok.ExpiresIn) * time.Second)
	}
	return tok, nil
}
