package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
)

const (
	wranglerAuthGuidance    = "Wrangler is not authenticated. Run wrangler login for browser login, or set CLOUDFLARE_API_TOKEN for CI and agent shells."
	wranglerInstallGuidance = "Wrangler 4+ is required. Run npm install -g wrangler."
)

var (
	semverPattern     = regexp.MustCompile(`\b(\d+)\.\d+\.\d+\b`)
	bearerPattern     = regexp.MustCompile(`(?i)\bbearer\s+(?:"[^"]*"|'[^']*'|[^\s,;"']+)`)
	tokenFieldPattern = regexp.MustCompile(`(?i)\b([\w-]*token[\w-]*["']?\s*(?:[:=]\s*|\s+))(?:"[^"]*"|'[^']*'|[^\s,;]+)`)
	subdomainErrRegex = regexp.MustCompile(`(?i)workers\.dev subdomain|register a workers\.dev|\b10063\b`)
	authErrRegex      = regexp.MustCompile(`(?i)authentication|not authenticated|not logged in|code:\s*(10000|9109)\b`)
	httpsURLRegex     = regexp.MustCompile(`https://[^\s"'<>]+`)
)

type WranglerCommand struct {
	Bin  string
	Args []string
}

func ResolveWrangler(ctx context.Context) (WranglerCommand, error) {
	if bin, err := exec.LookPath("wrangler"); err == nil {
		cmd := WranglerCommand{Bin: bin}
		if err := assertWranglerVersion(ctx, cmd); err == nil {
			return cmd, nil
		} else if npxBin, npxErr := exec.LookPath("npx"); npxErr == nil {
			return WranglerCommand{Bin: npxBin, Args: []string{"--yes", "wrangler@4"}}, nil
		} else {
			return WranglerCommand{}, err
		}
	}

	if npxBin, err := exec.LookPath("npx"); err == nil {
		return WranglerCommand{Bin: npxBin, Args: []string{"--yes", "wrangler@4"}}, nil
	}

	msg := wranglerInstallGuidance
	if runtime.GOOS == "darwin" {
		msg += " On macOS, you can also run brew install cloudflare-wrangler."
	}
	return WranglerCommand{}, errors.New(msg)
}

func assertWranglerVersion(ctx context.Context, cmd WranglerCommand) error {
	args := append(append([]string{}, cmd.Args...), "--version")
	c := exec.CommandContext(ctx, cmd.Bin, args...)
	c.Dir = os.TempDir()
	out, err := c.Output()
	if err != nil {
		return fmt.Errorf("%s (%w)", wranglerInstallGuidance, err)
	}
	m := semverPattern.FindSubmatch(out)
	if len(m) < 2 {
		return errors.New(wranglerInstallGuidance)
	}
	major, err := strconv.Atoi(string(m[1]))
	if err != nil || major < 4 {
		return errors.New(wranglerInstallGuidance)
	}
	return nil
}

type wranglerWhoAmI struct {
	LoggedIn bool      `json:"loggedIn"`
	Accounts []Account `json:"accounts"`
}

func ResolveWranglerAccount(ctx context.Context, cmd WranglerCommand, requested string) (Account, error) {
	args := append(append([]string{}, cmd.Args...), "whoami", "--json")
	c := exec.CommandContext(ctx, cmd.Bin, args...)
	c.Dir = os.TempDir()
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	err := c.Run()

	var whoami wranglerWhoAmI
	if err != nil {
		loggedOut := false
		if json.Unmarshal(stdout.Bytes(), &whoami) == nil && !whoami.LoggedIn {
			loggedOut = true
		}
		detail := ""
		if !loggedOut {
			for _, line := range strings.Split(stderr.String(), "\n") {
				trimmed := strings.TrimSpace(line)
				if trimmed != "" {
					detail = redactSecrets(trimmed)
					break
				}
			}
		}
		if detail != "" {
			return Account{}, fmt.Errorf("%s (%s)", wranglerAuthGuidance, detail)
		}
		return Account{}, errors.New(wranglerAuthGuidance)
	}

	if err := json.Unmarshal(stdout.Bytes(), &whoami); err != nil {
		return Account{}, errors.New("Wrangler returned invalid account data")
	}
	if !whoami.LoggedIn {
		return Account{}, errors.New(wranglerAuthGuidance)
	}
	if requested == "" {
		requested = os.Getenv("CLOUDFLARE_ACCOUNT_ID")
	}
	return selectAccountFromList(whoami.Accounts, requested)
}

