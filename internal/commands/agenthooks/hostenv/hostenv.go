// Package hostenv tells where a GitHub Copilot, Claude Code or Codex hook runs — the terminal CLI, the agent
// inside VS Code, or (Claude Code and Codex only) a JetBrains IDE — and derives the telemetry agent label from
// it. Shared by the cx hook handlers and the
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
	// HostJetBrains is Claude Code or Codex running inside a JetBrains IDE: its AI chat or its integrated terminal.
	HostJetBrains = "jetbrains"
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

// How a JetBrains host is recognised. Claude Code runs in three places that matter here, each leaving
// different variables in the environment of the hook process (values observed live):
//
//	Where Claude Code runs            CLAUDE_CODE_ENTRYPOINT  Identifying variables
//	JetBrains AI chat (Air / Claude   sdk-ts (any sdk-*)      IJ_MCP_LAUNCH_ORIGIN=air-chat
//	  Agent over ACP)
//	JetBrains terminal (JediTerm)     cli                     TERMINAL_EMULATOR=JetBrains-JediTerm,
//	                                                          TERM_PROGRAM not "vscode"
//	Any other terminal (standalone    cli                     none of the above
//	  `claude`, VS Code terminal, ...)
//
// Rule (values compared trimmed and case-insensitively; either rule is enough):
//  1. Chat: IJ_MCP_LAUNCH_ORIGIN == "air-chat" and the entrypoint starts with "sdk".
//  2. Terminal: the entrypoint is "cli", TERMINAL_EMULATOR contains "jetbrains" and TERM_PROGRAM != "vscode".
//
// CLAUDE_CODE_ENTRYPOINT alone never decides: sdk-* is reported by every SDK host and cli by every terminal,
// the standalone CLI included. IJ_MCP_LAUNCH_ORIGIN and TERMINAL_EMULATOR are set by the JetBrains IDE and
// carry the IDE identity. TERM_PROGRAM=vscode is a veto: a VS Code terminal opened from a JetBrains terminal
// inherits TERMINAL_EMULATOR. When a signal is missing the hook is not in JetBrains and behaves as before.
// Kept in step with hooks/cx_check.py (_jetbrains_surface) and hooks/_cx_ide_host.sh of the cx-devassist plugin.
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

// claudeInJetBrains reports whether a hook with this (lower-cased, trimmed) entrypoint runs in a JetBrains IDE:
// its AI chat (IJ_MCP_LAUNCH_ORIGIN=air-chat with an sdk-* entrypoint) or its terminal (cli entrypoint,
// TERMINAL_EMULATOR containing "jetbrains", TERM_PROGRAM not "vscode"). The standalone CLI or any other
// terminal is not JetBrains. See the table above.
func claudeInJetBrains(entrypoint string) bool {
	// JetBrains AI chat: the IDE launches Claude Code itself and tags the process.
	origin := strings.ToLower(strings.TrimSpace(os.Getenv(jetBrainsChatOriginEnv)))
	if origin == jetBrainsChatOrigin && strings.HasPrefix(entrypoint, claudeSDKEntrypoint) {
		return true
	}
	// JetBrains terminal: `claude` run by the user inside the IDE's terminal. TERM_PROGRAM=vscode vetoes a VS
	// Code terminal that inherited TERMINAL_EMULATOR from a JetBrains parent terminal.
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
//   - "claude-vscode": HostVSCode.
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
	return HostVSCode
}

// ClaudeInVSCode reports whether this Claude Code hook runs inside VS Code.
func ClaudeInVSCode() bool {
	return ClaudeHost() == HostVSCode
}

// ClaudeInJetBrains reports whether this Claude Code hook runs inside a JetBrains IDE (AI chat or terminal).
func ClaudeInJetBrains() bool {
	return ClaudeHost() == HostJetBrains
}

// codexAgent is the agent name the hook handlers use for Codex (see cx.agentToString).
const codexAgent = "Codex"

// agentCodexVSCode is the telemetry agent label for Codex inside VS Code. The terminal keeps "<agent>-cli".
const agentCodexVSCode = "Codex-VSCode"

// agentCodexJetBrains is the telemetry agent label for Codex inside a JetBrains IDE.
const agentCodexJetBrains = "Codex-JetBrains"

