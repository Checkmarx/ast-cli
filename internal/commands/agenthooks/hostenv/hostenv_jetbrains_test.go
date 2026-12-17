//go:build !integration

package hostenv

import (
	"testing"
)

// useJetBrainsEnv sets what a JetBrains IDE (and a terminal) put in Claude Code's environment; empty means "not set".
func useJetBrainsEnv(t *testing.T, entrypoint, origin, emulator, termProgram string) {
	t.Helper()
	useClaudeHost(t, entrypoint)
	t.Setenv(jetBrainsChatOriginEnv, origin)
	t.Setenv(jetBrainsTerminalEnv, emulator)
	t.Setenv(termProgramEnv, termProgram)
}

func TestClaudeHost_JetBrains(t *testing.T) {
	cases := []struct {
		name, entrypoint, origin, emulator, termProgram, want string
	}{
		// The two JetBrains surfaces, as observed live.
		{"AI chat", "sdk-ts", "air-chat", "", "", HostJetBrains},
		{"integrated terminal", "cli", "", "JetBrains-JediTerm", "", HostJetBrains},
		{"values are trimmed and case-insensitive", " SDK-TS ", " AIR-CHAT ", "jetbrains-jediterm", "", HostJetBrains},
		{"any sdk entrypoint counts for the chat", "sdk-py", "air-chat", "", "", HostJetBrains},
		{"a terminal in JetBrains may carry another TERM_PROGRAM", "cli", "", "JetBrains-JediTerm", "iTerm.app", HostJetBrains},

		// The entrypoint alone never decides: everything below keeps today's behaviour.
		{"standalone CLI", "cli", "", "", "", HostCLI},
		{"standalone SDK host", "sdk-ts", "", "", "", HostCLI},
		{"another terminal emulator", "cli", "", "Windows Terminal", "", HostCLI},
		{"chat origin without an sdk entrypoint", "cli", "air-chat", "", "", HostCLI},
		{"other chat origin", "sdk-ts", "air", "", "", HostCLI},
		{"terminal emulator with an sdk entrypoint", "sdk-ts", "", "JetBrains-JediTerm", "", HostCLI},
		{"a VS Code terminal started from a JetBrains terminal", "cli", "", "JetBrains-JediTerm", "vscode", HostCLI},
		{"entrypoint not set", "", "air-chat", "JetBrains-JediTerm", "", HostUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useJetBrainsEnv(t, tc.entrypoint, tc.origin, tc.emulator, tc.termProgram)
			if got := ClaudeHost(); got != tc.want {
				t.Fatalf("ClaudeHost() = %q, want %q", got, tc.want)
			}
			if got, want := ClaudeInJetBrains(), tc.want == HostJetBrains; got != want {
				t.Fatalf("ClaudeInJetBrains() = %v, want %v", got, want)
			}
		})
	}
}

func TestClaudeHost_VSCodeStillWinsOverLeakedJetBrainsVariables(t *testing.T) {
	useJetBrainsEnv(t, "claude-vscode", "air-chat", "JetBrains-JediTerm", "")
	if got := ClaudeHost(); got != HostVSCode {
		t.Fatalf("ClaudeHost() = %q, want %q", got, HostVSCode)
	}
}

// useCodexJetBrains sets the host the Codex plugin hands to cx in CX_CODEX_HOST; empty means "not set".
func useCodexJetBrains(t *testing.T, pluginHost string) {
	t.Helper()
	useCodexHost(t, pluginHost, "")
}

func TestCodexHost_JetBrains(t *testing.T) {
	cases := []struct {
		name, pluginHost, originator, want string
	}{
		{"plugin says the AI chat", "jetbrains-chat", "", HostJetBrains},
		{"plugin says the terminal", "jetbrains-terminal", "", HostJetBrains},
		{"plugin value is trimmed and case-insensitive", " JetBrains-Chat ", "", HostJetBrains},
		{"the plugin value wins over the originator variable", "jetbrains-terminal", "codex_vscode", HostJetBrains},
		{"a bare jetbrains is not a surface the plugin reports", "jetbrains", "", HostCLI},
		{"plugin says other: neither", "other", "", HostCLI},
		{"VS Code is unchanged", "vscode", "", HostVSCode},
		{"the originator variable alone never means JetBrains", "", "JetBrains.IntelliJ IDEA", HostCLI},
		{"nothing set is unknown", "", "", HostUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useCodexHost(t, tc.pluginHost, tc.originator)
			if got := CodexHost(); got != tc.want {
				t.Fatalf("CodexHost() = %q, want %q", got, tc.want)
			}
			if got, want := CodexInJetBrains(), tc.want == HostJetBrains; got != want {
				t.Fatalf("CodexInJetBrains() = %v, want %v", got, want)
			}
		})
	}
}

