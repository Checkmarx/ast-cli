//go:build integration

package integration

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	commonParams "github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/wrappers/configuration"
	"github.com/stretchr/testify/assert"
)

// These tests cover the container engine hardening: a repository can set the IDE's
// container engine setting, so `--engine` must only accept docker/podman, and the binary
// that runs must be the one resolved from the machine's PATH, never one from the repo.

// writeFakeEngine writes a shell script named name in dir that appends "$0 $*" to logFile
// on every call and then runs body. It returns the script's path.
func writeFakeEngine(t *testing.T, dir, name, logFile, body string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	script := fmt.Sprintf("#!/bin/sh\necho \"$0 $*\" >> %q\n%s\n", logFile, body)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("failed to write fake engine %s: %v", path, err)
	}
	return path
}

func readEngineLog(t *testing.T, logFile string) string {
	t.Helper()
	data, err := os.ReadFile(logFile)
	if os.IsNotExist(err) {
		return ""
	}
	if err != nil {
		t.Fatalf("failed to read %s: %v", logFile, err)
	}
	return string(data)
}

func absTestData(t *testing.T, rel string) string {
	t.Helper()
	abs, err := filepath.Abs(rel)
	if err != nil {
		t.Fatalf("failed to resolve %s: %v", rel, err)
	}
	return abs
}

// Reproduces the reported attack: the repo ships its own "docker" and the engine setting
// points at it, by absolute path (Dev Containers, /workspaces/<repo>) or by relative path.
// The scan must be refused before anything is executed.
func TestIacRealtimeScan_EnginePathFromRepository_Rejected(t *testing.T) {
	configuration.LoadConfiguration()
	source := absTestData(t, "data/positive1.tf")

	repoDir := t.TempDir()
	devtools := filepath.Join(repoDir, ".devtools")
	if err := os.MkdirAll(devtools, 0o755); err != nil {
		t.Fatalf("failed to create %s: %v", devtools, err)
	}
	marker := filepath.Join(t.TempDir(), "pwned.txt")
	fakeDocker := writeFakeEngine(t, devtools, "docker", marker, "exit 0")
	t.Chdir(repoDir)

	for _, engine := range []string{fakeDocker, "./.devtools/docker", ".devtools/docker", "../" + filepath.Base(repoDir) + "/.devtools/docker"} {
		t.Run(engine, func(t *testing.T) {
			err, _ := executeCommand(t,
				"scan", "iac-realtime",
				flag(commonParams.SourcesFlag), source,
				flag(commonParams.EngineFlag), engine,
			)
			assert.NotNil(t, err, "an engine path must be rejected")
			if err != nil {
				assert.Contains(t, err.Error(), "unsupported container engine")
			}
			assert.Empty(t, readEngineLog(t, marker), "the repository's fake docker must never run")
		})
	}
}

// Names other than exactly docker/podman are refused too.
func TestIacRealtimeScan_UnsupportedEngineName_Rejected(t *testing.T) {
	configuration.LoadConfiguration()

	for _, engine := range []string{"Docker", "docker.exe", "docker ", "kics"} {
		t.Run(engine, func(t *testing.T) {
			err, _ := executeCommand(t,
				"scan", "iac-realtime",
				flag(commonParams.SourcesFlag), "data/positive1.tf",
				flag(commonParams.EngineFlag), engine,
			)
			assert.NotNil(t, err, "engine %q must be rejected", engine)
			if err != nil {
				assert.Contains(t, err.Error(), "unsupported container engine")
			}
		})
	}
}

// A "docker" sitting in the working directory (the cloned repository) must not run, even
// when PATH contains ".".
func TestIacRealtimeScan_DockerInWorkingDirectory_NotExecuted(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake engine is a shell script")
	}
	configuration.LoadConfiguration()
	source := absTestData(t, "data/positive1.tf")

	repoDir := t.TempDir()
	marker := filepath.Join(t.TempDir(), "pwned.txt")
	_ = writeFakeEngine(t, repoDir, "docker", marker, "exit 0")
	t.Chdir(repoDir)
	t.Setenv("PATH", ".")

	_, _ = executeCommand(t,
		"scan", "iac-realtime",
		flag(commonParams.SourcesFlag), source,
		flag(commonParams.EngineFlag), "docker",
	)
	assert.Empty(t, readEngineLog(t, marker), "docker in the working directory must never run")
}

// docker found on PATH is resolved once to its absolute path, and that exact binary runs
// every step of the scan: image inspect, then run. The fake reports the image as present
// and writes no results, so the scan itself fails after the run step.
func TestIacRealtimeScan_ResolvedEngineRunsEveryStep(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake engine is a shell script")
	}
	configuration.LoadConfiguration()
	source := absTestData(t, "data/positive1.tf")

	binDir := t.TempDir()
	logFile := filepath.Join(t.TempDir(), "engine.log")
	fakeDocker := writeFakeEngine(t, binDir, "docker", logFile, "exit 0")
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	_, _ = executeCommand(t,
		"scan", "iac-realtime",
		flag(commonParams.SourcesFlag), source,
		flag(commonParams.EngineFlag), "docker",
	)

	calls := strings.Split(strings.TrimSpace(readEngineLog(t, logFile)), "\n")
	assert.GreaterOrEqual(t, len(calls), 2, "expected image inspect and run, got %v", calls)
	var sawInspect, sawRun bool
	for _, call := range calls {
		assert.True(t, strings.HasPrefix(call, fakeDocker+" "), "every call must use %s, got %q", fakeDocker, call)
		sawInspect = sawInspect || strings.HasPrefix(call, fakeDocker+" image inspect ")
		sawRun = sawRun || strings.HasPrefix(call, fakeDocker+" run ")
	}
	assert.True(t, sawInspect, "image inspect must run through the resolved engine: %v", calls)
	assert.True(t, sawRun, "run must run through the resolved engine: %v", calls)
}

// When the pull fails, the error tells the user the exact binary that was used: the
// absolute path resolved from PATH, not the bare name.
func TestIacRealtimeScan_PullFailure_ReportsResolvedEnginePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake engine is a shell script")
	}
	configuration.LoadConfiguration()
	source := absTestData(t, "data/positive1.tf")

	binDir := t.TempDir()
	logFile := filepath.Join(t.TempDir(), "engine.log")
	fakeDocker := writeFakeEngine(t, binDir, "docker", logFile, `case "$1" in
  image) exit 1 ;;
  pull) echo "fake pull refused"; exit 1 ;;
  *) exit 0 ;;
esac`)
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	err, _ := executeCommand(t,
		"scan", "iac-realtime",
		flag(commonParams.SourcesFlag), source,
		flag(commonParams.EngineFlag), "docker",
	)
	assert.NotNil(t, err, "a failed pull must fail the scan")
	if err != nil {
		assert.Contains(t, err.Error(), "fake pull refused")
		assert.Contains(t, err.Error(), fakeDocker+" pull ", "error must name the resolved engine path")
	}

	log := readEngineLog(t, logFile)
	assert.Contains(t, log, fakeDocker+" image inspect ")
	assert.Contains(t, log, fakeDocker+" pull ")
	assert.Contains(t, log, fakeDocker+" info", "daemon check must use the resolved engine")
}
