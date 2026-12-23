// Package version is the Single Source of Truth for ffmpeg-gui-quorator SemVer metadata.
package version

// Version is the semantic version of ffmpeg-gui-quorator.
const Version = "0.4.0"

// Build metadata injected via -ldflags during release builds.
var (
	Commit    = "dev"
	BuildDate = "unknown"
)

// BuildInfo describes the compiled binary version metadata.
type BuildInfo struct {
	Version   string `json:"version"`
	Commit    string `json:"commit"`
	BuildDate string `json:"build_date"`
}

// Info returns the current version and build metadata.
func Info() BuildInfo {
	return BuildInfo{
		Version:   Version,
		Commit:    Commit,
		BuildDate: BuildDate,
	}
}
