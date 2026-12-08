package testenv

import (
	"os"
	"path/filepath"
	"testing"
)

func Run(m *testing.M) int {
	dir, err := os.MkdirTemp("", "blueprint-test-env-")
	if err != nil {
		return 1
	}
	defer os.RemoveAll(dir)
	prevState, hadState := os.LookupEnv("BLUEPRINT_STATE_DIR")
	prevConfig, hadConfig := os.LookupEnv("BLUEPRINT_CONFIG_DIR")
	prevThemes, hadThemes := os.LookupEnv("BLUEPRINT_THEMES_DIR")
	_ = os.Setenv("BLUEPRINT_STATE_DIR", filepath.Join(dir, "state"))
	_ = os.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(dir, "config"))
	_ = os.Unsetenv("BLUEPRINT_THEMES_DIR")
	code := m.Run()
	if hadState {
		_ = os.Setenv("BLUEPRINT_STATE_DIR", prevState)
	} else {
		_ = os.Unsetenv("BLUEPRINT_STATE_DIR")
	}
	if hadConfig {
		_ = os.Setenv("BLUEPRINT_CONFIG_DIR", prevConfig)
	} else {
		_ = os.Unsetenv("BLUEPRINT_CONFIG_DIR")
	}
	if hadThemes {
		_ = os.Setenv("BLUEPRINT_THEMES_DIR", prevThemes)
	} else {
		_ = os.Unsetenv("BLUEPRINT_THEMES_DIR")
	}
	return code
}
