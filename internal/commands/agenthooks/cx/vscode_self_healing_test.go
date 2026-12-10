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

// CLAUDE_CODE_EXECPATH values as the Claude Code VS Code extension and a fork report them.
const (
	claudeExecVSCode = `C:\Users\u\.vscode\extensions\anthropic.claude-code-2.1.332-win32-x64\resources\native-binary\claude.exe`
	claudeExecCursor = `C:\Users\u\.cursor\extensions\anthropic.claude-code-2.1.332-win32-x64\resources\native-binary\claude.exe`
)

// useClaudeHost sets the environment Claude Code gives its hooks.
func useClaudeHost(t *testing.T, entrypoint, execPath string) {
	t.Helper()
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", entrypoint)
	t.Setenv("CLAUDE_CODE_EXECPATH", execPath)
}

func TestCxBeforeFileEdit_SelfHealingOff_Claude(t *testing.T) {
	const off = "cx_schema_version=1\ncx_self_healing_enabled=false\n"
	cases := []struct {
		name       string
		entrypoint string
		execPath   string
		ide        string
		wantBlock  bool
	}{
		{"VS Code + OFF allows without scanning", "claude-vscode", claudeExecVSCode, off, false},
		{"VS Code + ON scans", "claude-vscode", claudeExecVSCode, "cx_self_healing_enabled=true\n", true},
		{"VS Code + no IDE file allows (default OFF)", "claude-vscode", claudeExecVSCode, "", false},
		{"VS Code + unknown schema allows (default OFF)", "claude-vscode", claudeExecVSCode, "cx_schema_version=2\ncx_self_healing_enabled=true\n", false},
		{"terminal ignores the IDE file", "cli", claudeExecVSCode, off, true},
		{"no entrypoint ignores the IDE file", "", "", off, true},
		{"VS Code fork ignores the IDE file", "claude-vscode", claudeExecCursor, off, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetHookGlobals(t)
			useIDEConfig(t, tc.ide, "")
			useClaudeHost(t, tc.entrypoint, tc.execPath)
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
	useClaudeHost(t, "claude-vscode", claudeExecVSCode)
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
	const ideHigh = "cx_schema_version=1\ncx_severity_threshold=high\n"
	cases := []struct {
		name       string
		entrypoint string
		execPath   string
		ide        string
		wantKics   bool
		wantBelow  bool // is a Medium finding below the threshold
	}{
		{"VS Code follows the IDE scanner flag", "claude-vscode", claudeExecVSCode, ideKicsOff, false, true},
		{"VS Code defaults to high (Medium passes)", "claude-vscode", claudeExecVSCode, "cx_schema_version=1\n", true, true},
		{"VS Code honours the IDE threshold", "claude-vscode", claudeExecVSCode, ideHigh, true, true},
		{"terminal ignores the IDE file and uses its default (high)", "cli", claudeExecVSCode, ideKicsOff + "cx_severity_threshold=critical\n", true, true},
		{"VS Code fork ignores the IDE file and uses its default (high)", "claude-vscode", claudeExecCursor, ideHigh + "cx_kics_scanner_enabled=false\n", true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetHookGlobals(t)
			useIDEConfig(t, tc.ide, "")
			useClaudeHost(t, tc.entrypoint, tc.execPath)
			if got := scannerOn(agenthooks.AgentClaude, scannerconfig.KICS); got != tc.wantKics {
				t.Fatalf("scannerOn = %v, want %v", got, tc.wantKics)
			}
			if got := belowThreshold(agenthooks.AgentClaude, "Medium"); got != tc.wantBelow {
				t.Fatalf("belowThreshold = %v, want %v", got, tc.wantBelow)
			}
		})
	}
}

func TestSecretsGuardrail_RunsForClaudeInVSCode(t *testing.T) {
	// The secrets guardrail runs for Claude, in VS Code too (AST-196419); only Cursor, Gemini and Codex skip it.
	if !secretsApply(agenthooks.AgentClaude) {
		t.Fatal("secretsApply must be true for Claude")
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
