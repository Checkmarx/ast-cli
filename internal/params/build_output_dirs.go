package params

// dotnetProjectFiles are the project files that confirm "bin" and "obj" are .NET build output.
var dotnetProjectFiles = []string{csprojGlob, "*.fsproj", "*.vbproj"}

// csprojGlob is a constant because the literal already appears in the default filters of this package.
const csprojGlob = "*.csproj"

// BuildOutputDirs maps a lowercase directory name to the marker files that confirm it is a build output directory.
//
//   - A non-empty value gates the exclusion: the directory is excluded only when its parent directory contains at
//     least one of the marker files (glob patterns such as "*.csproj" are allowed). This protects directories whose
//     name is shared by several tools (build, dist, bin ...) and may hold real source in other projects.
//   - A nil value means "always exclude": the name is never source code.
//
// Go has no entry on purpose: it has no standard build output directory, "vendor" is dependency source and compiled
// binaries are already dropped by the default include filters.
// "node_modules" stays in BaseExcludeFilters.
var BuildOutputDirs = map[string][]string{
	// Maven, Rust (Cargo), sbt.
	"target": {"pom.xml", "Cargo.toml", "build.sbt"},
	// Gradle, npm/Yarn/pnpm, Python, Dart (pub), C/C++ (CMake).
	"build": {"build.gradle", "build.gradle.kts", "package.json", "setup.py", "pyproject.toml", "pubspec.yaml", "CMakeLists.txt"},
	// npm/Yarn/pnpm, Vite, Angular, Python.
	"dist": {"package.json", "angular.json", "setup.py", "pyproject.toml"},
	// npm (Next.js export), CMake.
	"out": {"package.json", "CMakeLists.txt"},
	// .NET (NuGet).
	"bin": dotnetProjectFiles,
	"obj": dotnetProjectFiles,
	// Python virtual environments.
	".venv": {"requirements.txt", "pyproject.toml", "setup.py"},
	"venv":  {"requirements.txt", "pyproject.toml", "setup.py"},
	// SwiftPM.
	".build": {"Package.swift"},

	// Always excluded.
	".angular":      nil, // Angular
	"__pycache__":   nil, // Python
	".gradle":       nil, // Gradle
	".next":         nil, // Next.js
	".nuxt":         nil, // Nuxt
	".dart_tool":    nil, // Dart / Flutter
	".tox":          nil, // Python
	".pytest_cache": nil, // Python
	".mypy_cache":   nil, // Python
	"deriveddata":   nil, // Swift / Objective-C (Xcode)
}

// BuildOutputDirGlobs are build output directory name patterns that cannot be map keys. They are always excluded.
var BuildOutputDirGlobs = []string{
	"*.egg-info",    // Python (setuptools)
	"cmake-build-*", // C/C++ (CMake / CLion)
}
