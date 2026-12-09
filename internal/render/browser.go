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
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

var ErrBrowserUnavailable = errors.New("headless Chromium browser unavailable")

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

func DiscoverBrowser(getenv func(string) string) (string, error) {
	if getenv == nil {
		getenv = os.Getenv
	}
	if strings.TrimSpace(getenv("BLUEPRINT_NO_BROWSER")) == "1" {
		return "", fmt.Errorf("%w: disabled by BLUEPRINT_NO_BROWSER", ErrBrowserUnavailable)
	}
	if override := strings.TrimSpace(getenv("BLUEPRINT_BROWSER")); override != "" {
		resolved, err := validateExplicitBrowser(override)
		if err != nil {
			return "", fmt.Errorf("%w: invalid BLUEPRINT_BROWSER %q: %v", ErrBrowserUnavailable, override, err)
		}
		return resolved, nil
	}
	for _, candidate := range platformBrowserCandidates(getenv) {
		if candidate == "" {
			continue
		}
		if isExecutableFile(candidate) {
			return candidate, nil
		}
	}
	for _, name := range platformBrowserCommands() {
		if path, err := exec.LookPath(name); err == nil && isExecutableFile(path) {
			return path, nil
		}
	}
	return "", fmt.Errorf("%w: no Chrome, Chromium, or Edge binary found", ErrBrowserUnavailable)
}

func validateExplicitBrowser(raw string) (string, error) {
	if strings.ContainsAny(raw, "\x00\r\n") {
		return "", errors.New("path contains invalid characters")
	}
	path := raw
	if !filepath.IsAbs(path) && !strings.ContainsRune(path, filepath.Separator) && !strings.ContainsRune(path, '/') {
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
	base := strings.ToLower(strings.TrimSuffix(filepath.Base(abs), ".exe"))
	if _, banned := forbiddenBrowserNames[base]; banned {
		return "", fmt.Errorf("system opener %q is not a CDP browser", base)
	}
	if !isExecutableFile(abs) {
		return "", errors.New("file does not exist or is not executable")
	}
	return abs, nil
}

func platformBrowserCandidates(getenv func(string) string) []string {
	switch runtime.GOOS {
	case "darwin":
		paths := []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Google Chrome Canary.app/Contents/MacOS/Google Chrome Canary",
		}
		if home := strings.TrimSpace(getenv("HOME")); home != "" {
			paths = append(paths,
				filepath.Join(home, "Applications/Google Chrome.app/Contents/MacOS/Google Chrome"),
				filepath.Join(home, "Applications/Chromium.app/Contents/MacOS/Chromium"),
				filepath.Join(home, "Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge"),
			)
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
			"/usr/local/bin/google-chrome",
			"/usr/local/bin/chromium",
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
		return []string{"chrome.exe", "msedge.exe", "chromium.exe"}
	default:
		return []string{
			"google-chrome",
			"google-chrome-stable",
			"chromium",
			"chromium-browser",
			"microsoft-edge",
			"microsoft-edge-stable",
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
