//go:build linux && (arm64 || arm)

package ascaconfig

// Platform-specific names. The engine binary is named vorpal_* for both Vorpal and Vigil.
const (
	executableFile = "vorpal_linux_arm64"
	archiveName    = "vorpal_linux_arm64.tar.gz"
	fileName       = "vorpal.tar.gz"
)
