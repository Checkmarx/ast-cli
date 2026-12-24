//go:build !integration

package hooktelemetry

import "testing"

func TestNormalizers(t *testing.T) {
	for in, want := range map[string]string{"claude-cli": "Claude-cli", "CLAUDE-CLI": "Claude-cli", " " + "Copilot" + " ": "Copilot-cli",
		"copilot-vscode": "Copilot-VSCode", "Gemini-Cli": "Gemini-cli", "other-agent": "other-agent", "": ""} {
		if got := NormalizeAgent(in); got != want {
			t.Errorf("NormalizeAgent(%q)=%q want %q", in, got, want)
		}
	}
	if KnownAgent("other-agent") != "" || KnownAgent("codex-CLI") != AgentCodexCLI {
		t.Error("KnownAgent mismatch")
	}
	for in, want := range map[string]string{"success": "success", "SUCCESS": "success", "failure": "failure", "Failure": "failure", "Success": "success", "pending": "pending", "": ""} {
		if got := NormalizeStatus(in); got != want {
			t.Errorf("NormalizeStatus(%q)=%q want %q", in, got, want)
		}
	}
}
