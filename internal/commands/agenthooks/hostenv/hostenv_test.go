//go:build !integration

package hostenv

import (
	"testing"
)

// PLUGIN_ROOT values as the hosts set them (AST-186850 PoC; Windows paths, any user name).
const (
	rootVSCodeFromCLIInstall  = `C:\Users\u\AppData\Roaming\Code\agentPlugins\file-c-3A-Users-u-copilot-installed-plugins-cx-devassist-marketplace-cx-devassist\1a15407167c`
	rootVSCodeFromMarketplace = `C:\Users\u\AppData\Roaming\Code\agentPlugins\file-c-3A-Users-u-vscode-agent-plugins-marketplace-repositories-github-com-Checkmarx-cx-agentic-ai\1a1542d091b`
	rootCLI                   = `C:\Users\u\.copilot\installed-plugins\cx-devassist-marketplace\cx-devassist`
)

func useHost(t *testing.T, pluginRoot, integrationID string) {
	t.Helper()
	t.Setenv("PLUGIN_ROOT", pluginRoot)
	t.Setenv("GITHUB_COPILOT_INTEGRATION_ID", integrationID)
	t.Setenv(pluginHostEnv, "")
	useClaudeHost(t, "", "")
}

// useClaudeHost sets the environment Claude Code gives its hooks; empty values mean "not set".
func useClaudeHost(t *testing.T, entrypoint, execPath string) {
	t.Helper()
	t.Setenv(claudeEntrypointEnv, entrypoint)
	t.Setenv(claudeExecPathEnv, execPath)
}

// CLAUDE_CODE_EXECPATH values as the Claude Code VS Code extension reports them (read from a live session).
const (
	execVSCode          = `C:\Users\u\.vscode\extensions\anthropic.claude-code-2.1.332-win32-x64\resources\native-binary\claude.exe`
	execVSCodeInsiders  = "/home/u/.vscode-insiders/extensions/anthropic.claude-code-2.1.332-linux-x64/resources/native-binary/claude"
	execVSCodeMac       = "/Users/u/.vscode/extensions/anthropic.claude-code-2.1.332-darwin-arm64/resources/native-binary/claude"
	execCursor          = `C:\Users\u\.cursor\extensions\anthropic.claude-code-2.1.332-win32-x64\resources\native-binary\claude.exe`
	execWindsurf        = "/home/u/.windsurf/extensions/anthropic.claude-code-2.1.332-linux-x64/resources/native-binary/claude"
	execCustomExtDir    = "/opt/ext/anthropic.claude-code-2.1.332-linux-x64/resources/native-binary/claude"
	execAnotherExtOfVSC = `C:\Users\u\.vscode\extensions\someone.other-1.0.0\claude.exe`
)

func TestClaudeHost(t *testing.T) {
	cases := []struct {
		name, entrypoint, execPath, want string
	}{
		{"VS Code extension (Windows)", "claude-vscode", execVSCode, HostVSCode},
		{"VS Code Insiders extension (Linux)", "claude-vscode", execVSCodeInsiders, HostVSCode},
		{"VS Code extension (macOS)", "claude-vscode", execVSCodeMac, HostVSCode},
		{"entrypoint is trimmed and case-insensitive", " Claude-VSCode ", execVSCode, HostVSCode},
		{"Cursor is not VS Code", "claude-vscode", execCursor, HostOther},
		{"Windsurf is not VS Code", "claude-vscode", execWindsurf, HostOther},
		{"custom extensions folder is not VS Code", "claude-vscode", execCustomExtDir, HostOther},
		{"another extension in VS Code's folder is not Claude Code", "claude-vscode", execAnotherExtOfVSC, HostOther},
		{"no exec path", "claude-vscode", "", HostOther},
		{"terminal CLI", "cli", execVSCode, HostCLI},
		{"terminal CLI without a path", "cli", "", HostCLI},
		{"SDK entrypoint", "sdk-ts", execVSCode, HostCLI},
		{"desktop entrypoint", "claude-desktop", "", HostCLI},
		{"entrypoint not set", "", execVSCode, HostUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useClaudeHost(t, tc.entrypoint, tc.execPath)
			if got := ClaudeHost(); got != tc.want {
				t.Fatalf("ClaudeHost() = %q, want %q", got, tc.want)
			}
			if got, want := ClaudeInVSCode(), tc.want == HostVSCode; got != want {
				t.Fatalf("ClaudeInVSCode() = %v, want %v", got, want)
			}
		})
	}
}

func TestInVSCodeFor(t *testing.T) {
	cases := []struct {
		name, agent, pluginRoot, entrypoint, execPath string
		want                                          bool
	}{
		{"Copilot in VS Code", "Copilot", rootVSCodeFromMarketplace, "", "", true},
		{"Copilot in the terminal", "Copilot", rootCLI, "", "", false},
		{"Copilot ignores the Claude environment", "Copilot", rootCLI, "claude-vscode", execVSCode, false},
		{"Claude in VS Code", "Claude", "", "claude-vscode", execVSCode, true},
		{"Claude ignores Copilot's PLUGIN_ROOT", "Claude", rootVSCodeFromMarketplace, "cli", "", false},
		{"Claude in a fork", "Claude", "", "claude-vscode", execCursor, false},
		{"other agents are never in VS Code", "Cursor", rootVSCodeFromMarketplace, "claude-vscode", execVSCode, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useHost(t, tc.pluginRoot, "")
			useClaudeHost(t, tc.entrypoint, tc.execPath)
			if got := InVSCodeFor(tc.agent); got != tc.want {
				t.Fatalf("InVSCodeFor(%q) = %v, want %v", tc.agent, got, tc.want)
			}
		})
	}
}

