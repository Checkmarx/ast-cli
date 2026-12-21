//go:build !integration

package commands

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/checkmarx/ast-cli/internal/filtering"
	commonParams "github.com/checkmarx/ast-cli/internal/params"
	"gotest.tools/assert"
)

func TestIsBuildOutputDirGatedByMarker(t *testing.T) {
	tests := []struct {
		name    string
		dirName string
		marker  string // file created in the parent directory; empty = no marker
		want    bool
	}{
		{"maven target", "target", "pom.xml", true},
		{"cargo target", "target", "Cargo.toml", true},
		{"sbt target", "target", "build.sbt", true},
		{"target without marker", "target", "", false},
		{"target with unrelated file", "target", "README.md", false},
		{"gradle build", "build", "build.gradle", true},
		{"gradle kts build", "build", "build.gradle.kts", true},
		{"npm build", "build", "package.json", true},
		{"python build", "build", "setup.py", true},
		{"dart build", "build", "pubspec.yaml", true},
		{"cmake build", "build", "CMakeLists.txt", true},
		{"build without marker", "build", "", false},
		{"npm dist", "dist", "package.json", true},
		{"angular dist", "dist", "angular.json", true},
		{"python dist", "dist", "pyproject.toml", true},
		{"dist without marker", "dist", "", false},
		{"next out", "out", "package.json", true},
		{"out without marker", "out", "", false},
		{"dotnet bin csproj", "bin", testCsprojName, true},
		{"dotnet bin fsproj", "bin", "App.fsproj", true},
		{"dotnet obj vbproj", "obj", "App.vbproj", true},
		{"bin without marker", "bin", "", false},
		{"obj without marker", "obj", "", false},
		{"venv with requirements", "venv", "requirements.txt", true},
		{".venv with pyproject", ".venv", "pyproject.toml", true},
		{"venv without marker", "venv", "", false},
		{"swiftpm build", testSwiftBuildDir, "Package.swift", true},
		{".build without marker", testSwiftBuildDir, "", false},
		{"marker match is case-insensitive", "target", "POM.XML", true},
		{"dir name match is case-insensitive", "Target", "pom.xml", true},
		{"go project has no gated rule", "bin", "go.mod", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parent := t.TempDir()
			if tt.marker != "" {
				assert.NilError(t, os.WriteFile(filepath.Join(parent, tt.marker), []byte("x"), 0o600))
			}
			assert.Equal(t, isBuildOutputDir(parent+string(os.PathSeparator), tt.dirName), tt.want)
		})
	}
}

func TestIsBuildOutputDirAlwaysExcluded(t *testing.T) {
	parent := t.TempDir() // no marker files at all
	always := []string{
		".angular", "__pycache__", ".gradle", ".next", ".nuxt", ".dart_tool", ".tox", ".pytest_cache", ".mypy_cache",
		"DerivedData", "mypkg.egg-info", "cmake-build-debug", "cmake-build-release",
	}
	for _, name := range always {
		assert.Assert(t, isBuildOutputDir(parent, name), "%q should always be excluded", name)
	}
}

func TestIsBuildOutputDirKeepsOrdinaryDirs(t *testing.T) {
	parent := t.TempDir()
	for _, name := range []string{"src", "vendor", "Pods", "Carthage", "node_modules", "lib", "docs", "egg-info", "cmake"} {
		assert.Assert(t, !isBuildOutputDir(parent, name), "%q must not be treated as build output", name)
	}
}

func TestIsBuildOutputDirMissingParent(t *testing.T) {
	assert.Assert(t, !isBuildOutputDir(filepath.Join(t.TempDir(), "does-not-exist"), "target"))
}

func TestBuildOutputDirsKeysAreLowercase(t *testing.T) {
	for key := range commonParams.BuildOutputDirs {
		assert.Equal(t, key, strings.ToLower(key), "BuildOutputDirs keys must be lowercase")
	}
}

const (
	buildOutputTestSep = string(os.PathSeparator)
	testCsprojName     = "App.csproj"
	testSwiftBuildDir  = ".build"
)

func zipBuildOutputTree(t *testing.T, root string, excludeBuildOutput bool) []string {
	t.Helper()
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	err := addDirFiles(zw, "", root+buildOutputTestSep, commonParams.BaseExcludeFilters, commonParams.BaseIncludeFilters, true,
		filtering.NopMatcher{}, false, excludeBuildOutput)
	assert.NilError(t, err)
	assert.NilError(t, zw.Close())
	return zipEntryNames(t, out.Bytes())
}

