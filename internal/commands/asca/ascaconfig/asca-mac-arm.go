//go:build darwin && arm64

package ascaconfig

// Platform-specific names. The engine binary is named vorpal_* for both Vorpal and Vigil.
const (
	executableFile = "vorpal_darwin_arm64"
	archiveName    = "vorpal_darwin_arm64.tar.gz"
	fileName       = "vorpal.tar.gz"
)
