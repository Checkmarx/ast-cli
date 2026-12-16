//go:build !integration

package cx

import (
	"os"
	"path/filepath"
	"testing"

	agenthooks "github.com/Checkmarx/ast-cx-hooks"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/scannerconfig"
)

// PLUGIN_ROOT values as the hosts set them (AST-186850 PoC; Windows paths, any user name).
const (
	rootVSCodeFromCLIInstall  = `C:\Users\u\AppData\Roaming\Code\agentPlugins\file-c-3A-Users-u-copilot-installed-plugins-cx-devassist-marketplace-cx-devassist\1a15407167c`
	rootVSCodeFromMarketplace = `C:\Users\u\AppData\Roaming\Code\agentPlugins\file-c-3A-Users-u-vscode-agent-plugins-marketplace-repositories-github-com-Checkmarx-cx-agentic-ai\1a1542d091b`
	rootCLI                   = `C:\Users\u\.copilot\installed-plugins\cx-devassist-marketplace\cx-devassist`
)

// useHost sets the hook environment the host would inject.
func useHost(t *testing.T, pluginRoot, integrationID string) {
	t.Helper()
	t.Setenv("PLUGIN_ROOT", pluginRoot)
	t.Setenv("GITHUB_COPILOT_INTEGRATION_ID", integrationID)
}

