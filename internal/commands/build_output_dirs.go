package commands

import (
	"os"
	"path"
	"strings"

	commonParams "github.com/checkmarx/ast-cli/internal/params"
)

// isBuildOutputDir reports whether the directory called name, located in parentDir, is a build output directory
// that must be left out of the scan zip. See commonParams.BuildOutputDirs for the rules.
func isBuildOutputDir(parentDir, name string) bool {
	key := strings.ToLower(name)

	// The two-value read matters: a missing key and a nil value ("always exclude") both read as nil.
	markers, found := commonParams.BuildOutputDirs[key]
	if found {
		if len(markers) == 0 {
			return true
		}
		return dirContainsAny(parentDir, markers)
	}

	for _, pattern := range commonParams.BuildOutputDirGlobs {
		if matched, _ := path.Match(pattern, key); matched {
			return true
		}
	}
	return false
}

// dirContainsAny reports whether dir holds a file whose name matches any of the patterns (case-insensitive).
func dirContainsAny(dir string, patterns []string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		fileName := strings.ToLower(entry.Name())
		for _, pattern := range patterns {
			if matched, _ := path.Match(strings.ToLower(pattern), fileName); matched {
				return true
			}
		}
	}
	return false
}
