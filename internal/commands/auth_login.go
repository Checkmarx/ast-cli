package commands

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/MakeNowJust/heredoc"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hooktelemetry"
	"github.com/checkmarx/ast-cli/internal/credentialstore"
	"github.com/checkmarx/ast-cli/internal/logger"
	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/checkmarx/ast-cli/internal/wrappers/configuration"
	"github.com/pkg/errors"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// defaultLoginClientID is the public PKCE client used for CLI login; its
// localhost callbacks are whitelisted and it needs no client secret.
const defaultLoginClientID = "cx-mcp-client"

// configFilePerm: owner-only, since the file holds a long-lived refresh token.
const configFilePerm = 0o600

func newAuthLoginCommand(telemetryWrapper wrappers.TelemetryWrapper) *cobra.Command {
	if transport, ok := telemetryWrapper.(*wrappers.TelemetryHTTPWrapper); ok {
		telemetryWrapper = transport.ForAgentHooks()
	}
	cmd := &cobra.Command{
		Use:   "login",
		Short: "Authenticate to Checkmarx One via browser-based OAuth or API key",
		Long: "Opens the default browser, walks the user through the Checkmarx One IAM login " +
			"(including MFA), and stores the resulting refresh token securely in the OS keyring " +
			"under the api-key credential slot — the same slot cx configure writes to, so every " +
			"other command picks it up automatically.\n\n" +
			"Browser sign-in requires --tenant and --base-uri (or --base-auth-uri). Pass them as flags, or run " +
			"cx auth login with none and it prompts for the missing ones like cx configure.\n\n" +
			"Use --apikey for API-key sign-in. A successful login with a supported --agent sends authentication telemetry.",
		Example: heredoc.Doc(`
			# With flags — stores the refresh token in the OS keyring
			$ cx auth login --base-uri https://<region>.ast.checkmarx.net --tenant my-tenant

			# Sign in with an API key
			$ cx auth login --apikey <key> --agent=copilot-cli

			# No flags — prompts for base URI / tenant, then opens the browser
			$ cx auth login

			# Print the authorization URL instead of opening a browser
			$ cx auth login --base-uri https://<region>.ast.checkmarx.net --tenant my-tenant --no-browser
		`),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(`
				https://checkmarx.com/resource/documents/en/34965-68627-auth.html
			`),
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runAuthLogin(cmd, telemetryWrapper)
		},
	}
	cmd.Flags().Int(params.LoginPortFlag, 0, params.LoginPortFlagUsage)
	cmd.Flags().Bool(params.LoginNoBrowserFlag, false, params.LoginNoBrowserFlagUsage)
	cmd.Flags().String(params.AgentVersionFlag, "", "Agent version attached to login telemetry")
	cmd.Flags().String(params.CxPluginVersionFlag, "", "Checkmarx plugin version attached to login telemetry")
	cmd.Flags().String(params.AIAgentSessionIDFlag, "", "Current agent session ID attached to login telemetry")

	return cmd
}

func runAuthLogin(cmd *cobra.Command, telemetryWrapper wrappers.TelemetryWrapper) (resultErr error) {
	method, failureReason := authMethodOAuth, browserAuthenticationFailed
	defer func() {
		if resultErr == nil {
			return
		}
		agent := loginTelemetryAgent(cmd)
		if agent == "" {
			return
		}
		logger.PrintfIfVerbose("Login failure: agent=%s authMethod=%s reasonCode=%s", agent, method, failureReason)
		// completeAuthLogin already reported the credential-save failure.
		if failureReason != loginCredentialSaveFailed {
			sendLoginFailureTelemetry(cmd, telemetryWrapper, agent, method, failureReason, resultErr)
		}
	}()
	if cmd.Flags().Changed(params.AstAPIKeyFlag) {
		method, failureReason = authMethodAPIKey, apiKeyAuthenticationFailed
		apiKey, err := cmd.Flags().GetString(params.AstAPIKeyFlag)
		if err != nil || strings.TrimSpace(apiKey) == "" {
			return errors.New("--apikey requires a nonempty API key")
		}
		accessToken, err := wrappers.ExchangeLoginAPIKey(apiKey)
		if err != nil {
			return err
		}
		failureReason = loginCredentialSaveFailed
		return completeAuthLogin(cmd, telemetryWrapper, apiKey, accessToken, method)
	}

	// Prompt for connection details like cx configure when none were passed as
	// flags, so a re-login can still review/change base-uri / tenant.
	if !connectionFlagsProvided(cmd) {
		configuration.PromptAuthConnection()
	}

	// Force explicit --tenant/--base-* to win over the realm in any stored key.
	// Set after the prompt so the prompt's write isn't persisted here.
	previousOverride := viper.GetBool(params.ApikeyOverrideFlag)
	viper.Set(params.ApikeyOverrideFlag, true)
	realmURL, err := wrappers.GetRealmURL()
	viper.Set(params.ApikeyOverrideFlag, previousOverride)
	if err != nil {
		return errors.Wrap(err, "failed to resolve IAM realm URL")
	}

	port, _ := cmd.Flags().GetInt(params.LoginPortFlag)
	noBrowser, _ := cmd.Flags().GetBool(params.LoginNoBrowserFlag)

	tokens, err := wrappers.LoginWithPKCE(context.Background(), wrappers.PKCELoginOptions{
		RealmURL:    realmURL,
		ClientID:    defaultLoginClientID,
		Port:        port,
		OpenBrowser: !noBrowser,
	})
	if err != nil {
		return err
	}

	failureReason = loginCredentialSaveFailed
	return completeAuthLogin(cmd, telemetryWrapper, tokens.RefreshToken, tokens.AccessToken, method)
}

