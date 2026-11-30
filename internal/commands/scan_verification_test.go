package commands

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/checkmarx/ast-cli/internal/wrappers/mock"
	"github.com/spf13/cobra"
	"github.com/stretchr/testify/require"
)

func TestVerifyFixRescansOnceAndHidesFlag(t *testing.T) {
	for _, tc := range []struct {
		command, engine, finding, output string
	}{
		{"asca", "Asca", `{"ruleId":1027}`, `{"status":true,"scan_details":[]}`},
		{"iac-realtime", "IaC", `{"title":"Example rule","similarityId":"original"}`, `[{"Title":"Example rule","SimilarityID":"other"}]`},
		{"oss-realtime", "oss", `{"packageName":"example","cve":"CVE-EXAMPLE"}`, `{"Packages":[{"PackageName":"example","Status":"OK"}]}`},
		{"secrets-realtime", "Secrets", `{"title":"Example rule"}`, `[]`},
	} {
		t.Run(tc.command, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "findings.json")
			require.NoError(t, os.WriteFile(path, []byte(`{"findings":[`+tc.finding+`],"aiAgentSessionId":"agent-session"}`), 0600))
			scan := &cobra.Command{Use: "scan"}
			scan.PersistentFlags().String(params.AgentFlag, params.DefaultAgent, "")
			calls := 0
			child := &cobra.Command{Use: tc.command, RunE: func(cmd *cobra.Command, _ []string) error {
				calls++
				_, err := fmt.Fprintln(cmd.OutOrStdout(), tc.output)
				return err
			}}
			scan.AddCommand(child)
			var event *wrappers.DataForAITelemetry
			enableScanVerification(scan, mock.TelemetryMockWrapper{CustomSendAIDataToLog: func(data *wrappers.DataForAITelemetry) error {
				event = data
				return nil
			}})
			require.True(t, child.Flags().Lookup(verifyFixFlag).Hidden)
			require.NotContains(t, child.UsageString(), "--verify-fix")

			var stdout, stderr bytes.Buffer
			scan.SetOut(&stdout)
			scan.SetErr(&stderr)
			scan.SetArgs([]string{tc.command, "--agent", "copilot-cli", "--verify-fix", path})
			require.NoError(t, scan.Execute())
			require.Equal(t, 1, calls)
			require.Equal(t, tc.output+"\n", stdout.String())
			require.Contains(t, stderr.String(), "Verified=1,StillPresent=0,Inconclusive=0")
			require.NotNil(t, event)
			require.Equal(t, tc.engine, event.Engine)
			require.Equal(t, "hooks-verify", event.Type)
			require.Equal(t, "verifyFix", event.SubType)
			require.Equal(t, "agent-session", event.AiAgentSessionId)
			require.Equal(t, 1, event.TotalCount)
			context, _, err := readVerificationContext(path)
			require.NoError(t, err)
			require.Empty(t, context.Findings)
		})
	}
}

func TestVerifyFixKeepsPendingWhenPublishFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "findings.json")
	original := []byte(`{"findings":[{"ruleId":1027}]}`)
	require.NoError(t, os.WriteFile(path, original, 0600))
	cmd := &cobra.Command{Use: "asca", RunE: func(cmd *cobra.Command, _ []string) error {
		_, err := fmt.Fprint(cmd.OutOrStdout(), `{"status":true,"scan_details":[]}`)
		return err
	}}
	cmd.Flags().String(params.AgentFlag, params.DefaultAgent, "")
	sends := 0
	addScanVerification(cmd, "Asca", mock.TelemetryMockWrapper{CustomSendAIDataToLog: func(data *wrappers.DataForAITelemetry) error {
		sends++
		return errors.New("publish unconfirmed")
	}})
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetArgs([]string{"--agent=copilot-cli", "--verify-fix", path})
	require.NoError(t, cmd.Execute())
	require.Equal(t, 1, sends)
	require.Contains(t, stderr.String(), "Verification telemetry was not confirmed")
	actual, err := os.ReadFile(path)
	require.NoError(t, err)
	require.Equal(t, original, actual)
}

func TestVerifyFixDoesNotCountAmbiguousOrMissingFindingsAsFixed(t *testing.T) {
	ctx := verificationContext{Findings: []verificationFinding{{RuleID: 1027}, {RuleID: 1027}}}
	pending, event := buildVerificationEvent(ctx, "Copilot-cli", "Asca", "Example.java", []byte(`{"status":true,"scan_details":[{"rule_id":1027}]}`), nil)
	require.Len(t, pending, 2)
	require.Equal(t, 0, event.TotalCount)
	require.Equal(t, "Verified=0,StillPresent=0,Inconclusive=2", event.StatusResult)

	ctx.Findings = []verificationFinding{{PackageName: "example", CVE: "CVE-EXAMPLE"}}
	pending, event = buildVerificationEvent(ctx, "Copilot-cli", "oss", "package.json", []byte(`{"Packages":[]}`), nil)
	require.Len(t, pending, 1)
	require.Equal(t, 0, event.TotalCount)
}
