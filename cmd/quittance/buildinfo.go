package main

import (
	"runtime"
	"runtime/debug"

	"github.com/Mohith-c7/quittance/internal/httpx"
)

// version is set for releases with -ldflags "-X main.version=v1.2.3".
var version string

func buildInfo() httpx.BuildInfo {
	info := httpx.BuildInfo{Version: version, GoVersion: runtime.Version()}
	if build, ok := debug.ReadBuildInfo(); ok {
		if info.Version == "" {
			info.Version = build.Main.Version // Derived by the go command from Git, or "(devel)".
		}
		for _, s := range build.Settings {
			switch s.Key {
			case "vcs.revision":
				info.Commit = s.Value
			case "vcs.time":
				info.CommitTime = s.Value
			case "vcs.modified":
				modified := s.Value == "true"
				info.Modified = &modified
			}
		}
	}
	if info.Version == "" {
		info.Version = "(devel)"
	}
	return info
}
