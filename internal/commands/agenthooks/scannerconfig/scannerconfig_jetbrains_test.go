//go:build !integration

package scannerconfig

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hostenv"
)

// useHome points the user's home at a temp dir and writes the given files into ~/.checkmarx; an empty body
// means no file.
func useHome(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	cxDir := filepath.Join(dir, ".checkmarx")
	if err := os.MkdirAll(cxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if body == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(cxDir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestIDEPathFor_EachIDEHasItsOwnFile(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
	if got, want := IDEPathFor(hostenv.HostJetBrains), filepath.Join(dir, ".checkmarx", "cx-onboarding-jetbrains.properties"); got != want {
		t.Errorf("JetBrains path = %q, want %q", got, want)
	}
	if got, want := IDEPathFor(hostenv.HostVSCode), filepath.Join(dir, ".checkmarx", "cx-onboarding-ide.properties"); got != want {
		t.Errorf("VS Code path = %q, want %q", got, want)
	}
	if IDEPathFor(hostenv.HostVSCode) != IDEPath() || IDEPathFor(hostenv.HostJetBrains) != JetBrainsPath() {
		t.Error("IDEPathFor must agree with IDEPath and JetBrainsPath")
	}
	if IDEPathFor(hostenv.HostJetBrains) == IDEPathFor(hostenv.HostVSCode) {
		t.Error("the two IDE files must differ")
	}
}

func TestSelfHealingEnabledFor_JetBrainsIsOffByDefault(t *testing.T) {
	cases := []struct {
		name  string
		files map[string]string
		want  bool
	}{
		{"no file", nil, false},
		{"explicitly on", map[string]string{"cx-onboarding-jetbrains.properties": "cx_schema_version=1\ncx_self_healing_enabled=true\n"}, true},
		{"explicitly off", map[string]string{"cx-onboarding-jetbrains.properties": "cx_schema_version=1\ncx_self_healing_enabled=false\n"}, false},
		{"missing key", map[string]string{"cx-onboarding-jetbrains.properties": "cx_schema_version=1\n"}, false},
		{"unknown schema", map[string]string{"cx-onboarding-jetbrains.properties": "cx_schema_version=2\ncx_self_healing_enabled=true\n"}, false},
		{"the VS Code file does not turn JetBrains on", map[string]string{"cx-onboarding-ide.properties": "cx_self_healing_enabled=true\n"}, false},
		{"the terminal CLI file does not turn JetBrains on", map[string]string{"cx-onboarding.properties": "cx_self_healing_enabled=true\n"}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useHome(t, tc.files)
			if got := SelfHealingEnabledFor(hostenv.HostJetBrains); got != tc.want {
				t.Fatalf("SelfHealingEnabledFor(jetbrains) = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestSelfHealingEnabledFor_FilesDoNotCross(t *testing.T) {
	useHome(t, map[string]string{
		"cx-onboarding-jetbrains.properties": "cx_self_healing_enabled=true\n",
		"cx-onboarding-ide.properties":       "cx_self_healing_enabled=false\n",
	})
	if !SelfHealingEnabledFor(hostenv.HostJetBrains) || SelfHealingEnabledFor(hostenv.HostVSCode) || SelfHealingEnabled() {
		t.Error("each IDE must read only its own file")
	}
}

func TestIDEEnabledForAndThreshold_JetBrainsFollowsItsOwnFile(t *testing.T) {
	useHome(t, map[string]string{
		"cx-onboarding-jetbrains.properties": "cx_schema_version=1\ncx_self_healing_enabled=true\ncx_kics_scanner_enabled=false\ncx_severity_threshold=high\n",
		"cx-onboarding-ide.properties":       "cx_schema_version=1\ncx_severity_threshold=low\n",
		"cx-onboarding.properties":           "cx_severity_threshold=critical\ncx_asca_scanner_enabled=false\n",
	})
	if IDEEnabledFor(hostenv.HostJetBrains, KICS) {
		t.Error("the JetBrains file switches KICS off")
	}
	if !IDEEnabledFor(hostenv.HostJetBrains, ASCA) {
		t.Error("the JetBrains file does not switch ASCA off, and the terminal config must not apply to it")
	}
	if !IDEEnabledFor(hostenv.HostVSCode, KICS) {
		t.Error("the VS Code file is independent of the JetBrains file")
	}
	if got := IDEThresholdFor(hostenv.HostJetBrains, RankLow); got != 3 {
		t.Errorf("JetBrains threshold = %d, want 3 (high, the IDE's own setting)", got)
	}
	if got := IDEThresholdFor(hostenv.HostVSCode, RankLow); got != 1 {
		t.Errorf("VS Code threshold = %d, want 1 (low)", got)
	}
	if !IDEBelowThresholdFor(hostenv.HostJetBrains, "Medium", RankLow) || IDEBelowThresholdFor(hostenv.HostJetBrains, "High", RankLow) ||
		IDEBelowThresholdFor(hostenv.HostJetBrains, "Critical", RankLow) {
		t.Error("with a high threshold Medium is relaxed and High and Critical keep blocking")
	}
	if IDEBelowThresholdFor(hostenv.HostVSCode, "Medium", RankLow) {
		t.Error("VS Code threshold is low: nothing is relaxed")
	}
}

func TestIDEThresholdFor_JetBrainsMissingOrInvalidIsLow(t *testing.T) {
	for _, body := range []string{"", "cx_schema_version=1\n", "cx_severity_threshold=hihg\n", "cx_schema_version=2\ncx_severity_threshold=critical\n"} {
		useHome(t, map[string]string{"cx-onboarding-jetbrains.properties": body})
		if got := IDEThresholdFor(hostenv.HostJetBrains, RankLow); got != 1 {
			t.Errorf("%q: threshold = %d, want 1 (low)", body, got)
		}
	}
}

func TestIDEThresholdFor_JetBrainsAcceptsEveryIDELevel(t *testing.T) {
	// The IDE writes DevAssistSeverityThreshold's lower-cased name.
	for value, want := range map[string]int{"low": 1, "medium": 2, "high": 3, "critical": 4} {
		useHome(t, map[string]string{"cx-onboarding-jetbrains.properties": "cx_schema_version=1\ncx_severity_threshold=" + value + "\n"})
		if got := IDEThresholdFor(hostenv.HostJetBrains, RankLow); got != want {
			t.Errorf("%s: threshold = %d, want %d", value, got, want)
		}
	}
}
