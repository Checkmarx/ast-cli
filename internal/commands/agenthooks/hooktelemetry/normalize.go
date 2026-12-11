package hooktelemetry

import "strings"

// Canonical telemetry labels. Callers may pass them in any case; they are stored in this spelling.
const (
	AgentClaudeCLI  = "Claude-cli"
	AgentCopilotCLI = "Copilot-cli"
	AgentCursorCLI  = "Cursor-cli"
	AgentGeminiCLI  = "Gemini-cli"
	AgentCodexCLI   = "Codex-cli"
	AgentCopilotVS  = "Copilot-VSCode"
)

var canonicalAgents = map[string]string{
	"claude": AgentClaudeCLI, "claude-cli": AgentClaudeCLI,
	"copilot": AgentCopilotCLI, "copilot-cli": AgentCopilotCLI,
	"cursor": AgentCursorCLI, "cursor-cli": AgentCursorCLI,
	"gemini": AgentGeminiCLI, "gemini-cli": AgentGeminiCLI,
	"codex": AgentCodexCLI, "codex-cli": AgentCodexCLI,
	"copilot-vscode": AgentCopilotVS,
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
