//go:build !integration

package cx

import (
	"os"
	"path/filepath"
	"testing"

	agenthooks "github.com/Checkmarx/ast-cx-hooks"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/scannerconfig"
)

const (
	jbOff = "cx_schema_version=1\ncx_self_healing_enabled=false\n"
	jbOn  = "cx_schema_version=1\ncx_self_healing_enabled=true\n"
)

// jbHost is the environment a JetBrains IDE puts in Claude Code's hooks (entrypoint plus the IDE signals).
type jbHost struct {
	entrypoint, origin, emulator, termProgram string
}

var (
	jbChat     = jbHost{entrypoint: "sdk-ts", origin: "air-chat"}
	jbTerminal = jbHost{entrypoint: "cli", emulator: "JetBrains-JediTerm"}
	// A terminal outside any JetBrains IDE: the standalone CLI.
	standaloneCLI = jbHost{entrypoint: "cli"}
	// VS Code started from a JetBrains terminal inherits TERMINAL_EMULATOR; its own terminal sets TERM_PROGRAM.
	vsCodeTerminalFromJetBrains = jbHost{entrypoint: "cli", emulator: "JetBrains-JediTerm", termProgram: "vscode"}
	vsCodeExtension             = jbHost{entrypoint: "claude-vscode"}
)

func useJBHost(t *testing.T, h jbHost) {
	t.Helper()
	execPath := ""
	if h.entrypoint == "claude-vscode" {
		execPath = claudeExecVSCode
	}
	useClaudeHost(t, h.entrypoint, execPath)
	t.Setenv("IJ_MCP_LAUNCH_ORIGIN", h.origin)
	t.Setenv("TERMINAL_EMULATOR", h.emulator)
	t.Setenv("TERM_PROGRAM", h.termProgram)
}

