//go:build !integration

package cx

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"

	"github.com/checkmarx/ast-cli/internal/wrappers/mock"

	"strings"

	"testing"

	agenthooks "github.com/Checkmarx/ast-cx-hooks"
	"github.com/Checkmarx/ast-cx-hooks/claude"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/guardrails"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/guardrails/kics"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/guardrails/secrets"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hooktelemetry"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/sca"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/iacrealtime"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/ossrealtime"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/secretsrealtime"
	"github.com/checkmarx/ast-cli/internal/wrappers"

	"github.com/Checkmarx/ast-cx-hooks/cursor"

	"github.com/stretchr/testify/assert"
)

// sampleJWT is a well-known test JWT (no real value) used to trigger the 2ms secret scanner.
const (
	sampleJWT = "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9." +
		"eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4gRG9lIiwiaWF0IjoxNTE2MjM5MDIyfQ." +
		"SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"
	osWindows = "windows"

	telemetryEngineIaC          = "IaC"
	telemetryTypeHooksRemediate = "hooks-remediate"
)

type recordingTelemetry struct {
	calls []*wrappers.DataForAITelemetry
	err   error
}

func (r *recordingTelemetry) SendAIDataToLog(data *wrappers.DataForAITelemetry) error {
	r.calls = append(r.calls, data)
	return r.err
}

func resetHookGlobals(t *testing.T) {
	t.Helper()
	// Claude Code's own environment must not leak into the tests (they may run inside a Claude Code session).
	t.Setenv("CLAUDE_CODE_ENTRYPOINT", "")
	t.Setenv("CLAUDE_CODE_EXECPATH", "")
	prevSCA, prevKICS, prevSecrets, prevTel := scaScanner, kicsScanner, secretsScanner, telemetryWrapper
	t.Cleanup(func() {
		scaScanner = prevSCA
		kicsScanner = prevKICS
		secretsScanner = prevSecrets
		telemetryWrapper = prevTel
		guardrails.ResetBlastRadiusCount()
		guardrails.ResetTotalFileSizeCount()
	})
	scaScanner = nil
	kicsScanner = nil
	secretsScanner = nil
	telemetryWrapper = nil
	guardrails.ResetBlastRadiusCount()
	guardrails.ResetTotalFileSizeCount()
}

func setHomeDir(dir string) func() {
	const osWindows = "windows"
	if runtime.GOOS == osWindows {
		orig, had := os.LookupEnv("USERPROFILE")
		_ = os.Setenv("USERPROFILE", dir)
		return func() {
			if had {
				_ = os.Setenv("USERPROFILE", orig)
			} else {
				_ = os.Unsetenv("USERPROFILE")
			}
		}
	}
	orig, had := os.LookupEnv("HOME")
	_ = os.Setenv("HOME", dir)
	return func() {
		if had {
			_ = os.Setenv("HOME", orig)
		} else {
			_ = os.Unsetenv("HOME")
		}
	}
}

func writePolicy(t *testing.T, policy *guardrails.HooksPolicy) func() {
	t.Helper()
	data, err := json.Marshal(policy)
	if err != nil {
		t.Fatalf("marshal policy: %v", err)
	}
	dir := t.TempDir()
	cxDir := filepath.Join(dir, ".checkmarx")
	if err := os.MkdirAll(cxDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(cxDir, "policyhooks.json"), data, 0o644); err != nil {
		t.Fatalf("write policy: %v", err)
	}
	return setHomeDir(dir)
}

func currentOS() string {
	switch runtime.GOOS {
	case "darwin":
		return "mac"
	case osWindows:
		return osWindows
	default:
		return "linux"
	}
}

func TestSessionIDFromToolCall(t *testing.T) {
	claudeEv := agenthooks.ToolCallEvent{
		Raw: &claude.PreToolUseEvent{EventBase: claude.EventBase{SessionID: "S9"}},
	}
	if got := sessionIDFromToolCall(&claudeEv); got != "S9" {
		t.Errorf("claude raw: want S9, got %q", got)
	}
	if got := sessionIDFromToolCall(&agenthooks.ToolCallEvent{Raw: nil}); got != "" {
		t.Errorf("nil raw: want empty, got %q", got)
	}
	if got := sessionIDFromToolCall(&agenthooks.ToolCallEvent{Raw: "not-claude"}); got != "" {
		t.Errorf("non-claude raw: want empty, got %q", got)
	}
}

func TestCxWhenAgentIdle(t *testing.T) {
	v := cxWhenAgentIdle(agenthooks.AgentIdleEvent{Agent: agenthooks.AgentClaude})
	if !v.Proceed {
		t.Fatal("cxWhenAgentIdle should Resume (Proceed=true)")
	}
}

