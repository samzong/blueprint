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
	_ = os.Setenv("BLUEPRINT_STATE_DIR", filepath.Join(dir, "state"))
	_ = os.Setenv("BLUEPRINT_CONFIG_DIR", filepath.Join(dir, "config"))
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
	return code
}
