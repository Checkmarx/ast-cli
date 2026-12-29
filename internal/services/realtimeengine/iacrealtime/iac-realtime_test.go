package iacrealtime

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	commonParams "github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/checkmarx/ast-cli/internal/wrappers/mock"
)

const (
	testFallbackDir          = "/test/fallback"
	testDifferentFallbackDir = "/different/fallback"
)

func TestNewIacRealtimeService(t *testing.T) {
	mockJWT := &mock.JWTMockWrapper{}
	mockFlags := &mock.FeatureFlagsMockWrapper{}

	service := NewIacRealtimeService(mockJWT, mockFlags, NewMockContainerManager())

	if service == nil {
		t.Error("NewIacRealtimeService() should not return nil")
		t.FailNow()
	}

	if service.JwtWrapper == nil {
		t.Error("NewIacRealtimeService() should set JwtWrapper")
	}

	if service.FeatureFlagWrapper == nil {
		t.Error("NewIacRealtimeService() should set FeatureFlagWrapper")
	}

	if service.fileHandler == nil {
		t.Error("NewIacRealtimeService() should initialize fileHandler")
	}

	if service.containerManager == nil {
		t.Error("NewIacRealtimeService() should initialize containerManager")
	}

	if service.scanner == nil {
		t.Error("NewIacRealtimeService() should initialize scanner")
	}
}

func TestIacRealtimeService_checkFeatureFlag(t *testing.T) {
	tests := []struct {
		name      string
		setupMock func()
		expectErr bool
	}{
		{
			name: "Feature flag enabled",
			setupMock: func() {
				mock.Flag = wrappers.FeatureFlagResponseModel{
					Name:   wrappers.OssRealtimeEnabled,
					Status: true,
				}
			},
			expectErr: false,
		},
		{
			name: "Feature flag disabled",
			setupMock: func() {
				mock.Flag = wrappers.FeatureFlagResponseModel{
					Name:   wrappers.OssRealtimeEnabled,
					Status: false,
				}
			},
			expectErr: true,
		},
	}

	for _, tt := range tests {
		ttt := tt
		t.Run(tt.name, func(t *testing.T) {
			// Setup mock
			ttt.setupMock()

			mockJWT := &mock.JWTMockWrapper{}
			mockFlags := &mock.FeatureFlagsMockWrapper{}

			service := NewIacRealtimeService(mockJWT, mockFlags, NewMockContainerManager())
			err := service.checkFeatureFlag()

			if ttt.expectErr && err == nil {
				t.Error("checkFeatureFlag() expected error but got none")
			}

			if !ttt.expectErr && err != nil {
				t.Errorf("checkFeatureFlag() unexpected error: %v", err)
			}
		})
	}
}

func TestIacRealtimeService_ensureLicense(t *testing.T) {
	tests := []struct {
		name      string
		setupMock func()
		expectErr bool
	}{
		{
			name: "Valid JWT allows all engines",
			setupMock: func() {
				// No special setup needed - default mock returns true for IsAllowedEngine
			},
			expectErr: false,
		},
	}

	for _, tt := range tests {
		ttt := tt
		t.Run(tt.name, func(t *testing.T) {
			ttt.setupMock()

			mockJWT := &mock.JWTMockWrapper{}
			mockFlags := &mock.FeatureFlagsMockWrapper{}

			service := NewIacRealtimeService(mockJWT, mockFlags, NewMockContainerManager())
			err := service.ensureLicense()

			if ttt.expectErr && err == nil {
				t.Error("ensureLicense() expected error but got none")
			}

			if !ttt.expectErr && err != nil {
				t.Errorf("ensureLicense() unexpected error: %v", err)
			}
		})
	}
}

func TestIacRealtimeService_validateFilePath(t *testing.T) {
	mockJWT := &mock.JWTMockWrapper{}
	mockFlags := &mock.FeatureFlagsMockWrapper{}
	service := NewIacRealtimeService(mockJWT, mockFlags, NewMockContainerManager())

	// Create a real test file for valid path testing
	testFile, err := os.CreateTemp("", "validate-test-*.yaml")
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}
	defer func() {
		cleanPath := filepath.Clean(testFile.Name())
		if err := os.Remove(cleanPath); err != nil && !os.IsNotExist(err) && !os.IsPermission(err) {
			t.Logf("Failed to cleanup test file: %v", err)
		}
	}()
	testFile.Close()

	tests := []struct {
		name      string
		filePath  string
		expectErr bool
	}{
		{
			name:      "Valid existing file",
			filePath:  testFile.Name(),
			expectErr: false,
		},
		{
			name:      "Empty file path",
			filePath:  "",
			expectErr: true,
		},
		{
			name:      "Non-existent file",
			filePath:  "/path/to/nonexistent/file.yaml",
			expectErr: true,
		},
		{
			name:      "Non-existent file in current dir",
			filePath:  "nonexistent.yaml",
			expectErr: true,
		},
	}

	for _, tt := range tests {
		ttt := tt
		t.Run(tt.name, func(t *testing.T) {
			err := service.validateFilePath(ttt.filePath)

			if ttt.expectErr && err == nil {
				t.Error("validateFilePath() expected error but got none")
			}

			if !ttt.expectErr && err != nil {
				t.Errorf("validateFilePath() unexpected error: %v", err)
			}
		})
	}
}

