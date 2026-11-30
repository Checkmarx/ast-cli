//go:build !integration

package commands

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hooktelemetry"
	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/ossrealtime"
	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/checkmarx/ast-cli/internal/wrappers/grpcs"
	"github.com/checkmarx/ast-cli/internal/wrappers/utils"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type verificationTelemetryRecorder struct {
	events []*wrappers.DataForAITelemetry
}

func (recorder *verificationTelemetryRecorder) SendAIDataToLog(event *wrappers.DataForAITelemetry) error {
	recorder.events = append(recorder.events, event)
	return nil
}

func TestHookVerificationForCLIAgents(t *testing.T) {
	t.Setenv("PLUGIN_ROOT", "")
	t.Setenv("CX_COPILOT_HOST", "")
	t.Setenv("GITHUB_COPILOT_INTEGRATION_ID", "")

	agents := map[string]string{
		"copilot-cli":    "Copilot-cli",
		"claude-cli":     "Claude-cli",
		"cursor-cli":     "Cursor-cli",
		"gemini-cli":     "Gemini-cli",
		"codex-cli":      "Codex-cli",
		"copilot-vscode": "Copilot-VSCode",
	}
	for flag, label := range agents {
		t.Run(flag, func(t *testing.T) {
			recorder := &verificationTelemetryRecorder{}
			cmd := verificationTestCommand(recorder, &grpcs.ScanResult{
				Status: true, ScanDetails: []grpcs.ScanDetail{{RuleID: 1027}},
			})
			var stdout bytes.Buffer
			cmd.SetOut(&stdout)
			cmd.SetArgs([]string{"--agent", flag, "--verify-finding", "1027", "--verify-finding", "4059"})
			require.NoError(t, cmd.Execute())
			var output grpcs.ScanResult
			require.NoError(t, json.Unmarshal(stdout.Bytes(), &output))
			assert.Equal(t, []grpcs.ScanDetail{{RuleID: 1027}}, output.ScanDetails)
			require.Len(t, recorder.events, 1)
			event := recorder.events[0]
			assert.Equal(t, "hooks-verify", event.Type)
			assert.Equal(t, "verifyFix", event.SubType)
			assert.Equal(t, label, event.Agent)
			assert.Equal(t, "CLI", event.PluginType)
			assert.Equal(t, 1, event.TotalCount)
			assert.Equal(t, "Verified=1,StillPresent=1,Inconclusive=0", event.StatusResult)
			assert.Equal(t, "1027,4059", (*event.EventAttributes)["vulnerabilityId"])
			assert.Equal(t, "4059", (*event.EventAttributes)["verifiedFindingIds"])
			assert.Equal(t, "1027", (*event.EventAttributes)["stillPresentFindingIds"])
			assert.Equal(t, hooktelemetry.RemediationModeSelfHealing, (*event.EventAttributes)["remediationMode"])
		})
	}
}

func TestHookVerificationPreservesOriginalMetadata(t *testing.T) {
	metadata := map[string]string{
		"vulnerabilityId": "finding-1027", "problemSeverity": "high", "aiAgentSessionId": "agent-session",
		"machineUniqueId": "device-id", "agentVersion": "1.0.117", "cxPluginVersion": "1.0.5",
	}
	for key := range metadata {
		previous := utils.GetOptionalParam(key)
		t.Cleanup(func() { _ = utils.SetOptionalParam(key, previous) })
	}
	previous := viper.Get(params.OptionalFlagsKey)
	t.Cleanup(func() { viper.Set(params.OptionalFlagsKey, previous) })
	viper.Set(params.OptionalFlagsKey, "vulnerabilityId=finding-1027;problemSeverity=high;aiAgentSessionId=agent-session;machineUniqueId=device-id;agentVersion=1.0.117;cxPluginVersion=1.0.5")
	require.NoError(t, extractOptionalFlags(&cobra.Command{}))
	recorder := &verificationTelemetryRecorder{}
	cmd := verificationTestCommand(recorder, &grpcs.ScanResult{Status: true})
	cmd.SetArgs([]string{"--agent", "codex-cli", "--verify-finding", "1027"})
	require.NoError(t, cmd.Execute())
	require.Len(t, recorder.events, 1)
	event := recorder.events[0]
	assert.Equal(t, "High", event.ProblemSeverity)
	assert.Equal(t, metadata["agentVersion"], event.AgentVersion)
	assert.Equal(t, metadata["cxPluginVersion"], event.CxPluginVersion)
	assert.Equal(t, metadata["aiAgentSessionId"], event.AiAgentSessionId)
	for _, key := range []string{"vulnerabilityId", "aiAgentSessionId", "machineUniqueId"} {
		assert.Equal(t, metadata[key], (*event.EventAttributes)[key], key)
	}
}

