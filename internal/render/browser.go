package render

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/samzong/blueprint/internal/themes"
)

var ErrBrowserUnavailable = errors.New("headless Chromium browser unavailable")

type BrowserSource string

const (
	BrowserSourceEnv    BrowserSource = "env"
	BrowserSourceConfig BrowserSource = "config"
	BrowserSourceAuto   BrowserSource = "auto"
	BrowserSourceNone   BrowserSource = "none"
)

type BrowserInfo struct {
	Available  bool          `json:"available"`
	Browser    string        `json:"browser,omitempty"`
	Source     BrowserSource `json:"source"`
	Configured string        `json:"configured,omitempty"`
	Error      string        `json:"error,omitempty"`
}

var forbiddenBrowserNames = map[string]struct{}{
	"open":     {},
	"xdg-open": {},
	"start":    {},
	"cmd":      {},
	"rundll32": {},
	"explorer": {},
	"sh":       {},
	"bash":     {},
	"zsh":      {},
}

var forbiddenAutomationCLIs = map[string]struct{}{
	"ego-browser":   {},
	"agent-browser": {},
	"playwright":    {},
	"puppeteer":     {},
}

var plistExecutablePattern = regexp.MustCompile(`<key>\s*CFBundleExecutable\s*</key>\s*<string>\s*([^<]+?)\s*</string>`)

func DiscoverBrowser(getenv func(string) string) (string, error) {
	info := ResolveBrowserInfo(getenv)
	if !info.Available {
		return "", fmt.Errorf("%w: %s", ErrBrowserUnavailable, info.Error)
	}
	return info.Browser, nil
}

func ResolveBrowserInfo(getenv func(string) string) BrowserInfo {
	allowHostHome := getenv == nil
	if getenv == nil {
		getenv = os.Getenv
	}
	configured, cfgErr := themes.ConfiguredBrowserFromEnv(nilIfHostHome(getenv, allowHostHome))
	info := BrowserInfo{
		Source:     BrowserSourceNone,
		Configured: configured,
	}
	if strings.TrimSpace(getenv("BLUEPRINT_NO_BROWSER")) == "1" {
		info.Error = "disabled by BLUEPRINT_NO_BROWSER"
		return info
	}
	if override := strings.TrimSpace(getenv("BLUEPRINT_BROWSER")); override != "" {
		resolved, err := validateExplicitBrowser(override, "", getenv, allowHostHome)
		if err != nil {
			info.Source = BrowserSourceEnv
			info.Error = fmt.Sprintf("invalid BLUEPRINT_BROWSER %q: %v", override, err)
			return info
		}
		info.Available = true
		info.Browser = resolved
		info.Source = BrowserSourceEnv
		return info
	}
	if cfgErr != nil {
		info.Source = BrowserSourceConfig
		info.Error = fmt.Sprintf("invalid browser configuration: %v", cfgErr)
		return info
	}
	if configured != "" {
		resolved, err := validateExplicitBrowser(configured, "", getenv, allowHostHome)
		if err != nil {
			info.Source = BrowserSourceConfig
			info.Error = fmt.Sprintf("invalid configured browser %q: %v; update with \"blueprint browser <path>\" or reset with \"blueprint browser --clear\"", configured, err)
			return info
		}
		info.Available = true
		info.Browser = resolved
		info.Source = BrowserSourceConfig
		return info
	}
	for _, candidate := range platformBrowserCandidates(getenv, allowHostHome) {
		if candidate == "" {
			continue
		}
		if isExecutableFile(candidate) {
			info.Available = true
			info.Browser = candidate
			info.Source = BrowserSourceAuto
			return info
		}
	}
	for _, name := range platformBrowserCommands() {
		if path, err := exec.LookPath(name); err == nil && isExecutableFile(path) {
			info.Available = true
			info.Browser = path
			info.Source = BrowserSourceAuto
			return info
		}
	}
	info.Error = "no Chromium-based browser binary found; install Chrome, Chromium, Edge, Brave, Arc, or Ego Lite, or configure one with \"blueprint browser <path>\""
	return info
}

func ValidateBrowserPath(raw, cwd string) (string, error) {
	return validateExplicitBrowser(raw, cwd, os.Getenv, true)
}

func nilIfHostHome(getenv func(string) string, allowHostHome bool) func(string) string {
	if allowHostHome {
		return nil
	}
	return getenv
}

func rejectForbiddenExecutableName(name string) error {
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(name), ".exe"))
	if _, banned := forbiddenBrowserNames[base]; banned {
		return fmt.Errorf("system opener %q is not a CDP browser", base)
	}
	if _, cli := forbiddenAutomationCLIs[base]; cli {
		return fmt.Errorf("automation CLI %q is not a Chromium browser executable; specify the browser app or binary instead", base)
	}
	return nil
}

