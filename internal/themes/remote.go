package themes

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"strings"
	"time"
)

const remoteFetchTimeout = 30 * time.Second
const maxRemoteRedirects = 10

func IsURLSource(source string) bool {
	idx := strings.Index(source, "://")
	if idx <= 0 {
		return false
	}
	scheme := source[:idx]
	for i := 0; i < len(scheme); i++ {
		c := scheme[i]
		isLetter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		isDigit := c >= '0' && c <= '9'
		if i == 0 && !isLetter {
			return false
		}
		if !isLetter && !isDigit && c != '+' && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

func isLoopbackHost(host string) bool {
	trimmed := strings.TrimSuffix(strings.ToLower(host), ".")
	if trimmed == "localhost" {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return addr.Unmap().IsLoopback()
}

func validateRemoteThemeURL(raw string, requireExtension bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid remote theme URL %q", raw)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return nil, fmt.Errorf("unsupported theme URL scheme %q; use https://", u.Scheme)
	}
	if u.Opaque != "" || u.Host == "" || u.Hostname() == "" {
		return nil, fmt.Errorf("invalid remote theme URL %q", raw)
	}
	if u.User != nil {
		return nil, fmt.Errorf("remote theme URL must not include user credentials")
	}
	if scheme == "http" && !isLoopbackHost(u.Hostname()) {
		return nil, fmt.Errorf("remote .bptheme URL must use https:// (or http:// on localhost)")
	}
	if requireExtension && path.Ext(u.Path) != ".bptheme" {
		return nil, fmt.Errorf("remote theme URL path must end with .bptheme")
	}
	return u, nil
}

func remoteHTTPClient(client *http.Client, initialLoopback bool) *http.Client {
	var httpClient http.Client
	var prevCheck func(*http.Request, []*http.Request) error
	if client != nil {
		httpClient = *client
		prevCheck = client.CheckRedirect
		if httpClient.Timeout == 0 {
			httpClient.Timeout = remoteFetchTimeout
		}
	} else {
		var transport http.RoundTripper
		if dt, ok := http.DefaultTransport.(*http.Transport); ok {
			cloned := dt.Clone()
			cloned.ForceAttemptHTTP2 = true
			transport = cloned
		}
		httpClient = http.Client{
			Transport: transport,
			Timeout:   remoteFetchTimeout,
		}
	}
	httpClient.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRemoteRedirects {
			return fmt.Errorf("theme download stopped after %d redirects", maxRemoteRedirects)
		}
		targetURL, err := validateRemoteThemeURL(req.URL.String(), false)
		if err != nil {
			return err
		}
		if len(via) > 0 && strings.EqualFold(via[len(via)-1].URL.Scheme, "https") && !strings.EqualFold(targetURL.Scheme, "https") {
			return fmt.Errorf("theme download redirect cannot downgrade from https:// to http://")
		}
		if !initialLoopback && isLoopbackHost(targetURL.Hostname()) {
			return fmt.Errorf("theme download redirect to localhost is not allowed")
		}
		if prevCheck != nil {
			return prevCheck(req, via)
		}
		return nil
	}
	return &httpClient
}

func fetchRemotePackage(ctx context.Context, client *http.Client, rawURL string) (*ValidatedTheme, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	initialURL, err := validateRemoteThemeURL(rawURL, true)
	if err != nil {
		return nil, err
	}
	httpClient := remoteHTTPClient(client, isLoopbackHost(initialURL.Hostname()))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, initialURL.String(), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "blueprint")
	resp, err := httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("theme download failed with HTTP %d", resp.StatusCode)
	}
	if resp.ContentLength > maxThemeBytes {
		return nil, fmt.Errorf("theme exceeds 10 MiB")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxThemeBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxThemeBytes {
		return nil, fmt.Errorf("theme exceeds 10 MiB")
	}
	return readPackageBytes(data, initialURL.Redacted())
}