// useIDEConfig points the user's home at a temp dir holding ~/.checkmarx/cx-onboarding-ide.properties
// (and optionally cx-onboarding.properties); an empty body means no file at all.
func useIDEConfig(t *testing.T, ideBody, cliBody string) {
	t.Helper()
	dir := t.TempDir()
	t.Cleanup(setHomeDir(dir))
	cxDir := filepath.Join(dir, ".checkmarx")
	if err := os.MkdirAll(cxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{"cx-onboarding-ide.properties": ideBody, "cx-onboarding.properties": cliBody} {
		if body == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(cxDir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestCxBeforeFileEdit_SelfHealingOff(t *testing.T) {
	const secret = "ghp_self_healing_test_secret_value"
	const off = "cx_schema_version=1\ncx_self_healing_enabled=false\n"
	cases := []struct {
		name      string
		agent     agenthooks.AgentID
		root      string
		ide       string
		wantBlock bool
	}{
		{"VS Code + OFF allows without scanning", agenthooks.AgentCopilotCLI, rootVSCodeFromMarketplace, off, false},
		{"VS Code + ON scans", agenthooks.AgentCopilotCLI, rootVSCodeFromCLIInstall, "cx_self_healing_enabled=true\n", true},
		{"VS Code + no IDE file allows (default OFF)", agenthooks.AgentCopilotCLI, rootVSCodeFromCLIInstall, "", false},
		{"VS Code + unknown schema allows (default OFF)", agenthooks.AgentCopilotCLI, rootVSCodeFromCLIInstall, "cx_schema_version=2\ncx_self_healing_enabled=true\n", false},
		{"terminal ignores the IDE file", agenthooks.AgentCopilotCLI, rootCLI, off, true},
		{"other agents ignore it", agenthooks.AgentWindsurf, rootVSCodeFromCLIInstall, off, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetHookGlobals(t)
			useIDEConfig(t, tc.ide, "")
			useHost(t, tc.root, "")
			secretsScanner = stubSecretsScanner(secret)
			v := cxBeforeFileEdit(secretsEdit(secret, tc.agent))
			if v.Permit == tc.wantBlock {
				t.Fatalf("Permit=%v, wantBlock=%v", v.Permit, tc.wantBlock)
			}
		})
	}
}

// useClaudeHost sets the environment Claude Code gives its hooks.
func useClaudeHost(t *testing.T, entrypoint string) {
	t.Helper()
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", entrypoint)
}

func TestCxBeforeFileEdit_SelfHealingOff_Claude(t *testing.T) {
	const off = "cx_schema_version=1\ncx_self_healing_enabled=false\n"
	cases := []struct {
		name       string
		entrypoint string
		ide        string
		wantBlock  bool
	}{
		{"VS Code + OFF allows without scanning", "claude-vscode", off, false},
		{"VS Code + ON scans", "claude-vscode", "cx_self_healing_enabled=true\n", true},
		{"VS Code + no IDE file allows (default OFF)", "claude-vscode", "", false},
		{"VS Code + unknown schema allows (default OFF)", "claude-vscode", "cx_schema_version=2\ncx_self_healing_enabled=true\n", false},
		{"terminal ignores the IDE file", "cli", off, true},
		{"no entrypoint ignores the IDE file", "", off, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetHookGlobals(t)
			useIDEConfig(t, tc.ide, "")
			useClaudeHost(t, tc.entrypoint)
			kicsScanner = kicsFinding("HIGH")
			v := cxBeforeFileEdit(kicsEdit(agenthooks.AgentClaude))
			if v.Permit == tc.wantBlock {
				t.Fatalf("Permit=%v, wantBlock=%v", v.Permit, tc.wantBlock)
			}
		})
	}
}

func TestSelfHealingOff_ClaudeAndCopilotAreIndependent(t *testing.T) {
	const off = "cx_schema_version=1\ncx_self_healing_enabled=false\n"
	resetHookGlobals(t)
	useIDEConfig(t, off, "")
	// Claude says VS Code, Copilot says terminal: only Claude stands down.
	useClaudeHost(t, "claude-vscode")
	useHost(t, rootCLI, "")
	if !selfHealingOff(agenthooks.AgentClaude, "pre-file-write") {
		t.Error("Claude in VS Code with the file OFF must stand down")
	}
	if selfHealingOff(agenthooks.AgentCopilotCLI, "pre-file-write") {
		t.Error("Copilot in the terminal must ignore the file")
	}
	if selfHealingOff(agenthooks.AgentCursor, "pre-file-write") {
		t.Error("other agents must ignore the file")
	}
}

func TestScannerOnAndThreshold_ClaudeVSCodeUsesIDEFile(t *testing.T) {
	const ideKicsOff = "cx_schema_version=1\ncx_kics_scanner_enabled=false\n"
	const ideLow = "cx_schema_version=1\ncx_severity_threshold=low\n"
	cases := []struct {
		name       string
		entrypoint string
		ide        string
		wantKics   bool
		wantBelow  bool // is a Medium finding below the threshold
	}{
		{"VS Code follows the IDE scanner flag", "claude-vscode", ideKicsOff, false, true},
		{"VS Code defaults to high (Medium is below it)", "claude-vscode", "cx_schema_version=1\n", true, true},
		{"VS Code honours the IDE threshold", "claude-vscode", ideLow, true, false},
		{"terminal keeps scanning with everything on", "cli", ideKicsOff + "cx_severity_threshold=low\n", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetHookGlobals(t)
			useIDEConfig(t, tc.ide, "")
			useClaudeHost(t, tc.entrypoint)
			if got := scannerOn(agenthooks.AgentClaude, scannerconfig.KICS); got != tc.wantKics {
				t.Fatalf("scannerOn = %v, want %v", got, tc.wantKics)
			}
			if got := belowThreshold(agenthooks.AgentClaude, "Medium"); got != tc.wantBelow {
				t.Fatalf("belowThreshold = %v, want %v", got, tc.wantBelow)
			}
		})
	}
}

func TestScannerOn_VSCodeUsesIDEFile(t *testing.T) {
	const ideSecretsOff = "cx_schema_version=1\ncx_secret_scanner_enabled=false\n"
	const cliSecretsOff = "cx_secret_scanner_enabled=false\n"
	cases := []struct {
		name     string
		root     string
		ide, cli string
		want     bool
	}{
		{"VS Code follows the IDE file", rootVSCodeFromCLIInstall, ideSecretsOff, "", false},
		{"VS Code IDE file missing key is on, even if the terminal file is off", rootVSCodeFromCLIInstall, "cx_schema_version=1\n", cliSecretsOff, true},
		{"VS Code without a valid IDE file falls back to the terminal file", rootVSCodeFromCLIInstall, "", cliSecretsOff, false},
		{"terminal never reads the IDE file", rootCLI, ideSecretsOff, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useIDEConfig(t, tc.ide, tc.cli)
			useHost(t, tc.root, "")
			if got := scannerOn(agenthooks.AgentCopilotCLI, scannerconfig.Secrets); got != tc.want {
				t.Fatalf("scannerOn = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBelowThreshold_VSCodeDefaultsToHigh(t *testing.T) {
	const cliLow = "cx_severity_threshold=low\n"
	cases := []struct {
		name     string
		root     string
		ide, cli string
		want     bool
	}{
		{"VS Code without a threshold relaxes Medium (default high)", rootVSCodeFromCLIInstall, "cx_schema_version=1\n", "", true},
		{"VS Code without an IDE file relaxes Medium (default high)", rootVSCodeFromMarketplace, "", "", true},
		{"VS Code IDE file can still lower the threshold to low", rootVSCodeFromCLIInstall, "cx_schema_version=1\n" + cliLow, "", false},
		{"terminal file is ignored by VS Code even when it sets low", rootVSCodeFromCLIInstall, "cx_schema_version=1\n", cliLow, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useIDEConfig(t, tc.ide, tc.cli)
			useHost(t, tc.root, "")
			if got := belowThreshold(agenthooks.AgentCopilotCLI, "Medium"); got != tc.want {
				t.Fatalf("belowThreshold = %v, want %v", got, tc.want)
			}
		})
	}
}

// useCodexHost sets the signals a Codex hook can carry: the host the plugin passes in CX_CODEX_HOST and
// Codex's own originator variable. An empty value means "not set".
func useCodexHost(t *testing.T, pluginHost, originator string) {
	t.Helper()
	t.Setenv("CX_CODEX_HOST", pluginHost)
	t.Setenv("CODEX_INTERNAL_ORIGINATOR_OVERRIDE", originator)
}

func TestCxBeforeFileEdit_SelfHealingOff_Codex(t *testing.T) {
	const off = "cx_schema_version=1\ncx_self_healing_enabled=false\n"
	cases := []struct {
		name, pluginHost, originator, ide string
		wantBlock                         bool
	}{
		{"VS Code + OFF allows without scanning", "vscode", "", off, false},
		{"VS Code (originator only) + OFF allows", "", "codex_vscode", off, false},
		{"VS Code + ON scans", "vscode", "", "cx_self_healing_enabled=true\n", true},
		{"VS Code + no IDE file allows (default OFF)", "vscode", "", "", false},
		{"VS Code + unknown schema allows (default OFF)", "vscode", "", "cx_schema_version=2\ncx_self_healing_enabled=true\n", false},
		{"JetBrains ignores the IDE file", "jetbrains", "", off, true},
		{"terminal originator ignores the IDE file", "", "codex-tui", off, true},
		{"no host signal ignores the IDE file", "", "", off, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetHookGlobals(t)
			useIDEConfig(t, tc.ide, "")
			useCodexHost(t, tc.pluginHost, tc.originator)
			kicsScanner = kicsFinding("HIGH")
			v := cxBeforeFileEdit(kicsEdit(agenthooks.AgentCodex))
			if v.Permit == tc.wantBlock {
				t.Fatalf("Permit=%v, wantBlock=%v", v.Permit, tc.wantBlock)
			}
		})
	}
}

func TestScannerOnAndThreshold_CodexVSCodeUsesIDEFile(t *testing.T) {
	const ideKicsOff = "cx_schema_version=1\ncx_kics_scanner_enabled=false\n"
	const ideLow = "cx_schema_version=1\ncx_severity_threshold=low\n"
	const cliKicsOff = "cx_kics_scanner_enabled=false\n"

	// In VS Code the IDE file decides, and the terminal file is ignored.
	resetHookGlobals(t)
	useIDEConfig(t, ideKicsOff, "")
	useCodexHost(t, "vscode", "")
	if scannerOn(agenthooks.AgentCodex, scannerconfig.KICS) {
		t.Error("IDE file switches KICS off for Codex in VS Code")
	}
	resetHookGlobals(t)
	useIDEConfig(t, "cx_schema_version=1\n", cliKicsOff)
	useCodexHost(t, "vscode", "")
	if !scannerOn(agenthooks.AgentCodex, scannerconfig.KICS) {
		t.Error("terminal file must not apply to Codex in VS Code")
	}
	// The default threshold in VS Code is high: a medium finding is let through, a high one still blocks.
	if !belowThreshold(agenthooks.AgentCodex, "Medium") || belowThreshold(agenthooks.AgentCodex, "High") {
		t.Error("Codex in VS Code defaults to a high threshold")
	}
	resetHookGlobals(t)
	useIDEConfig(t, ideLow, "")
	useCodexHost(t, "vscode", "")
	if belowThreshold(agenthooks.AgentCodex, "Low") {
		t.Error("IDE file threshold=low filters nothing")
	}
	// Outside VS Code the IDE file is ignored: Codex follows the terminal file like every other agent.
	resetHookGlobals(t)
	useIDEConfig(t, ideLow, cliKicsOff)
	useCodexHost(t, "jetbrains", "")
	if scannerOn(agenthooks.AgentCodex, scannerconfig.KICS) {
		t.Error("terminal file switches KICS off for Codex outside VS Code")
	}
	if !belowThreshold(agenthooks.AgentCodex, "Low") {
		t.Error("IDE threshold=low must not apply outside VS Code; the high default filters Low")
	}
}
