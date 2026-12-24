//go:build linux && amd64

package ascaconfig

// Platform-specific names. The engine binary is named vorpal_* for both Vorpal and Vigil.
const (
	executableFile = "vorpal_linux_x64"
	archiveName    = "vorpal_linux_x64.tar.gz"
	fileName       = "vorpal.tar.gz"
)
