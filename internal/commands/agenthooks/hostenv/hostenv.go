// Package hostenv tells where a GitHub Copilot or Claude Code hook runs — the terminal CLI or the agent
// inside VS Code — and derives the telemetry agent label from it. Shared by the cx hook handlers and the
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
	HostOther   = "other" // a VS Code fork (Cursor, Windsurf, Kiro, Devin, ...): never treated as VS Code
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
//
// CLAUDE_CODE_EXECPATH is NOT used to tell VS Code forks (Cursor, Windsurf, ...) apart from real VS Code:
// Claude Code hooks (PreToolUse, PostToolUse, ...) never receive that variable at all — only the top-level
// `claude` process does — so requiring it made ClaudeHost() always return HostCLI/HostOther from a hook,
// never HostVSCode, regardless of which editor the extension actually runs in. The fork side effect this
// accepts: a user who disables Self-Healing in real VS Code only (never ticking it in a fork) stays off by
// default in the fork too, since the fork never writes ~/.checkmarx/cx-onboarding-ide.properties itself.
const (
	claudeEntrypointEnv    = "CLAUDE_CODE_ENTRYPOINT"
	claudeVSCodeEntrypoint = "claude-vscode"
)

// ClaudeHost reports where this Claude Code hook runs, from the environment Claude Code sets:
//   - CLAUDE_CODE_ENTRYPOINT unset: HostUnknown (terminal behaviour applies).
//   - any entrypoint other than "claude-vscode" (cli, sdk-*, claude-desktop, mcp, ...): HostCLI.
//   - "claude-vscode": HostVSCode.
func ClaudeHost() string {
	entrypoint := strings.ToLower(strings.TrimSpace(os.Getenv(claudeEntrypointEnv)))
	if entrypoint == "" {
		return HostUnknown
	}
	if entrypoint != claudeVSCodeEntrypoint {
		return HostCLI
	}
	return HostVSCode
}

// ClaudeInVSCode reports whether this Claude Code hook runs inside VS Code.
func ClaudeInVSCode() bool {
	return ClaudeHost() == HostVSCode
}

// codexAgent is the agent name the hook handlers use for Codex (see cx.agentToString).
const codexAgent = "Codex"

// agentCodexVSCode is the telemetry agent label for Codex inside VS Code. The terminal keeps "<agent>-cli".
const agentCodexVSCode = "Codex-VSCode"

// Where a Codex hook runs. Codex gives its hooks no documented client marker, so the host comes from two
// undocumented signals, in this order:
//
//  1. CX_CODEX_HOST, set by the cx-devassist Codex plugin's hook scripts (hooks/cx_run.sh) after they read
//     "originator" from the first line of the session rollout that the hook payload's transcript_path
//     points to: "vscode" for the VS Code extension, anything else is not VS Code. The plugin does this
//     because the hook payload that reaches cx carries no transcript path.
//  2. CODEX_INTERNAL_ORIGINATOR_OVERRIDE, which the Codex VS Code extension sets to "codex_vscode" on the
//     app-server it starts; hooks inherit it. The terminal Codex does not have it.
//
// PLUGIN_ROOT cannot tell the hosts apart (every Codex host runs the plugin from ~/.codex/plugins/cache),
// and neither can "source" in the rollout (the terminal and IntelliJ report "vscode" too), TERM_PROGRAM or
// VSCODE_* (the integrated terminal sets them). Both signals are internal to Codex and may change in a
// release, so anything unrecognised is NOT VS Code and keeps today's behaviour (always scan).
const (
	codexHostEnv          = "CX_CODEX_HOST"
	codexOriginatorEnv    = "CODEX_INTERNAL_ORIGINATOR_OVERRIDE"
	codexVSCodeOriginator = "codex_vscode"
)

// CodexHost reports where this Codex hook runs:
//   - CX_CODEX_HOST "vscode": HostVSCode. Any other value: HostCLI (not VS Code).
//   - else CODEX_INTERNAL_ORIGINATOR_OVERRIDE "codex_vscode": HostVSCode. Any other value: HostCLI.
//   - neither set: HostUnknown (terminal behaviour applies).
func CodexHost() string {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv(codexHostEnv))); v != "" {
		if v == HostVSCode {
			return HostVSCode
		}
		return HostCLI
	}
	if v := strings.ToLower(strings.TrimSpace(os.Getenv(codexOriginatorEnv))); v != "" {
		if v == codexVSCodeOriginator {
			return HostVSCode
		}
		return HostCLI
	}
	return HostUnknown
}

// CodexInVSCode reports whether this Codex hook runs inside VS Code.
func CodexInVSCode() bool {
	return CodexHost() == HostVSCode
}

// InVSCodeFor reports whether a hook of the given agent name runs inside VS Code. Only GitHub Copilot,
// Claude Code and Codex have a VS Code mode; every other agent is never in VS Code.
func InVSCodeFor(agent string) bool {
	switch agent {
	case copilotAgent:
		return InVSCode()
	case claudeAgent:
		return ClaudeInVSCode()
	case codexAgent:
		return CodexInVSCode()
	default:
		return false
	}
}

// TelemetryAgent is the telemetry `agent` value for an event from the given agent name: GitHub Copilot
// inside VS Code is "Copilot-VSCode", Claude Code inside VS Code is "Claude-VSCode", Codex inside VS Code
// is "Codex-VSCode"; everything else keeps "<agent>-cli".
func TelemetryAgent(agent string) string {
	if !InVSCodeFor(agent) {
		return agent + cliAgentSuffix
	}
	switch agent {
	case claudeAgent:
		return agentClaudeVSCode
	case codexAgent:
		return agentCodexVSCode
	default:
		return agentVSCode
	}
}
