package themes

import (
	"context"
	"fmt"
	"io"
	"net"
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

func isBlockedResolvedAddr(addr netip.Addr) bool {
	unmapped := addr.Unmap()
	return unmapped.IsLoopback() || unmapped.IsUnspecified() || unmapped.IsLinkLocalUnicast() || unmapped.IsLinkLocalMulticast()
}

func isBlockedRedirectHost(host string) bool {
	trimmed := strings.TrimSuffix(strings.ToLower(host), ".")
	if trimmed == "localhost" || strings.HasSuffix(trimmed, ".localhost") {
		return true
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return false
	}
	return isBlockedResolvedAddr(addr)
}

func validateRemoteThemeURL(raw string, requireExtension bool) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, fmt.Errorf("invalid remote theme URL")
	}
	if u.User != nil {
		return nil, fmt.Errorf("remote theme URL must not include user credentials")
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return nil, fmt.Errorf("unsupported theme URL scheme %q; use https://", u.Scheme)
	}
	if u.Opaque != "" || u.Host == "" || u.Hostname() == "" {
		return nil, fmt.Errorf("invalid remote theme URL %q", u.Redacted())
	}
	if scheme == "http" && !isLoopbackHost(u.Hostname()) {
		return nil, fmt.Errorf("remote .bptheme URL must use https:// (or http:// on localhost)")
	}
	if requireExtension && path.Ext(u.Path) != ".bptheme" {
		return nil, fmt.Errorf("remote theme URL path must end with .bptheme")
	}
	return u, nil
}

type safeRemoteTransport struct {
	direct  *http.Transport
	proxied *http.Transport
}

func (t *safeRemoteTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if t.proxied.Proxy != nil {
		proxyURL, err := t.proxied.Proxy(req)
		if err != nil {
			return nil, err
		}
		if proxyURL != nil {
			return t.proxied.RoundTrip(req)
		}
	}
	return t.direct.RoundTrip(req)
}

func guardedDialContext(initialHost string, initialLoopback bool) func(context.Context, string, string) (net.Conn, error) {
	return guardedDialContextWithLookup(initialHost, initialLoopback, net.DefaultResolver.LookupIPAddr)
}

func guardedDialContextWithLookup(initialHost string, initialLoopback bool, lookup func(context.Context, string) ([]net.IPAddr, error)) func(context.Context, string, string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 15 * time.Second, KeepAlive: 30 * time.Second}
	return func(ctx context.Context, network, addr string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, err
		}
		allowLoopback := initialLoopback && strings.EqualFold(host, initialHost)
		if !allowLoopback && isBlockedRedirectHost(host) {
			return nil, fmt.Errorf("theme download connection to localhost or local address is not allowed")
		}
		ips, err := lookup(ctx, host)
		if err != nil {
			return nil, err
		}
		if len(ips) == 0 {
			return nil, fmt.Errorf("theme download host %q resolved to no addresses", host)
		}
		var allowed []string
		for _, ipAddr := range ips {
			parsed, ok := netip.AddrFromSlice(ipAddr.IP)
			if !ok {
				continue
			}
			if !allowLoopback && isBlockedResolvedAddr(parsed) {
				return nil, fmt.Errorf("theme download resolved to blocked local address")
			}
			ipStr := parsed.Unmap().String()
			if ipAddr.Zone != "" {
				ipStr += "%" + ipAddr.Zone
			}
			allowed = append(allowed, ipStr)
		}
		if len(allowed) == 0 {
			return nil, fmt.Errorf("theme download host %q resolved to no valid addresses", host)
		}
		var lastErr error
		for _, ipStr := range allowed {
			conn, dialErr := dialer.DialContext(ctx, network, net.JoinHostPort(ipStr, port))
			if dialErr == nil {
				return conn, nil
			}
			lastErr = dialErr
		}
		return nil, lastErr
	}
}

func wrapTransportWithDialGuard(base *http.Transport, initialHost string, initialLoopback bool) http.RoundTripper {
	proxied := base.Clone()
	proxied.ForceAttemptHTTP2 = true
	direct := base.Clone()
	direct.ForceAttemptHTTP2 = true
	direct.Proxy = nil
	direct.DialContext = guardedDialContext(initialHost, initialLoopback)
	return &safeRemoteTransport{direct: direct, proxied: proxied}
}

func remoteHTTPClient(client *http.Client, initialHost string, initialLoopback bool) *http.Client {
	var httpClient http.Client
	var prevCheck func(*http.Request, []*http.Request) error
	if client != nil {
		httpClient = *client
		prevCheck = client.CheckRedirect
		if httpClient.Timeout == 0 {
			httpClient.Timeout = remoteFetchTimeout
		}
		if httpClient.Transport == nil {
			if dt, ok := http.DefaultTransport.(*http.Transport); ok {
				httpClient.Transport = wrapTransportWithDialGuard(dt, initialHost, initialLoopback)
			}
		} else if tr, ok := httpClient.Transport.(*http.Transport); ok && tr.DialContext == nil {
			httpClient.Transport = wrapTransportWithDialGuard(tr, initialHost, initialLoopback)
		}
	} else {
		var transport http.RoundTripper
		if dt, ok := http.DefaultTransport.(*http.Transport); ok {
			transport = wrapTransportWithDialGuard(dt, initialHost, initialLoopback)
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
		if len(via) > 0 {
			prevURL := via[len(via)-1].URL
			if strings.EqualFold(prevURL.Scheme, "https") && !strings.EqualFold(targetURL.Scheme, "https") {
				return fmt.Errorf("theme download redirect cannot downgrade from https:// to http://")
			}
			prevLoopback := isLoopbackHost(prevURL.Hostname())
			if (!initialLoopback || !prevLoopback) && isBlockedRedirectHost(targetURL.Hostname()) {
				return fmt.Errorf("theme download redirect to localhost or local address is not allowed")
			}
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
	initialHost := initialURL.Hostname()
	httpClient := remoteHTTPClient(client, initialHost, isLoopbackHost(initialHost))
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