func TestHookVerificationReadsPluginVersionsFromHookContext(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CX_LOG_DIR", dir)
	content := "CX_AGENT_VERSION=1.0.117\nCX_PLUGIN_VERSION=1.0.5\nUNRELATED=value\n"
	require.NoError(t, os.WriteFile(filepath.Join(dir, "cx_telemetry_context"), []byte(content), 0600))
	event := &wrappers.DataForAITelemetry{Agent: "Copilot-VSCode", AgentVersion: "1.0.118"}
	applyVerificationVersions(event)
	assert.Equal(t, "1.0.118", event.AgentVersion)
	assert.Equal(t, "1.0.5", event.CxPluginVersion)
}

func TestHookVerificationStaysPendingWhenScanIsInconclusive(t *testing.T) {
	t.Setenv("PLUGIN_ROOT", "")
	t.Setenv("CX_COPILOT_HOST", "")
	t.Setenv("GITHUB_COPILOT_INTEGRATION_ID", "")

	recorder := &verificationTelemetryRecorder{}
	cmd := verificationTestCommand(recorder, &grpcs.ScanResult{Error: &grpcs.Error{Description: "scanner unavailable"}})
	cmd.SetArgs([]string{"--agent", "claude-cli", "--verify-finding", "1027"})
	require.NoError(t, cmd.Execute())
	require.Len(t, recorder.events, 1)
	event := recorder.events[0]
	assert.Equal(t, hooktelemetry.StatusFailure, event.Status)
	assert.Zero(t, event.TotalCount)
	assert.Equal(t, "1", (*event.EventAttributes)["inconclusiveCount"])
}

func TestHookVerificationSkipsOrdinaryScansAndRejectsUnsupportedClients(t *testing.T) {
	t.Setenv("PLUGIN_ROOT", "")
	t.Setenv("CX_COPILOT_HOST", "")
	t.Setenv("GITHUB_COPILOT_INTEGRATION_ID", "")

	recorder := &verificationTelemetryRecorder{}
	ordinary := verificationTestCommand(recorder, &grpcs.ScanResult{Status: true})
	ordinary.SetArgs([]string{"--agent", "copilot-cli"})
	require.NoError(t, ordinary.Execute())
	for _, args := range [][]string{
		{"--verify-finding", "1027"},
		{"--agent", "ast-cli", "--verify-finding", "1027"},
		{"--agent", "vscode", "--verify-finding", "1027"},
		{"--agent", "windsurf-cli", "--verify-finding", "1027"},
	} {
		unsupported := verificationTestCommand(recorder, &grpcs.ScanResult{Status: true})
		unsupported.SetArgs(args)
		require.ErrorContains(t, unsupported.Execute(), "supported Dev Assist hook client")
	}
	assert.Empty(t, recorder.events)
}

