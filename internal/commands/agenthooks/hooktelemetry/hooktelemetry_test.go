//go:build !integration

package hooktelemetry

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gogit "github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/spf13/viper"
	"gotest.tools/assert"

	errorconstants "github.com/checkmarx/ast-cli/internal/constants/errors"
	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/checkmarx/ast-cli/internal/wrappers/mock"
)

// testRemotePassword is the password embedded in a credentialed remote URL fixture. It is read from the
// environment so no credential is hardcoded; any non-empty value exercises the stripping logic.
func testRemotePassword() string {
	if v := os.Getenv("CX_TEST_REMOTE_PASSWORD"); v != "" {
		return v
	}
	return "unused"
}

//nolint:goconst // test fixtures repeat values on purpose
func TestSanitizeRepoURL(t *testing.T) {
	credentialedURL := "https://user:" + testRemotePassword() + "@github.com/acme/repo"
	tests := []struct{ in, want string }{
		{"https://github.com/acme/repo.git", "https://github.com/acme/repo"},
		{"https://token@github.com/acme/repo.git", "https://github.com/acme/repo"},
		{credentialedURL, "https://github.com/acme/repo"},
		{"https://github.com/acme/repo?token=abc#frag", "https://github.com/acme/repo"},
		{"ssh://git@github.com:22/acme/repo.git", "https://github.com/acme/repo"},
		{"git@github.com:acme/repo.git", "https://github.com/acme/repo"},
		{"https://dev.azure.com:443/org/proj/_git/repo/", "https://dev.azure.com/org/proj/_git/repo"},
		{"https://github.com/acme/repo@v1", "https://github.com/acme/repo@v1"},
		{"https://token@github.com/acme/repo@v1", "https://github.com/acme/repo@v1"},
		{"https://github.com?token=abc", "https://github.com"},
		{"https://[::1]/acme/repo", "https://[::1]/acme/repo"},
		{"https://[::1]:8443/acme/repo.git", "https://[::1]/acme/repo"},
		{"ssh://git@[2001:db8::1]:22/acme/repo", "https://[2001:db8::1]/acme/repo"},
		{`C:\work\repo`, ""},
		{"/home/me/repo", ""},
		{"", ""},
	}
	for _, tt := range tests {
		assert.Equal(t, SanitizeRepoURL(tt.in), tt.want, "input %q", tt.in)
	}
}

//nolint:goconst // test fixtures repeat values on purpose
func TestScanSeveritySummary(t *testing.T) {
	highest, counts := ScanSeveritySummary([]string{"High", "critical", "High", "Low", "unknown"})
	assert.Equal(t, highest, "Critical")
	assert.Equal(t, counts, "Critical=1, High=2, Medium=0, Low=1, Info=0")

	highest, counts = ScanSeveritySummary(nil)
	assert.Equal(t, highest, "")
	assert.Equal(t, counts, "Critical=0, High=0, Medium=0, Low=0, Info=0")
}

func TestFailureResult(t *testing.T) {
	assert.Equal(t, FailureResult("Scan", "scanner_error", "Unavailable"), "Scan failed. Reason: scanner_error, Error Code: Unavailable")
}

func TestErrorCode(t *testing.T) {
	assert.Equal(t, ErrorCode(nil), ErrorCodeNone)
	assert.Equal(t, ErrorCode(context.DeadlineExceeded), "DeadlineExceeded")
	assert.Equal(t, ErrorCode(errors.New("boom")), errorCodeUnknown)
}

func TestLogScan(t *testing.T) {
	t.Setenv("CX_COPILOT_HOST", "")
	var events []*wrappers.DataForAITelemetry
	tel := mock.TelemetryMockWrapper{CustomSendAIDataToLog: func(data *wrappers.DataForAITelemetry) error {
		events = append(events, data)
		return nil
	}}
	LogScan(nil, "Claude", "Asca", "sess-1", "", []string{"High"}) // must not panic
	LogScan(tel, "Claude", "Asca", "sess-1", "", []string{"HIGH", "Low"})
	LogScan(tel, "Cursor", "IaC", "", "", nil)
	assert.Equal(t, len(events), 2)

	withFindings := events[0]
	assert.Equal(t, withFindings.Type, "hooks-detect")
	assert.Equal(t, withFindings.SubType, "scan")
	assert.Equal(t, withFindings.APIVersion, APIVersionV2)
	assert.Equal(t, withFindings.Engine, "Asca")
	assert.Equal(t, withFindings.ScanType, "asca")
	assert.Equal(t, withFindings.Agent, "Claude-CLI")
	assert.Equal(t, withFindings.AIProvider, "Claude")
	assert.Equal(t, withFindings.TotalCount, 2)
	assert.Equal(t, withFindings.ProblemSeverity, "High")
	assert.Equal(t, withFindings.StatusResult, "Critical=0, High=1, Medium=0, Low=1, Info=0")
	assert.Equal(t, withFindings.Status, StatusSuccess)
	assert.Equal(t, withFindings.AiAgentSessionId, "sess-1")
	assert.Equal(t, (*withFindings.EventAttributes)["aiAgentSessionId"], "sess-1")

	clean := events[1]
	assert.Equal(t, clean.TotalCount, 0)
	assert.Equal(t, clean.ProblemSeverity, "")
	assert.Equal(t, clean.StatusResult, "Critical=0, High=0, Medium=0, Low=0, Info=0")
	_, hasSession := (*clean.EventAttributes)["aiAgentSessionId"]
	assert.Assert(t, !hasSession)
}

