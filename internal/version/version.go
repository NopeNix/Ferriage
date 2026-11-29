// Package version exposes build-time identity for the peer binary.
package version

import (
	"runtime/debug"
	"strings"
)

// Version and Commit are overridden at image build time via -ldflags
// (Phase 1.6). Defaults keep local `go test` meaningful.
var Version = "dev"

var Commit = "unknown"

func init() {
	info, ok := debug.ReadBuildInfo()
	if !ok || info == nil {
		return
	}
	commit, version := vcsInfo(info)
	if Commit == "unknown" && commit != "" {
		Commit = commit
	}
	if Version == "dev" && version != "" {
		Version = version
	}
}

// vcsInfo extracts the source revision and version from Go build
// metadata (buildvcs). An unstamped binary still reports VCS
// identity when built inside a clean checkout — the common
// dev/test-peer case (I-091-09).
func vcsInfo(info *debug.BuildInfo) (commit, version string) {
	for _, s := range info.Settings {
		switch s.Key {
		case "vcs.revision":
			commit = s.Value
		case "vcs.time":
			version = s.Value
		}
	}
	commit = strings.TrimSpace(commit)
	version = strings.TrimSpace(version)
	return commit, version
}