func TestCxBeforeToolCall_Blacklisted_Denies(t *testing.T) {
	resetHookGlobals(t)
	policy := guardrails.HooksPolicy{}
	policy.DefaultPolicy.BlacklistTools.Enabled = true
	policy.DefaultPolicy.BlacklistTools.Tools = []guardrails.BlacklistedTool{
		{Name: "rm -rf", OS: []string{currentOS()}, Category: "destructive", Risk: "wipes files"},
	}
	defer writePolicy(t, &policy)()

	v := cxBeforeToolCall(agenthooks.ToolCallEvent{
		Kind:    agenthooks.ToolKindShell,
		Command: "rm -rf /tmp/foo",
	})
	if v.Permit {
		t.Fatal("blacklisted shell should Deny")
	}
	if v.NeedsConfirm {
		t.Fatal("blacklist should hard-deny, not AskUser")
	}
	if v.Message == "" {
		t.Fatal("expected deny reason")
	}
}

func TestCxBeforeToolCall_ToolRule_AsksUser(t *testing.T) {
	resetHookGlobals(t)
	policy := guardrails.HooksPolicy{}
	policy.Tools.Enabled = true
	policy.Tools.Rules = []guardrails.ToolRule{{
		ID:          "t2",
		Tool:        []string{"mvn"},
		OS:          []string{currentOS()},
		ArgsInclude: []string{"compile", "test"},
	}}
	defer writePolicy(t, &policy)()

	v := cxBeforeToolCall(agenthooks.ToolCallEvent{
		Kind:    agenthooks.ToolKindShell,
		Command: "mvn unknown-goal",
	})
	if v.Permit {
		t.Fatal("unknown arg should not Permit")
	}
	if !v.NeedsConfirm {
		t.Fatal("unknown arg should AskUser (NeedsConfirm=true)")
	}
}

//nolint:goconst // test fixtures repeat values on purpose
func TestCxBeforeToolCall_SCAFinding_DeniesWithContext(t *testing.T) {
	resetHookGlobals(t)
	tel := &recordingTelemetry{}
	telemetryWrapper = tel
	scaScanner = sca.NewScannerWithFunc(func(string) (*ossrealtime.OssPackageResults, error) {
		return &ossrealtime.OssPackageResults{Packages: []ossrealtime.OssPackage{{
			PackageName: "lodash", PackageVersion: "4.17.21", Status: "Malicious",
		}}}, nil
	})

	v := cxBeforeToolCall(agenthooks.ToolCallEvent{
		Agent:   agenthooks.AgentClaude,
		Kind:    agenthooks.ToolKindShell,
		Command: "npm install lodash@4.17.21",
		Raw:     &claude.PreToolUseEvent{EventBase: claude.EventBase{SessionID: "sess-sca"}},
	})
	if v.Permit {
		t.Fatal("malicious install should Deny")
	}
	if v.Context == "" {
		t.Fatal("expected remediation Context")
	}
	if !strings.Contains(v.Message, "MALICIOUS") {
		t.Errorf("expected MALICIOUS in finding, got %q", v.Message)
	}
	if len(tel.calls) != 1 {
		t.Fatalf("expected 1 telemetry call, got %d", len(tel.calls))
	}
	if tel.calls[0].Engine != "oss" || tel.calls[0].ScanType != "oss" {
		t.Errorf("Engine/ScanType = %q/%q, want oss/oss", tel.calls[0].Engine, tel.calls[0].ScanType)
	}
}

func TestCxBeforeToolCall_CleanShell_Allows(t *testing.T) {
	resetHookGlobals(t)
	scaScanner = sca.NewScannerWithFunc(func(string) (*ossrealtime.OssPackageResults, error) {
		return &ossrealtime.OssPackageResults{Packages: []ossrealtime.OssPackage{{
			PackageName: "lodash", Status: "OK",
		}}}, nil
	})
	policy := guardrails.HooksPolicy{}
	policy.DefaultPolicy.BlacklistTools.Enabled = true
	policy.DefaultPolicy.BlacklistTools.Tools = []guardrails.BlacklistedTool{
		{Name: "rm -rf", OS: []string{currentOS()}, Category: "destructive", Risk: "bad"},
	}
	defer writePolicy(t, &policy)()

	v := cxBeforeToolCall(agenthooks.ToolCallEvent{
		Kind:    agenthooks.ToolKindShell,
		Command: "npm install lodash",
	})
	if !v.Permit {
		t.Fatalf("clean install should Allow, got Message=%q", v.Message)
	}
}

