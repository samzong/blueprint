package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMinimalHelpSurfaceAndCanonicalAliases(t *testing.T) {
	root := isolated(t)
	help := succeed(t, root, "--help")
	order := []string{"  init", "  build", "  preview", "  check", "  export", "  deploy", "  list", "  theme"}
	prev := -1
	for _, item := range order {
		idx := strings.Index(help, item)
		if idx < 0 || idx <= prev {
			t.Fatalf("expected command %q in workflow order:\n%s", strings.TrimSpace(item), help)
		}
		prev = idx
	}
	for _, hidden := range []string{"  browser", "  palette", "  credentials", "  undeploy", "  skill", "  completion"} {
		if strings.Contains(help, hidden) {
			t.Fatalf("root --help should hide secondary command %q:\n%s", strings.TrimSpace(hidden), help)
		}
	}

	pageDir := filepath.Join(root, "my-page")
	succeed(t, root, "new", pageDir)
	succeed(t, root, "check", pageDir)

	deckDir := fixture(t, root, "slides")
	succeed(t, root, "init", "--slides", deckDir)
	succeed(t, root, "build", deckDir)
	succeed(t, root, "check", deckDir)

	deployHelp := succeed(t, root, "deploy", "--help")
	for _, sub := range []string{"login", "logout", "status", "credentials"} {
		if !strings.Contains(deployHelp, sub) {
			t.Fatalf("deploy --help missing subcommand %q:\n%s", sub, deployHelp)
		}
	}
}
