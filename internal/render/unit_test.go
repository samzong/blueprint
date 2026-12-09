package render

import "testing"

func TestDiscoverBrowserRejectsOpenersAndHonorsNoBrowser(t *testing.T) {
	if _, err := DiscoverBrowser(func(k string) string {
		if k == "BLUEPRINT_NO_BROWSER" {
			return "1"
		}
		return ""
	}); err == nil {
		t.Fatal("expected error when BLUEPRINT_NO_BROWSER=1")
	}

	if _, err := DiscoverBrowser(func(k string) string {
		if k == "BLUEPRINT_BROWSER" {
			return "open"
		}
		return ""
	}); err == nil {
		t.Fatal("expected system opener to be rejected")
	}

	if _, err := DiscoverBrowser(func(k string) string {
		if k == "BLUEPRINT_BROWSER" {
			return "/nonexistent/path/to/chrome"
		}
		return ""
	}); err == nil {
		t.Fatal("expected missing explicit browser path to fail")
	}
}

func TestClassifyRequestURL(t *testing.T) {
	allowed := "127.0.0.1:45678"
	cases := []struct {
		url    string
		method string
		want   urlDisposition
	}{
		{"http://127.0.0.1:45678/index.html", "GET", urlAllow},
		{"http://127.0.0.1:45678/app.css", "HEAD", urlAllow},
		{"http://127.0.0.1:45678/mutate", "POST", urlBlockUnsafe},
		{"data:image/png;base64,AAAA", "GET", urlAllow},
		{"blob:http://127.0.0.1:45678/1234", "GET", urlAllow},
		{"file:///etc/passwd", "GET", urlBlockUnsafe},
		{"chrome://settings", "GET", urlBlockUnsafe},
		{"http://127.0.0.1:9999/secret", "GET", urlBlockUnsafe},
		{"http://localhost:8080/api", "GET", urlBlockUnsafe},
		{"http://169.254.169.254/latest/meta-data/", "GET", urlBlockUnsafe},
		{"http://10.0.0.1/internal", "GET", urlBlockUnsafe},
		{"http://[::1]:8000/", "GET", urlBlockUnsafe},
		{"https://cdn.jsdelivr.net/npm/mermaid@11/dist/mermaid.esm.min.mjs", "GET", urlSkipExternal},
		{"https://fonts.googleapis.com/css2?family=Inter", "GET", urlSkipExternal},
	}
	for _, tc := range cases {
		got, _ := classifyRequestURL(tc.url, tc.method, allowed)
		if got != tc.want {
			t.Errorf("classifyRequestURL(%q, %q) = %v, want %v", tc.url, tc.method, got, tc.want)
		}
	}
}

func TestEvaluateContrastPairs(t *testing.T) {
	bad := evaluateContrastPairs([]colorPair{
		{Foreground: "#bdbdbd", Background: "#ffffff", Role: "text", Selector: "p", Sample: "faint"},
		{Foreground: "#cccccc", Background: "#ffffff", Role: "mark", Selector: "path", Sample: "stroke"},
	}, "1280x900", "light", "", "", "")
	if len(bad) != 2 {
		t.Fatalf("expected 2 low-contrast diagnostics, got %+v", bad)
	}
	good := evaluateContrastPairs([]colorPair{
		{Foreground: "#222222", Background: "#ffffff", Role: "text", Selector: "p", Sample: "crisp"},
		{Foreground: "#555555", Background: "#ffffff", Role: "mark", Selector: "path", Sample: "stroke"},
	}, "1280x900", "light", "", "", "")
	if len(good) != 0 {
		t.Fatalf("expected 0 diagnostics for accessible colors, got %+v", good)
	}
}
