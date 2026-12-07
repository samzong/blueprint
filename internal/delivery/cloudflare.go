package delivery

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"
)

const (
	DefaultCloudflareAPIBaseURL = "https://api.cloudflare.com/client/v4"
	MissingAPITokenGuidance     = "Set CLOUDFLARE_API_TOKEN before you run blueprint deploy. Create a token with Workers Scripts Edit permission at https://dash.cloudflare.com/profile/api-tokens?permissionGroupKeys=%5B%7B%22key%22%3A%22workers_scripts%22%2C%22type%22%3A%22edit%22%7D%5D&accountId=%2A&zoneId=all&name=Blueprint%20CLI"
	defaultCompatibilityDate    = "2025-04-01"
	verifyMaxAttempts           = 5
	defaultVerifyRetryDelay     = time.Second
)

const gateWorkerSource = `export default {
  async fetch(request, env) {
    if (!isAuthorized(request.headers.get("Authorization"), env.BASIC_AUTH_USER, env.BASIC_AUTH_PASS)) {
      return new Response("401 Unauthorized", {
        status: 401,
        headers: {
          "WWW-Authenticate": 'Basic realm="blueprint", charset="UTF-8"',
          "Cache-Control": "no-store",
        },
      });
    }
    return env.ASSETS.fetch(request);
  },
};

function isAuthorized(header, user, pass) {
  if (!header || !header.startsWith("Basic ") || !user || !pass) return false;
  let decoded;
  try {
    decoded = atob(header.slice(6));
  } catch {
    return false;
  }
  const expected = user + ":" + pass;
  if (decoded.length !== expected.length) return false;
  let diff = 0;
  for (let i = 0; i < decoded.length; i++) diff |= decoded.charCodeAt(i) ^ expected.charCodeAt(i);
  return diff === 0;
}
`

type Account struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

type DeployMode string

const (
	ModeAuto            DeployMode = ""
	ModeStaticDirectory DeployMode = "static-directory"
	ModeSingleFile      DeployMode = "single-file"
	ModeArchive         DeployMode = "archive"
)

type DeployOptions struct {
	Target           string
	EntryPath        string
	WorkerName       string
	Account          string
	ResolvedAccount  *Account
	Mode             DeployMode
	Protected        bool
	Credentials      *Credentials
	APIToken         string
	APIBaseURL       string
	HTTPClient       *http.Client
	VerifyRetryDelay time.Duration
	OnStatus         func(string)
}

func (o DeployOptions) reportStatus(format string, args ...any) {
	if o.OnStatus != nil {
		o.OnStatus(fmt.Sprintf(format, args...))
	}
}

type DeployResult struct {
	Account     string       `json:"account"`
	AccountID   string       `json:"accountId"`
	WorkerName  string       `json:"workerName"`
	URL         string       `json:"url"`
	Credentials *Credentials `json:"credentials,omitempty"`
	Method      string       `json:"method,omitempty"`
}

type cfAPIError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

type cfEnvelope[T any] struct {
	Success bool         `json:"success"`
	Errors  []cfAPIError `json:"errors"`
	Result  T            `json:"result"`
}

type cfUploadSessionResult struct {
	JWT     string     `json:"jwt"`
	Buckets [][]string `json:"buckets"`
}

type cfBucketUploadResult struct {
	JWT string `json:"jwt"`
}

type cfSubdomainResult struct {
	Subdomain string `json:"subdomain"`
}

type cfManifestEntry struct {
	Hash string `json:"hash"`
	Size int64  `json:"size"`
}

func defaultHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ForceAttemptHTTP2 = true
	return &http.Client{
		Transport: transport,
		Timeout:   30 * time.Second,
	}
}

func resolveHTTPClient(c *http.Client) *http.Client {
	if c != nil {
		return c
	}
	return defaultHTTPClient()
}

func resolveAPIBase(apiBase string) string {
	trimmed := strings.TrimRight(strings.TrimSpace(apiBase), "/")
	if trimmed == "" {
		return DefaultCloudflareAPIBaseURL
	}
	return trimmed
}

