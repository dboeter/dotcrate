package version

import (
	"runtime/debug"
	"testing"
)

func TestDescribe(t *testing.T) {
	platform := []debug.BuildSetting{{Key: "GOOS", Value: "linux"}, {Key: "GOARCH", Value: "amd64"}}
	commit := append([]debug.BuildSetting{{Key: "vcs.revision", Value: "0123456789abcdef0123"}}, platform...)
	for name, tc := range map[string]struct {
		version  string
		settings []debug.BuildSetting
		want     string
	}{
		"release archive":   {"v0.1.0", commit, "v0.1.0 (commit 0123456789ab, go1.27.0, linux/amd64)"},
		"go install":        {"v0.1.0", platform, "v0.1.0 (go1.27.0, linux/amd64)"},
		"changed clone":     {"v0.1.1-0.20261217000000-0123456789ab+dirty", commit, "v0.1.1-0.20261217000000-0123456789ab+dirty (commit 0123456789ab, go1.27.0, linux/amd64)"},
		"no version at all": {"(devel)", platform, "development build (go1.27.0, linux/amd64)"},
	} {
		info := &debug.BuildInfo{GoVersion: "go1.27.0", Main: debug.Module{Version: tc.version}, Settings: tc.settings}
		if got := describe(info); got != tc.want {
			t.Errorf("%s: describe = %q, want %q", name, got, tc.want)
		}
	}
}