func TestCxBeforeFileEdit_CursorRead_SecretsReject(t *testing.T) {
	resetHookGlobals(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "secret.env")
	if err := os.WriteFile(path, []byte("TOKEN="+sampleJWT+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	v := cxBeforeFileEdit(agenthooks.FileEditEvent{
		Agent:    agenthooks.AgentCursor,
		FilePath: path,
		Changes:  nil,
	})
	if v.Permit {
		t.Fatal("Cursor read of secret file should RejectEdit")
	}
	if v.Message == "" {
		t.Fatal("expected rejection reason")
	}
}

func TestCxBeforeFileEdit_CursorRead_CleanAccept(t *testing.T) {
	resetHookGlobals(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "readme.md")
	if err := os.WriteFile(path, []byte("hello world\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	v := cxBeforeFileEdit(agenthooks.FileEditEvent{
		Agent:    agenthooks.AgentCursor,
		FilePath: path,
		Changes:  nil,
	})
	if !v.Permit {
		t.Fatalf("clean Cursor read should AcceptEdit, got Message=%q", v.Message)
	}
}

func TestCxBeforeFileEdit_BlastRadius_Rejects(t *testing.T) {
	resetHookGlobals(t)
	policy := guardrails.HooksPolicy{}
	policy.DefaultPolicy.BlastRadiusLimit = guardrails.BlastRadiusLimit{Enabled: true, Threshold: 1}
	defer writePolicy(t, &policy)()

	// Consume the single allowed write so the next edit is blocked.
	if blocked, _ := guardrails.CheckAndIncrementBlastRadius(); blocked {
		t.Fatal("first blast-radius increment should be allowed")
	}

	v := cxBeforeFileEdit(agenthooks.FileEditEvent{
		Agent:    agenthooks.AgentClaude,
		FilePath: "notes.txt",
		Changes:  []agenthooks.FileDiff{{Before: "", After: "hi"}},
	})
	if v.Permit {
		t.Fatal("edit past blast-radius threshold should RejectEdit")
	}
	if !strings.Contains(v.Message, "blast radius") {
		t.Errorf("expected blast radius reason, got %q", v.Message)
	}
}

func TestCxBeforeFileEdit_TotalFileSize_Rejects(t *testing.T) {
	resetHookGlobals(t)
	policy := guardrails.HooksPolicy{}
	policy.DefaultPolicy.ContextPolicy.Enabled = true
	policy.DefaultPolicy.ContextPolicy.FilesLimits = guardrails.FilesLimits{
		Enabled:            true,
		MaxTotalFileSizeKB: 1,
	}
	defer writePolicy(t, &policy)()

	big := strings.Repeat("a", 1100)
	v := cxBeforeFileEdit(agenthooks.FileEditEvent{
		Agent:    agenthooks.AgentClaude,
		FilePath: "notes.txt",
		Changes:  []agenthooks.FileDiff{{Before: "", After: big}},
	})
	if v.Permit {
		t.Fatal("oversized edit should RejectEdit")
	}
	if !strings.Contains(v.Message, "total file size") {
		t.Errorf("expected total file size reason, got %q", v.Message)
	}
}

func TestCxBeforeFileEdit_KICSFinding_RejectsWithContext(t *testing.T) {
	resetHookGlobals(t)
	tel := &recordingTelemetry{}
	telemetryWrapper = tel
	kicsScanner = kics.NewScannerWithFunc(func(string, string) ([]iacrealtime.IacRealtimeResult, error) {
		return []iacrealtime.IacRealtimeResult{{
			Title:        "Privileged Container",
			SimilarityID: "sim123",
			Severity:     "HIGH",
			Description:  "Container runs as privileged",
			Locations:    []realtimeengine.Location{{Line: 5}},
		}}, nil
	})

	v := cxBeforeFileEdit(agenthooks.FileEditEvent{
		Agent:     agenthooks.AgentClaude,
		SessionID: "kics-sess",
		FilePath:  "/project/Dockerfile",
		Changes:   []agenthooks.FileDiff{{Before: "", After: "FROM ubuntu\nUSER root\n"}},
	})
	if v.Permit {
		t.Fatal("KICS finding should RejectEdit")
	}
	if v.Context == "" {
		t.Fatal("expected remediation Context")
	}
	if !strings.Contains(v.Message, "KICS") {
		t.Errorf("expected KICS in reason, got %q", v.Message)
	}
	if len(tel.calls) != 2 {
		t.Fatalf("expected 2 telemetry calls (detect + remediate), got %d", len(tel.calls))
	}
	if tel.calls[0].Type != "hooks-detect" || tel.calls[0].Engine != telemetryEngineIaC {
		t.Errorf("detect telemetry = Type %q Engine %q", tel.calls[0].Type, tel.calls[0].Engine)
	}
	if tel.calls[1].Type != telemetryTypeHooksRemediate || tel.calls[1].Engine != telemetryEngineIaC {
		t.Errorf("remediate telemetry = Type %q Engine %q", tel.calls[1].Type, tel.calls[1].Engine)
	}
	if tel.calls[1].ProblemSeverity != "HIGH" {
		t.Errorf("ProblemSeverity = %q, want HIGH", tel.calls[1].ProblemSeverity)
	}
}

func TestCxBeforeFileEdit_SCAManifest_RejectsWithContext(t *testing.T) {
	resetHookGlobals(t)
	tel := &recordingTelemetry{}
	telemetryWrapper = tel
	scaScanner = sca.NewScannerWithFunc(func(string) (*ossrealtime.OssPackageResults, error) {
		return &ossrealtime.OssPackageResults{Packages: []ossrealtime.OssPackage{{
			PackageName: "evil-pkg", PackageVersion: "1.0.0", Status: "Malicious",
		}}}, nil
	})

	dir := t.TempDir()
	manifest := filepath.Join(dir, "package.json")
	before := `{"dependencies":{}}`
	after := `{"dependencies":{"evil-pkg":"1.0.0"}}`
	if err := os.WriteFile(manifest, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}

	v := cxBeforeFileEdit(agenthooks.FileEditEvent{
		Agent:     agenthooks.AgentClaude,
		SessionID: "sca-edit",
		FilePath:  manifest,
		WorkDir:   dir,
		Changes:   []agenthooks.FileDiff{{Before: before, After: after}},
	})
	if v.Permit {
		t.Fatal("malicious manifest edit should RejectEdit")
	}
	if v.Context == "" {
		t.Fatal("expected remediation Context")
	}
	if len(tel.calls) != 1 {
		t.Fatalf("expected 1 telemetry call, got %d", len(tel.calls))
	}
	if tel.calls[0].Engine != "oss" || tel.calls[0].ScanType != "oss" {
		t.Errorf("Engine/ScanType = %q/%q, want oss/oss", tel.calls[0].Engine, tel.calls[0].ScanType)
	}
}

func TestCxBeforeFileEdit_SecretsFinding_RejectsWithContext(t *testing.T) {
	resetHookGlobals(t)
	const secret = "ghp_hook_test_secret_value"
	tel := &recordingTelemetry{}
	telemetryWrapper = tel
	secretsScanner = secrets.NewScannerWithFunc(func(_, content, _ string) ([]secretsrealtime.SecretsRealtimeResult, error) {
		if strings.Contains(content, secret) {
			return []secretsrealtime.SecretsRealtimeResult{{
				Title:       "github-pat",
				Description: "GitHub personal access token",
				SecretValue: secret,
				Severity:    "Critical",
				Locations:   []realtimeengine.Location{{Line: 1}},
			}}, nil
		}
		return nil, nil
	})

	v := cxBeforeFileEdit(agenthooks.FileEditEvent{
		Agent:     agenthooks.AgentCopilotCLI,
		SessionID: "sec-sess",
		FilePath:  "config.env",
		WorkDir:   t.TempDir(),
		Changes:   []agenthooks.FileDiff{{Before: "", After: "TOKEN=" + secret}},
	})
	if v.Permit {
		t.Fatal("secret finding should RejectEdit")
	}
	if strings.Contains(v.Message, secret) || strings.Contains(v.Context, secret) {
		t.Fatal("verdict leaked the secret value")
	}
	if !strings.Contains(v.Context, "cx-devassist:cx-devassist-secrets") {
		t.Errorf("expected Copilot skill in context, got %q", v.Context)
	}
	if len(tel.calls) != 2 {
		t.Fatalf("expected 2 telemetry calls (detect + remediate), got %d", len(tel.calls))
	}
	if tel.calls[0].Type != "hooks-detect" || tel.calls[0].Engine != engineSecrets {
		t.Errorf("detect telemetry = Type %q Engine %q", tel.calls[0].Type, tel.calls[0].Engine)
	}
	if tel.calls[1].Type != telemetryTypeHooksRemediate || tel.calls[1].Engine != "Secrets" {
		t.Errorf("remediate telemetry = Type %q Engine %q", tel.calls[1].Type, tel.calls[1].Engine)
	}
}

func TestCxBeforeFileEdit_CleanEdit_Accepts(t *testing.T) {
	resetHookGlobals(t)
	v := cxBeforeFileEdit(agenthooks.FileEditEvent{
		Agent:    agenthooks.AgentClaude,
		FilePath: "notes.txt",
		Changes:  []agenthooks.FileDiff{{Before: "", After: "hello"}},
	})
	if !v.Permit {
		t.Fatalf("clean edit should AcceptEdit, got Message=%q", v.Message)
	}
}

func TestFullAfterContent(t *testing.T) {
	t.Run("write_op_returns_after", func(t *testing.T) {
		got := fullAfterContent("/no/such/file", agenthooks.FileDiff{Before: "", After: "new"})
		if string(got) != "new" {
			t.Errorf("got %q, want new", got)
		}
	})

	t.Run("exact_replace", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "f.txt")
		if err := os.WriteFile(path, []byte("hello world"), 0o600); err != nil {
			t.Fatal(err)
		}
		got := fullAfterContent(path, agenthooks.FileDiff{Before: "world", After: "there"})
		if string(got) != "hello there" {
			t.Errorf("got %q, want hello there", got)
		}
	})

	t.Run("crlf_normalized_replace", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "f.txt")
		if err := os.WriteFile(path, []byte("line1\r\nline2\r\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		// Diff region uses LF while file on disk uses CRLF.
		got := fullAfterContent(path, agenthooks.FileDiff{
			Before: "line1\nline2\n",
			After:  "line1\nline2-changed\n",
		})
		if !strings.Contains(string(got), "line2-changed") {
			t.Errorf("normalized replace failed, got %q", got)
		}
	})

	t.Run("missing_file_falls_back_to_after", func(t *testing.T) {
		got := fullAfterContent(filepath.Join(t.TempDir(), "missing.txt"), agenthooks.FileDiff{
			Before: "old", After: "snippet",
		})
		if string(got) != "snippet" {
			t.Errorf("got %q, want snippet", got)
		}
	})

	t.Run("unmatched_region_scans_normalized_after", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "f.txt")
		if err := os.WriteFile(path, []byte("unchanged content"), 0o600); err != nil {
			t.Fatal(err)
		}
		got := fullAfterContent(path, agenthooks.FileDiff{
			Before: "not-in-file", After: "proposed\r\nsnippet",
		})
		if string(got) != "proposed\nsnippet" {
			t.Errorf("got %q, want LF-normalized snippet", got)
		}
	})
}

