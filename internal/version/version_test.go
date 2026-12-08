package version

import (
	"runtime/debug"
	"testing"
)

func TestResolve(t *testing.T) {
	t.Parallel()

	info := func(v string) func() (*debug.BuildInfo, bool) {
		return func() (*debug.BuildInfo, bool) {
			return &debug.BuildInfo{Main: debug.Module{Version: v}}, true
		}
	}
	noInfo := func() (*debug.BuildInfo, bool) {
		return nil, false
	}

	cases := []struct {
		name     string
		injected string
		readInfo func() (*debug.BuildInfo, bool)
		want     string
	}{
		{name: "injected stable wins", injected: "0.4.0", readInfo: info("v0.3.0"), want: "0.4.0"},
		{name: "injected prefixed prerelease", injected: "v0.4.0-rc.2", readInfo: info("(devel)"), want: "0.4.0-rc.2"},
		{name: "go install module version", injected: "", readInfo: info("v0.4.0"), want: "0.4.0"},
		{name: "vcs pseudo version", injected: "dev", readInfo: info("v0.4.0-rc.1.0.20261208030500-abcdef123456+dirty"), want: "0.4.0-rc.1.0.20261208030500-abcdef123456+dirty"},
		{name: "devel falls back to dev", injected: "(devel)", readInfo: info("(devel)"), want: "dev"},
		{name: "missing build info falls back to dev", injected: "", readInfo: noInfo, want: "dev"},
		{name: "nil reader falls back to dev", injected: "", readInfo: nil, want: "dev"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := resolve(tc.injected, tc.readInfo); got != tc.want {
				t.Fatalf("resolve(%q) = %q, want %q", tc.injected, got, tc.want)
			}
		})
	}
}

func TestVersionNonEmpty(t *testing.T) {
	t.Parallel()
	if Version == "" {
		t.Fatal("Version must not be empty")
	}
}