// useOnboardingFiles points the user's home at a temp dir and writes the given files into ~/.checkmarx;
// an empty body means no file.
func useOnboardingFiles(t *testing.T, files map[string]string) {
	t.Helper()
	dir := t.TempDir()
	t.Cleanup(setHomeDir(dir))
	cxDir := filepath.Join(dir, ".checkmarx")
	if err := os.MkdirAll(cxDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if body == "" {
			continue
		}
		if err := os.WriteFile(filepath.Join(cxDir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

const (
	jbFile = "cx-onboarding-jetbrains.properties"
	vsFile = "cx-onboarding-ide.properties"
)

func TestCxBeforeFileEdit_SelfHealing_JetBrains(t *testing.T) {
	cases := []struct {
		name      string
		host      jbHost
		files     map[string]string
		wantBlock bool
	}{
		// Self-Healing OFF stands the file-write scans down, in both JetBrains surfaces.
		{"chat + OFF allows without scanning", jbChat, map[string]string{jbFile: jbOff}, false},
		{"terminal + OFF allows without scanning", jbTerminal, map[string]string{jbFile: jbOff}, false},
		// ON scans.
		{"chat + ON scans", jbChat, map[string]string{jbFile: jbOn}, true},
		{"terminal + ON scans", jbTerminal, map[string]string{jbFile: jbOn}, true},
		// OFF is the default.
		{"chat + no file allows (default OFF)", jbChat, nil, false},
		{"terminal + no file allows (default OFF)", jbTerminal, nil, false},
		{"chat + file without the key allows (default OFF)", jbChat, map[string]string{jbFile: "cx_schema_version=1\n"}, false},
		{"chat + unknown schema allows (default OFF)", jbChat, map[string]string{jbFile: "cx_schema_version=2\ncx_self_healing_enabled=true\n"}, false},
		// The standalone CLI keeps its behaviour whatever the JetBrains file says.
		{"standalone CLI ignores an OFF file", standaloneCLI, map[string]string{jbFile: jbOff}, true},
		{"standalone CLI ignores an ON file", standaloneCLI, map[string]string{jbFile: jbOn}, true},
		{"standalone CLI with no file scans", standaloneCLI, nil, true},
		{"a VS Code terminal with a leaked JetBrains variable is not JetBrains", vsCodeTerminalFromJetBrains, map[string]string{jbFile: jbOff}, true},
		// The two IDE files are independent.
		{"a VS Code ON file does not turn JetBrains on", jbChat, map[string]string{vsFile: jbOn}, false},
		{"a JetBrains ON file does not turn VS Code on", vsCodeExtension, map[string]string{jbFile: jbOn}, false},
		{"VS Code keeps reading its own file", vsCodeExtension, map[string]string{vsFile: jbOn, jbFile: jbOff}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetHookGlobals(t)
			useOnboardingFiles(t, tc.files)
			useJBHost(t, tc.host)
			kicsScanner = kicsFinding("HIGH")
			v := cxBeforeFileEdit(kicsEdit(agenthooks.AgentClaude))
			if v.Permit == tc.wantBlock {
				t.Fatalf("Permit=%v, wantBlock=%v", v.Permit, tc.wantBlock)
			}
		})
	}
}

func TestSelfHealingOff_JetBrainsOnlyAffectsClaudeInJetBrains(t *testing.T) {
	resetHookGlobals(t)
	useOnboardingFiles(t, map[string]string{jbFile: jbOff})
	useJBHost(t, jbChat)
	useHost(t, rootCLI, "")
	if !selfHealingOff(agenthooks.AgentClaude, "pre-file-write") {
		t.Error("Claude in a JetBrains chat with the file OFF must stand down")
	}
	if selfHealingOff(agenthooks.AgentCopilotCLI, "pre-file-write") {
		t.Error("Copilot must ignore the JetBrains file")
	}
	if selfHealingOff(agenthooks.AgentCursor, "pre-file-write") {
		t.Error("other agents must ignore the JetBrains file")
	}
	if got := ideHost(agenthooks.AgentClaude); got != "jetbrains" {
		t.Errorf("ideHost(Claude) = %q, want jetbrains", got)
	}
	if got := ideHost(agenthooks.AgentCopilotCLI); got != "" {
		t.Errorf("ideHost(Copilot in the terminal) = %q, want empty", got)
	}
}

func TestScannerOnAndThreshold_JetBrainsFollowsTheIDESettings(t *testing.T) {
	// What the plugin writes: the IDE's own severity setting (high by default) and its scanner switches.
	const ide = "cx_schema_version=1\ncx_self_healing_enabled=true\ncx_kics_scanner_enabled=false\ncx_severity_threshold=high\n"
	cases := []struct {
		name      string
		host      jbHost
		wantKics  bool
		wantBelow bool // is a Medium finding below the threshold
	}{
		{"chat follows the IDE scanner flag and threshold", jbChat, false, true},
		{"terminal follows the IDE scanner flag and threshold", jbTerminal, false, true},
		{"the standalone CLI ignores the IDE file and uses its default (high)", standaloneCLI, true, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resetHookGlobals(t)
			useOnboardingFiles(t, map[string]string{jbFile: ide})
			useJBHost(t, tc.host)
			if got := scannerOn(agenthooks.AgentClaude, scannerconfig.KICS); got != tc.wantKics {
				t.Fatalf("scannerOn = %v, want %v", got, tc.wantKics)
			}
			if got := belowThreshold(agenthooks.AgentClaude, "Medium"); got != tc.wantBelow {
				t.Fatalf("belowThreshold(Medium) = %v, want %v", got, tc.wantBelow)
			}
			if tc.wantBelow {
				if belowThreshold(agenthooks.AgentClaude, "High") || belowThreshold(agenthooks.AgentClaude, "Critical") {
					t.Fatal("High and Critical must keep blocking at a high threshold")
				}
			}
		})
	}
}

func TestSelfHealing_JetBrainsThresholdIsNotTheTerminalOrVSCodeThreshold(t *testing.T) {
	resetHookGlobals(t)
	useOnboardingFiles(t, map[string]string{
		jbFile:                     "cx_schema_version=1\ncx_self_healing_enabled=true\ncx_severity_threshold=critical\n",
		vsFile:                     "cx_schema_version=1\ncx_severity_threshold=low\n",
		"cx-onboarding.properties": "cx_severity_threshold=medium\n",
	})
	useJBHost(t, jbChat)
	if !belowThreshold(agenthooks.AgentClaude, "High") {
		t.Error("the JetBrains file's critical threshold must relax High")
	}
	useJBHost(t, vsCodeExtension)
	if belowThreshold(agenthooks.AgentClaude, "High") {
		t.Error("VS Code reads its own file (low): nothing is relaxed")
	}
}