func TestIacRealtimeService_RunIacRealtimeScan_FeatureFlagValidation(t *testing.T) {
	tests := []struct {
		name       string
		setupMock  func()
		expectErr  bool
		errorCheck func(error) bool
	}{
		{
			name: "Feature flag disabled should fail",
			setupMock: func() {
				mock.Flag = wrappers.FeatureFlagResponseModel{
					Name:   wrappers.OssRealtimeEnabled,
					Status: false,
				}
			},
			expectErr: true,
			errorCheck: func(err error) bool {
				return err != nil // Should get a realtime engine error
			},
		},
		{
			name: "Feature flag enabled should proceed to next validation",
			setupMock: func() {
				mock.Flag = wrappers.FeatureFlagResponseModel{
					Name:   wrappers.OssRealtimeEnabled,
					Status: true,
				}
			},
			expectErr: true, // Will fail at file validation stage since file doesn't exist
			errorCheck: func(err error) bool {
				return err != nil // Should get to file validation and fail there
			},
		},
	}

	for _, tt := range tests {
		ttt := tt
		t.Run(tt.name, func(t *testing.T) {
			ttt.setupMock()

			mockJWT := &mock.JWTMockWrapper{}
			mockFlags := &mock.FeatureFlagsMockWrapper{}

			service := NewIacRealtimeService(mockJWT, mockFlags, NewMockContainerManager())

			_, err := service.RunIacRealtimeScan("test.yaml", "docker", "")

			if ttt.expectErr && err == nil {
				t.Error("RunIacRealtimeScan() expected error but got none")
			}

			if !ttt.expectErr && err != nil {
				t.Errorf("RunIacRealtimeScan() unexpected error: %v", err)
			}

			if ttt.errorCheck != nil && !ttt.errorCheck(err) {
				t.Errorf("RunIacRealtimeScan() error doesn't match expected pattern: %v", err)
			}
		})
	}
}

func TestIacRealtimeService_RunIacRealtimeScan_FilePathValidation(t *testing.T) {
	// Setup feature flag to be enabled so we get to file path validation
	mock.Flag = wrappers.FeatureFlagResponseModel{
		Name:   wrappers.OssRealtimeEnabled,
		Status: true,
	}

	mockJWT := &mock.JWTMockWrapper{}
	mockFlags := &mock.FeatureFlagsMockWrapper{}
	service := NewIacRealtimeService(mockJWT, mockFlags, NewMockContainerManager())

	tests := []struct {
		name      string
		filePath  string
		expectErr bool
	}{
		{
			name:      "Empty file path should fail validation",
			filePath:  "",
			expectErr: true,
		},
		{
			name:      "Valid file path should proceed to file operations",
			filePath:  "test.yaml",
			expectErr: true, // Will fail at file operations since file doesn't exist
		},
	}

	for _, tt := range tests {
		ttt := tt
		t.Run(tt.name, func(t *testing.T) {
			_, err := service.RunIacRealtimeScan(ttt.filePath, "docker", "")

			if ttt.expectErr && err == nil {
				t.Error("RunIacRealtimeScan() expected error but got none")
			}

			if !ttt.expectErr && err != nil {
				t.Errorf("RunIacRealtimeScan() unexpected error: %v", err)
			}
		})
	}
}

func TestIacRealtimeService_RunIacRealtimeScan_WithRealFile(t *testing.T) {
	// Setup mocks for successful validation
	mock.Flag = wrappers.FeatureFlagResponseModel{
		Name:   wrappers.OssRealtimeEnabled,
		Status: true,
	}

	// Setup supported file extensions for testing
	originalFilters := commonParams.KicsBaseFilters
	commonParams.KicsBaseFilters = []string{".yaml", ".yml"}
	defer func() {
		commonParams.KicsBaseFilters = originalFilters
	}()

	mockJWT := &mock.JWTMockWrapper{}
	mockFlags := &mock.FeatureFlagsMockWrapper{}
	service := NewIacRealtimeService(mockJWT, mockFlags, NewMockContainerManager())

	// Create a real test file
	testContent := "`apiVersion: v1\nkind: Pod\nmetadata:\n  name: test-pod"
	tempFile, err := os.CreateTemp("", "iac-test-*.yaml")
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}
	defer func() {
		cleanPath := filepath.Clean(tempFile.Name())
		if err := os.Remove(cleanPath); err != nil && !os.IsNotExist(err) && !os.IsPermission(err) {
			t.Logf("Failed to cleanup test file: %v", err)
		}
	}()

	if _, err := tempFile.WriteString(testContent); err != nil {
		t.Fatalf("Failed to write test content: %v", err)
	}
	tempFile.Close()

	// Test the full workflow - it will fail at Docker execution but should pass all validation steps
	_, err = service.RunIacRealtimeScan(tempFile.Name(), "docker", "")

	// We expect this to fail at the Docker execution stage, not at validation
	if err == nil {
		t.Log("RunIacRealtimeScan() succeeded unexpectedly (Docker might be available and working)")
	} else {
		t.Logf("RunIacRealtimeScan() failed at Docker execution as expected: %v", err)
	}
}