func TestLogScanTotalCountMatchesTheSeveritiesReported(t *testing.T) {
	t.Setenv("CX_COPILOT_HOST", "")
	var event *wrappers.DataForAITelemetry
	tel := mock.TelemetryMockWrapper{CustomSendAIDataToLog: func(data *wrappers.DataForAITelemetry) error {
		event = data
		return nil
	}}
	LogScan(tel, "Claude", "Asca", "", "", []string{"High", "Unrecognised", ""})
	assert.Equal(t, event.TotalCount, 1)
	assert.Equal(t, event.StatusResult, "Critical=0, High=1, Medium=0, Low=0, Info=0")
}

func TestPluginContext(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".checkmarx", "agent-logs", "cursor")
	assert.NilError(t, os.MkdirAll(dir, 0o755))
	content := "CX_AGENT_VERSION=2026.11.3\nCX_PLUGIN_VERSION=1.0.4\nCX_PLUGIN_TYPE=CLI\nCX_OTHER=x\nCX_PLUGIN_TYPE_BAD=a b\n"
	assert.NilError(t, os.WriteFile(filepath.Join(dir, pluginContextFile), []byte(content), 0o600))

	got := PluginContext("Cursor-CLI")
	assert.DeepEqual(t, got, map[string]string{"agentVersion": "2026.11.3", "cxPluginVersion": "1.0.4", "pluginType": "CLI"})
	assert.Equal(t, len(PluginContext("Claude-CLI")), 0, "no context file for this agent")
	assert.Equal(t, len(PluginContext("Unknown")), 0)

	assert.NilError(t, os.WriteFile(filepath.Join(dir, pluginContextFile), []byte("CX_AGENT_VERSION=1;rm\n"), 0o600))
	assert.Equal(t, len(PluginContext("Cursor-CLI")), 0, "values outside the allowed character set are dropped")
}

//nolint:goconst // test fixtures repeat values on purpose
func TestQueueFailedLogin(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".checkmarx", "agent-logs", "claude")
	path := filepath.Join(dir, failedLoginsFile)

	assert.NilError(t, QueueFailedLogin("Claude-CLI", FailedLogin{Method: "APIKey", At: 1}))
	_, err := os.Stat(path)
	assert.Assert(t, os.IsNotExist(err), "nothing is kept when the plugin has no state directory")

	assert.NilError(t, os.MkdirAll(dir, 0o755))
	assert.NilError(t, QueueFailedLogin("Unknown", FailedLogin{Method: "APIKey", At: 1}))
	_, err = os.Stat(path)
	assert.Assert(t, os.IsNotExist(err), "nothing is kept for an unknown agent")

	for at := 1; at <= 4; at++ {
		failure := FailedLogin{Method: "APIKey", Reason: "api_key_authentication_failed", ErrorCode: errorCodeUnknown, At: float64(at)}
		assert.NilError(t, QueueFailedLogin("Claude-CLI", failure))
	}
	raw, err := os.ReadFile(path)
	assert.NilError(t, err)
	assert.Equal(t, string(raw), `[`+
		`{"method":"APIKey","reason":"api_key_authentication_failed","errorCode":"Unknown","at":2},`+
		`{"method":"APIKey","reason":"api_key_authentication_failed","errorCode":"Unknown","at":3},`+
		`{"method":"APIKey","reason":"api_key_authentication_failed","errorCode":"Unknown","at":4}]`,
		"only the most recent failures are kept")

	assert.NilError(t, os.WriteFile(path, []byte("not json"), 0o600))
	assert.NilError(t, QueueFailedLogin("Claude-CLI", FailedLogin{Method: "OAuth", Reason: "browser_authentication_failed", ErrorCode: errorCodeUnknown, At: 5}))
	raw, err = os.ReadFile(path)
	assert.NilError(t, err)
	assert.Equal(t, string(raw), `[{"method":"OAuth","reason":"browser_authentication_failed","errorCode":"Unknown","at":5}]`,
		"an unreadable file is replaced")
}