func redactSecrets(detail string) string {
	for _, env := range os.Environ() {
		k, v, ok := strings.Cut(env, "=")
		if !ok || v == "" {
			continue
		}
		upper := strings.ToUpper(k)
		if strings.Contains(upper, "TOKEN") || strings.Contains(upper, "SECRET") || strings.Contains(upper, "PASSWORD") {
			detail = strings.ReplaceAll(detail, v, "[redacted]")
		}
	}
	detail = bearerPattern.ReplaceAllString(detail, "Bearer [redacted]")
	detail = tokenFieldPattern.ReplaceAllString(detail, "${1}[redacted]")
	return detail
}

type redactingStreamWriter struct {
	mu  *sync.Mutex
	w   io.Writer
	buf bytes.Buffer
}

func (r *redactingStreamWriter) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range p {
		r.buf.WriteByte(b)
		if b == '\n' || b == '\r' {
			if err := r.flushLocked(); err != nil {
				return 0, err
			}
		}
	}
	return len(p), nil
}

func (r *redactingStreamWriter) Flush() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.flushLocked()
}

func (r *redactingStreamWriter) flushLocked() error {
	if r.buf.Len() == 0 {
		return nil
	}
	line := redactSecrets(r.buf.String())
	r.buf.Reset()
	_, err := io.WriteString(r.w, line)
	return err
}

func runWranglerStep(ctx context.Context, cmd WranglerCommand, args, env []string, dir, stdinInput string, streamOut, streamErr io.Writer) (string, error) {
	fullArgs := append(append([]string{}, cmd.Args...), args...)
	c := exec.CommandContext(ctx, cmd.Bin, fullArgs...)
	c.Dir = dir
	c.Env = env
	if stdinInput != "" {
		c.Stdin = strings.NewReader(stdinInput)
	}
	var stdout, stderr bytes.Buffer
	var streamMu sync.Mutex
	var outStream, errStream *redactingStreamWriter
	if streamOut != nil {
		outStream = &redactingStreamWriter{mu: &streamMu, w: streamOut}
		c.Stdout = io.MultiWriter(&stdout, outStream)
	} else {
		c.Stdout = &stdout
	}
	if streamErr != nil {
		errStream = &redactingStreamWriter{mu: &streamMu, w: streamErr}
		c.Stderr = io.MultiWriter(&stderr, errStream)
	} else {
		c.Stderr = &stderr
	}

	err := c.Run()
	if outStream != nil {
		_ = outStream.Flush()
	}
	if errStream != nil {
		_ = errStream.Flush()
	}
	if err == nil {
		return stdout.String(), nil
	}

	diag := stderr.String()
	if len(diag) > 65536 {
		diag = diag[len(diag)-65536:]
	}
	if len(args) > 0 && args[0] == "deploy" && subdomainErrRegex.MatchString(diag) {
		return "", errors.New("Register a workers.dev subdomain once at https://dash.cloudflare.com/?to=/:account/workers-and-pages. Then run blueprint deploy again.")
	}
	if authErrRegex.MatchString(diag) {
		return "", errors.New(wranglerAuthGuidance)
	}
	return "", fmt.Errorf("wrangler exited with %v: %s", err, redactSecrets(strings.TrimSpace(diag)))
}

type wranglerDeployEvent struct {
	Type    string   `json:"type"`
	Targets []string `json:"targets"`
}

func parseWranglerDeploymentURL(ndjsonContent, stdoutContent string) (string, error) {
	lines := strings.Split(strings.TrimSpace(ndjsonContent), "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		var evt wranglerDeployEvent
		if json.Unmarshal([]byte(line), &evt) != nil {
			continue
		}
		if evt.Type != "deploy" {
			continue
		}
		for _, candidate := range evt.Targets {
			if u, err := url.Parse(candidate); err == nil && u.Scheme == "https" && u.Host != "" {
				return candidate, nil
			}
		}
	}

	stdoutLines := strings.Split(strings.TrimSpace(stdoutContent), "\n")
	for i := len(stdoutLines) - 1; i >= 0; i-- {
		matches := httpsURLRegex.FindAllString(stdoutLines[i], -1)
		for _, m := range matches {
			trimmed := strings.TrimRight(m, ".,;)")
			if u, err := url.Parse(trimmed); err == nil && u.Scheme == "https" && u.Host != "" {
				return trimmed, nil
			}
		}
	}

	return "", errors.New("Wrangler did not report a deployment URL")
}