func doCFJSON[T any](ctx context.Context, client *http.Client, method, endpoint, bearer string, body any) (T, error) {
	var zero T
	var bodyReader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return zero, err
		}
		bodyReader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, endpoint, bodyReader)
	if err != nil {
		return zero, err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := client.Do(req)
	if err != nil {
		return zero, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return zero, err
	}

	var env cfEnvelope[T]
	if err := json.Unmarshal(raw, &env); err != nil {
		if resp.StatusCode >= 400 {
			return zero, fmt.Errorf("cloudflare api %s %s failed with status %d", method, endpoint, resp.StatusCode)
		}
		return zero, fmt.Errorf("decode cloudflare api response: %w", err)
	}

	if resp.StatusCode >= 400 || !env.Success {
		return zero, formatCFError(method, endpoint, resp.StatusCode, env.Errors)
	}
	return env.Result, nil
}

func formatCFError(method, endpoint string, status int, errs []cfAPIError) error {
	if len(errs) > 0 {
		parts := make([]string, 0, len(errs))
		for _, e := range errs {
			if e.Code != 0 {
				parts = append(parts, fmt.Sprintf("%d: %s", e.Code, e.Message))
			} else {
				parts = append(parts, e.Message)
			}
		}
		return fmt.Errorf("cloudflare api %s %s failed (status %d): %s", method, endpoint, status, strings.Join(parts, "; "))
	}
	return fmt.Errorf("cloudflare api %s %s failed with status %d", method, endpoint, status)
}

func selectAccountFromList(accounts []Account, requested string) (Account, error) {
	if requested != "" {
		var matches []Account
		for _, acc := range accounts {
			if acc.ID == requested || acc.Name == requested {
				matches = append(matches, acc)
			}
		}
		if len(matches) == 1 {
			return matches[0], nil
		}
		if len(matches) > 1 {
			return Account{}, fmt.Errorf("Cloudflare account name is ambiguous: %s", requested)
		}
		return Account{}, fmt.Errorf("Cloudflare account not found: %s", requested)
	}

	if len(accounts) == 0 {
		return Account{}, errors.New("no Cloudflare accounts are available")
	}
	if len(accounts) == 1 {
		return accounts[0], nil
	}

	names := make([]string, 0, len(accounts))
	for _, acc := range accounts {
		names = append(names, acc.Name)
	}
	return Account{}, fmt.Errorf("multiple Cloudflare accounts available; pass --account <name-or-id>: %s", strings.Join(names, ", "))
}

func ResolveAccount(ctx context.Context, client *http.Client, apiBase, token, accountFlag string) (Account, error) {
	if strings.TrimSpace(token) == "" {
		return Account{}, errors.New(MissingAPITokenGuidance)
	}
	c := resolveHTTPClient(client)
	base := resolveAPIBase(apiBase)
	accounts, err := doCFJSON[[]Account](ctx, c, http.MethodGet, base+"/accounts?per_page=50", token, nil)
	if err != nil {
		return Account{}, err
	}
	return selectAccountFromList(accounts, accountFlag)
}

func prepareDeployAssets(opts DeployOptions, stageDir string) ([]AssetEntry, string, error) {
	workerName := opts.WorkerName
	targetPath := opts.Target
	entryPath := opts.EntryPath

	if targetPath == "" && entryPath != "" {
		targetPath = entryPath
	}
	if targetPath == "" {
		return nil, "", errors.New("deploy target or entry path is required")
	}

	absTarget, err := filepath.Abs(targetPath)
	if err != nil {
		return nil, "", err
	}
	info, err := os.Stat(absTarget)
	if err != nil {
		return nil, "", err
	}

	mode := opts.Mode
	if mode == ModeAuto {
		if info.IsDir() {
			mode = ModeStaticDirectory
		} else {
			mode = ModeSingleFile
		}
	}

	if workerName == "" {
		rawName := filepath.Base(absTarget)
		if !info.IsDir() {
			stem := strings.TrimSuffix(rawName, filepath.Ext(rawName))
			if stem != "" {
				rawName = stem
			}
		}
		workerName, err = DeriveWorkerName(rawName)
		if err != nil {
			return nil, "", err
		}
	} else if err := ValidateWorkerName(workerName); err != nil {
		return nil, "", err
	}

	if mode == ModeStaticDirectory {
		srcDir := absTarget
		if !info.IsDir() {
			srcDir = filepath.Dir(absTarget)
		}
		assets, err := StageDirectory(srcDir, stageDir)
		return assets, workerName, err
	}

	entry := entryPath
	if entry == "" {
		if info.IsDir() {
			entry = filepath.Join(absTarget, "index.html")
		} else {
			entry = absTarget
		}
	}
	assets, err := StageSingleFile(entry, stageDir, mode == ModeArchive)
	return assets, workerName, err
}

