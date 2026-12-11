// Package hostenv tells where a GitHub Copilot hook runs — the terminal Copilot CLI or GitHub Copilot
// inside VS Code — and derives the telemetry agent label from it. Shared by the cx hook handlers and the
// guardrail packages so they cannot drift apart. Mirrors the cx-devassist Copilot plugin's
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

// InVSCode reports whether this hook runs inside VS Code.
func InVSCode() bool {
	return PluginHost() == HostVSCode
}

// TelemetryAgent is the telemetry `agent` value for an event from the given agent name: GitHub Copilot
// inside VS Code is "Copilot-VSCode"; everything else is "<agent>-cli".
func TelemetryAgent(agent string) string {
	if agent != copilotAgent || !InVSCode() {
		return agent + cliAgentSuffix
	}
	return agentVSCode
}
