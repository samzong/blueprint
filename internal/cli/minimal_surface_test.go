package cli

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMinimalHelpSurfaceAndCanonicalAliases(t *testing.T) {
	root := isolated(t)
	help := succeed(t, root, "--help")
	for _, want := range []string{"new", "preview", "deploy", "list", "theme"} {
		if !strings.Contains(help, want) {
			t.Fatalf("root --help missing primary command %q:\n%s", want, help)
		}
	}
	for _, hidden := range []string{"  palette", "  credentials", "  undeploy", "  export", "  check", "  skill", "  completion"} {
		if strings.Contains(help, hidden) {
			t.Fatalf("root --help should hide secondary command %q:\n%s", strings.TrimSpace(hidden), help)
		}
	}
	order := []string{"  new", "  preview", "  deploy", "  list", "  theme"}
	prev := -1
	for _, item := range order {
		idx := strings.Index(help, item)
		if idx < 0 || idx <= prev {
			t.Fatalf("expected command %q in workflow order:\n%s", strings.TrimSpace(item), help)
		}
		prev = idx
	}

	htmlDir := filepath.Join(root, "my-page")
	succeed(t, root, "new", "html", htmlDir)
	succeed(t, root, "check", htmlDir)

	deckDir := fixture(t, root, "slides")
	succeed(t, root, "new", "deck", deckDir)
	succeed(t, root, "check", deckDir)

	if code, _, stderr := runCLI(t, root, "new", "app", filepath.Join(root, "removed-app")); code == 0 || !strings.Contains(stderr, `unknown Preset "app"`) {
		t.Fatalf("expected removed app alias to fail, got code=%d stderr=%q", code, stderr)
	}

	deployHelp := succeed(t, root, "deploy", "--help")
	for _, sub := range []string{"login", "logout", "status", "credentials"} {
		if !strings.Contains(deployHelp, sub) {
			t.Fatalf("deploy --help missing subcommand %q:\n%s", sub, deployHelp)
		}
	}
}
