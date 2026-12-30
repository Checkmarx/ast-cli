//go:build !integration

package commands

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hooktelemetry"
	"github.com/checkmarx/ast-cli/internal/credentialstore"
	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/checkmarx/ast-cli/internal/wrappers/configuration"
	"github.com/checkmarx/ast-cli/internal/wrappers/mock"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// The full runAuthLogin (browser + network) is out of scope; these cover the
// deterministic pieces: persistLogin and runAuthLogout.

// withTempConfigDir sandboxes viper at a temp config file and clears CX_APIKEY.
func withTempConfigDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	prev := viper.GetString(params.ConfigFilePathKey)
	viper.Set(params.ConfigFilePathKey, filepath.Join(dir, "checkmarxcli.yaml"))
	t.Setenv(params.AstAPIKeyEnv, "")
	t.Cleanup(func() { viper.Set(params.ConfigFilePathKey, prev) })
	return dir
}

// swapCredentialResolver binds a mock-backed resolver to the sandbox config
// path so credential reads/writes never reach the real OS keyring.
func swapCredentialResolver(t *testing.T) *mock.CredentialStoreMock {
	t.Helper()
	configPath, err := configuration.GetConfigFilePath()
	if err != nil {
		t.Fatalf("GetConfigFilePath failed: %v", err)
	}
	store := mock.NewCredentialStoreMock()
	credentialstore.SetDefaultResolverForTest(credentialstore.NewResolver(configPath, credentialstore.PolicyAuto, store))
	t.Cleanup(credentialstore.ResetForTest)
	return store
}

// newBufferedCmd returns a cobra command whose stdout/stderr are captured.
func newBufferedCmd() (*cobra.Command, *bytes.Buffer, *bytes.Buffer) {
	cmd := &cobra.Command{}
	var out, errOut bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errOut)
	return cmd, &out, &errOut
}

// readYamlKey reads any key directly from the sandbox yaml file.
func readYamlKey(t *testing.T, key string) string {
	t.Helper()
	configPath, err := configuration.GetConfigFilePath()
	if err != nil {
		t.Fatalf("GetConfigFilePath failed: %v", err)
	}
	yamlConfig, err := configuration.LoadConfig(configPath)
	if err != nil {
		return ""
	}
	if v, ok := yamlConfig[key].(string); ok {
		return v
	}
	return ""
}

// readYamlAPIKey reads cx_apikey directly from the sandbox yaml file.
func readYamlAPIKey(t *testing.T) string {
	t.Helper()
	return readYamlKey(t, params.AstAPIKey)
}

// Token must be saved to the yaml fallback but never echoed to stdout.

// persistLogin stores the token through the credential store (keyring in prod).

// Prompt is skipped only when a connection detail is passed as a flag; with no
// flags login always prompts (parity with cx configure, incl. re-login after logout).
func TestConnectionFlagsProvided(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want bool
	}{
		{"no flags", []string{}, false},
		{"base-uri", []string{"--base-uri", "https://x"}, true},
		{"base-auth-uri", []string{"--base-auth-uri", "https://x"}, true},
		{"tenant", []string{"--tenant", "t"}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := &cobra.Command{Use: "login", RunE: func(*cobra.Command, []string) error { return nil }}
			cmd.Flags().String(params.BaseURIFlag, "", "")
			cmd.Flags().String(params.BaseAuthURIFlag, "", "")
			cmd.Flags().String(params.TenantFlag, "", "")
			cmd.SetArgs(tc.args)
			if err := cmd.Execute(); err != nil {
				t.Fatalf("execute: %v", err)
			}
			if got := connectionFlagsProvided(cmd); got != tc.want {
				t.Errorf("connectionFlagsProvided() = %v, want %v", got, tc.want)
			}
		})
	}
}

