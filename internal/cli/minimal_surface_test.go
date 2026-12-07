package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMinimalHelpSurfaceAndCanonicalAliases(t *testing.T) {
	root := isolated(t)
	help := succeed(t, root, "--help")
	for _, want := range []string{"new", "preview", "deploy", "list"} {
		if !strings.Contains(help, want) {
			t.Fatalf("root --help missing primary command %q:\n%s", want, help)
		}
	}
	for _, hidden := range []string{"  palette", "  theme", "  credentials", "  undeploy", "  export", "  check"} {
		if strings.Contains(help, hidden) {
			t.Fatalf("root --help should hide secondary command %q:\n%s", strings.TrimSpace(hidden), help)
		}
	}

	appDir := filepath.Join(root, "my-app")
	succeed(t, root, "new", "app", appDir)
	succeed(t, root, "check", appDir)

	deployHelp := succeed(t, root, "deploy", "--help")
	for _, sub := range []string{"login", "logout", "status", "credentials"} {
		if !strings.Contains(deployHelp, sub) {
			t.Fatalf("deploy --help missing subcommand %q:\n%s", sub, deployHelp)
		}
	}
}