// Where a Codex hook runs. Codex gives its hooks no documented client marker, so the host comes from two
// undocumented signals, in this order:
//
//  1. CX_CODEX_HOST, set by the cx-devassist Codex plugin's hook scripts (hooks/cx_run.sh): "vscode" for the VS
//     Code extension (read from "originator" in the first line of the session rollout that the hook payload's
//     transcript_path points to), "jetbrains-chat" for a JetBrains AI chat (IJ_MCP_LAUNCH_ORIGIN=air-chat) and
//     "jetbrains-terminal" for the JetBrains integrated terminal. Anything else is not VS Code or JetBrains. The
//     plugin does this because the hook payload that reaches cx carries no transcript path.
//  2. CODEX_INTERNAL_ORIGINATOR_OVERRIDE, which the Codex VS Code extension sets to "codex_vscode" on the
//     app-server it starts; hooks inherit it. The terminal Codex does not have it.
//
// PLUGIN_ROOT cannot tell the hosts apart (every Codex host runs the plugin from ~/.codex/plugins/cache),
// and neither can "source" in the rollout (the terminal and IntelliJ report "vscode" too), TERM_PROGRAM or
// VSCODE_* (the integrated terminal sets them). Both signals are internal to Codex and may change in a
// release, so anything unrecognised is NOT VS Code or JetBrains and keeps today's behaviour (always scan).
const (
	codexHostEnv           = "CX_CODEX_HOST"
	codexOriginatorEnv     = "CODEX_INTERNAL_ORIGINATOR_OVERRIDE"
	codexVSCodeOriginator  = "codex_vscode"
	codexJetBrainsChat     = "jetbrains-chat"
	codexJetBrainsTerminal = "jetbrains-terminal"
)

// CodexHost reports where this Codex hook runs:
//   - CX_CODEX_HOST "vscode": HostVSCode; "jetbrains-chat" or "jetbrains-terminal": HostJetBrains. Any other
//     value: HostCLI.
//   - else CODEX_INTERNAL_ORIGINATOR_OVERRIDE "codex_vscode": HostVSCode. Any other value: HostCLI.
//   - neither set: HostUnknown (terminal behaviour applies).
func CodexHost() string {
	if v := strings.ToLower(strings.TrimSpace(os.Getenv(codexHostEnv))); v != "" {
		switch v {
		case HostVSCode:
			return HostVSCode
		case codexJetBrainsChat, codexJetBrainsTerminal:
			return HostJetBrains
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

// CodexInJetBrains reports whether this Codex hook runs inside a JetBrains IDE (AI chat or terminal).
func CodexInJetBrains() bool {
	return CodexHost() == HostJetBrains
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

// IDEHostFor returns HostVSCode for Copilot, Claude Code or Codex in VS Code,
// and HostJetBrains for Claude Code or Codex in JetBrains. Other agents,
// standalone CLIs and VS Code forks retain existing behaviour.
func IDEHostFor(agent string) string {
	switch agent {
	case copilotAgent:
		if InVSCode() {
			return HostVSCode
		}
	case claudeAgent:
		return ideHostOf(ClaudeHost())
	case codexAgent:
		return ideHostOf(CodexHost())
	default:
		return ""
	}
	return ""
}

// ideHostOf maps an agent's host to the IDE whose file applies: VS Code and JetBrains read their own file,
// every other host (a terminal, a fork, unknown) reads none.
func ideHostOf(host string) string {
	switch host {
	case HostVSCode, HostJetBrains:
		return host
	default:
		return ""
	}
}

// agentClaudeJetBrains is the telemetry agent label for Claude Code inside a JetBrains IDE.
const agentClaudeJetBrains = "Claude-JetBrains"

// TelemetryAgent is the telemetry `agent` value for an event from the given agent name: GitHub Copilot
// inside VS Code is "Copilot-VSCode", Claude Code inside VS Code is "Claude-VSCode", Codex inside VS Code
// is "Codex-VSCode", Claude Code inside a JetBrains IDE is "Claude-JetBrains", Codex inside a JetBrains IDE
// is "Codex-JetBrains"; everything else keeps "<agent>-cli".
func TelemetryAgent(agent string) string {
	if agent == claudeAgent && ClaudeInJetBrains() {
		return agentClaudeJetBrains
	}
	if agent == codexAgent && CodexInJetBrains() {
		return agentCodexJetBrains
	}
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