func loginTelemetryAgent(cmd *cobra.Command) string {
	if !cmd.Flags().Changed(params.AgentFlag) {
		return ""
	}
	agent, _ := cmd.Flags().GetString(params.AgentFlag)
	switch strings.ToLower(strings.TrimSpace(agent)) {
	case "copilot-cli":
		return agentCopilotCLI
	case "claude-cli":
		return agentClaudeCLI
	case "cursor-cli":
		return agentCursorCLI
	case "gemini-cli":
		return agentGeminiCLI
	case "codex-cli":
		return agentCodexCLI
	default:
		return ""
	}
}

// The authMethod values and the telemetry agent labels a CLI login reports.
const (
	authMethodOAuth  = "OAuth"
	authMethodAPIKey = "APIKey"

	browserAuthenticationFailed = "browser_authentication_failed"
	apiKeyAuthenticationFailed  = "api_key_authentication_failed"

	agentCopilotCLI = "Copilot-cli"
	agentClaudeCLI  = "Claude-cli"
	agentCursorCLI  = "Cursor-cli"
	agentGeminiCLI  = "Gemini-cli"
	agentCodexCLI   = "Codex-cli"
)

const loginCredentialSaveFailed = "credential_save_failed"

func completeAuthLogin(cmd *cobra.Command, telemetryWrapper wrappers.TelemetryWrapper, credential, accessToken, authMethod string) error {
	err := persistLoginCredential(cmd, credential, authMethod == authMethodAPIKey)
	sendLoginTelemetry(cmd, telemetryWrapper, accessToken, authMethod, err)
	return err
}

func sendLoginTelemetry(cmd *cobra.Command, telemetryWrapper wrappers.TelemetryWrapper, accessToken, authMethod string, saveErr error) {
	agent := loginTelemetryAgent(cmd)
	if telemetryWrapper == nil || agent == "" || accessToken == "" {
		return
	}
	wrappers.CacheAuthenticatedAccessToken(accessToken)
	data, attrs := loginTelemetryData(cmd, agent, authMethod)
	if saveErr != nil {
		data.Status = hooktelemetry.StatusFailure
		data.StatusResult = hooktelemetry.FailureResult("Authentication", loginCredentialSaveFailed, hooktelemetry.ErrorCode(saveErr))
		attrs["reasonCode"] = loginCredentialSaveFailed
	} else {
		data.SessionID = wrappers.GetSessionID()
	}
	if err := telemetryWrapper.SendAIDataToLog(data); err != nil {
		logger.PrintIfVerbose("Failed to send authentication telemetry: " + err.Error())
	}
}

// loginFailureTokenTimeout bounds how long reporting a failed sign-in may wait on IAM for a stored token,
// the same cap a hook telemetry POST has.
const loginFailureTokenTimeout = time.Second

// storedAccessTokenWithin returns a token for the stored credential, or "" when there is none or IAM does
// not answer within the timeout.
func storedAccessTokenWithin(timeout time.Duration) string {
	result := make(chan string, 1)
	go func() {
		token, err := wrappers.GetAccessToken()
		if err != nil {
			token = ""
		}
		result <- strings.TrimSpace(token)
	}()
	select {
	case token := <-result:
		return token
	case <-time.After(timeout):
		return ""
	}
}

// sendLoginFailureTelemetry reports a sign-in that never produced a token. It is best effort: auth login
// runs in a fresh process, while hook telemetry posts through a short-lived in-memory token cache.
// Seed that cache from any stored credential so a failed re-login can still report the failure. A
// signed-out cx has no token to post with, so a failure it cannot send is left for the agent's Dev
// Assist plugin to send after the next successful sign-in.
func sendLoginFailureTelemetry(cmd *cobra.Command, telemetryWrapper wrappers.TelemetryWrapper, agent, authMethod, reason string, loginErr error) {
	if telemetryWrapper == nil {
		return
	}
	failedAt := time.Now()
	if token := storedAccessTokenWithin(loginFailureTokenTimeout); token != "" {
		wrappers.CacheAuthenticatedAccessToken(token)
	}
	errorCode := hooktelemetry.ErrorCode(loginErr)
	data, attrs := loginTelemetryData(cmd, agent, authMethod)
	data.Status = hooktelemetry.StatusFailure
	data.StatusResult = hooktelemetry.FailureResult("Authentication", reason, errorCode)
	attrs["reasonCode"] = reason
	if err := telemetryWrapper.SendAIDataToLog(data); err != nil {
		logger.PrintIfVerbose("Failed to send authentication failure telemetry: " + err.Error())
		failure := hooktelemetry.FailedLogin{
			Method:    authMethod,
			Reason:    reason,
			ErrorCode: errorCode,
			At:        float64(failedAt.UnixNano()) / float64(time.Second),
		}
		if queueErr := hooktelemetry.QueueFailedLogin(agent, failure); queueErr != nil {
			logger.PrintIfVerbose("Failed to keep the authentication failure for the plugin: " + queueErr.Error())
		}
	}
}