func buildOutputTestTree(t *testing.T) string {
	t.Helper()
	return writeLinguistTree(t, []string{
		"Main.java",
		"pom.xml", "target/out.jar", // maven
		"src/build/Keep.java",                       // "build" without a marker next to it is real source
		testCsprojName, "bin/App.dll", "obj/x.json", // .NET
		"scripts/bin/run.py",                                              // "bin" without a .csproj is kept
		"web/package.json", "web/dist/main.js", "web/node_modules/dep.js", // npm
		"pkg/__pycache__/m.py", "pkg/lib.egg-info/PKG.xml", // python, always excluded
	})
}

func TestAddDirFilesExcludesBuildOutputDirs(t *testing.T) {
	got := zipBuildOutputTree(t, buildOutputTestTree(t), true)
	want := []string{testCsprojName, "Main.java", "pom.xml", "scripts/bin/run.py", "src/build/Keep.java", "web/package.json"}
	sort.Strings(want)
	assert.DeepEqual(t, got, want)
}

func TestAddDirFilesKeepsBuildOutputDirsWhenDisabled(t *testing.T) {
	got := zipBuildOutputTree(t, buildOutputTestTree(t), false)
	want := []string{
		testCsprojName, "Main.java", "bin/App.dll", "obj/x.json", "pkg/__pycache__/m.py", "pkg/lib.egg-info/PKG.xml", "pom.xml",
		"scripts/bin/run.py", "src/build/Keep.java", "target/out.jar", "web/dist/main.js", "web/package.json",
	}
	sort.Strings(want)
	assert.DeepEqual(t, got, want) // node_modules is still excluded by BaseExcludeFilters
}

func TestIsDirEmptyHonoursBuildOutputDirs(t *testing.T) {
	onlyBuildOutput := writeLinguistTree(t, []string{"pkg/__pycache__/m.py", "pkg/lib.egg-info/PKG.xml"})

	empty, err := isDirEmpty(onlyBuildOutput, commonParams.BaseExcludeFilters, commonParams.BaseIncludeFilters, true, filtering.NopMatcher{}, true)
	assert.NilError(t, err)
	assert.Assert(t, empty, "a tree holding only build output must count as empty, like the zip")

	empty, err = isDirEmpty(onlyBuildOutput, commonParams.BaseExcludeFilters, commonParams.BaseIncludeFilters, true, filtering.NopMatcher{}, false)
	assert.NilError(t, err)
	assert.Assert(t, !empty, "with build output exclusion disabled the files count as scannable")
}

func TestIsDirEmptyKeepsUnconfirmedBuildDirs(t *testing.T) {
	// "dist" has no package.json/angular.json/... next to it, so it is not build output.
	tree := writeLinguistTree(t, []string{"dist/main.js"})
	empty, err := isDirEmpty(tree, commonParams.BaseExcludeFilters, commonParams.BaseIncludeFilters, true, filtering.NopMatcher{}, true)
	assert.NilError(t, err)
	assert.Assert(t, !empty)
}

func TestCompressFolderExcludesBuildOutputUnlessSkipDefaultFilter(t *testing.T) {
	root := buildOutputTestTree(t)

	zipPath, err := compressFolder(root+buildOutputTestSep, "", "", "", filtering.NopMatcher{}, false, false, false, commonParams.BaseIncludeFilters)
	assert.NilError(t, err)
	t.Cleanup(func() { _ = os.Remove(zipPath) })
	data, err := os.ReadFile(zipPath)
	assert.NilError(t, err)
	names := strings.Join(zipEntryNames(t, data), ",")
	assert.Assert(t, !strings.Contains(names, "target/"), names)
	assert.Assert(t, !strings.Contains(names, "web/dist/"), names)
	assert.Assert(t, strings.Contains(names, "src/build/Keep.java"), names)

	// --skip-default-filter turns the build output rules off together with the other default filters.
	zipPath, err = compressFolder(root+buildOutputTestSep, "", "", "", filtering.NopMatcher{}, true, false, false, commonParams.BaseIncludeFilters)
	assert.NilError(t, err)
	t.Cleanup(func() { _ = os.Remove(zipPath) })
	data, err = os.ReadFile(zipPath)
	assert.NilError(t, err)
	names = strings.Join(zipEntryNames(t, data), ",")
	assert.Assert(t, strings.Contains(names, "target/out.jar"), names)
	assert.Assert(t, strings.Contains(names, "web/dist/main.js"), names)
}
