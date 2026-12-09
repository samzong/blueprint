package render

import (
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"net/url"
	"sort"
	"strings"
	"sync"
)

type urlDisposition int

const (
	urlAllow urlDisposition = iota
	urlSkipExternal
	urlBlockUnsafe
)

func classifyRequestURL(rawURL string, method string, allowedHostPort string) (urlDisposition, string) {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" || strings.EqualFold(trimmed, "about:blank") {
		return urlAllow, ""
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return urlBlockUnsafe, "malformed request URL"
	}
	scheme := strings.ToLower(parsed.Scheme)
	switch scheme {
	case "data", "blob", "about":
		return urlAllow, ""
	case "file", "chrome", "chrome-extension", "devtools", "filesystem", "ftp":
		return urlBlockUnsafe, fmt.Sprintf("disallowed scheme %s://", scheme)
	case "http", "https", "ws", "wss":
	default:
		return urlBlockUnsafe, fmt.Sprintf("unsupported scheme %q", scheme)
	}

	if scheme == "http" && strings.EqualFold(parsed.Host, allowedHostPort) {
		upperMethod := strings.ToUpper(strings.TrimSpace(method))
		if upperMethod == "" || upperMethod == "GET" || upperMethod == "HEAD" {
			return urlAllow, ""
		}
		return urlBlockUnsafe, fmt.Sprintf("disallowed HTTP method %s to local preview origin", upperMethod)
	}

	hostname := strings.ToLower(strings.TrimSuffix(parsed.Hostname(), "."))
	if isUnsafeLocalHost(hostname) {
		return urlBlockUnsafe, fmt.Sprintf("blocked local or private network target %s", parsed.Host)
	}

	return urlSkipExternal, "external request skipped by local render sandbox"
}

func isUnsafeLocalHost(hostname string) bool {
	if hostname == "" || hostname == "localhost" || strings.HasSuffix(hostname, ".localhost") || hostname == "0.0.0.0" {
		return true
	}
	if strings.HasSuffix(hostname, ".local") || strings.HasSuffix(hostname, ".internal") {
		return true
	}
	addr, err := netip.ParseAddr(hostname)
	if err != nil {
		return false
	}
	addr = addr.Unmap()
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsUnspecified() || addr.IsMulticast() {
		return true
	}
	cgnat := netip.MustParsePrefix("100.64.0.0/10")
	return cgnat.Contains(addr)
}

type sessionTracker struct {
	mu              sync.Mutex
	allowedHostPort string
	primaryTargetID string
	viewport        string
	mode            string
	locale          string
	slide           string
	document        string
	skippedReqIDs   map[string]struct{}
	blockedReqIDs   map[string]struct{}
	skippedURLs     map[string]struct{}
	diagnostics     []Diagnostic
	seenDiag        map[string]struct{}
}

func newSessionTracker(allowedHostPort string) *sessionTracker {
	return &sessionTracker{
		allowedHostPort: allowedHostPort,
		skippedReqIDs:   map[string]struct{}{},
		blockedReqIDs:   map[string]struct{}{},
		skippedURLs:     map[string]struct{}{},
		seenDiag:        map[string]struct{}{},
	}
}

func (t *sessionTracker) setPrimaryTarget(targetID string) {
	t.mu.Lock()
	t.primaryTargetID = targetID
	t.mu.Unlock()
}

func (t *sessionTracker) isPrimaryTarget(targetID string) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.primaryTargetID != "" && targetID == t.primaryTargetID
}

func (t *sessionTracker) setScope(viewport, mode, locale, slide, document string) {
	t.mu.Lock()
	t.viewport = viewport
	t.mode = mode
	t.locale = locale
	t.slide = slide
	t.document = document
	t.mu.Unlock()
}

func (t *sessionTracker) currentScope() (string, string, string, string, string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.viewport, t.mode, t.locale, t.slide, t.document
}

func (t *sessionTracker) addDiagnostic(d Diagnostic) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if d.Severity == "" {
		d.Severity = "error"
	}
	if d.Viewport == "" {
		d.Viewport = t.viewport
	}
	if d.Mode == "" {
		d.Mode = t.mode
	}
	if d.Locale == "" {
		d.Locale = t.locale
	}
	if d.Slide == "" {
		d.Slide = t.slide
	}
	if d.Document == "" {
		d.Document = t.document
	}
	key := strings.Join([]string{d.Code, d.Viewport, d.Mode, d.Locale, d.Slide, d.Document, d.Selector, d.URL, d.Message}, "|")
	if _, exists := t.seenDiag[key]; exists {
		return
	}
	t.seenDiag[key] = struct{}{}
	t.diagnostics = append(t.diagnostics, d)
}