func TestCxBeforePrompt_Secret_Rejects(t *testing.T) {
	resetHookGlobals(t)
	v := cxBeforePrompt(agenthooks.PromptEvent{Text: "here is my token " + sampleJWT})
	if v.Accept {
		t.Fatal("prompt with JWT should RejectPrompt")
	}
	if v.Message == "" {
		t.Fatal("expected rejection message")
	}
}

func TestCxBeforePrompt_Clean_Accepts(t *testing.T) {
	resetHookGlobals(t)
	v := cxBeforePrompt(agenthooks.PromptEvent{Text: "please refactor the helper"})
	if !v.Accept {
		t.Fatalf("clean prompt should AcceptPrompt, got Message=%q", v.Message)
	}
}

func TestPromptWorkspaceRoots(t *testing.T) {
	t.Run("cursor_with_roots", func(t *testing.T) {
		roots := []string{"/ws/a", "/ws/b"}
		got := promptWorkspaceRoots(&cursor.PromptPreEvent{
			EventBase: cursor.EventBase{WorkspaceRoots: roots},
		})
		if len(got) != 2 || got[0] != "/ws/a" || got[1] != "/ws/b" {
			t.Errorf("got %v, want %v", got, roots)
		}
	})

	t.Run("fallback_cwd", func(t *testing.T) {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		got := promptWorkspaceRoots(nil)
		if len(got) != 1 || got[0] != cwd {
			t.Errorf("got %v, want [%q]", got, cwd)
		}
	})

	t.Run("cursor_empty_roots_falls_back", func(t *testing.T) {
		cwd, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		got := promptWorkspaceRoots(&cursor.PromptPreEvent{})
		if len(got) != 1 || got[0] != cwd {
			t.Errorf("got %v, want [%q]", got, cwd)
		}
	})
}

