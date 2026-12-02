// Package version exposes build information set at link time.
package version

// Set with -ldflags "-X github.com/Ward-Oss/ward/internal/version.Version=..."
var (
	Version = "dev"
	Commit  = "unknown"
)
