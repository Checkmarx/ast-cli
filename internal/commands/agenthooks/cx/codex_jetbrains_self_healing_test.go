//go:build !integration

package cx

import (
	"testing"

	agenthooks "github.com/Checkmarx/ast-cx-hooks"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/scannerconfig"
)

const (
	codexJBChat     = "jetbrains-chat"
	codexJBTerminal = "jetbrains-terminal"
)

func TestCxBeforeFileEdit_SelfHealing_CodexJetBrains(t *testing.T) {
	cases := []struct {
		name       string
		pluginHost string
		files      map[string]string
		wantBlock  bool
	}{
		// OFF by default on both surfaces: only a valid file that turns it on keeps the scans running.
		{"chat + OFF allows without scanning", codexJBChat, map[string]string{jbFile: jbOff}, false},
		{"chat + ON scans", codexJBChat, map[string]string{jbFile: jbOn}, true},
		{"chat + no file allows (default OFF)", codexJBChat, nil, false},
		{"chat + file without the key allows (default OFF)", codexJBChat, map[string]string{jbFile: "cx_schema_version=1\n"}, false},
		{"chat + unknown schema allows (default OFF)", codexJBChat, map[string]string{jbFile: "cx_schema_version=2\ncx_self_healing_enabled=true\n"}, false},
		{"terminal + no file allows (default OFF)", codexJBTerminal, nil, false},
		{"terminal + file without the key allows (default OFF)", codexJBTerminal, map[string]string{jbFile: "cx_schema_version=1\n"}, false},
		{"terminal + unknown schema allows (default OFF)", codexJBTerminal, map[string]string{jbFile: "cx_schema_version=2\ncx_self_healing_enabled=true\n"}, false},
		{"terminal + OFF allows without scanning", codexJBTerminal, map[string]string{jbFile: jbOff}, false},
		{"terminal + ON scans", codexJBTerminal, map[string]string{jbFile: jbOn}, true},
		// Everything that is not a JetBrains host ignores the JetBrains file.
		{"standalone Codex ignores an OFF JetBrains file", "other", map[string]string{jbFile: jbOff}, true},
		{"Codex with no host signal ignores an OFF JetBrains file", "", map[string]string{jbFile: jbOff}, true},
		// The two IDE files are independent.
		{"a VS Code ON file does not turn the chat on", codexJBChat, map[string]string{vsFile: jbOn}, false},
		{"a VS Code ON file does not turn the terminal on", codexJBTerminal, map[string]string{vsFile: jbOn}, false},
		{"a VS Code OFF file does not turn a JetBrains ON terminal off", codexJBTerminal, map[string]string{vsFile: jbOff, jbFile: jbOn}, true},
		{"VS Code keeps reading its own file", "vscode", map[string]string{vsFile: jbOn, jbFile: jbOff}, true},
		{"a JetBrains ON file does not turn VS Code on", "vscode", map[string]string{jbFile: jbOn}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetHookGlobals(t)
			useOnboardingFiles(t, tc.files)
			useCodexHost(t, tc.pluginHost, "")
			kicsScanner = kicsFinding("HIGH")
			v := cxBeforeFileEdit(kicsEdit(agenthooks.AgentCodex))
			if v.Permit == tc.wantBlock {
				t.Fatalf("Permit=%v, wantBlock=%v", v.Permit, tc.wantBlock)
			}
		})
	}
}

func TestSelfHealingOff_CodexJetBrainsOnlyAffectsCodex(t *testing.T) {
	resetHookGlobals(t)
	useOnboardingFiles(t, map[string]string{jbFile: jbOff})
	useCodexHost(t, codexJBChat, "")
	if !selfHealingOff(agenthooks.AgentCodex, "pre-file-write") {
		t.Error("Codex in a JetBrains chat with the file OFF must stand down")
	}
	for _, other := range []agenthooks.AgentID{agenthooks.AgentClaude, agenthooks.AgentCopilotCLI, agenthooks.AgentCursor, agenthooks.AgentGemini} {
		if selfHealingOff(other, "pre-file-write") {
			t.Errorf("agent %v must ignore the Codex JetBrains host", other)
		}
	}
}

func TestScannerOnAndThreshold_CodexJetBrainsUsesTheJetBrainsFile(t *testing.T) {
	const jbKicsOffThresholdLow = "cx_schema_version=1\ncx_self_healing_enabled=true\ncx_kics_scanner_enabled=false\ncx_severity_threshold=low\n"
	resetHookGlobals(t)
	useOnboardingFiles(t, map[string]string{jbFile: jbKicsOffThresholdLow, vsFile: "cx_schema_version=1\ncx_severity_threshold=critical\n"})
	for _, host := range []string{codexJBChat, codexJBTerminal} {
		useCodexHost(t, host, "")
		if scannerOn(agenthooks.AgentCodex, scannerconfig.KICS) {
			t.Errorf("%s: the JetBrains file switches KICS off", host)
		}
		if !scannerOn(agenthooks.AgentCodex, scannerconfig.SCA) {
			t.Errorf("%s: a scanner the file does not switch off stays on", host)
		}
		if belowThreshold(agenthooks.AgentCodex, "Low") {
			t.Errorf("%s: the JetBrains threshold (low) lets a Low finding through to a block", host)
		}
	}
}

func TestBelowThreshold_CodexJetBrainsDefaultsToHigh(t *testing.T) {
	resetHookGlobals(t)
	useOnboardingFiles(t, map[string]string{jbFile: jbOn})
	for _, host := range []string{codexJBChat, codexJBTerminal} {
		useCodexHost(t, host, "")
		if !belowThreshold(agenthooks.AgentCodex, "Medium") || belowThreshold(agenthooks.AgentCodex, "High") {
			t.Errorf("%s: without cx_severity_threshold Codex defaults to high", host)
		}
	}
}
