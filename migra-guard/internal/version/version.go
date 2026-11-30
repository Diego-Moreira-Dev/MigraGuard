// Package version reports build information about the running migra-guard
// binary.
//
// Release builds inject the version, commit and date with -ldflags:
//
//	-X github.com/migraguard/migra-guard/internal/version.version=v0.1.0
//	-X github.com/migraguard/migra-guard/internal/version.commit=<sha>
//	-X github.com/migraguard/migra-guard/internal/version.date=<RFC 3339 time>
//
// Binaries built without those flags (go install, plain go build) fall back to
// the module and VCS metadata that the Go toolchain embeds automatically.
package version

import (
	"runtime"
	"runtime/debug"
)

// Set by the linker with -ldflags "-X ...". They must remain package-level
// string variables: the linker cannot set constants or other types.
var (
	version string
	commit  string
	date    string
)

// develVersion is reported when no version information is available, for
// example for a binary built from a source tree outside version control.
const develVersion = "dev"

// Info describes the running binary.
type Info struct {
	// Version is a semantic version ("v0.1.0"), a Go pseudo-version for an
	// untagged commit, or "dev".
	Version string `json:"version"`
	// Commit is the VCS revision the binary was built from, if known.
	Commit string `json:"commit,omitempty"`
	// Date is the commit (or build) time in RFC 3339 format, if known.
	Date string `json:"date,omitempty"`
	// Modified reports whether the source tree had uncommitted changes.
	Modified bool `json:"modified,omitempty"`
	// GoVersion is the Go toolchain that compiled the binary.
	GoVersion string `json:"go_version"`
	// Platform is the target operating system and architecture, e.g. "linux/amd64".
	Platform string `json:"platform"`
}

// Get returns the build information of the running binary.
func Get() Info {
	bi, _ := debug.ReadBuildInfo() // nil when the binary carries no build info
	return resolve(version, commit, date, bi)
}

// resolve merges the values injected by the linker with the build info
// embedded by the Go toolchain. Injected values take precedence.
func resolve(ldVersion, ldCommit, ldDate string, bi *debug.BuildInfo) Info {
	info := Info{
		Version:   ldVersion,
		Commit:    ldCommit,
		Date:      ldDate,
		GoVersion: runtime.Version(),
		Platform:  runtime.GOOS + "/" + runtime.GOARCH,
	}
	if bi != nil {
		if info.Version == "" && bi.Main.Version != "" && bi.Main.Version != "(devel)" {
			info.Version = bi.Main.Version
		}
		for _, s := range bi.Settings {
			switch s.Key {
			case "vcs.revision":
				if info.Commit == "" {
					info.Commit = s.Value
				}
			case "vcs.time":
				if info.Date == "" {
					info.Date = s.Value
				}
			case "vcs.modified":
				info.Modified = s.Value == "true"
			}
		}
	}
	if info.Version == "" {
		info.Version = develVersion
	}
	return info
}