func TestRegisterGuardrails_AndPassThrough(t *testing.T) {
	resetHookGlobals(t)

	RegisterGuardrails(
		&mock.JWTMockWrapper{},
		mock.FeatureFlagsMockWrapper{},
		mock.NewRealtimeScannerMockWrapper(),
		mock.TelemetryMockWrapper{},
	)
	if scaScanner == nil {
		t.Fatal("RegisterGuardrails should set scaScanner")
	}
	if kicsScanner == nil {
		t.Fatal("RegisterGuardrails should set kicsScanner")
	}
	if secretsScanner == nil {
		t.Fatal("RegisterGuardrails should set secretsScanner")
	}
	if telemetryWrapper == nil {
		t.Fatal("RegisterGuardrails should set telemetryWrapper")
	}

	RegisterPassThrough()
	if scaScanner != nil {
		t.Fatal("RegisterPassThrough should clear scaScanner")
	}
	if kicsScanner != nil {
		t.Fatal("RegisterPassThrough should clear kicsScanner")
	}
	if secretsScanner != nil {
		t.Fatal("RegisterPassThrough should clear secretsScanner")
	}
}

//nolint:goconst // test fixtures repeat values on purpose
func TestLogRemediationTelemetry(t *testing.T) {
	resetHookGlobals(t)

	t.Run("nil_wrapper_noop", func(t *testing.T) {
		telemetryWrapper = nil
		logRemediationTelemetry("Claude", "SCA", "High", "s1", "", "guidance") // must not panic
	})

	t.Run("sends_payload", func(t *testing.T) {
		tel := &recordingTelemetry{}
		telemetryWrapper = tel
		const ruleID = "1027"
		hooktelemetry.SetRemediationFindings([]string{ruleID, ruleID}, 2)
		logRemediationTelemetry("Cursor", "Asca", "Critical", "sess-9", "", "guidance")
		if len(tel.calls) != 1 {
			t.Fatalf("got %d calls, want 1", len(tel.calls))
		}
		got := tel.calls[0]
		if got.AIProvider != "Cursor" || got.Agent != "Cursor-cli" {
			t.Errorf("AIProvider/Agent = %q/%q", got.AIProvider, got.Agent)
		}
		if got.Engine != "Asca" || got.ScanType != "asca" {
			t.Errorf("Engine/ScanType = %q/%q", got.Engine, got.ScanType)
		}
		if got.Type != telemetryTypeHooksRemediate || got.SubType != "fixWithAIAssist" {
			t.Errorf("Type/SubType = %q/%q", got.Type, got.SubType)
		}
		assert.Equal(t, 2, got.TotalCount)
		assert.Equal(t, ruleID, (*got.EventAttributes)["vulnerabilityId"])
		if got.StatusResult != "Remediation completed successfully." {
			t.Errorf("StatusResult = %q", got.StatusResult)
		}
		if got.ProblemSeverity != "Critical" || got.AiAgentSessionId != "sess-9" {
			t.Errorf("severity/session = %q/%q", got.ProblemSeverity, got.AiAgentSessionId)
		}
	})

	t.Run("send_error_fail_open", func(t *testing.T) {
		tel := &recordingTelemetry{err: os.ErrPermission}
		telemetryWrapper = tel
		logRemediationTelemetry("Claude", "SCA", "High", "s2", "", "guidance") // must not panic
		if len(tel.calls) != 1 {
			t.Fatalf("got %d calls, want 1", len(tel.calls))
		}
	})
}