func TestEnrich(t *testing.T) {
	dir := t.TempDir()
	repo, err := gogit.PlainInit(dir, false)
	assert.NilError(t, err)
	_, err = repo.CreateRemote(&config.RemoteConfig{Name: "origin", URLs: []string{"https://token@github.com/acme/repo.git"}})
	assert.NilError(t, err)

	t.Setenv(params.AgentVersionEnv, " 2.1.4 ")
	t.Setenv(params.CxPluginVersionEnv, "1.0.3")
	t.Setenv(params.PluginTypeEnv, "CLI")
	original := viper.GetString(params.SessionIDConfigKey)
	defer viper.Set(params.SessionIDConfigKey, original)
	viper.Set(params.SessionIDConfigKey, "sess-123")

	data := &wrappers.DataForAITelemetry{Type: "hooks-detect"}
	Enrich(data, dir)

	assert.Equal(t, data.AgentVersion, "2.1.4")
	assert.Equal(t, data.CxPluginVersion, "1.0.3")
	assert.Equal(t, data.PluginType, "CLI")
	assert.Equal(t, data.SessionID, "sess-123")
	assert.Equal(t, data.RepoURL, "https://github.com/acme/repo")
	assert.Equal(t, data.Status, StatusSuccess)
}

//nolint:goconst // test fixtures repeat values on purpose
func TestRemediationFindings(t *testing.T) {
	SetRemediationFindings([]string{"CVE-1", " ", "CVE-2", "CVE-1"}, 4)
	ids, count := TakeRemediationFindings()
	assert.Equal(t, ids, "CVE-1,CVE-2")
	assert.Equal(t, count, 4)

	ids, count = TakeRemediationFindings()
	assert.Equal(t, ids, "")
	assert.Equal(t, count, 0)

	many := make([]string, 0, maxFindingIDs+5)
	for i := 0; i < maxFindingIDs+5; i++ {
		many = append(many, "id"+string(rune('a'+i)))
	}
	SetRemediationFindings(many, len(many))
	ids, count = TakeRemediationFindings()
	assert.Equal(t, len(strings.Split(ids, ",")), maxFindingIDs)
	assert.Equal(t, count, len(many))
}

func TestEnrichToleratesMissingContext(t *testing.T) {
	Enrich(nil, "") // must not panic
	data := &wrappers.DataForAITelemetry{Status: "failure"}
	Enrich(data, t.TempDir()) // not a git repo
	assert.Equal(t, data.RepoURL, "")
	assert.Equal(t, data.Status, "failure", "an explicit status is kept")
}

func TestIgnoreFlags(t *testing.T) {
	t.Setenv("PLUGIN_ROOT", "")
	t.Setenv("CX_COPILOT_HOST", "vscode")
	t.Setenv(params.AgentVersionEnv, " 1.2.3 ")
	t.Setenv(params.CxPluginVersionEnv, "2.3.4")
	t.Setenv(params.PluginTypeEnv, "CLI")

	want := " --optional-flags \"aiProvider=Copilot;agent=Copilot-VSCode;aiAgentSessionId=session-1;agentVersion=1.2.3;cxPluginVersion=2.3.4;pluginType=CLI\""
	assert.Equal(t, IgnoreFlags("Copilot", "session-1"), want)

	t.Setenv(params.AgentVersionEnv, "1;pluginType=unexpected")
	t.Setenv(params.CxPluginVersionEnv, "")
	assert.Equal(t, IgnoreFlags("Cursor", "invalid session"), " --optional-flags \"aiProvider=Cursor;agent=Cursor-CLI;pluginType=CLI\"")
	assert.Equal(t, IgnoreFlags("", ""), "")
}

func TestLogScanFailure(t *testing.T) {
	t.Setenv("CX_COPILOT_HOST", "")
	var events []*wrappers.DataForAITelemetry
	tel := mock.TelemetryMockWrapper{CustomSendAIDataToLog: func(data *wrappers.DataForAITelemetry) error {
		events = append(events, data)
		return nil
	}}
	LogScanFailure(tel, "Copilot", "Secrets", "session", "", context.DeadlineExceeded)
	LogScanFailure(tel, "Copilot", "Secrets", "session", "", errors.New(errorconstants.RealtimeEngineNotAvailable))
	assert.Equal(t, len(events), 1)
	event := events[0]
	assert.Equal(t, event.Type, "hooks-detect")
	assert.Equal(t, event.Status, StatusFailure)
	assert.Equal(t, event.APIVersion, "v2")
	assert.Equal(t, event.TotalCount, 0)
	assert.Equal(t, event.ProblemSeverity, "")
	assert.Equal(t, event.Agent, "Copilot-CLI")
	assert.Equal(t, event.StatusResult, "Scan failed. Reason: scanner_timeout, Error Code: DeadlineExceeded")
	assert.Equal(t, (*event.EventAttributes)["reasonCode"], "scanner_timeout")
}