func TestHookVerificationDetectsCopilotVSCodeHost(t *testing.T) {
	t.Setenv("PLUGIN_ROOT", "")
	t.Setenv("CX_COPILOT_HOST", "vscode")
	t.Setenv("GITHUB_COPILOT_INTEGRATION_ID", "")

	recorder := &verificationTelemetryRecorder{}
	cmd := verificationTestCommand(recorder, &grpcs.ScanResult{Status: true})
	cmd.SetArgs([]string{"--agent", "copilot-cli", "--verify-finding", "1027"})
	require.NoError(t, cmd.Execute())
	require.Len(t, recorder.events, 1)
	assert.Equal(t, "Copilot-VSCode", recorder.events[0].Agent)
	assert.Equal(t, "CLI", recorder.events[0].PluginType)
}

func TestHookVerificationKeepsUnclassifiedOSSPackagesPending(t *testing.T) {
	result := &ossrealtime.OssPackageResults{Packages: []ossrealtime.OssPackage{
		{PackageName: "@example/module", Status: "Unknown"},
		{PackageName: "example", Status: "Vulnerable", Vulnerabilities: []ossrealtime.Vulnerability{{CVE: "CVE-example"}}},
	}}
	present, unknown, completed := verificationResults(result)
	assert.True(t, completed)
	assert.Contains(t, present, "example@cve-example")
	assert.Contains(t, unknown, "@example/module")
}

func TestHookVerificationDecodesRealtimeScanResults(t *testing.T) {
	for _, tc := range []struct {
		engine     string
		output     string
		identifier string
	}{
		{"Asca", `{"status":true,"scan_details":[{"rule_id":1027}]}`, "1027"},
		{"IaC", `[{"Title":"Example IaC query"}]`, "Example IaC query"},
		{hooktelemetry.EngineOSS, `{"Packages":[{"PackageName":"example","Status":"Malicious"}]}`, "example@malicious"},
		{"Secrets", `[{"Title":"Example credential rule"}]`, "Example credential rule"},
	} {
		t.Run(tc.engine, func(t *testing.T) {
			present, _, complete := verificationResults(decodeVerificationResult(tc.engine, []byte(tc.output)))
			assert.True(t, complete)
			assert.Contains(t, present, tc.identifier)
		})
	}
	for engine, output := range map[string]string{"Asca": `{}`, "IaC": `null`, hooktelemetry.EngineOSS: `{}`, "Secrets": `null`} {
		present, _, complete := verificationResults(decodeVerificationResult(engine, []byte(output)))
		assert.False(t, complete, engine)
		assert.Empty(t, present, engine)
	}
}

func TestHookVerificationTreatsMalformedScanOutputAsInconclusive(t *testing.T) {
	t.Setenv("PLUGIN_ROOT", "")
	t.Setenv("CX_COPILOT_HOST", "")
	t.Setenv("GITHUB_COPILOT_INTEGRATION_ID", "")

	recorder := &verificationTelemetryRecorder{}
	cmd := &cobra.Command{
		Use: "asca",
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, err := cmd.OutOrStdout().Write([]byte("invalid scan output"))
			return err
		},
	}
	cmd.Flags().String(params.AgentFlag, "", "")
	addScanVerification(cmd, "Asca", recorder)
	cmd.SetArgs([]string{"--agent", "claude-cli", "--verify-finding", "1027"})
	require.NoError(t, cmd.Execute())
	require.Len(t, recorder.events, 1)
	assert.Equal(t, hooktelemetry.StatusFailure, recorder.events[0].Status)
	assert.Zero(t, recorder.events[0].TotalCount)
	assert.Equal(t, "1", (*recorder.events[0].EventAttributes)["inconclusiveCount"])
}

func verificationTestCommand(recorder *verificationTelemetryRecorder, result *grpcs.ScanResult) *cobra.Command {
	cmd := &cobra.Command{
		Use: "asca",
		RunE: func(cmd *cobra.Command, _ []string) error {
			return json.NewEncoder(cmd.OutOrStdout()).Encode(result)
		},
	}
	cmd.Flags().String(params.AgentFlag, "", "")
	addScanVerification(cmd, "Asca", recorder)
	return cmd
}