// setEmptyHomeDir redirects the OS-specific home-dir env var to a fresh empty
// temp directory so guardrail policy loading (~/.checkmarx/policyhooks.json)
// fails open deterministically, regardless of the real machine's home dir.
func setEmptyHomeDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		t.Setenv("USERPROFILE", dir)
	} else {
		t.Setenv("HOME", dir)
	}
}

func TestCxWhenAgentIdle_AlwaysResumes(t *testing.T) {
	verdict := cxWhenAgentIdle(agenthooks.AgentIdleEvent{})
	assert.True(t, verdict.Proceed)
}

func TestAgentToString(t *testing.T) {
	tests := []struct {
		name  string
		agent agenthooks.AgentID
		want  string
	}{
		{"claude", agenthooks.AgentClaude, "Claude"},
		{"copilot", agenthooks.AgentCopilot, "Copilot"},
		{"cursor", agenthooks.AgentCursor, "Cursor"},
		{"gemini", agenthooks.AgentGemini, "Gemini"},
		{"droid", agenthooks.AgentDroid, "Droid"},
		{"windsurf", agenthooks.AgentWindsurf, "Windsurf"},
		{"codex", agenthooks.AgentCodex, "Codex"},
		{"unknown", agenthooks.AgentID("something-else"), "Unknown"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, agentToString(tt.agent))
		})
	}
}

func TestNormalizeNewlines(t *testing.T) {
	assert.Equal(t, "a\nb\nc", normalizeNewlines("a\r\nb\rc"))
	assert.Equal(t, "no-newlines", normalizeNewlines("no-newlines"))
}

func TestFullAfterContent_FullWrite_ReturnsAfterAsIs(t *testing.T) {
	diff := agenthooks.FileDiff{Before: "", After: "brand new content"}
	got := fullAfterContent(filepath.Join(t.TempDir(), "missing.txt"), diff)
	assert.Equal(t, "brand new content", string(got))
}

func TestFullAfterContent_ExactReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.txt")
	assert.NoError(t, os.WriteFile(path, []byte("hello old world"), 0600))

	diff := agenthooks.FileDiff{Before: "old", After: "new"}
	got := fullAfterContent(path, diff)
	assert.Equal(t, "hello new world", string(got))
}

func TestFullAfterContent_LineEndingNormalizedReplacement(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.txt")
	assert.NoError(t, os.WriteFile(path, []byte("line1\r\nold-region\r\nline3"), 0600))

	diff := agenthooks.FileDiff{Before: "old-region\n", After: "new-region\n"}
	got := fullAfterContent(path, diff)
	assert.Equal(t, "line1\nnew-region\nline3", string(got))
}

func TestFullAfterContent_RegionNotFound_FallsBackToNormalizedAfter(t *testing.T) {
	path := filepath.Join(t.TempDir(), "file.txt")
	assert.NoError(t, os.WriteFile(path, []byte("completely unrelated content"), 0600))

	diff := agenthooks.FileDiff{Before: "not-present-anywhere", After: "fallback\r\ncontent"}
	got := fullAfterContent(path, diff)
	assert.Equal(t, "fallback\ncontent", string(got))
}

func TestFullAfterContent_MissingFileWithBefore_ReturnsAfter(t *testing.T) {
	diff := agenthooks.FileDiff{Before: "old", After: "new content"}
	got := fullAfterContent(filepath.Join(t.TempDir(), "missing.txt"), diff)
	assert.Equal(t, "new content", string(got))
}

func TestPromptWorkspaceRoots_CursorEventWithRoots(t *testing.T) {
	raw := &cursor.PromptPreEvent{EventBase: cursor.EventBase{WorkspaceRoots: []string{"/repo/a", "/repo/b"}}}
	roots := promptWorkspaceRoots(raw)
	assert.Equal(t, []string{"/repo/a", "/repo/b"}, roots)
}

func TestPromptWorkspaceRoots_NonCursorEvent_FallsBackToCwd(t *testing.T) {
	cwd, err := os.Getwd()
	assert.NoError(t, err)

	roots := promptWorkspaceRoots(nil)
	assert.Equal(t, []string{cwd}, roots)
}

func TestCxBeforeToolCall_NonShell_Allows(t *testing.T) {
	verdict := cxBeforeToolCall(agenthooks.ToolCallEvent{Kind: agenthooks.ToolKindBuiltin})
	assert.True(t, verdict.Permit)
}

func TestCxBeforeToolCall_ShellNoScanner_Allows(t *testing.T) {
	setEmptyHomeDir(t)
	scaScanner = nil

	verdict := cxBeforeToolCall(agenthooks.ToolCallEvent{Kind: agenthooks.ToolKindShell, Command: "ls -la"})
	assert.True(t, verdict.Permit)
}

