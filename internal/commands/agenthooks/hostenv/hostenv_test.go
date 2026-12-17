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
	useClaudeHost(t, "")
	useCodexHost(t, "", "")
}

// useClaudeHost sets the environment Claude Code gives its hooks; an empty entrypoint means "not set".
func useClaudeHost(t *testing.T, entrypoint string) {
	t.Helper()
	t.Setenv(claudeEntrypointEnv, entrypoint)
}

func TestClaudeHost(t *testing.T) {
	cases := []struct {
		name, entrypoint, want string
	}{
		{"VS Code extension", "claude-vscode", HostVSCode},
		{"entrypoint is trimmed and case-insensitive", " Claude-VSCode ", HostVSCode},
		{"terminal CLI", "cli", HostCLI},
		{"SDK entrypoint", "sdk-ts", HostCLI},
		{"desktop entrypoint", "claude-desktop", HostCLI},
		{"entrypoint not set", "", HostUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useClaudeHost(t, tc.entrypoint)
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
		name, agent, pluginRoot, entrypoint string
		want                                bool
	}{
		{"Copilot in VS Code", "Copilot", rootVSCodeFromMarketplace, "", true},
		{"Copilot in the terminal", "Copilot", rootCLI, "", false},
		{"Copilot ignores the Claude environment", "Copilot", rootCLI, "claude-vscode", false},
		{"Claude in VS Code", "Claude", "", "claude-vscode", true},
		{"Claude ignores Copilot's PLUGIN_ROOT", "Claude", rootVSCodeFromMarketplace, "cli", false},
		{"other agents are never in VS Code", "Cursor", rootVSCodeFromMarketplace, "claude-vscode", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useHost(t, tc.pluginRoot, "")
			useClaudeHost(t, tc.entrypoint)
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
		name, agent, entrypoint, want string
	}{
		{"Claude in VS Code", "Claude", "claude-vscode", "Claude-VSCode"},
		{"Claude in the terminal", "Claude", "cli", "Claude-cli"},
		{"Claude with no host signal stays -cli", "Claude", "", "Claude-cli"},
		{"Copilot unaffected by the Claude environment", "Copilot", "claude-vscode", "Copilot-cli"},
		{"other agents unaffected by the Claude environment", "Cursor", "claude-vscode", "Cursor-cli"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useHost(t, "", "")
			useClaudeHost(t, tc.entrypoint)
			if got := TelemetryAgent(tc.agent); got != tc.want {
				t.Fatalf("TelemetryAgent(%q) = %q, want %q", tc.agent, got, tc.want)
			}
		})
	}
}

// useCodexHost sets the two signals a Codex hook can carry; an empty value means "not set".
func useCodexHost(t *testing.T, pluginHost, originator string) {
	t.Helper()
	t.Setenv(codexHostEnv, pluginHost)
	t.Setenv(codexOriginatorEnv, originator)
}

func TestCodexHost(t *testing.T) {
	cases := []struct {
		name, pluginHost, originator, want string
	}{
		{"nothing set is unknown", "", "", HostUnknown},
		{"plugin says vscode", "vscode", "", HostVSCode},
		{"plugin value is trimmed and case-insensitive", " VSCode ", "", HostVSCode},
		{"plugin says jetbrains: not VS Code", "jetbrains", "", HostCLI},
		{"plugin says cli: not VS Code", "cli", "", HostCLI},
		{"plugin wins over the originator variable", "cli", "codex_vscode", HostCLI},
		{"originator variable codex_vscode", "", "codex_vscode", HostVSCode},
		{"originator variable is trimmed and case-insensitive", "", " Codex_VSCode ", HostVSCode},
		{"another originator is not VS Code", "", "codex_exec", HostCLI},
		{"JetBrains originator is not VS Code", "", "JetBrains.IntelliJ IDEA", HostCLI},
		{"terminal Codex originator is not VS Code", "", "codex-tui", HostCLI},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useCodexHost(t, tc.pluginHost, tc.originator)
			if got := CodexHost(); got != tc.want {
				t.Fatalf("CodexHost() = %q, want %q", got, tc.want)
			}
			if got, want := CodexInVSCode(), tc.want == HostVSCode; got != want {
				t.Fatalf("CodexInVSCode() = %v, want %v", got, want)
			}
		})
	}
}

func TestInVSCodeForAndTelemetryAgentCodex(t *testing.T) {
	cases := []struct {
		name, agent, pluginHost, originator string
		wantVSCode                          bool
		wantLabel                           string
	}{
		{"Codex in VS Code (plugin host)", "Codex", "vscode", "", true, "Codex-VSCode"},
		{"Codex in VS Code (originator)", "Codex", "", "codex_vscode", true, "Codex-VSCode"},
		{"Codex in JetBrains", "Codex", "jetbrains", "", false, "Codex-cli"},
		{"Codex with no host signal stays -cli", "Codex", "", "", false, "Codex-cli"},
		{"Claude ignores the Codex signals", "Claude", "vscode", "codex_vscode", false, "Claude-cli"},
		{"Copilot ignores the Codex signals", "Copilot", "vscode", "codex_vscode", false, "Copilot-cli"},
		{"other agents ignore the Codex signals", "Cursor", "vscode", "codex_vscode", false, "Cursor-cli"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useHost(t, "", "")
			useCodexHost(t, tc.pluginHost, tc.originator)
			if got := InVSCodeFor(tc.agent); got != tc.wantVSCode {
				t.Fatalf("InVSCodeFor(%q) = %v, want %v", tc.agent, got, tc.wantVSCode)
			}
			if got := TelemetryAgent(tc.agent); got != tc.wantLabel {
				t.Fatalf("TelemetryAgent(%q) = %q, want %q", tc.agent, got, tc.wantLabel)
			}
		})
	}
}
