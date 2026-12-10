package themes

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func TestIsURLSource(t *testing.T) {
	cases := []struct {
		input string
		want  bool
	}{
		{"https://themes.example.com/stage.bptheme", true},
		{"http://127.0.0.1:8080/stage.bptheme", true},
		{"HTTP://localhost/stage.bptheme", true},
		{"ftp://example.com/stage.bptheme", true},
		{"file:///tmp/stage.bptheme", true},
		{"custom+scheme-1.0://host/stage.bptheme", true},
		{"./stage.bptheme", false},
		{"/tmp/stage.bptheme", false},
		{"stage", false},
		{`C:\themes\stage.bptheme`, false},
		{"C:/themes/stage.bptheme", false},
		{"1bad://example.com/stage.bptheme", false},
		{"://example.com/stage.bptheme", false},
	}
	for _, tc := range cases {
		if got := IsURLSource(tc.input); got != tc.want {
			t.Errorf("IsURLSource(%q) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestRemoteInstallHTTPSAndRedirect(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	pkgFile := writePackageFixture(t, packageFixture(t), nil)
	pkgBytes, err := os.ReadFile(pkgFile)
	if err != nil {
		t.Fatal(err)
	}

	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/themes/pitch.bptheme":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(pkgBytes)
		case "/releases/v1.2.3/pitch.bptheme":
			http.Redirect(w, r, "/cdn/blob-9f8e7d?token=abc", http.StatusFound)
		case "/cdn/blob-9f8e7d":
			w.Header().Set("Content-Type", "application/octet-stream")
			_, _ = w.Write(pkgBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	res, err := InstallContext(context.Background(), server.Client(), server.URL+"/themes/pitch.bptheme?v=1", false)
	if err != nil {
		t.Fatalf("https install failed: %v", err)
	}
	if res.ID != "pitch" || res.Version != "1.2.3" || res.SHA256 == "" {
		t.Fatalf("unexpected result: %+v", res)
	}

	if _, err := InstallContext(context.Background(), server.Client(), server.URL+"/themes/pitch.bptheme", false); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatalf("expected --force error on duplicate install, got %v", err)
	}

	forced, err := InstallContext(context.Background(), server.Client(), server.URL+"/releases/v1.2.3/pitch.bptheme", true)
	if err != nil {
		t.Fatalf("https redirect install with --force failed: %v", err)
	}
	if forced.SHA256 != res.SHA256 {
		t.Fatalf("digest mismatch after redirect install: got %s, want %s", forced.SHA256, res.SHA256)
	}

	projectDir := t.TempDir()
	projRes, err := InstallProjectContext(context.Background(), server.Client(), projectDir, server.URL+"/releases/v1.2.3/pitch.bptheme", false)
	if err != nil {
		t.Fatalf("project remote install failed: %v", err)
	}
	if projRes.ID != "pitch" || projRes.Directory != filepath.Join(projectDir, ".blueprint", "themes", "pitch") {
		t.Fatalf("unexpected project result: %+v", projRes)
	}
}

func TestRemoteInstallRejectsUnsafeURLsBeforeNetwork(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	called := false
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			called = true
			return nil, fmt.Errorf("unexpected network call to %s", r.URL)
		}),
	}
	cases := []struct {
		name string
		url  string
		want string
	}{
		{"plain-http-public", "http://example.com/themes/pitch.bptheme", "https://"},
		{"ftp-scheme", "ftp://example.com/themes/pitch.bptheme", "unsupported theme URL scheme"},
		{"file-scheme", "file:///tmp/pitch.bptheme", "unsupported theme URL scheme"},
		{"credentials", "https://user:pass@example.com/themes/pitch.bptheme", "user credentials"},
		{"wrong-extension", "https://example.com/themes/pitch.zip", ".bptheme"},
		{"missing-host", "https:///themes/pitch.bptheme", "invalid remote theme URL"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			called = false
			_, err := InstallContext(context.Background(), client, tc.url, false)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("InstallContext(%q) error = %v, want substring %q", tc.url, err, tc.want)
			}
			if called {
				t.Fatalf("rejected URL %q triggered network call", tc.url)
			}
		})
	}
}

