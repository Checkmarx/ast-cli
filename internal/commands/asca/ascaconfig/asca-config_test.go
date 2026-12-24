//go:build !integration

package ascaconfig

import (
	"strings"
	"testing"

	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/spf13/viper"
	"gotest.tools/assert"
)

func TestEngineSelection(t *testing.T) {
	tests := []struct {
		name       string
		value      string
		wantEngine string
		wantDir    string
		wantPort   string
	}{
		{"unset defaults to vorpal", "", EngineVorpal, vorpalWorkingDir, params.ASCAPortKey},
		{"explicit vorpal", "vorpal", EngineVorpal, vorpalWorkingDir, params.ASCAPortKey},
		{"explicit vigil", EngineVigil, EngineVigil, vigilWorkingDir, params.ASCAVigilPortKey},
		{"vigil is case and space insensitive", "  ViGiL ", EngineVigil, vigilWorkingDir, params.ASCAVigilPortKey},
		{"unknown value falls back to vorpal", "other", EngineVorpal, vorpalWorkingDir, params.ASCAPortKey},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			viper.Set(params.ASCAEngineKey, tt.value)
			defer viper.Set(params.ASCAEngineKey, "")

			assert.Equal(t, Engine(), tt.wantEngine)
			assert.Equal(t, Active().WorkingDirName, tt.wantDir)
			assert.Equal(t, PortKey(), tt.wantPort)
		})
	}
}

func TestEngineParams_SameSourceSeparateInstall(t *testing.T) {
	// Both engines ship under the Vorpal executable name from the same download location.
	assert.Equal(t, VigilParams.ExecutableFile, Params.ExecutableFile)
	assert.Assert(t, strings.HasPrefix(Params.ExecutableFile, "vorpal_"))
	assert.Assert(t, strings.HasPrefix(Params.DownloadURL, "https://download.checkmarx.com/vorpal-binary/"), Params.DownloadURL)
	assert.Equal(t, VigilParams.DownloadURL, Params.DownloadURL)
	assert.Equal(t, VigilParams.HashDownloadURL, Params.HashDownloadURL)
	assert.Equal(t, VigilParams.ArchiveChecksumDownloadURL, Params.ArchiveChecksumDownloadURL)
	// Each engine keeps its own local install.
	assert.Assert(t, VigilParams.WorkingDir() != Params.WorkingDir())
}