func TestIDEHostFor(t *testing.T) {
	cases := []struct {
		name, agent, pluginRoot, entrypoint, origin, emulator, codexHost, want string
	}{
		{"Claude in a JetBrains chat", "Claude", "", "sdk-ts", "air-chat", "", "", HostJetBrains},
		{"Claude in a JetBrains terminal", "Claude", "", "cli", "", "JetBrains-JediTerm", "", HostJetBrains},
		{"Claude in VS Code", "Claude", "", "claude-vscode", "", "", "", HostVSCode},
		{"Copilot in VS Code", "Copilot", rootVSCodeFromMarketplace, "", "", "", "", HostVSCode},
		{"Codex in the JetBrains chat", "Codex", "", "", "", "", "jetbrains-chat", HostJetBrains},
		{"Codex in a JetBrains terminal", "Codex", "", "", "", "", "jetbrains-terminal", HostJetBrains},
		{"Codex in VS Code", "Codex", "", "", "", "", "vscode", HostVSCode},
		{"standalone Claude CLI has no IDE", "Claude", "", "cli", "", "", "", ""},
		{"standalone Codex has no IDE", "Codex", "", "", "", "", "other", ""},
		{"Codex with no host signal has no IDE", "Codex", "", "", "", "", "", ""},
		{"Copilot never follows JetBrains variables", "Copilot", rootCLI, "sdk-ts", "air-chat", "JetBrains-JediTerm", "jetbrains-chat", ""},
		{"Claude ignores the Codex host", "Claude", "", "cli", "", "", "jetbrains-chat", ""},
		{"Codex ignores the Claude environment", "Codex", "", "sdk-ts", "air-chat", "JetBrains-JediTerm", "", ""},
		{"other agents have no IDE", "Cursor", "", "sdk-ts", "air-chat", "JetBrains-JediTerm", "jetbrains-chat", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useHost(t, tc.pluginRoot, "")
			useJetBrainsEnv(t, tc.entrypoint, tc.origin, tc.emulator, "")
			useCodexJetBrains(t, tc.codexHost)
			if got := IDEHostFor(tc.agent); got != tc.want {
				t.Fatalf("IDEHostFor(%q) = %q, want %q", tc.agent, got, tc.want)
			}
		})
	}
}

func TestTelemetryAgent_JetBrains(t *testing.T) {
	useJetBrainsEnv(t, "sdk-ts", "air-chat", "", "")
	if got := TelemetryAgent("Claude"); got != agentClaudeJetBrains {
		t.Errorf("chat:TelemetryAgent(Claude) = %q", got)
	}
	useJetBrainsEnv(t, "cli", "", "JetBrains-JediTerm", "")
	if got := TelemetryAgent("Claude"); got != agentClaudeJetBrains {
		t.Errorf("terminal:TelemetryAgent(Claude) = %q", got)
	}
	if got := TelemetryAgent("Copilot"); got != "Copilot-cli" {
		t.Errorf("other agents keep their label: TelemetryAgent(Copilot) = %q", got)
	}
	useJetBrainsEnv(t, "cli", "", "", "")
	if got := TelemetryAgent("Claude"); got != "Claude-cli" {
		t.Errorf("standalone CLI keeps its label: TelemetryAgent(Claude) = %q", got)
	}
}

func TestTelemetryAgent_CodexJetBrains(t *testing.T) {
	cases := []struct {
		name, agent, codexHost, want string
	}{
		{"Codex in the JetBrains chat", "Codex", "jetbrains-chat", "Codex-JetBrains"},
		{"Codex in a JetBrains terminal", "Codex", "jetbrains-terminal", "Codex-JetBrains"},
		{"Codex in VS Code keeps its label", "Codex", "vscode", "Codex-VSCode"},
		{"standalone Codex keeps -cli", "Codex", "other", "Codex-cli"},
		{"Codex with no host signal keeps -cli", "Codex", "", "Codex-cli"},
		{"Claude ignores the Codex host", "Claude", "jetbrains-chat", "Claude-cli"},
		{"Copilot ignores the Codex host", "Copilot", "jetbrains-chat", "Copilot-cli"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			useHost(t, "", "")
			useJetBrainsEnv(t, "", "", "", "")
			useCodexJetBrains(t, tc.codexHost)
			if got := TelemetryAgent(tc.agent); got != tc.want {
				t.Fatalf("TelemetryAgent(%q) = %q, want %q", tc.agent, got, tc.want)
			}
		})
	}
}
