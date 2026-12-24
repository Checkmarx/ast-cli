// Package hostenv tells where a GitHub Copilot or Claude Code hook runs — the terminal CLI, the agent
// inside VS Code, or (Claude Code only) a JetBrains IDE — and derives the telemetry agent label from it. Shared by the cx hook handlers and the
// guardrail packages so they cannot drift apart. Mirrors the cx-devassist plugins'
// _in_vscode / cx_in_vscode.
package hostenv

import (
	"os"
	"strings"
)

// Where a Copilot hook runs.
const (
	HostUnknown = ""
	HostCLI     = "cli"
	HostVSCode  = "vscode"
	// HostJetBrains is Claude Code running inside a JetBrains IDE: its AI chat or its integrated terminal.
	HostJetBrains = "jetbrains"
	HostOther     = "other" // a VS Code fork (Cursor, Windsurf, Kiro, Devin, ...): never treated as VS Code
)

// copilotAgent is the agent name the hook handlers use for GitHub Copilot (see cx.agentToString).
const copilotAgent = "Copilot"

// VSCodeIntegrationID is the GITHUB_COPILOT_INTEGRATION_ID VS Code sets on the Copilot CLI engine it bundles.
const VSCodeIntegrationID = "vscode-chat"

// pluginHostEnv is set by the cx-devassist Copilot plugin's hooks/cx_run.sh to "vscode" when its own host
// check (which also reads the process tree) finds VS Code. VS Code's Copilot CLI chat sessions run the
// plugin from ~/.copilot/installed-plugins/, the terminal's folder, so PLUGIN_ROOT alone cannot tell.
const pluginHostEnv = "CX_COPILOT_HOST"

// agentVSCode is the telemetry agent label for GitHub Copilot inside VS Code. The terminal keeps "<agent>-cli".
const agentVSCode = "Copilot-VSCode"

// cliAgentSuffix follows the analytics design's agent names (Claude-cli, Copilot-cli, Gemini-cli, ...).
const cliAgentSuffix = "-cli"

