package version

import (
	"regexp"
	"testing"
)

func TestVersionSemVer(t *testing.T) {
	semVerRe := regexp.MustCompile(`^\d+\.\d+\.\d+(-[0-9A-Za-z.-]+)?$`)
	if !semVerRe.MatchString(Version) {
		t.Fatalf("Version %q is not valid SemVer", Version)
	}
	info := Info()
	if info.Version != Version {
		t.Fatalf("Info().Version = %q, want %q", info.Version, Version)
	}
	if info.Commit == "" || info.BuildDate == "" {
		t.Fatalf("Info() returned empty build metadata: %+v", info)
	}
}
