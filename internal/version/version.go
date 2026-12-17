// Package version names the build of the running binary. Nothing is
// set at link time: the go command records the version itself, so a release
// build, go install and a build from a clone all answer the same way.
package version

import (
	"runtime/debug"
	"strings"
)

// String describes the running binary: the module version, then the
// commit when Go recorded one, the Go release and the platform.
func String() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown version"
	}
	return describe(info)
}

func describe(info *debug.BuildInfo) string {
	settings := map[string]string{}
	for _, s := range info.Settings {
		settings[s.Key] = s.Value
	}
	v := info.Main.Version
	if v == "" || v == "(devel)" { // built without version control, as go run does
		v = "development build"
	}
	var details []string
	if rev := settings["vcs.revision"]; rev != "" {
		details = append(details, "commit "+rev[:min(12, len(rev))])
	}
	details = append(details, info.GoVersion, settings["GOOS"]+"/"+settings["GOARCH"])
	return v + " (" + strings.Join(details, ", ") + ")"
}
