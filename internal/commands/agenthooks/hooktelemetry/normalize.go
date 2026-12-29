package hooktelemetry

import (
	"strings"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hostenv"
)

// Canonical telemetry labels. Callers may pass them in any case; they are stored in this spelling.
const (
	AgentClaudeCLI  = "Claude-cli"
	AgentCopilotCLI = "Copilot-cli"
	AgentCursorCLI  = "Cursor-cli"
	AgentGeminiCLI  = "Gemini-cli"
	AgentCodexCLI   = "Codex-cli"
	AgentCopilotVS  = "Copilot-VSCode"
	AgentClaudeVS   = "Claude-VSCode"
	AgentCodexVS    = "Codex-VSCode"
)

var canonicalAgents = map[string]string{
	"claude": AgentClaudeCLI, "claude-cli": AgentClaudeCLI,
	"copilot": AgentCopilotCLI, "copilot-cli": AgentCopilotCLI,
	"cursor": AgentCursorCLI, "cursor-cli": AgentCursorCLI,
	"gemini": AgentGeminiCLI, "gemini-cli": AgentGeminiCLI,
	"codex": AgentCodexCLI, "codex-cli": AgentCodexCLI,
	"copilot-vscode": AgentCopilotVS,
	"claude-vscode":  AgentClaudeVS,
	"codex-vscode":   AgentCodexVS,
}

// HostAgent upgrades a canonical "<Agent>-cli" label to "<Agent>-VSCode" when the running host is that
// agent's VS Code extension, so an event sent by a command the agent runs from its shell (cx telemetry ai,
// cx ignore-vulnerability) carries the same agent value as the events the hooks send. Any other label, and
// any host that cannot be determined, is returned unchanged.
func HostAgent(label string) string {
	switch label {
	case AgentClaudeCLI:
		if hostenv.ClaudeInVSCode() {
			return AgentClaudeVS
		}
	case AgentCodexCLI:
		if hostenv.CodexInVSCode() {
			return AgentCodexVS
		}
	}
	return label
}

// KnownAgent returns the canonical telemetry agent label for name in any case ("claude-cli",
// "Claude", "CLAUDE-CLI" -> "Claude-cli"), or "" when name is not a supported agent.
func KnownAgent(name string) string {
	return canonicalAgents[strings.ToLower(strings.TrimSpace(name))]
}

// NormalizeAgent returns the canonical agent label, or the trimmed input when it is not a known agent.
func NormalizeAgent(name string) string {
	if known := KnownAgent(name); known != "" {
		return known
	}
	return strings.TrimSpace(name)
}

// NormalizeStatus returns the lowercase StatusSuccess or StatusFailure for any casing of those words, otherwise the trimmed input.
func NormalizeStatus(status string) string {
	trimmed := strings.TrimSpace(status)
	switch {
	case strings.EqualFold(trimmed, StatusSuccess):
		return StatusSuccess
	case strings.EqualFold(trimmed, StatusFailure):
		return StatusFailure
	default:
		return trimmed
	}
}