func TestIacRealtimeService_Integration(t *testing.T) {
	// Setup successful mocks
	mock.Flag = wrappers.FeatureFlagResponseModel{
		Name:   wrappers.OssRealtimeEnabled,
		Status: true,
	}

	mockJWT := &mock.JWTMockWrapper{}
	mockFlags := &mock.FeatureFlagsMockWrapper{}

	service := NewIacRealtimeService(mockJWT, mockFlags, NewMockContainerManager())

	// Test service initialization
	if service.JwtWrapper == nil {
		t.Error("Service should have JWT wrapper")
	}

	if service.FeatureFlagWrapper == nil {
		t.Error("Service should have feature flag wrapper")
	}

	if service.fileHandler == nil {
		t.Error("Service should have file handler")
	}

	if service.containerManager == nil {
		t.Error("Service should have docker manager")
	}

	if service.scanner == nil {
		t.Error("Service should have scanner")
	}

	// Test individual validation methods
	if err := service.checkFeatureFlag(); err != nil {
		t.Errorf("checkFeatureFlag() should succeed with enabled flag: %v", err)
	}

	if err := service.ensureLicense(); err != nil {
		t.Errorf("ensureLicense() should succeed with valid JWT: %v", err)
	}

	// Create a real file for validateFilePath testing
	testFile, err := os.CreateTemp("", "integration-test-*.yaml")
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}
	defer func() {
		cleanPath := filepath.Clean(testFile.Name())
		if err := os.Remove(cleanPath); err != nil && !os.IsNotExist(err) && !os.IsPermission(err) {
			t.Logf("Failed to cleanup test file: %v", err)
		}
	}()
	testFile.Close()

	if err := service.validateFilePath(testFile.Name()); err != nil {
		t.Errorf("validateFilePath() should succeed with valid existing file: %v", err)
	}

	// Test that the container ID generation works
	containerID := service.containerManager.GenerateContainerID()
	if containerID == "" {
		t.Error("Docker manager should generate container ID")
	}

	// Test that subsequent container IDs are different
	containerID2 := service.containerManager.GenerateContainerID()
	if containerID == containerID2 {
		t.Error("Docker manager should generate unique container IDs")
	}
}

func TestFilterIgnoredFindings_WithOneIgnored(t *testing.T) {
	results := []IacRealtimeResult{
		{
			Title:        "Container Traffic Not Bound To Host Interface",
			FilePath:     "test/path/to/file.yaml",
			SimilarityID: "7540e8c3cdc3b13c3a24b8ce501d9e39fb485368e20922df18cec9564e075049",
		},
		{
			Title:        "Memory Not Limited",
			FilePath:     "test/path/to/file.yaml",
			SimilarityID: "4022c1441ba03ca00c1ad057f5e3cfb25ed165cb6b94988276bacad0485d3b74",
		},
	}

	ignored := []IgnoredIacFinding{
		{
			Title:        "Container Traffic Not Bound To Host Interface",
			SimilarityID: "7540e8c3cdc3b13c3a24b8ce501d9e39fb485368e20922df18cec9564e075049",
		},
	}

	ignoreMap := buildIgnoreMap(ignored)
	filtered := filterIgnoredFindings(results, ignoreMap)

	if len(filtered) != 1 {
		t.Fatalf("Expected 1 result after filtering, got %d", len(filtered))
	}

	if filtered[0].Title != "Memory Not Limited" {
		t.Errorf("Unexpected result after filtering: got %s, expected 'Memory Not Limited'", filtered[0].Title)
	}
}

func createExecutable(t *testing.T, tempDir, name string) string {
	t.Helper()
	path := filepath.Join(tempDir, name)
	if runtime.GOOS == "windows" {
		path += ".exe"
	}

	err := os.WriteFile(path, []byte("#!/bin/sh\necho test"), 0755)
	if err != nil {
		t.Fatalf("failed to create executable: %v", err)
	}
	return filepath.Base(path)
}

func TestEngineName_Resolution_FoundInPATH(t *testing.T) {
	tmpDir := t.TempDir()
	// createExecutable writes docker.exe on Windows; LookPath still finds it for the bare name via PATHEXT.
	expected := filepath.Join(tmpDir, createExecutable(t, tmpDir, engineDocker))
	engineName := engineDocker
	previousPath := os.Getenv("PATH")

	err := os.Setenv("PATH", tmpDir+string(os.PathListSeparator)+previousPath)
	if err != nil {
		t.Fatalf("Failed to set the PATH in env")
	}
	defer func() {
		_ = os.Setenv("PATH", previousPath)
	}()
	res, err := engineNameResolution(engineName, IacEnginePath)
	if err != nil || res != expected {
		t.Fatalf("Expected absolute engine path %q, got %q, err %v", expected, res, err)
	}
}

// The resolved engine must be the absolute path found on PATH, so later commands run
// that exact binary rather than searching PATH again.
func TestEngineNameResolution_ReturnsAbsolutePathFromPATH(t *testing.T) {
	for _, engine := range []string{engineDocker, enginePodman} {
		t.Run(engine, func(t *testing.T) {
			tmpDir := t.TempDir()
			expected := filepath.Join(tmpDir, createExecutable(t, tmpDir, engine))
			t.Setenv("PATH", tmpDir)

			res, err := engineNameResolution(engine, IacEnginePath)
			if err != nil {
				t.Fatalf("expected %q to resolve, got error %v", engine, err)
			}
			if !filepath.IsAbs(res) {
				t.Errorf("expected an absolute path, got %q", res)
			}
			if res != expected {
				t.Errorf("expected %q, got %q", expected, res)
			}
		})
	}
}

