//go:build windows

package ascaconfig

// Platform-specific names. The engine binary is named vorpal_* for both Vorpal and Vigil.
const (
	executableFile = "vorpal_windows_x64.exe"
	archiveName    = "vorpal_windows_x64.zip"
	fileName       = "vorpal.zip"
)