func TestRemoteInstallRejectsUnsafeRedirects(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	cases := []struct {
		name     string
		startURL string
		location string
		want     string
	}{
		{"https-to-http-downgrade", "https://themes.example.com/pitch.bptheme", "http://cdn.example.com/blob", "https://"},
		{"https-to-http-localhost", "https://themes.example.com/pitch.bptheme", "http://127.0.0.1:8080/blob", "downgrade"},
		{"public-https-to-localhost-ip", "https://themes.example.com/pitch.bptheme", "https://127.0.0.1:8443/blob", "localhost"},
		{"public-https-to-localhost-name", "https://themes.example.com/pitch.bptheme", "https://localhost./blob", "localhost"},
		{"public-https-to-ipv6-loopback", "https://themes.example.com/pitch.bptheme", "https://[::1]/blob", "localhost"},
		{"redirect-with-credentials", "https://themes.example.com/pitch.bptheme", "https://user:secret@cdn.example.com/blob", "credentials"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{
				Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					calls++
					if calls > 1 {
						return nil, fmt.Errorf("blocked redirect reached transport: %s", r.URL)
					}
					return &http.Response{
						StatusCode: http.StatusFound,
						Header:     http.Header{"Location": []string{tc.location}},
						Body:       io.NopCloser(strings.NewReader("")),
						Request:    r,
					}, nil
				}),
			}
			_, err := InstallContext(context.Background(), client, tc.startURL, false)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("redirect %s -> %s error = %v, want substring %q", tc.startURL, tc.location, err, tc.want)
			}
			if calls != 1 {
				t.Fatalf("expected exactly 1 HTTP request before blocking redirect, got %d", calls)
			}
		})
	}
}

func TestRemoteInstallRejectsTooManyRedirects(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusFound,
				Header:     http.Header{"Location": []string{"https://themes.example.com/loop.bptheme"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    r,
			}, nil
		}),
	}
	_, err := InstallContext(context.Background(), client, "https://themes.example.com/loop.bptheme", false)
	if err == nil || !strings.Contains(err.Error(), "10 redirects") {
		t.Fatalf("expected redirect limit error, got %v", err)
	}
}

func TestRemoteInstallRejectsBadResponsesAndArchives(t *testing.T) {
	t.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(t.TempDir(), "config"))
	unsafeFiles := append(packageFixture(t), ThemeFile{RelativePath: "../escape.css", Content: []byte("body{}")})
	unsafePkgFile := writePackageFixture(t, unsafeFiles, func(h *zip.FileHeader) {
		if h.Name == "../escape.css" {
			h.SetMode(0644)
		}
	})
	unsafeBytes, err := os.ReadFile(unsafePkgFile)
	if err != nil {
		t.Fatal(err)
	}
	oversized := bytes.Repeat([]byte("a"), maxThemeBytes+1)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing.bptheme":
			http.NotFound(w, r)
		case "/error.bptheme":
			http.Error(w, "boom", http.StatusInternalServerError)
		case "/oversized-header.bptheme":
			w.Header().Set("Content-Length", fmt.Sprintf("%d", maxThemeBytes+1))
			_, _ = w.Write(oversized)
		case "/oversized-stream.bptheme":
			flusher, ok := w.(http.Flusher)
			chunk := bytes.Repeat([]byte("b"), 1024*1024)
			for i := 0; i < 11; i++ {
				_, _ = w.Write(chunk)
				if ok {
					flusher.Flush()
				}
			}
		case "/not-zip.bptheme":
			_, _ = w.Write([]byte("not a zip archive"))
		case "/unsafe.bptheme":
			_, _ = w.Write(unsafeBytes)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	cases := []struct {
		path string
		want string
	}{
		{"/missing.bptheme", "404"},
		{"/error.bptheme", "500"},
		{"/oversized-header.bptheme", "10 MiB"},
		{"/oversized-stream.bptheme", "10 MiB"},
		{"/not-zip.bptheme", "zip"},
		{"/unsafe.bptheme", "unsupported package entry"},
	}
	for _, tc := range cases {
		t.Run(strings.TrimPrefix(tc.path, "/"), func(t *testing.T) {
			_, err := InstallContext(context.Background(), server.Client(), server.URL+tc.path, false)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("InstallContext(%s) error = %v, want substring %q", tc.path, err, tc.want)
			}
			if _, statErr := os.Stat(ThemesRootDir()); !os.IsNotExist(statErr) {
				t.Fatalf("rejected remote archive wrote themes directory")
			}
		})
	}
}
