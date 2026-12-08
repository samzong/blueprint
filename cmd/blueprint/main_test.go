package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/samzong/blueprint/internal/testenv"
)

func TestMain(m *testing.M) {
	os.Exit(testenv.Run(m))
}

func TestStaticBinaryEntry(t *testing.T) {
	root := t.TempDir()
	name := "blueprint"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	binary := filepath.Join(root, name)
	build := exec.Command("go", "build", "-trimpath", "-o", binary, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if output, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build: %v: %s", err, output)
	}
	for _, args := range [][]string{{"--version"}, {"--help"}, {}, {"init", filepath.Join(root, "artifact")}, {"check", filepath.Join(root, "artifact")}, {"list", "--root", root, "--json"}} {
		cmd := exec.Command(binary, args...)
		cmd.Env = append(os.Environ(), "NO_COLOR=1", "BLUEPRINT_CONFIG_DIR="+filepath.Join(root, "config"), "BLUEPRINT_STATE_DIR="+filepath.Join(root, "state"), "BLUEPRINT_THEMES_DIR=")
		output, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%v: %v: %s", args, err, output)
		}
		if bytes.Contains(output, []byte{27}) {
			t.Fatalf("ANSI output for %v", args)
		}
	}
	if err := exec.Command(binary, "invalid-command").Run(); err == nil {
		t.Fatal("invalid command returned zero")
	}
}