// The first matching PATH entry wins, as with any shell lookup.
func TestEngineNameResolution_FirstPATHEntryWins(t *testing.T) {
	first := t.TempDir()
	second := t.TempDir()
	expected := filepath.Join(first, createExecutable(t, first, engineDocker))
	_ = createExecutable(t, second, engineDocker)
	t.Setenv("PATH", first+string(os.PathListSeparator)+second)

	res, err := engineNameResolution(engineDocker, IacEnginePath)
	if err != nil || res != expected {
		t.Fatalf("expected %q, got %q, err %v", expected, res, err)
	}
}

// A docker binary in the current directory (for example the root of a cloned repository)
// must never be picked up, even when PATH contains a relative entry such as ".".
func TestEngineNameResolution_IgnoresBinaryInCurrentDirectory(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osWindows } // no fallback paths, so only the PATH lookup is exercised

	repoDir := t.TempDir()
	_ = createExecutable(t, repoDir, engineDocker)
	t.Chdir(repoDir)

	for _, pathValue := range []string{".", "", "." + string(os.PathListSeparator) + t.TempDir()} {
		t.Run("PATH="+pathValue, func(t *testing.T) {
			t.Setenv("PATH", pathValue)
			res, err := engineNameResolution(engineDocker, "/fallback")
			if err == nil {
				t.Fatalf("expected the binary in the current directory to be ignored, got %q", res)
			}
		})
	}
}

// IsEngineInstalled keeps working for an engine on PATH now that resolution returns an absolute path.
func TestIsEngineInstalled_EngineOnPATH(t *testing.T) {
	tmpDir := t.TempDir()
	_ = createExecutable(t, tmpDir, engineDocker)
	t.Setenv("PATH", tmpDir)

	if !IsEngineInstalled(engineDocker) {
		t.Error("IsEngineInstalled should be true for docker on PATH")
	}
}

func TestEngineName_Resolution_check_fallBackPath_for_MAC_Linux(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return "darwin" } // or "linux"

	testPath := IacEnginePath
	testFile := filepath.Join(testPath, "docker")

	err := os.WriteFile(testFile, []byte("#!/bin/sh\necho test"), 0755)
	if err != nil {
		t.Skipf("skipping test, cannot write file: %v", err)
	}
	defer func() { _ = os.Remove(testFile) }()

	oldPATH := os.Getenv("PATH")
	defer func() { _ = os.Setenv("PATH", oldPATH) }()
	_ = os.Setenv("PATH", "")

	result, err := engineNameResolution("docker", IacEnginePath)
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	expected := filepath.Join(IacEnginePath, "docker")
	if result != expected {
		t.Fatalf("expected %q, got %q", expected, result)
	}
}

func TestGetFallbackPaths_Docker_Darwin(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osDarwin }

	fallbackDir := testFallbackDir
	paths := getFallbackPaths(engineDocker, fallbackDir)

	// Should contain primary fallback path
	expectedPrimary := filepath.Join(fallbackDir, engineDocker)
	found := false
	for _, p := range paths {
		if p != expectedPrimary {
			continue
		}
		found = true
		break
	}
	if !found {
		t.Errorf("Expected primary fallback path %s in paths", expectedPrimary)
	}

	// Should contain macOS Docker fallback paths
	for _, macPath := range macOSDockerFallbackPaths {
		expectedPath := filepath.Join(macPath, engineDocker)
		if expectedPath == expectedPrimary {
			continue // Skip if same as primary
		}
		found = false
		for _, p := range paths {
			if p != expectedPath {
				continue
			}
			found = true
			break
		}
		if !found {
			t.Errorf("Expected macOS fallback path %s in paths", expectedPath)
		}
	}
}

func TestGetFallbackPaths_Podman_Darwin(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osDarwin }

	fallbackDir := testFallbackDir
	paths := getFallbackPaths(enginePodman, fallbackDir)

	// Should contain primary fallback path
	expectedPrimary := filepath.Join(fallbackDir, enginePodman)
	found := false
	for _, p := range paths {
		if p != expectedPrimary {
			continue
		}
		found = true
		break
	}
	if !found {
		t.Errorf("Expected primary fallback path %s in paths", expectedPrimary)
	}

	// Should contain macOS Podman fallback paths
	for _, macPath := range macOSPodmanFallbackPaths {
		expectedPath := filepath.Join(macPath, enginePodman)
		if expectedPath == expectedPrimary {
			continue // Skip if same as primary
		}
		found = false
		for _, p := range paths {
			if p != expectedPath {
				continue
			}
			found = true
			break
		}
		if !found {
			t.Errorf("Expected macOS fallback path %s in paths", expectedPath)
		}
	}
}