// Logout clears cx_apikey and is idempotent.
func TestRunAuthLogout_ClearsYaml(t *testing.T) {
	dir := withTempConfigDir(t)
	swapCredentialResolver(t)
	configPath := filepath.Join(dir, "checkmarxcli.yaml")
	if err := configuration.SafeWriteSingleConfigKeyString(configPath, params.AstAPIKey, "stored-token"); err != nil {
		t.Fatalf("setup yaml write failed: %v", err)
	}

	cmd, out, _ := newBufferedCmd()
	if err := runAuthLogout(cmd, nil); err != nil {
		t.Fatalf("runAuthLogout failed: %v", err)
	}
	if got := readYamlAPIKey(t); got != "" {
		t.Errorf("expected yaml cx_apikey cleared, got %q", got)
	}
	if !strings.Contains(out.String(), "Successfully logged out of Checkmarx One server!") {
		t.Errorf("expected logout confirmation, got: %q", out.String())
	}

	// Idempotent: running again on empty storage must not error.
	if err := runAuthLogout(cmd, nil); err != nil {
		t.Fatalf("second runAuthLogout failed: %v", err)
	}
}

// Logout does not clear OAuth2 client credentials - they are intentionally left alone.
func TestRunAuthLogout_DoesNotClearClientCredentials(t *testing.T) {
	dir := withTempConfigDir(t)
	configPath := filepath.Join(dir, "checkmarxcli.yaml")
	if err := configuration.SafeWriteSingleConfigKeyString(configPath, params.AccessKeyIDConfigKey, "stored-client-id"); err != nil {
		t.Fatalf("setup client id write failed: %v", err)
	}
	if err := configuration.SafeWriteSingleConfigKeyString(configPath, params.AccessKeySecretConfigKey, "stored-client-secret"); err != nil {
		t.Fatalf("setup client secret write failed: %v", err)
	}

	cmd, _, _ := newBufferedCmd()
	if err := runAuthLogout(cmd, nil); err != nil {
		t.Fatalf("runAuthLogout failed: %v", err)
	}
	if got := readYamlKey(t, params.AccessKeyIDConfigKey); got != "stored-client-id" {
		t.Errorf("expected yaml cx_client_id preserved, got %q", got)
	}
	if got := readYamlKey(t, params.AccessKeySecretConfigKey); got != "stored-client-secret" {
		t.Errorf("expected yaml cx_client_secret preserved, got %q", got)
	}
}

// persistLogin saves the refresh token to the credential store.
func TestPersistLogin_SavesTokenAndPrintsSuccess(t *testing.T) {
	_ = withTempConfigDir(t)
	store := swapCredentialResolver(t)
	cmd, out, _ := newBufferedCmd()
	refreshToken := "refresh-token-abc123"

	if err := persistLogin(cmd, refreshToken); err != nil {
		t.Fatalf("persistLogin failed: %v", err)
	}

	if got := store.Store[credentialstore.CredentialAPIKey]; got != refreshToken {
		t.Errorf("expected token saved to credential store, got %q want %q", got, refreshToken)
	}
	if got := readYamlAPIKey(t); got != "" {
		t.Errorf("expected legacy yaml entry scrubbed, got %q", got)
	}

	if !strings.Contains(out.String(), "Successfully authenticated to Checkmarx One server!") {
		t.Errorf("expected success message, got: %q", out.String())
	}
}

// persistLogin does not echo the token to stdout
func TestPersistLogin_DoesNotEchoToken(t *testing.T) {
	_ = withTempConfigDir(t)
	cmd, out, _ := newBufferedCmd()
	refreshToken := "secret-refresh-token-12345"

	if err := persistLogin(cmd, refreshToken); err != nil {
		t.Fatalf("persistLogin failed: %v", err)
	}

	output := out.String()
	if strings.Contains(output, refreshToken) {
		t.Errorf("token should not be echoed to stdout, but got: %q", output)
	}
}

// persistLogin handles different token formats
func TestPersistLogin_DifferentTokenFormats(t *testing.T) {
	testTokens := []string{
		"eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9...",
		"simple-token",
		"token-with-special-chars-!@#$%^&*()",
	}

	for _, token := range testTokens {
		t.Run("token format", func(t *testing.T) {
			_ = withTempConfigDir(t)
			store := swapCredentialResolver(t)
			cmd, _, _ := newBufferedCmd()

			if err := persistLogin(cmd, token); err != nil {
				t.Fatalf("persistLogin failed for token %q: %v", token, err)
			}

			if got := store.Store[credentialstore.CredentialAPIKey]; got != token {
				t.Errorf("token mismatch for %q: got %q", token, got)
			}
		})
	}
}