func expandBrowserPath(raw, cwd string, getenv func(string) string, allowHostHome bool) (string, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", errors.New("browser path must not be empty")
	}
	if strings.ContainsAny(trimmed, "\x00\r\n") {
		return "", errors.New("path contains invalid characters")
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || (runtime.GOOS == "windows" && strings.HasPrefix(trimmed, `~\`)) {
		home := strings.TrimSpace(getenv("HOME"))
		if home == "" && runtime.GOOS == "windows" {
			home = strings.TrimSpace(getenv("USERPROFILE"))
		}
		if home == "" && allowHostHome {
			if h, err := os.UserHomeDir(); err == nil {
				home = strings.TrimSpace(h)
			}
		}
		if home == "" {
			return "", errors.New("cannot resolve home directory")
		}
		if trimmed == "~" {
			return filepath.Clean(home), nil
		}
		return filepath.Join(home, trimmed[2:]), nil
	}
	if strings.HasPrefix(trimmed, "~") {
		return "", fmt.Errorf("cannot expand user prefix %q", trimmed)
	}
	if !filepath.IsAbs(trimmed) && (strings.ContainsRune(trimmed, filepath.Separator) || strings.ContainsRune(trimmed, '/')) && cwd != "" {
		return filepath.Join(cwd, trimmed), nil
	}
	return trimmed, nil
}

func resolveAppBundleExecutable(appDir string) (string, error) {
	macosDir := filepath.Join(appDir, "Contents", "MacOS")
	appName := strings.TrimSuffix(filepath.Base(appDir), filepath.Ext(appDir))
	direct := filepath.Join(macosDir, appName)
	if isExecutableFile(direct) {
		return direct, nil
	}
	plistPath := filepath.Join(appDir, "Contents", "Info.plist")
	info, err := os.Stat(plistPath)
	if err == nil && !info.IsDir() && info.Size() <= 256*1024 {
		if data, readErr := os.ReadFile(plistPath); readErr == nil {
			if match := plistExecutablePattern.FindSubmatch(data); len(match) == 2 {
				execName := strings.TrimSpace(string(match[1]))
				if execName != "" && !strings.ContainsAny(execName, `/\`) && execName != "." && execName != ".." {
					candidate := filepath.Join(macosDir, execName)
					if isExecutableFile(candidate) {
						return candidate, nil
					}
				}
			}
		}
	}
	return "", fmt.Errorf("macOS app bundle %q does not contain a runnable executable under Contents/MacOS", appDir)
}

func validateExplicitBrowser(raw, cwd string, getenv func(string) string, allowHostHome bool) (string, error) {
	path, err := expandBrowserPath(raw, cwd, getenv, allowHostHome)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(path) && !strings.ContainsRune(path, filepath.Separator) && !strings.ContainsRune(path, '/') {
		if err := rejectForbiddenExecutableName(path); err != nil {
			return "", err
		}
		looked, err := exec.LookPath(path)
		if err != nil {
			return "", err
		}
		path = looked
	}
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if info, statErr := os.Stat(abs); statErr == nil && info.IsDir() && strings.EqualFold(filepath.Ext(abs), ".app") {
		unwrapped, bundleErr := resolveAppBundleExecutable(abs)
		if bundleErr != nil {
			return "", bundleErr
		}
		abs = unwrapped
	}
	if err := rejectForbiddenExecutableName(abs); err != nil {
		return "", err
	}
	if !isExecutableFile(abs) {
		return "", errors.New("file does not exist or is not executable")
	}
	return abs, nil
}

func platformBrowserCandidates(getenv func(string) string, allowHostHome bool) []string {
	switch runtime.GOOS {
	case "darwin":
		relApps := []string{
			"Google Chrome.app/Contents/MacOS/Google Chrome",
			"Chromium.app/Contents/MacOS/Chromium",
			"Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"Brave Browser.app/Contents/MacOS/Brave Browser",
			"Arc.app/Contents/MacOS/Arc",
			"Helium.app/Contents/MacOS/Helium",
			"Vivaldi.app/Contents/MacOS/Vivaldi",
			"Dia.app/Contents/MacOS/Dia",
			"Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
			"ego lite.app/Contents/MacOS/ego lite",
		}
		paths := make([]string, 0, len(relApps)*2)
		for _, rel := range relApps {
			paths = append(paths, filepath.Join("/Applications", rel))
		}
		home := strings.TrimSpace(getenv("HOME"))
		if home == "" && allowHostHome {
			if h, err := os.UserHomeDir(); err == nil {
				home = strings.TrimSpace(h)
			}
		}
		if home != "" {
			for _, rel := range relApps {
				paths = append(paths, filepath.Join(home, "Applications", rel))
			}
		}
		return paths
	case "linux":
		return []string{
			"/usr/bin/google-chrome",
			"/usr/bin/google-chrome-stable",
			"/usr/bin/chromium",
			"/usr/bin/chromium-browser",
			"/usr/bin/microsoft-edge",
			"/usr/bin/microsoft-edge-stable",
			"/usr/bin/brave-browser",
			"/usr/bin/brave-browser-stable",
			"/usr/bin/vivaldi",
			"/usr/bin/vivaldi-stable",
			"/usr/local/bin/google-chrome",
			"/usr/local/bin/chromium",
			"/usr/local/bin/brave-browser",
		}
	case "windows":
		var roots []string
		for _, key := range []string{"PROGRAMFILES", "PROGRAMFILES(X86)", "LOCALAPPDATA"} {
			if v := strings.TrimSpace(getenv(key)); v != "" {
				roots = append(roots, v)
			}
		}
		rels := []string{
			`Google\Chrome\Application\chrome.exe`,
			`Microsoft\Edge\Application\msedge.exe`,
			`Chromium\Application\chrome.exe`,
			`BraveSoftware\Brave-Browser\Application\brave.exe`,
			`Vivaldi\Application\vivaldi.exe`,
			`Citro Labs\ego lite\Application\ego lite.exe`,
		}
		var out []string
		for _, root := range roots {
			for _, rel := range rels {
				out = append(out, filepath.Join(root, rel))
			}
		}
		return out
	default:
		return nil
	}
}

func platformBrowserCommands() []string {
	switch runtime.GOOS {
	case "windows":
		return []string{"chrome.exe", "msedge.exe", "chromium.exe", "brave.exe", "vivaldi.exe"}
	default:
		return []string{
			"google-chrome",
			"google-chrome-stable",
			"chromium",
			"chromium-browser",
			"microsoft-edge",
			"microsoft-edge-stable",
			"brave-browser",
			"brave-browser-stable",
			"vivaldi",
			"vivaldi-stable",
		}
	}
}

func isExecutableFile(path string) bool {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || !info.Mode().IsRegular() {
		return false
	}
	if runtime.GOOS == "windows" {
		return true
	}
	return info.Mode()&0111 != 0
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type browserInstance struct {
	executable string
	product    string
	profileDir string
	cmd        *exec.Cmd
	handle     *processHandle
	client     *cdpClient
	stopProxy  func()
	stderr     *lockedBuffer
	waitDone   chan error
	closeOnce  sync.Once
}

func startDenyProxy() (string, func(), error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	go func() {
		for {
			conn, acceptErr := ln.Accept()
			if acceptErr != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_ = c.SetWriteDeadline(time.Now().Add(200 * time.Millisecond))
				_, _ = c.Write([]byte("HTTP/1.1 403 Forbidden\r\nConnection: close\r\nContent-Length: 0\r\n\r\n"))
			}(conn)
		}
	}()
	return ln.Addr().String(), func() { _ = ln.Close() }, nil
}

func launchBrowser(ctx context.Context, executable, allowedHostPort string) (*browserInstance, error) {
	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		inst, err := launchBrowserOnce(ctx, executable, allowedHostPort)
		if err == nil {
			return inst, nil
		}
		lastErr = err
		if ctx.Err() != nil {
			break
		}
		if deadline, ok := ctx.Deadline(); ok && time.Until(deadline) < 15*time.Second {
			break
		}
	}
	return nil, lastErr
}

func launchBrowserOnce(ctx context.Context, executable, allowedHostPort string) (*browserInstance, error) {
	profileDir, err := os.MkdirTemp("", "blueprint-cdp-*")
	if err != nil {
		return nil, fmt.Errorf("create browser profile dir: %w", err)
	}
	denyProxyAddr, stopProxy, err := startDenyProxy()
	if err != nil {
		_ = os.RemoveAll(profileDir)
		return nil, fmt.Errorf("start deny proxy: %w", err)
	}
	bypassList := "<-loopback>"
	if allowedHostPort != "" {
		bypassList += ";" + allowedHostPort
	}
	args := []string{
		"--headless=new",
		"--disable-gpu",
		"--disable-dev-shm-usage",
		"--user-data-dir=" + profileDir,
		"--remote-debugging-address=127.0.0.1",
		"--remote-debugging-port=0",
		"--host-resolver-rules=MAP * ~NOTFOUND, EXCLUDE 127.0.0.1",
		"--proxy-server=http://" + denyProxyAddr,
		"--proxy-bypass-list=" + bypassList,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-extensions",
		"--disable-background-networking",
		"--disable-sync",
		"--disable-translate",
		"--disable-component-update",
		"--disable-default-apps",
		"--disable-background-timer-throttling",
		"--disable-renderer-backgrounding",
		"--force-color-profile=srgb",
		"--hide-scrollbars",
		"--mute-audio",
		"--password-store=basic",
		"--use-mock-keychain",
		"--webrtc-ip-handling-policy=disable_non_proxied_udp",
		"about:blank",
	}
	cmd := exec.Command(executable, args...)
	configureProcessGroup(cmd)
	stderrBuf := &lockedBuffer{}
	cmd.Stderr = stderrBuf

	if err := cmd.Start(); err != nil {
		stopProxy()
		_ = os.RemoveAll(profileDir)
		return nil, fmt.Errorf("%w: start %s: %v", ErrBrowserUnavailable, executable, err)
	}
	handle, _ := attachProcessCleanup(cmd)
	waitDone := make(chan error, 1)
	go func() {
		waitDone <- cmd.Wait()
	}()

	inst := &browserInstance{
		executable: executable,
		profileDir: profileDir,
		cmd:        cmd,
		handle:     handle,
		stopProxy:  stopProxy,
		stderr:     stderrBuf,
		waitDone:   waitDone,
	}

	wsURL, err := waitDevToolsActivePort(ctx, profileDir, waitDone, stderrBuf)
	if err != nil {
		_ = inst.Close()
		return nil, fmt.Errorf("%w: %v", ErrBrowserUnavailable, err)
	}

	client, err := dialCDP(ctx, wsURL)
	if err != nil {
		_ = inst.Close()
		return nil, fmt.Errorf("%w: connect CDP: %v", ErrBrowserUnavailable, err)
	}
	inst.client = client

	var ver struct {
		Product string `json:"product"`
	}
	if err := client.Call(ctx, "", "Browser.getVersion", nil, &ver); err != nil {
		_ = inst.Close()
		return nil, fmt.Errorf("%w: CDP handshake failed: %v", ErrBrowserUnavailable, err)
	}
	inst.product = ver.Product
	if inst.product == "" {
		inst.product = filepath.Base(executable)
	}
	return inst, nil
}

func waitDevToolsActivePort(ctx context.Context, profileDir string, waitDone <-chan error, stderr *lockedBuffer) (string, error) {
	portFile := filepath.Join(profileDir, "DevToolsActivePort")
	deadline := time.Now().Add(30 * time.Second)
	if ctxDeadline, ok := ctx.Deadline(); ok && ctxDeadline.Before(deadline) {
		deadline = ctxDeadline
	}
	ticker := time.NewTicker(40 * time.Millisecond)
	defer ticker.Stop()

	for {
		if data, err := os.ReadFile(portFile); err == nil && len(data) > 0 && len(data) <= 4096 {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(lines) >= 2 {
				port, portErr := strconv.Atoi(strings.TrimSpace(lines[0]))
				wsPath := strings.TrimSpace(lines[1])
				if portErr == nil && port > 0 && port <= 65535 && strings.HasPrefix(wsPath, "/devtools/") {
					return fmt.Sprintf("ws://127.0.0.1:%d%s", port, wsPath), nil
				}
			}
		}
		select {
		case err := <-waitDone:
			msg := strings.TrimSpace(stderr.String())
			if len(msg) > 240 {
				msg = msg[:240]
			}
			if msg != "" {
				return "", fmt.Errorf("browser exited before CDP ready (%v): %s", err, msg)
			}
			return "", fmt.Errorf("browser exited before CDP ready: %v", err)
		case <-ctx.Done():
			return "", ctx.Err()
		case <-ticker.C:
			if time.Now().After(deadline) {
				msg := strings.TrimSpace(stderr.String())
				if len(msg) > 240 {
					msg = msg[:240]
				}
				if msg != "" {
					return "", fmt.Errorf("timed out waiting for DevToolsActivePort: %s", msg)
				}
				return "", errors.New("timed out waiting for DevToolsActivePort")
			}
		}
	}
}

func (b *browserInstance) Close() error {
	b.closeOnce.Do(func() {
		if b.client != nil {
			closeCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
			_ = b.client.Call(closeCtx, "", "Browser.close", nil, nil)
			cancel()
			_ = b.client.Close()
		}
		select {
		case <-b.waitDone:
		case <-time.After(600 * time.Millisecond):
			if b.handle != nil {
				b.handle.killTree(b.cmd)
			}
			select {
			case <-b.waitDone:
			case <-time.After(2 * time.Second):
			}
		}
		if b.handle != nil {
			b.handle.release()
		}
		if b.stopProxy != nil {
			b.stopProxy()
		}
		if b.profileDir != "" {
			_ = os.RemoveAll(b.profileDir)
		}
	})
	return nil
}