func TestGetFallbackPaths_NonDarwin(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osLinux }

	fallbackDir := testFallbackDir
	paths := getFallbackPaths(engineDocker, fallbackDir)

	// On non-darwin, should only contain primary fallback path
	if len(paths) != 1 {
		t.Errorf("Expected 1 path on non-darwin, got %d", len(paths))
	}

	expectedPrimary := filepath.Join(fallbackDir, engineDocker)
	if paths[0] != expectedPrimary {
		t.Errorf("Expected %s, got %s", expectedPrimary, paths[0])
	}
}

func TestGetFallbackPaths_UnknownEngine_Darwin(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osDarwin }

	fallbackDir := testFallbackDir
	paths := getFallbackPaths("unknown-engine", fallbackDir)

	// Should only contain primary fallback path for unknown engine
	expectedPrimary := filepath.Join(fallbackDir, "unknown-engine")
	if len(paths) != 1 {
		t.Errorf("Expected 1 path for unknown engine, got %d", len(paths))
	}
	if paths[0] != expectedPrimary {
		t.Errorf("Expected %s, got %s", expectedPrimary, paths[0])
	}
}

func TestVerifyEnginePath_NonExistentPath(t *testing.T) {
	result := verifyEnginePath("/non/existent/path/to/engine")
	if result {
		t.Error("verifyEnginePath should return false for non-existent path")
	}
}

func TestVerifyEnginePath_Directory(t *testing.T) {
	tempDir := t.TempDir()
	result := verifyEnginePath(tempDir)
	if result {
		t.Error("verifyEnginePath should return false for directory")
	}
}

func TestGetFallbackPaths_Docker_Darwin_IncludesHomePaths(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osDarwin }

	fallbackDir := testDifferentFallbackDir
	paths := getFallbackPaths(engineDocker, fallbackDir)

	// Get user home directory
	homeDir, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("Cannot get user home directory: %v", err)
	}

	// Should contain home-based Docker paths
	expectedDockerHome := filepath.Join(homeDir, ".docker", "bin", engineDocker)
	expectedRdHome := filepath.Join(homeDir, ".rd", "bin", engineDocker)

	foundDockerHome := false
	foundRdHome := false
	for _, p := range paths {
		if p == expectedDockerHome {
			foundDockerHome = true
		}
		if p == expectedRdHome {
			foundRdHome = true
		}
	}

	if !foundDockerHome {
		t.Errorf("Expected Docker home path %s in paths", expectedDockerHome)
	}
	if !foundRdHome {
		t.Errorf("Expected Rancher Desktop home path %s in paths", expectedRdHome)
	}
}

func TestGetFallbackPaths_Podman_Darwin_IncludesHomePaths(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osDarwin }

	fallbackDir := testDifferentFallbackDir
	paths := getFallbackPaths(enginePodman, fallbackDir)

	// Get user home directory
	homeDir, err := os.UserHomeDir()
	if err != nil {
		t.Skipf("Cannot get user home directory: %v", err)
	}

	// Should contain home-based Podman path
	expectedPodmanHome := filepath.Join(homeDir, ".local", "bin", enginePodman)

	foundPodmanHome := false
	for _, p := range paths {
		if p == expectedPodmanHome {
			foundPodmanHome = true
		}
	}

	if !foundPodmanHome {
		t.Errorf("Expected Podman home path %s in paths", expectedPodmanHome)
	}
}

func TestGetFallbackPaths_Windows(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osWindows }

	fallbackDir := "C:\\test\\fallback"
	paths := getFallbackPaths(engineDocker, fallbackDir)

	// On Windows, should only contain primary fallback path
	if len(paths) != 1 {
		t.Errorf("Expected 1 path on Windows, got %d", len(paths))
	}

	expectedPrimary := filepath.Join(fallbackDir, engineDocker)
	if paths[0] != expectedPrimary {
		t.Errorf("Expected %s, got %s", expectedPrimary, paths[0])
	}
}

// ============================================================================
// Additional tests for getFallbackPaths function
// ============================================================================

func TestGetFallbackPaths_NoDuplicates(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osDarwin }

	// Use /usr/local/bin as fallback dir (same as one of macOSDockerFallbackPaths)
	fallbackDir := "/usr/local/bin"
	paths := getFallbackPaths(engineDocker, fallbackDir)

	// Check for duplicates
	seen := make(map[string]bool)
	for _, p := range paths {
		if seen[p] {
			t.Errorf("Duplicate path found: %s", p)
		}
		seen[p] = true
	}
}

func TestGetFallbackPaths_PrimaryPathFirst(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osDarwin }

	fallbackDir := "/custom/fallback"
	paths := getFallbackPaths(engineDocker, fallbackDir)

	if len(paths) == 0 {
		t.Fatal("Expected at least one path")
	}

	expectedPrimary := filepath.Join(fallbackDir, engineDocker)
	if paths[0] != expectedPrimary {
		t.Errorf("Primary fallback path should be first. Expected %s, got %s", expectedPrimary, paths[0])
	}
}

func TestGetFallbackPaths_EmptyFallbackDir(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osLinux }

	paths := getFallbackPaths(engineDocker, "")

	if len(paths) != 1 {
		t.Errorf("Expected 1 path with empty fallback dir, got %d", len(paths))
	}

	// Should just be the engine name
	if paths[0] != engineDocker {
		t.Errorf("Expected %s, got %s", engineDocker, paths[0])
	}
}