func TestCxBeforeToolCall_ShellWithMaliciousPackage_DeniesWithContext(t *testing.T) {
	setEmptyHomeDir(t)
	prevScanner, prevTelemetry := scaScanner, telemetryWrapper
	defer func() { scaScanner, telemetryWrapper = prevScanner, prevTelemetry }()

	scaScanner = sca.NewScannerWithFunc(func(string) (*ossrealtime.OssPackageResults, error) {
		return &ossrealtime.OssPackageResults{
			Packages: []ossrealtime.OssPackage{{PackageName: "lodash", PackageVersion: "4.17.21", Status: "Malicious"}},
		}, nil
	})
	telemetryWrapper = mock.TelemetryMockWrapper{}

	verdict := cxBeforeToolCall(agenthooks.ToolCallEvent{Kind: agenthooks.ToolKindShell, Command: "npm install lodash@4.17.21"})
	assert.False(t, verdict.Permit)
	assert.Contains(t, verdict.Message, "MALICIOUS")
}

func TestCxBeforeFileEdit_CursorRead_NoSecrets_Accepts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "readme.txt")
	assert.NoError(t, os.WriteFile(path, []byte("just some plain text, nothing sensitive here"), 0600))

	verdict := cxBeforeFileEdit(agenthooks.FileEditEvent{Agent: agenthooks.AgentCursor, FilePath: path})
	assert.True(t, verdict.Permit)
}

func TestCxBeforeFileEdit_UnsupportedFileType_Accepts(t *testing.T) {
	setEmptyHomeDir(t)
	prevSca, prevKics, prevSecrets := scaScanner, kicsScanner, secretsScanner
	defer func() { scaScanner, kicsScanner, secretsScanner = prevSca, prevKics, prevSecrets }()
	scaScanner = nil
	kicsScanner = nil
	secretsScanner = nil

	path := filepath.Join(t.TempDir(), "notes.txt")
	ev := agenthooks.FileEditEvent{
		Agent:    agenthooks.AgentClaude,
		FilePath: path,
		Changes:  []agenthooks.FileDiff{{Before: "", After: "hello world"}},
	}

	verdict := cxBeforeFileEdit(ev)
	assert.True(t, verdict.Permit)
}

func TestCxBeforePrompt_Benign_Accepts(t *testing.T) {
	setEmptyHomeDir(t)
	verdict := cxBeforePrompt(agenthooks.PromptEvent{Text: "please explain how this function works"})
	assert.True(t, verdict.Accept)
}

func TestRegisterGuardrails_SetsScanners(t *testing.T) {
	prevSca, prevKics, prevSecrets, prevTelemetry := scaScanner, kicsScanner, secretsScanner, telemetryWrapper
	defer func() {
		scaScanner, kicsScanner, secretsScanner, telemetryWrapper = prevSca, prevKics, prevSecrets, prevTelemetry
	}()

	telemetry := mock.TelemetryMockWrapper{}
	RegisterGuardrails(&mock.JWTMockWrapper{}, &mock.FeatureFlagsMockWrapper{}, &mock.RealtimeScannerMockWrapper{}, telemetry)

	assert.NotNil(t, scaScanner)
	assert.NotNil(t, kicsScanner)
	assert.NotNil(t, secretsScanner)
	assert.Equal(t, telemetry, telemetryWrapper)
}

func TestRegisterPassThrough_ClearsScanners(t *testing.T) {
	prevSca, prevKics, prevSecrets := scaScanner, kicsScanner, secretsScanner
	defer func() { scaScanner, kicsScanner, secretsScanner = prevSca, prevKics, prevSecrets }()

	RegisterGuardrails(&mock.JWTMockWrapper{}, &mock.FeatureFlagsMockWrapper{}, &mock.RealtimeScannerMockWrapper{}, mock.TelemetryMockWrapper{})
	assert.NotNil(t, scaScanner)

	RegisterPassThrough()
	assert.Nil(t, scaScanner)
	assert.Nil(t, kicsScanner)
	assert.Nil(t, secretsScanner)
}

func TestLogRemediationTelemetry_NilWrapper_NoOp(t *testing.T) {
	prevTelemetry := telemetryWrapper
	defer func() { telemetryWrapper = prevTelemetry }()

	telemetryWrapper = nil
	assert.NotPanics(t, func() {
		logRemediationTelemetry("Claude", "SCA", "finding", "remediation", "", "guidance")
	})
}

func TestLogRemediationTelemetry_WithWrapper_Sends(t *testing.T) {
	prevTelemetry := telemetryWrapper
	defer func() { telemetryWrapper = prevTelemetry }()

	telemetryWrapper = mock.TelemetryMockWrapper{}
	assert.NotPanics(t, func() {
		logRemediationTelemetry("Claude", "SCA", "finding", "remediation", "", "guidance")
	})
}

