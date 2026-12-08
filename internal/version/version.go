package version

import (
	"runtime/debug"
	"strings"
)

var Version string

func init() {
	Version = resolve(Version, debug.ReadBuildInfo)
}

func resolve(injected string, readInfo func() (*debug.BuildInfo, bool)) string {
	if v := cleanVersion(injected); v != "" {
		return v
	}
	if readInfo != nil {
		if info, ok := readInfo(); ok && info != nil {
			if v := cleanVersion(info.Main.Version); v != "" {
				return v
			}
		}
	}
	return "dev"
}

func cleanVersion(raw string) string {
	v := strings.TrimSpace(raw)
	if v == "" || v == "dev" || v == "(devel)" {
		return ""
	}
	if len(v) > 1 && v[0] == 'v' && v[1] >= '0' && v[1] <= '9' {
		return v[1:]
	}
	return v
}