func DeployWithWrangler(ctx context.Context, opts DeployOptions) (*DeployResult, error) {
	tmpDir, err := os.MkdirTemp("", "blueprint-deploy-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)

	cacheDir := filepath.Join(tmpDir, "cache")
	siteDir := filepath.Join(tmpDir, "site")
	ndjsonPath := filepath.Join(tmpDir, "wrangler.ndjson")
	if err := os.MkdirAll(cacheDir, 0o755); err != nil {
		return nil, err
	}

	assets, workerName, err := prepareDeployAssets(opts, siteDir)
	if err != nil {
		return nil, err
	}
	if len(assets) == 0 {
		return nil, errors.New("no publishable site assets found")
	}

	var cmd WranglerCommand
	if opts.Wrangler != nil {
		cmd = *opts.Wrangler
	} else {
		cmd, err = ResolveWrangler(ctx)
		if err != nil {
			return nil, err
		}
	}

	var account Account
	if opts.ResolvedAccount != nil && opts.ResolvedAccount.ID != "" {
		account = *opts.ResolvedAccount
	} else {
		account, err = ResolveWranglerAccount(ctx, cmd, opts.Account)
		if err != nil {
			return nil, err
		}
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

	env := append(os.Environ(),
		"CLOUDFLARE_ACCOUNT_ID="+account.ID,
		"WRANGLER_CACHE_DIR="+cacheDir,
		"WRANGLER_OUTPUT_FILE_PATH="+ndjsonPath,
	)

	cfg := map[string]any{
		"name":               workerName,
		"compatibility_date": defaultCompatibilityDate,
		"workers_dev":        true,
		"assets": map[string]any{
			"directory":          "site",
			"html_handling":      "auto-trailing-slash",
			"not_found_handling": "404-page",
		},
	}

	if creds != nil {
		if err := os.WriteFile(filepath.Join(tmpDir, "gate.mjs"), []byte(gateWorkerSource), 0o600); err != nil {
			return nil, err
		}
		cfg["main"] = "gate.mjs"
		cfg["assets"] = map[string]any{
			"directory":        "site",
			"binding":          "ASSETS",
			"run_worker_first": true,
		}
	}

	cfgBytes, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(tmpDir, "wrangler.jsonc"), append(cfgBytes, '\n'), 0o600); err != nil {
		return nil, err
	}

	opts.reportStatus("Deploying Worker %s...", workerName)
	stdoutOut, err := runWranglerStep(ctx, cmd, []string{"deploy", "--strict"}, env, tmpDir, "", opts.StreamOut, opts.StreamErr)
	if err != nil {
		return nil, err
	}

	if creds != nil {
		opts.reportStatus("Configuring Basic Auth for %s...", workerName)
		if _, err := runWranglerStep(ctx, cmd, []string{"secret", "put", "BASIC_AUTH_USER", "--name", workerName}, env, tmpDir, creds.Username, nil, nil); err != nil {
			return nil, err
		}
		if _, err := runWranglerStep(ctx, cmd, []string{"secret", "put", "BASIC_AUTH_PASS", "--name", workerName}, env, tmpDir, creds.Password, nil, nil); err != nil {
			return nil, err
		}
	}

	ndjsonBytes, _ := os.ReadFile(ndjsonPath)
	siteURL, err := parseWranglerDeploymentURL(string(ndjsonBytes), stdoutOut)
	if err != nil {
		return nil, err
	}

	opts.reportStatus("Verifying %s...", siteURL)
	retryDelay := opts.VerifyRetryDelay
	if retryDelay <= 0 {
		retryDelay = defaultVerifyRetryDelay
	}
	if err := verifyDeploymentWithDelay(ctx, opts.HTTPClient, siteURL, creds, retryDelay); err != nil {
		return nil, err
	}

	return &DeployResult{
		Account:     account.Name,
		AccountID:   account.ID,
		WorkerName:  workerName,
		URL:         siteURL,
		Credentials: creds,
		Method:      "wrangler",
	}, nil
}

func Deploy(ctx context.Context, opts DeployOptions) (*DeployResult, error) {
	token := opts.APIToken
	if token == "" {
		token = os.Getenv("CLOUDFLARE_API_TOKEN")
	}
	if token != "" {
		opts.APIToken = token
		return DeployDirect(ctx, opts)
	}
	return DeployWithWrangler(ctx, opts)
}