// pipeStdio replaces os.Stdin/os.Stdout with temp files so agenthooks.Dispatch
// (which reads a real stdin JSON payload and writes a real stdout JSON verdict)
// can be driven end-to-end inside a unit test. Mirrors the helper of the same
// name in ast-cx-hooks's own codex_unified_test.go / copilot_unified_test.go.
func pipeStdio(t *testing.T, stdin string) func() string {
	t.Helper()

	inFile, err := os.CreateTemp("", "codex-stdin-*.json")
	assert.NoError(t, err)
	t.Cleanup(func() { _ = os.Remove(inFile.Name()) })
	_, err = inFile.WriteString(stdin)
	assert.NoError(t, err)
	_, err = inFile.Seek(0, 0)
	assert.NoError(t, err)

	outFile, err := os.CreateTemp("", "codex-stdout-*.json")
	assert.NoError(t, err)
	t.Cleanup(func() { _ = os.Remove(outFile.Name()) })

	origIn, origOut := os.Stdin, os.Stdout
	os.Stdin, os.Stdout = inFile, outFile
	t.Cleanup(func() { os.Stdin, os.Stdout = origIn, origOut })

	return func() string {
		_ = outFile.Sync()
		data, err := os.ReadFile(outFile.Name())
		assert.NoError(t, err)
		return string(data)
	}
}

// TestCodexApplyPatch_KICSFinding_DeniesEndToEnd drives a genuine Codex CLI
// "apply_patch" PreToolUse payload — a V4A "Add File" patch introducing a
// Terraform file with a real KICS-detectable misconfiguration (an S3 bucket
// with public-read ACL) — through the actual codex-pre-file-write route:
// real stdin decoding, real Codex V4A patch parsing (codexDiff /
// codexPatchFilePath in ast-cx-hooks), the real cxBeforeFileEdit guardrail,
// and the real KICS extension gate + delta logic, down to a stubbed
// container-scan call. This proves the same KICS wiring that protects Claude
// (see TestCxBeforeFileEdit_KICSFinding_RejectsWithContext) is equally live
// for Codex, not merely present in cxBeforeFileEdit's agent-agnostic code.
func TestCodexApplyPatch_KICSFinding_DeniesEndToEnd(t *testing.T) {
	resetHookGlobals(t)

	agenthooks.ClearRoutes()
	RegisterGuardrails(&mock.JWTMockWrapper{}, &mock.FeatureFlagsMockWrapper{}, &mock.RealtimeScannerMockWrapper{}, mock.TelemetryMockWrapper{})
	t.Cleanup(agenthooks.ClearRoutes)

	// RegisterGuardrails wires up real SCA/KICS scanners; swap KICS's underlying
	// scan for a stub (no Docker/Podman needed) and disable SCA so this test
	// isolates the KICS guardrail's Codex wiring only.
	kicsScanner = kics.NewScannerWithFunc(func(string, string) ([]iacrealtime.IacRealtimeResult, error) {
		return []iacrealtime.IacRealtimeResult{{
			Title:        "S3 Bucket Has Public Read Access",
			SimilarityID: "sim-s3-public-read",
			Severity:     "HIGH",
			Description:  "S3 Bucket has an ACL defined which allows public READ Access",
			Locations:    []realtimeengine.Location{{Line: 2}},
		}}, nil
	})
	scaScanner = nil
	secretsScanner = nil

	patch := "*** Begin Patch\n" +
		"*** Add File: main.tf\n" +
		"+resource \"aws_s3_bucket\" \"bad\" {\n" +
		"+  bucket = \"my-bad-bucket\"\n" +
		"+  acl    = \"public-read\"\n" +
		"+}\n" +
		"*** End Patch"

	reqBody := map[string]any{
		"session_id": "codex-kics-sess",
		"cwd":        t.TempDir(),
		"tool_name":  "apply_patch",
		"tool_input": map[string]string{"command": patch},
	}
	stdinBytes, err := json.Marshal(reqBody)
	assert.NoError(t, err)

	readStdout := pipeStdio(t, string(stdinBytes))

	origArgs := os.Args
	os.Args = []string{"cx", "codex-pre-file-write"}
	t.Cleanup(func() { os.Args = origArgs })

	agenthooks.Dispatch()

	out := readStdout()
	assert.Contains(t, out, `"permissionDecision":"deny"`)
	assert.Contains(t, out, "KICS")
}

func TestLogRemediationTelemetry_MissingGuidance(t *testing.T) {
	resetHookGlobals(t)
	tel := &recordingTelemetry{}
	telemetryWrapper = tel
	hooktelemetry.SetRemediationFindings([]string{"rule-id"}, 1)
	logRemediationTelemetry("Copilot", "Asca", "High", "session", "", "")
	if len(tel.calls) != 1 {
		t.Fatalf("got %d events, want 1", len(tel.calls))
	}
	event := tel.calls[0]
	if event.Status != "failure" || event.TotalCount != 0 ||
		event.StatusResult != "Remediation failed. Reason: remediation_instructions_missing, Error Code: None" ||
		(*event.EventAttributes)["reasonCode"] != "remediation_instructions_missing" {
		t.Fatalf("unexpected remediation failure: %+v", event)
	}
}
