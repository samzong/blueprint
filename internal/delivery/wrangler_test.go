package delivery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestDeployFallbackToWranglerWhenTokenAbsent(t *testing.T) {
	t.Setenv("CLOUDFLARE_API_TOKEN", "")
	t.Setenv("CLOUDFLARE_ACCOUNT_ID", "")

	liveSite := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || u != "viewer" || p == "" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("protected live"))
	}))
	defer liveSite.Close()

	binDir := t.TempDir()
	logFile := filepath.Join(binDir, "invocations.log")
	mockWrangler := filepath.Join(binDir, "wrangler")
	script := `#!/bin/sh
set -eu
echo "$*" >> "` + logFile + `"
if [ "$1" = "whoami" ]; then
  echo '{"loggedIn":true,"accounts":[{"id":"acc-w1","name":"Wrangler Account"}]}'
  exit 0
fi
if [ "$1" = "deploy" ]; then
  if [ ! -f "wrangler.jsonc" ] || [ ! -f "gate.mjs" ] || [ ! -f "site/index.html" ]; then
    echo "missing staged files" >&2
    exit 1
  fi
  echo '{"type":"deploy","targets":["` + liveSite.URL + `"]}' > "$WRANGLER_OUTPUT_FILE_PATH"
  exit 0
fi
if [ "$1" = "secret" ] && [ "$2" = "put" ]; then
  cat >/dev/null
  exit 0
fi
exit 1
`
	if err := os.WriteFile(mockWrangler, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	siteDir := t.TempDir()
	if err := os.WriteFile(filepath.Join(siteDir, "index.html"), []byte("<html>ok</html>"), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := Deploy(context.Background(), DeployOptions{
		Target:           siteDir,
		WorkerName:       "wrangler-site",
		Protected:        true,
		HTTPClient:       liveSite.Client(),
		VerifyRetryDelay: 5 * time.Millisecond,
		Wrangler:         &WranglerCommand{Bin: mockWrangler},
	})
	if err != nil {
		t.Fatalf("Deploy fallback failed: %v", err)
	}
	if res.Method != "wrangler" || res.AccountID != "acc-w1" || res.URL != liveSite.URL {
		t.Fatalf("unexpected deploy result: %+v", res)
	}
	if res.Credentials == nil || res.Credentials.Username != "viewer" {
		t.Fatalf("expected generated credentials, got %+v", res.Credentials)
	}

	logBytes, err := os.ReadFile(logFile)
	if err != nil {
		t.Fatal(err)
	}
	logText := string(logBytes)
	if !strings.Contains(logText, "secret put BASIC_AUTH_USER") || !strings.Contains(logText, "secret put BASIC_AUTH_PASS") {
		t.Fatalf("expected secret put calls in wrangler log: %s", logText)
	}
}