// PluginHost reports where this hook runs, from the PLUGIN_ROOT the host injected into the hook's
// environment (cx inherits it from the plugin's hook script). VS Code always runs its own copy of the
// plugin under <VS Code user data>/agentPlugins/ (Windows %APPDATA%\Code\agentPlugins, macOS
// ~/Library/Application Support/Code/agentPlugins, Linux ~/.config/Code/agentPlugins, Insiders
// likewise), whether the plugin was installed by the Copilot CLI or from VS Code's marketplace; the
// terminal Copilot CLI (also when started in VS Code's integrated terminal) runs it from
// ~/.copilot/installed-plugins/. Hashes and user names in the path are ignored. Any other PLUGIN_ROOT
// (a VS Code fork, JetBrains, Visual Studio, ...) is HostOther. When PLUGIN_ROOT is under
// ~/.copilot/installed-plugins/ or not set, CX_COPILOT_HOST=vscode (from the plugin) marks VS Code. Only
// when PLUGIN_ROOT is not set at all does GITHUB_COPILOT_INTEGRATION_ID=vscode-chat mark VS Code too
// (VS Code's Copilot CLI chat sessions); otherwise no PLUGIN_ROOT is HostUnknown.
func PluginHost() string {
	root := strings.ToLower(strings.ReplaceAll(os.Getenv("PLUGIN_ROOT"), `\`, "/"))
	pluginSaysVSCode := strings.EqualFold(strings.TrimSpace(os.Getenv(pluginHostEnv)), HostVSCode)
	// The terminal marker is checked first: VS Code's folder names encode the source path with dashes
	// (…-copilot-installed-plugins-…), so they never contain it, while a terminal path could contain
	// "agentPlugins" by chance (a user or folder name). Only VS Code's own user-data folder ("Code",
	// "Code - Insiders") counts: VS Code forks keep their agentPlugins copies under their own folder.
	switch {
	case strings.Contains(root, "/.copilot/installed-plugins/"):
		if pluginSaysVSCode {
			return HostVSCode
		}
		return HostCLI
	case strings.Contains(root, "/code/agentplugins/"), strings.Contains(root, "/code - insiders/agentplugins/"):
		return HostVSCode
	case strings.TrimSpace(root) != "":
		// Any other plugin folder (a VS Code fork's agentPlugins, JetBrains, Visual Studio, ...) is not
		// VS Code, and the fallback below must not override that.
		return HostOther
	case pluginSaysVSCode, strings.TrimSpace(os.Getenv("GITHUB_COPILOT_INTEGRATION_ID")) == VSCodeIntegrationID:
		return HostVSCode
	}
	return HostUnknown
}

// InVSCode reports whether this GitHub Copilot hook runs inside VS Code.
func InVSCode() bool {
	return PluginHost() == HostVSCode
}

// claudeAgent is the agent name the hook handlers use for Claude Code (see cx.agentToString).
const claudeAgent = "Claude"

// agentClaudeVSCode is the telemetry agent label for Claude Code inside VS Code. The terminal keeps "<agent>-cli".
const agentClaudeVSCode = "Claude-VSCode"

// Environment Claude Code gives its hooks (and the cx process they start). The terminal CLI and the Claude
// Code VS Code extension run the same plugin from the same ~/.claude/plugins folder, so CLAUDE_PLUGIN_ROOT
// cannot tell them apart; the entrypoint can. VS Code and TERM_PROGRAM variables are not used: the
// integrated terminal sets them, so a `claude` started there would look like VS Code.
const (
	claudeEntrypointEnv    = "CLAUDE_CODE_ENTRYPOINT"
	claudeExecPathEnv      = "CLAUDE_CODE_EXECPATH"
	claudeVSCodeEntrypoint = "claude-vscode"
)

// claudeVSCodeExtensionDirs are the extension folders of VS Code itself (stable and Insiders), where the
// Claude Code extension's native binary lives. VS Code forks (Cursor, Windsurf, ...) use their own folder
// and report the same entrypoint, so the path is what keeps them from counting as VS Code.
var claudeVSCodeExtensionDirs = []string{
	"/.vscode/extensions/anthropic.claude-code-",
	"/.vscode-insiders/extensions/anthropic.claude-code-",
}

// What a JetBrains IDE puts in the environment of Claude Code (observed live), besides the entrypoint:
//   - AI chat (Claude Agent over ACP): IJ_MCP_LAUNCH_ORIGIN=air-chat with an sdk-* entrypoint.
//   - integrated terminal running `claude`: TERMINAL_EMULATOR=JetBrains-JediTerm with the cli entrypoint.
//
// CLAUDE_CODE_ENTRYPOINT alone never decides: sdk-* is shared by every SDK host and cli by every terminal.
// A VS Code terminal started from a JetBrains terminal inherits TERMINAL_EMULATOR, so TERM_PROGRAM=vscode
// vetoes the terminal rule. When a signal is missing the hook is not in JetBrains and behaves as before.
const (
	jetBrainsChatOriginEnv  = "IJ_MCP_LAUNCH_ORIGIN"
	jetBrainsChatOrigin     = "air-chat"
	jetBrainsTerminalEnv    = "TERMINAL_EMULATOR"
	jetBrainsTerminalMarker = "jetbrains"
	termProgramEnv          = "TERM_PROGRAM"
	termProgramVSCode       = "vscode"
	claudeCLIEntrypoint     = "cli"
	claudeSDKEntrypoint     = "sdk"
)

// claudeInJetBrains reports whether a hook with this (lower-cased, trimmed) entrypoint runs in a JetBrains IDE.
func claudeInJetBrains(entrypoint string) bool {
	origin := strings.ToLower(strings.TrimSpace(os.Getenv(jetBrainsChatOriginEnv)))
	if origin == jetBrainsChatOrigin && strings.HasPrefix(entrypoint, claudeSDKEntrypoint) {
		return true
	}
	emulator := strings.ToLower(os.Getenv(jetBrainsTerminalEnv))
	termProgram := strings.ToLower(strings.TrimSpace(os.Getenv(termProgramEnv)))
	return entrypoint == claudeCLIEntrypoint && strings.Contains(emulator, jetBrainsTerminalMarker) &&
		termProgram != termProgramVSCode
}

// ClaudeHost reports where this Claude Code hook runs, from the environment Claude Code and the IDE set:
//   - CLAUDE_CODE_ENTRYPOINT unset: HostUnknown (terminal behaviour applies).
//   - a JetBrains IDE's AI chat or integrated terminal (see claudeInJetBrains): HostJetBrains.
//   - any other entrypoint than "claude-vscode" (cli, sdk-*, claude-desktop, mcp, ...): HostCLI, which includes
//     the standalone `claude` CLI: it keeps its existing behaviour.
//   - "claude-vscode" with CLAUDE_CODE_EXECPATH inside VS Code's own extensions folder: HostVSCode.
//   - "claude-vscode" with any other path (a VS Code fork, a custom --extensions-dir): HostOther, never VS Code.
func ClaudeHost() string {
	entrypoint := strings.ToLower(strings.TrimSpace(os.Getenv(claudeEntrypointEnv)))
	if entrypoint == "" {
		return HostUnknown
	}
	if entrypoint != claudeVSCodeEntrypoint {
		if claudeInJetBrains(entrypoint) {
			return HostJetBrains
		}
		return HostCLI
	}
	execPath := strings.ToLower(strings.ReplaceAll(os.Getenv(claudeExecPathEnv), `\`, "/"))
	for _, dir := range claudeVSCodeExtensionDirs {
		if strings.Contains(execPath, dir) {
			return HostVSCode
		}
	}
	return HostOther
}

// ClaudeInVSCode reports whether this Claude Code hook runs inside VS Code.
func ClaudeInVSCode() bool {
	return ClaudeHost() == HostVSCode
}

// InVSCodeFor reports whether a hook of the given agent name runs inside VS Code. Only GitHub Copilot and
// Claude Code have a VS Code mode; every other agent is never in VS Code.
func InVSCodeFor(agent string) bool {
	switch agent {
	case copilotAgent:
		return InVSCode()
	case claudeAgent:
		return ClaudeInVSCode()
	}
	return false
}

// ClaudeInJetBrains reports whether this Claude Code hook runs inside a JetBrains IDE (AI chat or terminal).
func ClaudeInJetBrains() bool {
	return ClaudeHost() == HostJetBrains
}

// IDEHostFor is the IDE whose onboarding file decides Self-Healing for a hook of the given agent name:
// HostVSCode for GitHub Copilot or Claude Code inside VS Code, HostJetBrains for Claude Code inside a
// JetBrains IDE, and "" for everything else (a terminal CLI, a VS Code fork, every other agent), which never
// read an IDE file and keep their existing behaviour.
func IDEHostFor(agent string) string {
	switch agent {
	case copilotAgent:
		if InVSCode() {
			return HostVSCode
		}
	case claudeAgent:
		switch ClaudeHost() {
		case HostVSCode:
			return HostVSCode
		case HostJetBrains:
			return HostJetBrains
		}
	}
	return ""
}

// agentClaudeJetBrains is the telemetry agent label for Claude Code inside a JetBrains IDE.
const agentClaudeJetBrains = "Claude-JetBrains"

// TelemetryAgent is the telemetry `agent` value for an event from the given agent name: GitHub Copilot
// inside VS Code is "Copilot-VSCode", Claude Code inside VS Code is "Claude-VSCode", Claude Code inside a
// JetBrains IDE is "Claude-JetBrains"; everything else keeps "<agent>-cli".
func TelemetryAgent(agent string) string {
	if agent == claudeAgent && ClaudeInJetBrains() {
		return agentClaudeJetBrains
	}
	if !InVSCodeFor(agent) {
		return agent + "-cli"
	}
	if agent == claudeAgent {
		return agentClaudeVSCode
	}
	return agentVSCode
}