// persistLogin prints success message to stdout
func TestPersistLogin_PrintsSuccessMessage(t *testing.T) {
	_ = withTempConfigDir(t)
	cmd, out, _ := newBufferedCmd()
	refreshToken := "test-token-456"

	if err := persistLogin(cmd, refreshToken); err != nil {
		t.Fatalf("persistLogin failed: %v", err)
	}

	output := out.String()
	if !strings.Contains(output, "Successfully authenticated to Checkmarx One server!") {
		t.Errorf("expected success message in output, got: %q", output)
	}
}

type telemetryAgentCase struct {
	name  string
	agent *string
	want  string
}

//nolint:goconst // test fixtures repeat values on purpose
func TestCompleteAuthLogin_TelemetryAgentAllowlist(t *testing.T) {
	t.Setenv(params.AgentVersionEnv, "fallback-agent")
	t.Setenv(params.CxPluginVersionEnv, "fallback-plugin")
	cases := []telemetryAgentCase{
		{name: "omitted"},
		{name: "blank", agent: testLoginAgent(" ")},
		{name: "default", agent: testLoginAgent("ASTCLI")},
		{name: "other", agent: testLoginAgent("Copilot-VSCode")},
		{name: "copilot", agent: testLoginAgent(" Copilot-cli "), want: "Copilot-cli"},
		{name: "claude", agent: testLoginAgent("claude-cli"), want: "Claude-cli"},
		{name: "cursor", agent: testLoginAgent("cursor-cli"), want: "Cursor-cli"},
		{name: "gemini", agent: testLoginAgent("gemini-cli"), want: "Gemini-cli"},
		{name: "codex", agent: testLoginAgent("codex-cli"), want: "Codex-cli"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { runTelemetryAgentAllowlistCase(t, tc) })
	}
}

func runTelemetryAgentAllowlistCase(t *testing.T, tc telemetryAgentCase) {
	const credential = "test-login-credential"
	withTempConfigDir(t)
	store := swapCredentialResolver(t)
	oldExpiry, oldSession := viper.Get(params.TokenExpirySecondsKey), viper.Get(params.SessionIDConfigKey)
	t.Cleanup(func() {
		viper.Set(params.TokenExpirySecondsKey, oldExpiry)
		viper.Set(params.SessionIDConfigKey, oldSession)
		wrappers.InvalidateAccessTokenCache()
	})
	viper.Set(params.TokenExpirySecondsKey, 120)
	viper.Set(params.SessionIDConfigKey, "")
	cmd := newAuthLoginCommand(nil)
	setTelemetryLoginFlags(t, cmd, tc.agent)
	calls := 0
	telemetry := mock.TelemetryMockWrapper{CustomSendAIDataToLog: func(data *wrappers.DataForAITelemetry) error {
		calls++
		if store.Store[credentialstore.CredentialAPIKey] != credential {
			t.Fatal("telemetry sent before credential was saved")
		}
		assertAuthenticationSuccessEvent(t, data, tc.want)
		assertLoginMetadata(t, data)
		return errors.New("telemetry unavailable")
	}}
	if err := completeAuthLogin(cmd, telemetry, credential, "test-access-token", "OAuth"); err != nil {
		t.Fatal(err)
	}
	assertAllowlistOutcome(t, tc.want, calls)
	if store.Store[credentialstore.CredentialAPIKey] != credential {
		t.Fatal("login credential was not saved")
	}
}

//nolint:goconst // test fixtures repeat values on purpose
func setTelemetryLoginFlags(t *testing.T, cmd *cobra.Command, agent *string) {
	t.Helper()
	for flag, value := range map[string]string{
		params.AgentVersionFlag: "1.2.3", params.CxPluginVersionFlag: "4.5.6", params.AIAgentSessionIDFlag: "current-session",
	} {
		if err := cmd.Flags().Set(flag, value); err != nil {
			t.Fatal(err)
		}
	}
	cmd.Flags().String(params.AgentFlag, params.DefaultAgent, "")
	if agent != nil {
		if err := cmd.Flags().Set(params.AgentFlag, *agent); err != nil {
			t.Fatal(err)
		}
	}
}

