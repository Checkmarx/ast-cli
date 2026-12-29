//go:build darwin && amd64

package ascaconfig

// Platform-specific names. The engine binary is named vorpal_* for both Vorpal and Vigil.
const (
	executableFile = "vorpal_darwin_x64"
	archiveName    = "vorpal_darwin_x64.tar.gz"
	fileName       = "vorpal.tar.gz"
)