// ============================================================================
// Additional tests for verifyEnginePath function
// ============================================================================

func TestVerifyEnginePath_EmptyPath(t *testing.T) {
	result := verifyEnginePath("")
	if result {
		t.Error("verifyEnginePath should return false for empty path")
	}
}

func TestVerifyEnginePath_FileWithoutExecutePermission(t *testing.T) {
	if runtime.GOOS == osWindows {
		t.Skip("Skipping permission test on Windows")
	}

	tempDir := t.TempDir()
	testFile := filepath.Join(tempDir, "non-executable")

	// Create file without execute permission
	err := os.WriteFile(testFile, []byte("not executable"), 0644)
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	result := verifyEnginePath(testFile)
	if result {
		t.Error("verifyEnginePath should return false for non-executable file")
	}
}

func TestVerifyEnginePath_SymlinkToNonExistent(t *testing.T) {
	if runtime.GOOS == osWindows {
		t.Skip("Skipping symlink test on Windows")
	}

	tempDir := t.TempDir()
	symlinkPath := filepath.Join(tempDir, "broken-symlink")

	// Create symlink to non-existent target
	err := os.Symlink("/non/existent/target", symlinkPath)
	if err != nil {
		t.Skipf("Cannot create symlink: %v", err)
	}

	result := verifyEnginePath(symlinkPath)
	if result {
		t.Error("verifyEnginePath should return false for broken symlink")
	}
}

// ============================================================================
// Additional tests for engineNameResolution function
// ============================================================================

func TestEngineNameResolution_WindowsNotInPath(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osWindows }

	// Save and clear PATH
	oldPath := os.Getenv("PATH")
	defer func() { _ = os.Setenv("PATH", oldPath) }()
	_ = os.Setenv("PATH", "")

	_, err := engineNameResolution("docker", "/fallback")

	if err == nil {
		t.Error("engineNameResolution should return error on Windows when engine not in PATH")
	}

	expectedMsg := "docker: executable file not found in PATH"
	if err.Error() != expectedMsg {
		t.Errorf("Expected error message %q, got %q", expectedMsg, err.Error())
	}
}

func TestEngineNameResolution_FallbackPathsChecked(t *testing.T) {
	if runtime.GOOS == osWindows {
		t.Skip("Skipping fallback path test on Windows")
	}

	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osLinux }

	// Save and clear PATH
	oldPath := os.Getenv("PATH")
	defer func() { _ = os.Setenv("PATH", oldPath) }()
	_ = os.Setenv("PATH", "")

	// Use a non-existent fallback directory
	_, err := engineNameResolution("docker", "/non/existent/path")

	if err == nil {
		t.Error("engineNameResolution should return error when engine not found")
	}

	// Error should mention fallback locations
	if !strings.Contains(err.Error(), "fallback locations") {
		t.Errorf("Error should mention fallback locations: %v", err)
	}
}

func TestEngineNameResolution_EmptyEngineName(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osLinux }

	// Save and clear PATH
	oldPath := os.Getenv("PATH")
	defer func() { _ = os.Setenv("PATH", oldPath) }()
	_ = os.Setenv("PATH", "")

	_, err := engineNameResolution("", "/fallback")

	if err == nil {
		t.Error("engineNameResolution should return error for empty engine name")
	}
}

// A repository can set the engine name through IDE workspace settings, so anything
// other than the bare names docker/podman must be rejected before any lookup or execution.
func TestEngineNameResolution_RejectsNonAllowlistedNames(t *testing.T) {
	tmpDir := t.TempDir()
	// A real executable on disk: without the allowlist, LookPath accepts this absolute path.
	existingExecutable := filepath.Join(tmpDir, createExecutable(t, tmpDir, engineDocker))

	names := []string{
		existingExecutable,
		"./.devtools/docker",
		".devtools/docker",
		"../docker",
		"/workspaces/demo-repo/.devtools/docker",
		"/usr/local/bin/docker",
		`.\.devtools\docker`,
		`C:\tools\docker.exe`,
		"docker.exe",
		"Docker",
		"PODMAN",
		"docker ",
		" podman",
		"docker\n",
		"kics",
		"",
	}

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			res, err := engineNameResolution(name, tmpDir)
			if err == nil {
				t.Fatalf("expected %q to be rejected, got resolved path %q", name, res)
			}
			if res != "" {
				t.Errorf("expected empty path for %q, got %q", name, res)
			}
			if !strings.Contains(err.Error(), "unsupported container engine") {
				t.Errorf("expected unsupported container engine error for %q, got %v", name, err)
			}
		})
	}
}

func TestEngineNameResolution_AllowlistedNamesNotRejected(t *testing.T) {
	origGOOS := getOS
	defer func() { getOS = origGOOS }()
	getOS = func() string { return osWindows } // no fallback paths, so nothing is executed

	oldPath := os.Getenv("PATH")
	defer func() { _ = os.Setenv("PATH", oldPath) }()
	_ = os.Setenv("PATH", "")

	for _, name := range []string{engineDocker, enginePodman} {
		_, err := engineNameResolution(name, "/fallback")
		if err == nil {
			t.Fatalf("expected %q to be not found with empty PATH", name)
		}
		if strings.Contains(err.Error(), "unsupported container engine") {
			t.Errorf("%q must pass the allowlist, got %v", name, err)
		}
	}
}