// loginTelemetryData builds the successful authentication event; callers adjust it for failures.
func loginTelemetryData(cmd *cobra.Command, agent, authMethod string) (*wrappers.DataForAITelemetry, wrappers.EventAttributes) {
	attrs := wrappers.EventAttributes{"authMethod": authMethod}
	agentSessionID, _ := cmd.Flags().GetString(params.AIAgentSessionIDFlag)
	agentSessionID = strings.TrimSpace(agentSessionID)
	if agentSessionID != "" {
		attrs["aiAgentSessionId"] = agentSessionID
	}
	agentVersion, _ := cmd.Flags().GetString(params.AgentVersionFlag)
	agentVersion = strings.TrimSpace(agentVersion)
	if agentVersion == "" {
		agentVersion = strings.TrimSpace(os.Getenv(params.AgentVersionEnv))
	}
	pluginVersion, _ := cmd.Flags().GetString(params.CxPluginVersionFlag)
	pluginVersion = strings.TrimSpace(pluginVersion)
	if pluginVersion == "" {
		pluginVersion = strings.TrimSpace(os.Getenv(params.CxPluginVersionEnv))
	}
	// The developer runs the API-key login in their own terminal, where neither flags nor the
	// plugin's environment carry the versions; the plugin records them in its context file.
	if agentVersion == "" || pluginVersion == "" {
		pluginContext := hooktelemetry.PluginContext(agent)
		if agentVersion == "" {
			agentVersion = pluginContext["agentVersion"]
		}
		if pluginVersion == "" {
			pluginVersion = pluginContext["cxPluginVersion"]
		}
	}
	data := &wrappers.DataForAITelemetry{
		Type:             authenticationEventType,
		SubType:          authenticationEventType,
		Status:           hooktelemetry.StatusSuccess,
		StatusResult:     "Authentication successful.",
		Agent:            agent,
		AgentVersion:     agentVersion,
		CxPluginVersion:  pluginVersion,
		AIProvider:       strings.TrimSuffix(agent, "-cli"),
		AiAgentSessionId: agentSessionID,
		PluginType:       "CLI",
		UniqueID:         wrappers.GetUniqueID(),
		EventAttributes:  &attrs,
	}
	return data, attrs
}

// connectionFlagsProvided reports whether any connection detail was passed as a flag.
func connectionFlagsProvided(cmd *cobra.Command) bool {
	return cmd.Flags().Changed(params.BaseURIFlag) ||
		cmd.Flags().Changed(params.BaseAuthURIFlag) ||
		cmd.Flags().Changed(params.TenantFlag)
}

// persistLogin stores the credential without echoing it to stdout.
func persistLogin(cmd *cobra.Command, credential string) error {
	return persistLoginCredential(cmd, credential, false)
}

// persistLoginCredential stores the credential. userProvidedKey is true for
// "--apikey" logins: that key is long-lived and must not be replaced by a
// rotated refresh token, unlike the refresh token of a browser login.
func persistLoginCredential(cmd *cobra.Command, credential string, userProvidedKey bool) error {
	resolver := credentialstore.Default()
	ctx := context.Background()
	if userProvidedKey {
		// Marked before it is stored, so a failed marker write never leaves an unmarked key.
		if err := resolver.StoreUserProvided(ctx, credentialstore.CredentialAPIKey, credential); err != nil {
			return errors.Wrap(err, "failed to save login credential")
		}
	} else {
		if err := resolver.Store(ctx, credentialstore.CredentialAPIKey, credential); err != nil {
			return errors.Wrap(err, "failed to save login credential")
		}
		// A stale marker cannot match the new token, so a failed clear is harmless.
		if err := resolver.ClearNoRotate(credentialstore.CredentialAPIKey); err != nil {
			logger.PrintIfVerbose(fmt.Sprintf("failed to clear user-provided key marker: %v", err))
		}
	}
	if !credentialstore.Default().StoresInConfigFile() {
		if removeErr := credentialstore.Default().RemoveConfigFileEntry(credentialstore.CredentialAPIKey); removeErr != nil {
			logger.PrintIfVerbose(fmt.Sprintf("failed to remove old refresh token from config file: %v", removeErr))
		}
	}
	// Restrict a pre-existing config file to owner-only; best-effort no-op on
	// Windows and when the file does not exist.
	configPath, err := configuration.GetConfigFilePath()
	if err == nil {
		if chErr := os.Chmod(configPath, configFilePerm); chErr != nil {
			logger.PrintIfVerbose(fmt.Sprintf("failed to restrict config file permissions: %v", chErr))
		}
	}
	_, _ = fmt.Fprintln(cmd.OutOrStdout(), "Successfully authenticated to Checkmarx One server!")
	return nil
}