func assertAuthenticationSuccessEvent(t *testing.T, data *wrappers.DataForAITelemetry, want string) {
	t.Helper()
	if data.Agent != want || data.Type != authenticationEventType ||
		data.SubType != authenticationEventType || data.Status != hooktelemetry.StatusSuccess ||
		data.StatusResult != "Authentication successful." || data.AIProvider+"-cli" != want ||
		data.SessionID == "" || (*data.EventAttributes)["authMethod"] != "OAuth" {
		t.Fatalf("unexpected authentication telemetry: %+v", data)
	}
}

//nolint:goconst // test fixtures repeat values on purpose
func assertLoginMetadata(t *testing.T, data *wrappers.DataForAITelemetry) {
	t.Helper()
	if data.AgentVersion != "1.2.3" || data.CxPluginVersion != "4.5.6" ||
		data.AIProvider == "" || data.AiAgentSessionId != "current-session" ||
		(*data.EventAttributes)["aiAgentSessionId"] != "current-session" {
		t.Fatalf("missing login metadata: %+v", data)
	}
}

func assertAllowlistOutcome(t *testing.T, want string, calls int) {
	t.Helper()
	if want == "" {
		if calls != 0 || viper.GetString(params.SessionIDConfigKey) != "" {
			t.Fatal("non-eligible login sent telemetry or generated a session ID")
		}
	} else if calls != 1 || readYamlKey(t, params.SessionIDConfigKey) == "" {
		t.Fatal("eligible login should send one event and persist a session ID")
	}
}

func testLoginAgent(agent string) *string {
	return &agent
}