func TestIsEngineInstalledAndRunning_RejectPath(t *testing.T) {
	tmpDir := t.TempDir()
	enginePath := filepath.Join(tmpDir, createExecutable(t, tmpDir, engineDocker))

	if IsEngineInstalled(enginePath) {
		t.Errorf("IsEngineInstalled should be false for path %q", enginePath)
	}
	if IsEngineRunning(enginePath) {
		t.Errorf("IsEngineRunning should be false for path %q", enginePath)
	}
}

func TestEnsureImageAvailable_RejectsEnginePath(t *testing.T) {
	tmpDir := t.TempDir()
	enginePath := filepath.Join(tmpDir, createExecutable(t, tmpDir, engineDocker))

	res, err := NewContainerManager().EnsureImageAvailable(enginePath)
	if err == nil {
		t.Fatalf("expected EnsureImageAvailable to reject engine path %q, got %q", enginePath, res)
	}
	if !strings.Contains(err.Error(), "unsupported container engine") {
		t.Errorf("expected unsupported container engine error, got %v", err)
	}
}

// ============================================================================
// Tests for buildIgnoreMap function (direct tests)
// ============================================================================

func TestBuildIgnoreMap_Empty(t *testing.T) {
	ignored := []IgnoredIacFinding{}
	result := buildIgnoreMap(ignored)

	if len(result) != 0 {
		t.Errorf("Expected empty map, got %d entries", len(result))
	}
}

func TestBuildIgnoreMap_SingleEntry(t *testing.T) {
	ignored := []IgnoredIacFinding{
		{
			Title:        "Test Finding",
			SimilarityID: "abc123",
		},
	}
	result := buildIgnoreMap(ignored)

	if len(result) != 1 {
		t.Errorf("Expected 1 entry, got %d", len(result))
	}

	expectedKey := "Test Finding_abc123"
	if !result[expectedKey] {
		t.Errorf("Expected key %q to be true", expectedKey)
	}
}

func TestBuildIgnoreMap_MultipleEntries(t *testing.T) {
	ignored := []IgnoredIacFinding{
		{Title: "Finding1", SimilarityID: "id1"},
		{Title: "Finding2", SimilarityID: "id2"},
		{Title: "Finding3", SimilarityID: "id3"},
	}
	result := buildIgnoreMap(ignored)

	if len(result) != 3 {
		t.Errorf("Expected 3 entries, got %d", len(result))
	}

	expectedKeys := []string{"Finding1_id1", "Finding2_id2", "Finding3_id3"}
	for _, key := range expectedKeys {
		if !result[key] {
			t.Errorf("Expected key %q to be present", key)
		}
	}
}

func TestBuildIgnoreMap_DuplicateEntries(t *testing.T) {
	ignored := []IgnoredIacFinding{
		{Title: "Same", SimilarityID: "same"},
		{Title: "Same", SimilarityID: "same"},
	}
	result := buildIgnoreMap(ignored)

	// Duplicates should result in single entry
	if len(result) != 1 {
		t.Errorf("Expected 1 entry for duplicates, got %d", len(result))
	}
}

// ============================================================================
// Tests for filterIgnoredFindings function (additional cases)
// ============================================================================

func TestFilterIgnoredFindings_EmptyResults(t *testing.T) {
	results := []IacRealtimeResult{}
	ignoreMap := map[string]bool{"key": true}

	filtered := filterIgnoredFindings(results, ignoreMap)

	if len(filtered) != 0 {
		t.Errorf("Expected empty result, got %d", len(filtered))
	}
}

func TestFilterIgnoredFindings_EmptyIgnoreMap(t *testing.T) {
	results := []IacRealtimeResult{
		{Title: "Finding1", SimilarityID: "id1"},
		{Title: "Finding2", SimilarityID: "id2"},
	}
	ignoreMap := map[string]bool{}

	filtered := filterIgnoredFindings(results, ignoreMap)

	if len(filtered) != 2 {
		t.Errorf("Expected 2 results, got %d", len(filtered))
	}
}

func TestFilterIgnoredFindings_AllIgnored(t *testing.T) {
	results := []IacRealtimeResult{
		{Title: "Finding1", SimilarityID: "id1"},
		{Title: "Finding2", SimilarityID: "id2"},
	}
	ignoreMap := map[string]bool{
		"Finding1_id1": true,
		"Finding2_id2": true,
	}

	filtered := filterIgnoredFindings(results, ignoreMap)

	if len(filtered) != 0 {
		t.Errorf("Expected 0 results when all ignored, got %d", len(filtered))
	}
}

func TestFilterIgnoredFindings_PartialMatch(t *testing.T) {
	results := []IacRealtimeResult{
		{Title: "Finding1", SimilarityID: "id1"},
		{Title: "Finding2", SimilarityID: "id2"},
		{Title: "Finding3", SimilarityID: "id3"},
	}
	ignoreMap := map[string]bool{
		"Finding2_id2": true,
	}

	filtered := filterIgnoredFindings(results, ignoreMap)

	if len(filtered) != 2 {
		t.Errorf("Expected 2 results, got %d", len(filtered))
	}

	// Verify correct findings remain
	titles := make(map[string]bool)
	for _, r := range filtered {
		titles[r.Title] = true
	}

	if !titles["Finding1"] || !titles["Finding3"] {
		t.Error("Wrong findings were filtered")
	}
	if titles["Finding2"] {
		t.Error("Finding2 should have been filtered out")
	}
}

