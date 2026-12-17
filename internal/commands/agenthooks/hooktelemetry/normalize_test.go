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

func TestHostAgent_UpgradesOnlyInsideVSCode(t *testing.T) {
	for _, tc := range []struct {
		name, claudeEntrypoint, codexHost, in, want string
	}{
		{"Claude in VS Code", "claude-vscode", "", "Claude-cli", "Claude-VSCode"},
		{"Claude in the terminal", "cli", "", "Claude-cli", "Claude-cli"},
		{"Claude host unknown", "", "", "Claude-cli", "Claude-cli"},
		{"Codex in VS Code", "", "vscode", "Codex-cli", "Codex-VSCode"},
		{"Codex elsewhere", "", "other", "Codex-cli", "Codex-cli"},
		{"Codex host unknown", "", "", "Codex-cli", "Codex-cli"},
		{"VS Code Claude does not relabel Codex", "claude-vscode", "", "Codex-cli", "Codex-cli"},
		{"other agents are untouched", "claude-vscode", "vscode", "Gemini-cli", "Gemini-cli"},
		{"an explicit VS Code label is kept", "cli", "other", "Claude-VSCode", "Claude-VSCode"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("CLAUDE_CODE_ENTRYPOINT", tc.claudeEntrypoint)
			t.Setenv("CX_CODEX_HOST", tc.codexHost)
			t.Setenv("CODEX_INTERNAL_ORIGINATOR_OVERRIDE", "")
			if got := HostAgent(tc.in); got != tc.want {
				t.Errorf("HostAgent(%q)=%q want %q", tc.in, got, tc.want)
			}
		})
	}
	for in, want := range map[string]string{"claude-vscode": "Claude-VSCode", "CODEX-VSCODE": "Codex-VSCode"} {
		if got := NormalizeAgent(in); got != want {
			t.Errorf("NormalizeAgent(%q)=%q want %q", in, got, want)
		}
	}
}