func TestPluginHost(t *testing.T) {
	cases := []struct {
		name, root, integrationID, want string
	}{
		{"VS Code copy of a Copilot CLI install", rootVSCodeFromCLIInstall, "", HostVSCode},
		{"VS Code marketplace install", rootVSCodeFromMarketplace, "", HostVSCode},
		{"Linux VS Code", "/home/u/.config/Code/agentPlugins/x/1a", "", HostVSCode},
		{"macOS VS Code Insiders", "/Users/u/Library/Application Support/Code - Insiders/agentPlugins/x/1a", "", HostVSCode},
		{"terminal Copilot CLI", rootCLI, "", HostCLI},
		{"terminal path with the VS Code integration id", rootCLI, "vscode-chat", HostCLI},
		{"Windsurf copy is not VS Code", `C:\Users\u\AppData\Roaming\Windsurf\agentPlugins\x\1a`, "vscode-chat", HostOther},
		{"Cursor copy is not VS Code", "/Users/u/Library/Application Support/Cursor/agentPlugins/x/1a", "", HostOther},
		{"Kiro copy is not VS Code", "/home/u/.config/Kiro/agentPlugins/x/1a", "", HostOther},
		{"terminal path containing agentPlugins by chance", `C:\Users\agentPlugins\.copilot\installed-plugins\m\cx-devassist`, "", HostCLI},
		{"terminal path under an agentPlugins folder", `/home/u/agentPlugins/.copilot/installed-plugins/m/cx-devassist`, "", HostCLI},
		{"other plugin folder (JetBrains, Visual Studio, ...) is not VS Code", `D:\other\plugin`, "vscode-chat", HostOther},
		{"VS Code Copilot CLI session (integration id, no PLUGIN_ROOT)", "", "vscode-chat", HostVSCode},
		{"integration id with surrounding spaces", "", " vscode-chat ", HostVSCode},
		{"nothing set", "", "", HostUnknown},
		{"other integration id", "", "copilot-developer-cli", HostUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useHost(t, tc.root, tc.integrationID)
			if got := PluginHost(); got != tc.want {
				t.Fatalf("PluginHost() = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestPluginHostFromPlugin(t *testing.T) {
	cases := []struct {
		name, root, pluginHost, want string
	}{
		{"VS Code Copilot CLI session from the terminal's folder", rootCLI, "vscode", HostVSCode},
		{"plugin value is trimmed and case-insensitive", rootCLI, " VSCode ", HostVSCode},
		{"terminal Copilot CLI (plugin leaves it unset)", rootCLI, "", HostCLI},
		{"other plugin value is ignored", rootCLI, "cli", HostCLI},
		{"no PLUGIN_ROOT", "", "vscode", HostVSCode},
		{"VS Code copy stays VS Code", rootVSCodeFromCLIInstall, "", HostVSCode},
		{"VS Code fork is never VS Code", `C:\Users\u\AppData\Roaming\Windsurf\agentPlugins\x\1a`, "vscode", HostOther},
		{"other plugin folder is never VS Code", `D:\other\plugin`, "vscode", HostOther},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useHost(t, tc.root, "")
			t.Setenv(pluginHostEnv, tc.pluginHost)
			if got := PluginHost(); got != tc.want {
				t.Fatalf("PluginHost() = %q, want %q", got, tc.want)
			}
		})
	}
}

//nolint:goconst // test fixtures repeat values on purpose
func TestTelemetryAgent(t *testing.T) {
	cases := []struct {
		name, agent, root, want string
	}{
		{"terminal Copilot", copilotAgent, rootCLI, "Copilot-cli"},
		{"VS Code copy of a Copilot CLI install", copilotAgent, rootVSCodeFromCLIInstall, agentVSCode},
		{"VS Code marketplace install", copilotAgent, rootVSCodeFromMarketplace, agentVSCode},
		{"VS Code fork stays -cli", copilotAgent, `C:\Users\u\AppData\Roaming\Windsurf\agentPlugins\x\1a`, "Copilot-cli"},
		{"no host signal stays -cli", copilotAgent, "", "Copilot-cli"},
		{"other agents unchanged in VS Code", "Claude", rootVSCodeFromCLIInstall, "Claude-cli"},
		{"other agents unchanged", "Cursor", "", "Cursor-cli"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useHost(t, tc.root, "")
			if got := TelemetryAgent(tc.agent); got != tc.want {
				t.Fatalf("TelemetryAgent(%q) = %q, want %q", tc.agent, got, tc.want)
			}
		})
	}
}

func TestTelemetryAgentClaude(t *testing.T) {
	cases := []struct {
		name, agent, entrypoint, execPath, want string
	}{
		{"Claude in VS Code", "Claude", "claude-vscode", execVSCode, "Claude-VSCode"},
		{"Claude in VS Code Insiders", "Claude", "claude-vscode", execVSCodeInsiders, "Claude-VSCode"},
		{"Claude in the terminal", "Claude", "cli", execVSCode, "Claude-cli"},
		{"Claude in Cursor stays -cli", "Claude", "claude-vscode", execCursor, "Claude-cli"},
		{"Claude with no host signal stays -cli", "Claude", "", "", "Claude-cli"},
		{"Copilot unaffected by the Claude environment", "Copilot", "claude-vscode", execVSCode, "Copilot-cli"},
		{"other agents unaffected by the Claude environment", "Cursor", "claude-vscode", execVSCode, "Cursor-cli"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useHost(t, "", "")
			useClaudeHost(t, tc.entrypoint, tc.execPath)
			if got := TelemetryAgent(tc.agent); got != tc.want {
				t.Fatalf("TelemetryAgent(%q) = %q, want %q", tc.agent, got, tc.want)
			}
		})
	}
}
