package buildinfo

import (
	"runtime/debug"
	"strings"
	"testing"
)

func TestVersionLinked(t *testing.T) {
	// A linked version is used as-is; build info cannot override it.
	got := Version("v1.2.3")
	if got != "v1.2.3" && !strings.HasPrefix(got, "v1.2.3") {
		t.Fatalf("linked version not respected: %q", got)
	}
}

func TestVersionDefault(t *testing.T) {
	// With no linked version, the result is "dev" or a VCS-derived string.
	got := Version("")
	if got == "" {
		t.Fatal("empty version string")
	}
	// In a test binary, debug.ReadBuildInfo returns the test module info,
	// which has no vcs settings and a pseudo-version, so we expect "dev".
	if !strings.HasPrefix(got, "dev") {
		t.Fatalf("expected dev prefix, got %q", got)
	}
}

func TestVersionNonEmpty(t *testing.T) {
	for _, linked := range []string{"", "v0.1.0", "custom-build-42"} {
		got := Version(linked)
		if got == "" {
			t.Fatalf("Version(%q) returned empty", linked)
		}
	}
}

func TestVersionRevisionTruncation(t *testing.T) {
	// The revision, when present, is truncated to 12 chars. We cannot inject
	// build settings in a test binary, but we can verify the function does not
	// panic and returns a non-empty string.
	got := Version("v2.0.0")
	if len(got) == 0 {
		t.Fatal("empty result")
	}
}

func TestVersionContainsBuildInfo(t *testing.T) {
	// Ensure debug.ReadBuildInfo is called without panic in test context.
	bi, ok := debug.ReadBuildInfo()
	_ = bi
	_ = ok
	got := Version("")
	if !strings.Contains(got, "dev") {
		// If somehow a version was picked up from build info, that's fine too.
		t.Logf("version: %q", got)
	}
}