//nolint:goconst // test fixtures repeat values on purpose
func TestLoginTelemetryData_PluginContextFallback(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv(params.AgentVersionEnv, "")
	t.Setenv(params.CxPluginVersionEnv, "")
	dir := filepath.Join(home, ".checkmarx", "agent-logs", "claude")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "CX_AGENT_VERSION=2.1.4\nCX_PLUGIN_VERSION=1.0.5\nCX_PLUGIN_TYPE=CLI\n"
	if err := os.WriteFile(filepath.Join(dir, "cx_telemetry_context"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}

	cmd := newAuthLoginCommand(nil)
	data, _ := loginTelemetryData(cmd, "Claude-cli", "APIKey")
	if data.AgentVersion != "2.1.4" || data.CxPluginVersion != "1.0.5" {
		t.Fatalf("context file should fill missing versions: %+v", data)
	}

	if err := cmd.Flags().Set(params.AgentVersionFlag, "9.9.9"); err != nil {
		t.Fatal(err)
	}
	t.Setenv(params.CxPluginVersionEnv, "8.8.8")
	data, _ = loginTelemetryData(cmd, "Claude-cli", "APIKey")
	if data.AgentVersion != "9.9.9" || data.CxPluginVersion != "8.8.8" {
		t.Fatalf("flags and environment must win over the context file: %+v", data)
	}

	data, _ = loginTelemetryData(newAuthLoginCommand(nil), "Codex-cli", "APIKey")
	if data.AgentVersion != "" {
		t.Fatalf("another agent's context file must not be used: %+v", data)
	}
}

func TestRunAuthLogin_InvalidAPIKeyKeepsCredential(t *testing.T) {
	withTempConfigDir(t)
	store := swapCredentialResolver(t)
	const oldCredential = "existing-credential"
	store.Store[credentialstore.CredentialAPIKey] = oldCredential
	cmd, _, _ := newBufferedCmd()
	cmd.Flags().String(params.AstAPIKeyFlag, "", "")
	if err := cmd.Flags().Set(params.AstAPIKeyFlag, "not-a-token"); err != nil {
		t.Fatal(err)
	}
	if err := runAuthLogin(cmd, nil); err == nil {
		t.Fatal("expected API-key verification to fail")
	}
	if store.Store[credentialstore.CredentialAPIKey] != oldCredential {
		t.Fatal("invalid API key replaced the existing credential")
	}
}

func TestCompleteAuthLogin_CredentialSaveFailure(t *testing.T) {
	path := filepath.Join(withTempConfigDir(t), "checkmarxcli.yaml")
	store := mock.NewCredentialStoreMock()
	store.SetErr = errors.New("mock credential store failure")
	credentialstore.SetDefaultResolverForTest(credentialstore.NewResolver(path, credentialstore.PolicyRequired, store))
	t.Cleanup(credentialstore.ResetForTest)
	oldExpiry, oldSession := viper.Get(params.TokenExpirySecondsKey), viper.Get(params.SessionIDConfigKey)
	t.Cleanup(func() {
		viper.Set(params.TokenExpirySecondsKey, oldExpiry)
		viper.Set(params.SessionIDConfigKey, oldSession)
		wrappers.InvalidateAccessTokenCache()
	})
	viper.Set(params.TokenExpirySecondsKey, 120)
	viper.Set(params.SessionIDConfigKey, "previous-session")
	cmd, _, _ := newBufferedCmd()
	cmd.Flags().String(params.AgentFlag, params.DefaultAgent, "")
	if err := cmd.Flags().Set(params.AgentFlag, "copilot-cli"); err != nil {
		t.Fatal(err)
	}
	var event *wrappers.DataForAITelemetry
	telemetry := mock.TelemetryMockWrapper{CustomSendAIDataToLog: func(data *wrappers.DataForAITelemetry) error {
		event = data
		return nil
	}}
	if err := completeAuthLogin(cmd, telemetry, "test-credential", "test-access-token", "APIKey"); err == nil {
		t.Fatal("expected credential save to fail")
	}
	if event == nil || event.Status != hooktelemetry.StatusFailure || event.SessionID != "" ||
		!strings.HasPrefix(event.StatusResult, "Authentication failed. Reason: credential_save_failed, Error Code: ") ||
		(*event.EventAttributes)["reasonCode"] != loginCredentialSaveFailed {
		t.Fatalf("unexpected login failure: %+v", event)
	}
	if got := viper.GetString(params.SessionIDConfigKey); got != "previous-session" {
		t.Fatalf("existing session changed: %q", got)
	}
}

//nolint:goconst // test fixtures repeat values on purpose
func TestRunAuthLogin_UnsentFailureIsKeptForThePlugin(t *testing.T) {
	withTempConfigDir(t)
	swapCredentialResolver(t)
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	dir := filepath.Join(home, ".checkmarx", "agent-logs", "claude")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	queued := filepath.Join(dir, "cx_failed_logins.json")
	login := func(sendErr error) {
		cmd, _, _ := newBufferedCmd()
		cmd.Flags().String(params.AstAPIKeyFlag, "", "")
		cmd.Flags().String(params.AgentFlag, params.DefaultAgent, "")
		for flag, value := range map[string]string{params.AstAPIKeyFlag: "not-a-token", params.AgentFlag: "claude-cli"} {
			if err := cmd.Flags().Set(flag, value); err != nil {
				t.Fatal(err)
			}
		}
		telemetry := mock.TelemetryMockWrapper{CustomSendAIDataToLog: func(*wrappers.DataForAITelemetry) error {
			return sendErr
		}}
		if err := runAuthLogin(cmd, telemetry); err == nil {
			t.Fatal("expected API-key verification to fail")
		}
	}

	login(nil)
	if _, err := os.Stat(queued); !os.IsNotExist(err) {
		t.Fatalf("a failure cx sent must not be kept for the plugin: %v", err)
	}

	before := time.Now()
	login(errors.New("no token"))
	raw, err := os.ReadFile(queued)
	if err != nil {
		t.Fatal(err)
	}
	var failures []hooktelemetry.FailedLogin
	if err := json.Unmarshal(raw, &failures); err != nil {
		t.Fatal(err)
	}
	if len(failures) != 1 || failures[0].Method != "APIKey" || failures[0].Reason != apiKeyAuthenticationFailed ||
		failures[0].ErrorCode != "Unknown" || failures[0].At < float64(before.Unix()) {
		t.Fatalf("unexpected kept failure: %s", raw)
	}
}

func TestRunAuthLogin_FailureSendsTelemetry(t *testing.T) {
	withTempConfigDir(t)
	swapCredentialResolver(t)
	cases := []struct{ name, agent string }{{"eligible agent", "claude-cli"}, {"no agent", ""}}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) { runLoginFailureTelemetryCase(t, tc.agent) })
	}
}