func (t *sessionTracker) handleEvent(ctx context.Context, client *cdpClient, ev cdpEvent) {
	switch ev.Method {
	case "Target.attachedToTarget":
		var payload struct {
			SessionID  string `json:"sessionId"`
			TargetInfo struct {
				TargetID string `json:"targetId"`
				Type     string `json:"type"`
				URL      string `json:"url"`
			} `json:"targetInfo"`
		}
		if json.Unmarshal(ev.Params, &payload) == nil && payload.SessionID != "" {
			if payload.TargetInfo.Type == "page" && payload.TargetInfo.TargetID != "" && !t.isPrimaryTarget(payload.TargetInfo.TargetID) {
				targetURL := strings.TrimSpace(payload.TargetInfo.URL)
				if targetURL != "" && !strings.EqualFold(targetURL, "about:blank") {
					disp, reason := classifyRequestURL(targetURL, "GET", t.allowedHostPort)
					if disp == urlBlockUnsafe {
						t.addDiagnostic(Diagnostic{
							Code:     "blocked-unsafe-request",
							Severity: "error",
							URL:      targetURL,
							Message:  fmt.Sprintf("Blocked unsafe popup target %s: %s", targetURL, reason),
						})
					} else if disp == urlSkipExternal {
						t.mu.Lock()
						t.skippedURLs[targetURL] = struct{}{}
						t.mu.Unlock()
					}
				}
				go func(targetID string) {
					_ = client.Call(ctx, "", "Target.closeTarget", map[string]any{"targetId": targetID}, nil)
				}(payload.TargetInfo.TargetID)
				return
			}
			go func(sid string) {
				_ = client.Call(ctx, sid, "Fetch.enable", map[string]any{"patterns": []map[string]any{{"urlPattern": "*"}}}, nil)
				_ = client.Call(ctx, sid, "Network.enable", nil, nil)
				_ = client.Call(ctx, sid, "Runtime.enable", nil, nil)
				_ = client.Call(ctx, sid, "Target.setAutoAttach", map[string]any{"autoAttach": true, "waitForDebuggerOnStart": true, "flatten": true}, nil)
				_ = client.Call(ctx, sid, "Runtime.runIfWaitingForDebugger", nil, nil)
			}(payload.SessionID)
		}

	case "Network.webSocketCreated":
		var payload struct {
			RequestID string `json:"requestId"`
			URL       string `json:"url"`
		}
		if err := json.Unmarshal(ev.Params, &payload); err != nil {
			return
		}
		disp, reason := classifyRequestURL(payload.URL, "GET", t.allowedHostPort)
		switch disp {
		case urlSkipExternal:
			t.mu.Lock()
			if payload.RequestID != "" {
				t.skippedReqIDs[payload.RequestID] = struct{}{}
			}
			t.skippedURLs[payload.URL] = struct{}{}
			t.mu.Unlock()
		case urlBlockUnsafe:
			t.mu.Lock()
			if payload.RequestID != "" {
				t.blockedReqIDs[payload.RequestID] = struct{}{}
			}
			t.mu.Unlock()
			t.addDiagnostic(Diagnostic{
				Code:     "blocked-unsafe-request",
				Severity: "error",
				URL:      payload.URL,
				Message:  fmt.Sprintf("Blocked unsafe WebSocket to %s: %s", payload.URL, reason),
			})
		}

	case "Fetch.requestPaused":
		var payload struct {
			RequestID string `json:"requestId"`
			NetworkID string `json:"networkId"`
			Request   struct {
				URL    string `json:"url"`
				Method string `json:"method"`
			} `json:"request"`
		}
		if err := json.Unmarshal(ev.Params, &payload); err != nil {
			return
		}
		disp, reason := classifyRequestURL(payload.Request.URL, payload.Request.Method, t.allowedHostPort)
		switch disp {
		case urlAllow:
			go func(sid, reqID string) {
				_ = client.Call(ctx, sid, "Fetch.continueRequest", map[string]any{"requestId": reqID}, nil)
			}(ev.SessionID, payload.RequestID)
		case urlSkipExternal:
			t.mu.Lock()
			if payload.NetworkID != "" {
				t.skippedReqIDs[payload.NetworkID] = struct{}{}
			}
			t.skippedReqIDs[payload.RequestID] = struct{}{}
			t.skippedURLs[payload.Request.URL] = struct{}{}
			t.mu.Unlock()
			go func(sid, reqID string) {
				_ = client.Call(ctx, sid, "Fetch.failRequest", map[string]any{"requestId": reqID, "errorReason": "BlockedByClient"}, nil)
			}(ev.SessionID, payload.RequestID)
		case urlBlockUnsafe:
			t.mu.Lock()
			if payload.NetworkID != "" {
				t.blockedReqIDs[payload.NetworkID] = struct{}{}
			}
			t.blockedReqIDs[payload.RequestID] = struct{}{}
			t.mu.Unlock()
			t.addDiagnostic(Diagnostic{
				Code:     "blocked-unsafe-request",
				Severity: "error",
				URL:      payload.Request.URL,
				Message:  fmt.Sprintf("Blocked unsafe request to %s: %s", payload.Request.URL, reason),
			})
			go func(sid, reqID string) {
				_ = client.Call(ctx, sid, "Fetch.failRequest", map[string]any{"requestId": reqID, "errorReason": "AccessDenied"}, nil)
			}(ev.SessionID, payload.RequestID)
		}

	case "Network.responseReceived":
		var payload struct {
			RequestID string `json:"requestId"`
			Response  struct {
				URL        string `json:"url"`
				Status     int    `json:"status"`
				StatusText string `json:"statusText"`
			} `json:"response"`
		}
		if err := json.Unmarshal(ev.Params, &payload); err != nil {
			return
		}
		if payload.Response.Status >= 400 {
			disp, _ := classifyRequestURL(payload.Response.URL, "GET", t.allowedHostPort)
			if disp == urlAllow {
				t.addDiagnostic(Diagnostic{
					Code:      "resource-failed",
					Severity:  "error",
					URL:       payload.Response.URL,
					Actual:    fmt.Sprintf("HTTP %d", payload.Response.Status),
					Threshold: "HTTP < 400",
					Message:   fmt.Sprintf("Local resource %s returned HTTP %d", payload.Response.URL, payload.Response.Status),
				})
			}
		}

	case "Network.loadingFailed":
		var payload struct {
			RequestID     string `json:"requestId"`
			ErrorText     string `json:"errorText"`
			Canceled      bool   `json:"canceled"`
			BlockedReason string `json:"blockedReason"`
		}
		if err := json.Unmarshal(ev.Params, &payload); err != nil {
			return
		}
		t.mu.Lock()
		_, isSkipped := t.skippedReqIDs[payload.RequestID]
		_, isBlocked := t.blockedReqIDs[payload.RequestID]
		t.mu.Unlock()
		if isSkipped || isBlocked || payload.Canceled {
			return
		}
		if strings.EqualFold(payload.ErrorText, "net::ERR_BLOCKED_BY_CLIENT") {
			return
		}
		t.addDiagnostic(Diagnostic{
			Code:     "resource-failed",
			Severity: "error",
			Actual:   payload.ErrorText,
			Message:  fmt.Sprintf("Resource failed to load: %s", payload.ErrorText),
		})

	case "Runtime.exceptionThrown":
		var payload struct {
			ExceptionDetails struct {
				Text      string `json:"text"`
				Exception struct {
					Description string `json:"description"`
				} `json:"exception"`
			} `json:"exceptionDetails"`
		}
		if err := json.Unmarshal(ev.Params, &payload); err != nil {
			return
		}
		msg := strings.TrimSpace(payload.ExceptionDetails.Exception.Description)
		if msg == "" {
			msg = strings.TrimSpace(payload.ExceptionDetails.Text)
		}
		if msg == "" {
			msg = "Uncaught JavaScript exception"
		}
		if firstLine, _, ok := strings.Cut(msg, "\n"); ok {
			msg = firstLine
		}
		t.addDiagnostic(Diagnostic{
			Code:     "uncaught-exception",
			Severity: "error",
			Message:  msg,
		})

	case "Runtime.consoleAPICalled":
		var payload struct {
			Type string `json:"type"`
			Args []struct {
				Type        string `json:"type"`
				Value       any    `json:"value"`
				Description string `json:"description"`
			} `json:"args"`
		}
		if err := json.Unmarshal(ev.Params, &payload); err != nil {
			return
		}
		if payload.Type != "error" {
			return
		}
		parts := make([]string, 0, len(payload.Args))
		for _, arg := range payload.Args {
			if arg.Description != "" {
				parts = append(parts, arg.Description)
			} else if arg.Value != nil {
				parts = append(parts, fmt.Sprint(arg.Value))
			}
		}
		msg := strings.TrimSpace(strings.Join(parts, " "))
		if msg == "" {
			msg = "Console error"
		}
		t.addDiagnostic(Diagnostic{
			Code:     "console-error",
			Severity: "error",
			Message:  msg,
		})
	}
}

func (t *sessionTracker) snapshot() ([]Diagnostic, []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	diags := append([]Diagnostic(nil), t.diagnostics...)
	skipped := make([]string, 0, len(t.skippedURLs))
	for u := range t.skippedURLs {
		skipped = append(skipped, u)
	}
	sort.Strings(skipped)
	return diags, skipped
}