func Deploy(ctx context.Context, opts DeployOptions) (*DeployResult, error) {
	return DeployDirect(ctx, opts)
}

func DeployDirect(ctx context.Context, opts DeployOptions) (*DeployResult, error) {
	token := strings.TrimSpace(opts.APIToken)
	if token == "" {
		token = strings.TrimSpace(os.Getenv("CLOUDFLARE_API_TOKEN"))
	}
	if token == "" {
		return nil, errors.New(MissingAPITokenGuidance)
	}

	stageDir, err := os.MkdirTemp("", "blueprint-cf-stage-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(stageDir)

	assets, workerName, err := prepareDeployAssets(opts, stageDir)
	if err != nil {
		return nil, err
	}
	if len(assets) == 0 {
		return nil, errors.New("no publishable site assets found")
	}

	client := resolveHTTPClient(opts.HTTPClient)
	apiBase := resolveAPIBase(opts.APIBaseURL)
	var account Account
	if opts.ResolvedAccount != nil && opts.ResolvedAccount.ID != "" {
		account = *opts.ResolvedAccount
	} else {
		accountFlag := opts.Account
		if accountFlag == "" {
			accountFlag = os.Getenv("CLOUDFLARE_ACCOUNT_ID")
		}
		account, err = ResolveAccount(ctx, client, apiBase, token, accountFlag)
		if err != nil {
			return nil, err
		}
	}

	manifest := make(map[string]cfManifestEntry, len(assets))
	assetsByHash := make(map[string]AssetEntry, len(assets))
	for _, asset := range assets {
		manifest[asset.URLPath] = cfManifestEntry{
			Hash: asset.Hash,
			Size: asset.Size,
		}
		assetsByHash[asset.Hash] = asset
	}

	sessionEndpoint := fmt.Sprintf("%s/accounts/%s/workers/scripts/%s/assets-upload-session", apiBase, account.ID, workerName)
	sessionRes, err := doCFJSON[cfUploadSessionResult](ctx, client, http.MethodPost, sessionEndpoint, token, map[string]any{
		"manifest": manifest,
	})
	if err != nil {
		return nil, err
	}

	completionJWT := sessionRes.JWT
	if len(sessionRes.Buckets) > 0 {
		uploadCount := 0
		for _, bucket := range sessionRes.Buckets {
			uploadCount += len(bucket)
		}
		opts.reportStatus("Uploading %d asset(s)...", uploadCount)
		completionJWT, err = uploadAssetBuckets(ctx, client, apiBase, account.ID, sessionRes.JWT, sessionRes.Buckets, assetsByHash)
		if err != nil {
			return nil, err
		}
	}
	if completionJWT == "" {
		return nil, errors.New("cloudflare asset upload session did not yield a completion jwt")
	}

	var creds *Credentials
	if opts.Protected || opts.Credentials != nil {
		if opts.Credentials != nil {
			c := *opts.Credentials
			creds = &c
		} else {
			generated, genErr := GenerateBasicAuthCredentials()
			if genErr != nil {
				return nil, genErr
			}
			creds = &generated
		}
	}

	opts.reportStatus("Deploying Worker %s...", workerName)
	if err := uploadWorkerScript(ctx, client, apiBase, account.ID, workerName, token, completionJWT, creds); err != nil {
		return nil, err
	}

	subdomainEndpoint := fmt.Sprintf("%s/accounts/%s/workers/subdomain", apiBase, account.ID)
	subRes, err := doCFJSON[cfSubdomainResult](ctx, client, http.MethodGet, subdomainEndpoint, token, nil)
	if err != nil {
		return nil, err
	}
	if subRes.Subdomain == "" {
		return nil, errors.New("Register a workers.dev subdomain once at https://dash.cloudflare.com/?to=/:account/workers-and-pages. Then run blueprint deploy again.")
	}

	enableEndpoint := fmt.Sprintf("%s/accounts/%s/workers/scripts/%s/subdomain", apiBase, account.ID, workerName)
	_, err = doCFJSON[map[string]any](ctx, client, http.MethodPost, enableEndpoint, token, map[string]bool{
		"enabled": true,
	})
	if err != nil {
		return nil, err
	}

	siteURL := fmt.Sprintf("https://%s.%s.workers.dev", workerName, subRes.Subdomain)
	opts.reportStatus("Verifying %s...", siteURL)
	retryDelay := opts.VerifyRetryDelay
	if retryDelay <= 0 {
		retryDelay = defaultVerifyRetryDelay
	}
	if err := verifyDeploymentWithDelay(ctx, client, siteURL, creds, retryDelay); err != nil {
		return nil, err
	}

	return &DeployResult{
		Account:     account.Name,
		AccountID:   account.ID,
		WorkerName:  workerName,
		URL:         siteURL,
		Credentials: creds,
		Method:      "direct",
	}, nil
}

func uploadAssetBuckets(
	ctx context.Context,
	client *http.Client,
	apiBase, accountID, uploadJWT string,
	buckets [][]string,
	assetsByHash map[string]AssetEntry,
) (string, error) {
	uploadEndpoint := fmt.Sprintf("%s/accounts/%s/workers/assets/upload?base64=true", apiBase, accountID)

	var mu sync.Mutex
	var completionJWT string

	g, gCtx := errgroup.WithContext(ctx)
	g.SetLimit(4)

	for _, bucket := range buckets {
		hashes := bucket
		g.Go(func() error {
			var body bytes.Buffer
			mw := multipart.NewWriter(&body)

			for _, h := range hashes {
				asset, ok := assetsByHash[h]
				if !ok {
					return fmt.Errorf("cloudflare requested unknown asset hash %s", h)
				}
				raw, err := os.ReadFile(asset.LocalPath)
				if err != nil {
					return err
				}
				hdr := make(textproto.MIMEHeader)
				hdr.Set("Content-Disposition", fmt.Sprintf(`form-data; name="%s"`, h))
				hdr.Set("Content-Type", asset.ContentType)
				part, err := mw.CreatePart(hdr)
				if err != nil {
					return err
				}
				encoded := base64.StdEncoding.EncodeToString(raw)
				if _, err := io.WriteString(part, encoded); err != nil {
					return err
				}
			}

			if err := mw.Close(); err != nil {
				return err
			}

			req, err := http.NewRequestWithContext(gCtx, http.MethodPost, uploadEndpoint, &body)
			if err != nil {
				return err
			}
			req.Header.Set("Authorization", "Bearer "+uploadJWT)
			req.Header.Set("Content-Type", mw.FormDataContentType())
			req.Header.Set("Accept", "application/json")

			resp, err := client.Do(req)
			if err != nil {
				return err
			}
			defer resp.Body.Close()

			rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
			if err != nil {
				return err
			}

			var env cfEnvelope[cfBucketUploadResult]
			if err := json.Unmarshal(rawResp, &env); err != nil {
				if resp.StatusCode >= 400 {
					return fmt.Errorf("cloudflare bucket upload failed with status %d", resp.StatusCode)
				}
				return fmt.Errorf("decode bucket upload response: %w", err)
			}
			if resp.StatusCode >= 400 || !env.Success {
				return formatCFError(http.MethodPost, uploadEndpoint, resp.StatusCode, env.Errors)
			}

			if env.Result.JWT != "" {
				mu.Lock()
				completionJWT = env.Result.JWT
				mu.Unlock()
			}
			return nil
		})
	}

	if err := g.Wait(); err != nil {
		return "", err
	}
	return completionJWT, nil
}

func uploadWorkerScript(
	ctx context.Context,
	client *http.Client,
	apiBase, accountID, workerName, token, completionJWT string,
	creds *Credentials,
) error {
	endpoint := fmt.Sprintf("%s/accounts/%s/workers/scripts/%s", apiBase, accountID, workerName)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)

	meta := map[string]any{
		"compatibility_date": defaultCompatibilityDate,
		"assets": map[string]any{
			"jwt": completionJWT,
			"config": map[string]any{
				"html_handling":      "auto-trailing-slash",
				"not_found_handling": "404-page",
			},
		},
	}

	if creds != nil {
		assetsMap := meta["assets"].(map[string]any)
		assetsMap["config"] = map[string]any{
			"html_handling":      "auto-trailing-slash",
			"not_found_handling": "404-page",
			"run_worker_first":   true,
		}
		meta["main_module"] = "gate.mjs"
		meta["bindings"] = []map[string]string{
			{"name": "ASSETS", "type": "assets"},
			{"name": "BASIC_AUTH_USER", "type": "secret_text", "text": creds.Username},
			{"name": "BASIC_AUTH_PASS", "type": "secret_text", "text": creds.Password},
		}
	}

	metaBytes, err := json.Marshal(meta)
	if err != nil {
		return err
	}

	metaHdr := make(textproto.MIMEHeader)
	metaHdr.Set("Content-Disposition", `form-data; name="metadata"`)
	metaHdr.Set("Content-Type", "application/json")
	metaPart, err := mw.CreatePart(metaHdr)
	if err != nil {
		return err
	}
	if _, err := metaPart.Write(metaBytes); err != nil {
		return err
	}

	if creds != nil {
		scriptHdr := make(textproto.MIMEHeader)
		scriptHdr.Set("Content-Disposition", `form-data; name="gate.mjs"; filename="gate.mjs"`)
		scriptHdr.Set("Content-Type", "application/javascript+module")
		scriptPart, err := mw.CreatePart(scriptHdr)
		if err != nil {
			return err
		}
		if _, err := io.WriteString(scriptPart, gateWorkerSource); err != nil {
			return err
		}
	}

	if err := mw.Close(); err != nil {
		return err
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPut, endpoint, &body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("Accept", "application/json")

	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	rawResp, err := io.ReadAll(io.LimitReader(resp.Body, 4*1024*1024))
	if err != nil {
		return err
	}

	var env cfEnvelope[json.RawMessage]
	if err := json.Unmarshal(rawResp, &env); err != nil {
		if resp.StatusCode >= 400 {
			return fmt.Errorf("cloudflare worker upload failed with status %d", resp.StatusCode)
		}
		return fmt.Errorf("decode worker upload response: %w", err)
	}
	if resp.StatusCode >= 400 || !env.Success {
		return formatCFError(http.MethodPut, endpoint, resp.StatusCode, env.Errors)
	}
	return nil
}

func VerifyDeployment(ctx context.Context, client *http.Client, targetURL string, creds *Credentials) error {
	return verifyDeploymentWithDelay(ctx, client, targetURL, creds, defaultVerifyRetryDelay)
}

func verifyDeploymentWithDelay(ctx context.Context, client *http.Client, targetURL string, creds *Credentials, retryDelay time.Duration) error {
	c := resolveHTTPClient(client)
	var lastStatus int

	for attempt := 0; attempt < verifyMaxAttempts; attempt++ {
		if attempt > 0 {
			timer := time.NewTimer(retryDelay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return ctx.Err()
			case <-timer.C:
			}
		}

		reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, targetURL, nil)
		if err != nil {
			cancel()
			return err
		}
		resp, err := c.Do(req)
		if err == nil {
			lastStatus = resp.StatusCode
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
		} else {
			lastStatus = 0
		}
		cancel()

		if err == nil {
			if creds == nil && lastStatus >= 200 && lastStatus < 300 {
				return nil
			}
			if creds != nil && lastStatus == http.StatusUnauthorized {
				authCtx, authCancel := context.WithTimeout(ctx, 10*time.Second)
				authReq, authErr := http.NewRequestWithContext(authCtx, http.MethodGet, targetURL, nil)
				if authErr != nil {
					authCancel()
					return authErr
				}
				authReq.SetBasicAuth(creds.Username, creds.Password)
				authResp, authErr := c.Do(authReq)
				if authErr == nil {
					lastStatus = authResp.StatusCode
					_, _ = io.Copy(io.Discard, authResp.Body)
					authResp.Body.Close()
				} else {
					lastStatus = 0
				}
				authCancel()
				if authErr == nil && lastStatus >= 200 && lastStatus < 300 {
					return nil
				}
			}
		}
	}

	if lastStatus != 0 {
		return fmt.Errorf("published %s, but it did not return the expected response (last status: %d)", targetURL, lastStatus)
	}
	return fmt.Errorf("published %s, but it did not return the expected response", targetURL)
}