func runLoginFailureTelemetryCase(t *testing.T, agent string) {
	cmd, _, _ := newBufferedCmd()
	cmd.Flags().String(params.AstAPIKeyFlag, "", "")
	cmd.Flags().String(params.AgentFlag, params.DefaultAgent, "")
	if err := cmd.Flags().Set(params.AstAPIKeyFlag, "not-a-token"); err != nil {
		t.Fatal(err)
	}
	if agent != "" {
		if err := cmd.Flags().Set(params.AgentFlag, agent); err != nil {
			t.Fatal(err)
		}
	}
	var events []*wrappers.DataForAITelemetry
	telemetry := mock.TelemetryMockWrapper{CustomSendAIDataToLog: func(data *wrappers.DataForAITelemetry) error {
		events = append(events, data)
		return nil
	}}
	if err := runAuthLogin(cmd, telemetry); err == nil {
		t.Fatal("expected API-key verification to fail")
	}
	if agent == "" {
		if len(events) != 0 {
			t.Fatalf("login without an agent sent telemetry: %+v", events)
		}
		return
	}
	if len(events) != 1 {
		t.Fatalf("got %d events, want 1", len(events))
	}
	assertAPIKeyFailureEvent(t, events[0])
}

func assertAPIKeyFailureEvent(t *testing.T, event *wrappers.DataForAITelemetry) {
	t.Helper()
	if event.Type != authenticationEventType || event.Agent != "Claude-cli" || event.AIProvider != "Claude" ||
		event.Status != hooktelemetry.StatusFailure || event.SessionID != "" ||
		!strings.HasPrefix(event.StatusResult, "Authentication failed. Reason: api_key_authentication_failed, Error Code: ") ||
		(*event.EventAttributes)["reasonCode"] != apiKeyAuthenticationFailed ||
		(*event.EventAttributes)["authMethod"] != "APIKey" {
		t.Fatalf("unexpected login failure telemetry: %+v", event)
	}
}

const noRotateMarkerKey = "cx_apikey_no_rotate"

// An --apikey login stores a long-lived key, which must be marked so token
// rotation never replaces it.
func TestPersistLoginCredential_MarksUserProvidedKey(t *testing.T) {
	_ = withTempConfigDir(t)
	store := swapCredentialResolver(t)
	cmd, _, _ := newBufferedCmd()

	if err := persistLoginCredential(cmd, "user-api-key", true); err != nil {
		t.Fatalf("persistLoginCredential failed: %v", err)
	}

	if got := store.Store[credentialstore.CredentialAPIKey]; got != "user-api-key" {
		t.Errorf("expected key saved to credential store, got %q", got)
	}
	if got := readYamlKey(t, noRotateMarkerKey); got == "" || strings.Contains(got, "user-api-key") {
		t.Errorf("expected a fingerprint marker that hides the key, got %q", got)
	}
}

// A browser login stores a refresh token that must keep rotating, and clears a
// marker left by an earlier --apikey login.
func TestPersistLoginCredential_BrowserLoginClearsMarker(t *testing.T) {
	_ = withTempConfigDir(t)
	_ = swapCredentialResolver(t)
	cmd, _, _ := newBufferedCmd()
	if err := persistLoginCredential(cmd, "user-api-key", true); err != nil {
		t.Fatalf("persistLoginCredential failed: %v", err)
	}

	if err := persistLogin(cmd, "browser-refresh-token"); err != nil {
		t.Fatalf("persistLogin failed: %v", err)
	}

	if got := readYamlKey(t, noRotateMarkerKey); got != "" {
		t.Errorf("expected marker cleared by browser login, got %q", got)
	}
}

func TestCompleteAuthLogin_APIKeyMethodMarksKey(t *testing.T) {
	_ = withTempConfigDir(t)
	_ = swapCredentialResolver(t)
	cmd, _, _ := newBufferedCmd()

	if err := completeAuthLogin(cmd, mock.TelemetryMockWrapper{}, "user-api-key", "access", authMethodAPIKey); err != nil {
		t.Fatalf("completeAuthLogin failed: %v", err)
	}

	if got := readYamlKey(t, noRotateMarkerKey); got == "" {
		t.Error("expected --apikey login to write the marker")
	}
}
