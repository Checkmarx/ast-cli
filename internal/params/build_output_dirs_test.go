package params

import (
	"path"
	"strings"
	"testing"

	"gotest.tools/assert"
)

// path.Match errors are ignored when the rules are applied, so a malformed pattern would silently never match.
func TestBuildOutputDirsPatternsAreValid(t *testing.T) {
	for dir, markers := range BuildOutputDirs {
		assert.Assert(t, dir != "", "empty directory name in BuildOutputDirs")
		assert.Equal(t, dir, strings.ToLower(dir), "BuildOutputDirs key %q must be lowercase", dir)
		for _, marker := range markers {
			_, err := path.Match(strings.ToLower(marker), "x")
			assert.NilError(t, err, "marker %q of %q is not a valid pattern", marker, dir)
		}
	}
	for _, glob := range BuildOutputDirGlobs {
		_, err := path.Match(glob, "x")
		assert.NilError(t, err, "glob %q is not a valid pattern", glob)
		assert.Equal(t, glob, strings.ToLower(glob), "glob %q must be lowercase", glob)
	}
}

func TestBuildOutputDirsHaveNoGoEntry(t *testing.T) {
	// Go has no standard build output directory and "vendor" is dependency source (see BuildOutputDirs).
	for _, name := range []string{"vendor", "go", "pods", "carthage", "node_modules"} {
		_, found := BuildOutputDirs[name]
		assert.Assert(t, !found, "%q must not be a build output rule", name)
	}
}
