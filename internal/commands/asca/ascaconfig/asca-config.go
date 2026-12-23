package ascaconfig

import (
	"strings"

	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/services/osinstaller"
	"github.com/spf13/viper"
)

// Supported ASCA engines, selected with cx_asca_engine (config file) or CX_ASCA_ENGINE (env).
const (
	EngineVorpal = "vorpal"
	EngineVigil  = "vigil"
)

const (
	// Both engines are served from the same, already whitelisted host.
	vorpalBaseURL = "https://download.checkmarx.com/vorpal-binary/"
	// TODO: confirm the Vigil publish path once its release pipeline uploads binaries.
	vigilBaseURL = "https://download.checkmarx.com/vorpal-binary/v2/"

	vorpalWorkingDir = "CxVorpal"
	vigilWorkingDir  = "CxVigil"

	hashFileName     = "hash.txt"
	checksumFileName = "checksums.sha256"
)

// Params is the Vorpal installation configuration (the default engine).
var Params = newParams(vorpalBaseURL, vorpalWorkingDir)

// VigilParams is the Vigil installation configuration. Vigil ships as vorpal_* binaries.
var VigilParams = newParams(vigilBaseURL, vigilWorkingDir)

func newParams(baseURL, workingDir string) osinstaller.InstallationConfiguration {
	return osinstaller.InstallationConfiguration{
		ExecutableFile:             executableFile,
		DownloadURL:                baseURL + archiveName,
		HashDownloadURL:            baseURL + hashFileName,
		FileName:                   fileName,
		HashFileName:               hashFileName,
		WorkingDirName:             workingDir,
		ArchiveChecksumDownloadURL: baseURL + checksumFileName,
		ArchiveChecksumFileName:    checksumFileName,
	}
}

// Engine returns the configured ASCA engine. Any value other than "vigil" means Vorpal.
func Engine() string {
	if strings.EqualFold(strings.TrimSpace(viper.GetString(params.ASCAEngineKey)), EngineVigil) {
		return EngineVigil
	}
	return EngineVorpal
}

// Active returns the installation configuration of the configured engine.
func Active() *osinstaller.InstallationConfiguration {
	if Engine() == EngineVigil {
		return &VigilParams
	}
	return &Params
}

// PortKey returns the viper key that stores the configured engine's port.
// Each engine keeps its own port, so switching engines never reuses the other engine's running process.
func PortKey() string {
	if Engine() == EngineVigil {
		return params.ASCAVigilPortKey
	}
	return params.ASCAPortKey
}