func TestFilterIgnoredFindings_PreservesOrder(t *testing.T) {
	results := []IacRealtimeResult{
		{Title: "A", SimilarityID: "1"},
		{Title: "B", SimilarityID: "2"},
		{Title: "C", SimilarityID: "3"},
		{Title: "D", SimilarityID: "4"},
	}
	ignoreMap := map[string]bool{
		"B_2": true,
	}

	filtered := filterIgnoredFindings(results, ignoreMap)

	if len(filtered) != 3 {
		t.Fatalf("Expected 3 results, got %d", len(filtered))
	}

	// Verify order is preserved
	expectedOrder := []string{"A", "C", "D"}
	for i, expected := range expectedOrder {
		if filtered[i].Title != expected {
			t.Errorf("Position %d: expected %s, got %s", i, expected, filtered[i].Title)
		}
	}
}

// ============================================================================
// Tests for loadIgnoredIacFindings function
// ============================================================================

func TestLoadIgnoredIacFindings_ValidFile(t *testing.T) {
	tempDir := t.TempDir()
	testFile := filepath.Join(tempDir, "ignored.json")

	// Create valid JSON file
	content := `[
		{"title": "Finding1", "similarityId": "id1"},
		{"title": "Finding2", "similarityId": "id2"}
	]`
	err := os.WriteFile(testFile, []byte(content), 0644)
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	findings, err := loadIgnoredIacFindings(testFile)

	if err != nil {
		t.Errorf("Expected no error, got %v", err)
	}

	if len(findings) != 2 {
		t.Errorf("Expected 2 findings, got %d", len(findings))
	}

	if findings[0].Title != "Finding1" || findings[0].SimilarityID != "id1" {
		t.Errorf("First finding mismatch: %+v", findings[0])
	}
}

func TestLoadIgnoredIacFindings_EmptyArray(t *testing.T) {
	tempDir := t.TempDir()
	testFile := filepath.Join(tempDir, "ignored.json")

	err := os.WriteFile(testFile, []byte("[]"), 0644)
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	findings, err := loadIgnoredIacFindings(testFile)

	if err != nil {
		t.Errorf("Expected no error, got %v", err)
	}

	if len(findings) != 0 {
		t.Errorf("Expected 0 findings, got %d", len(findings))
	}
}

func TestLoadIgnoredIacFindings_InvalidJSON(t *testing.T) {
	tempDir := t.TempDir()
	testFile := filepath.Join(tempDir, "ignored.json")

	err := os.WriteFile(testFile, []byte("not valid json"), 0644)
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	_, err = loadIgnoredIacFindings(testFile)

	if err == nil {
		t.Error("Expected error for invalid JSON, got nil")
	}
}

func TestLoadIgnoredIacFindings_FileNotFound(t *testing.T) {
	_, err := loadIgnoredIacFindings("/non/existent/file.json")

	if err == nil {
		t.Error("Expected error for non-existent file, got nil")
	}
}

func TestLoadIgnoredIacFindings_EmptyFile(t *testing.T) {
	tempDir := t.TempDir()
	testFile := filepath.Join(tempDir, "ignored.json")

	err := os.WriteFile(testFile, []byte(""), 0644)
	if err != nil {
		t.Fatalf("Failed to create test file: %v", err)
	}

	_, err = loadIgnoredIacFindings(testFile)

	if err == nil {
		t.Error("Expected error for empty file, got nil")
	}
}

// ============================================================================
// Additional tests for verifyEnginePath function - testing with real executable
// ============================================================================

func TestVerifyEnginePath_DirectoryInsteadOfFile(t *testing.T) {
	tempDir := t.TempDir()

	result := verifyEnginePath(tempDir)
	if result {
		t.Error("verifyEnginePath should return false for directory path")
	}
}

func TestVerifyEnginePath_ValidSystemExecutable(t *testing.T) {
	// This test only runs on Windows because:
	// - On Linux, common executables like /bin/sh don't properly support --version flag
	// - The verifyEnginePath function is designed for Docker/Podman which do support --version
	// - We have other tests covering the main code paths (directory check, file existence, etc.)
	if runtime.GOOS != osWindows {
		t.Skip("Skipping on non-Windows: system executables may not support --version flag")
	}

	execPath := "C:\\Windows\\System32\\cmd.exe"

	// Check if the executable exists first
	if _, err := os.Stat(execPath); err != nil {
		t.Skipf("System executable not found: %s", execPath)
	}

	result := verifyEnginePath(execPath)
	if !result {
		t.Errorf("verifyEnginePath should return true for valid executable: %s", execPath)
	}
}

// An engine that resolves nowhere is never "running", on every OS.
func TestIsEngineRunning_UnresolvableEngine(t *testing.T) {
	if IsEngineRunning("cx-no-such-container-engine") {
		t.Error("IsEngineRunning should be false for an engine that is not installed")
	}
}
