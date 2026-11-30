package commands

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hooktelemetry"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hostenv"
	"github.com/checkmarx/ast-cli/internal/logger"
	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/iacrealtime"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/ossrealtime"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/secretsrealtime"
	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/checkmarx/ast-cli/internal/wrappers/grpcs"
	"github.com/checkmarx/ast-cli/internal/wrappers/utils"
	"github.com/spf13/cobra"
)

const verifyFindingFlag = "verify-finding"

func enableScanVerification(scan *cobra.Command, telemetry wrappers.TelemetryWrapper) {
	if transport, ok := telemetry.(*wrappers.TelemetryHTTPWrapper); ok {
		telemetry = transport.ForAgentHooks()
	}
	engines := map[string]string{
		"asca": "Asca", "iac-realtime": "IaC", "oss-realtime": hooktelemetry.EngineOSS, "secrets-realtime": "Secrets",
	}
	for _, cmd := range scan.Commands() {
		if engine, ok := engines[cmd.Name()]; ok {
			addScanVerification(cmd, engine, telemetry)
		}
	}
}

func addScanVerification(cmd *cobra.Command, engine string, telemetry wrappers.TelemetryWrapper) {
	cmd.Flags().StringArray(verifyFindingFlag, nil, "Verify a prior Dev Assist hook finding in this realtime re-scan. Repeat for multiple findings")
	run := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if !cmd.Flags().Changed(verifyFindingFlag) {
			return run(cmd, args)
		}
		agent := loginTelemetryAgent(cmd)
		rawAgent, _ := cmd.Flags().GetString(params.AgentFlag)
		switch {
		case cmd.Flags().Changed(params.AgentFlag) && strings.EqualFold(strings.TrimSpace(rawAgent), "copilot-vscode"):
			agent = "Copilot-VSCode"
		case agent == "Copilot-cli" && hostenv.InVSCode():
			agent = hostenv.TelemetryAgent("Copilot")
		case agent == "":
			return fmt.Errorf("--%s requires --agent with a supported Dev Assist hook client", verifyFindingFlag)
		}
		ignoredPath, _ := cmd.Flags().GetString(params.IgnoredFilePathFlag)
		if ignoredPath != "" {
			return fmt.Errorf("--%s requires a scan without --%s", verifyFindingFlag, params.IgnoredFilePathFlag)
		}
		raw, err := cmd.Flags().GetStringArray(verifyFindingFlag)
		if err != nil {
			return err
		}
		findings, err := verificationFindings(engine, raw)
		if err != nil {
			return err
		}

		var scanOutput bytes.Buffer
		stdout := cmd.OutOrStdout()
		cmd.SetOut(io.MultiWriter(stdout, &scanOutput))
		defer cmd.SetOut(stdout)
		err = run(cmd, args)
		var result any
		if err == nil {
			result = decodeVerificationResult(engine, scanOutput.Bytes())
		}
		reportVerification(cmd, telemetry, agent, engine, findings, result, err)
		return err
	}
}

// decodeVerificationResult reads the existing JSON output of the opt-in realtime re-scan.
func decodeVerificationResult(engine string, output []byte) any {
	switch engine {
	case "Asca":
		return decodeVerificationJSON[*grpcs.ScanResult](output)
	case "IaC":
		return decodeVerificationJSON[[]iacrealtime.IacRealtimeResult](output)
	case hooktelemetry.EngineOSS:
		return decodeVerificationJSON[*ossrealtime.OssPackageResults](output)
	case "Secrets":
		return decodeVerificationJSON[[]secretsrealtime.SecretsRealtimeResult](output)
	default:
		return nil
	}
}

func decodeVerificationJSON[T any](output []byte) any {
	var result T
	if err := json.Unmarshal(output, &result); err != nil {
		return nil
	}
	return result
}

func verificationFindings(engine string, raw []string) (map[string]struct{}, error) {
	findings := make(map[string]struct{}, len(raw))
	for _, id := range raw {
		id = strings.TrimSpace(id)
		switch engine {
		case "Asca":
			rule, err := strconv.ParseUint(id, 10, 32)
			if err != nil || rule == 0 {
				return nil, fmt.Errorf("--%s requires a positive ASCA rule ID", verifyFindingFlag)
			}
			id = strconv.FormatUint(rule, 10)
		case hooktelemetry.EngineOSS:
			separator := strings.LastIndexByte(id, '@')
			if separator <= 0 || separator == len(id)-1 {
				return nil, fmt.Errorf("--%s requires package-name@CVE or package-name@malicious for OSS", verifyFindingFlag)
			}
			id = strings.ToLower(id)
		}
		if id == "" {
			return nil, fmt.Errorf("--%s requires the finding identifier or title from the original scan", verifyFindingFlag)
		}
		findings[id] = struct{}{}
	}
	if len(findings) == 0 {
		return nil, fmt.Errorf("--%s requires at least one finding from the original scan", verifyFindingFlag)
	}
	return findings, nil
}

func verificationResults(result any) (map[string]struct{}, map[string]struct{}, bool) {
	present := make(map[string]struct{})
	unknownPackages := make(map[string]struct{})
	switch scan := result.(type) {
	case *grpcs.ScanResult:
		if scan == nil || !scan.Status || scan.Error != nil {
			return nil, nil, false
		}
		for _, finding := range scan.ScanDetails {
			if finding.RuleID == 0 {
				return nil, nil, false
			}
			present[strconv.FormatUint(uint64(finding.RuleID), 10)] = struct{}{}
		}
	case []iacrealtime.IacRealtimeResult:
		if scan == nil {
			return nil, nil, false
		}
		for _, finding := range scan {
			if strings.TrimSpace(finding.Title) == "" {
				return nil, nil, false
			}
			present[strings.TrimSpace(finding.Title)] = struct{}{}
		}
	case []secretsrealtime.SecretsRealtimeResult:
		if scan == nil {
			return nil, nil, false
		}
		for _, finding := range scan {
			if strings.TrimSpace(finding.Title) == "" {
				return nil, nil, false
			}
			present[strings.TrimSpace(finding.Title)] = struct{}{}
		}
	case *ossrealtime.OssPackageResults:
		if scan == nil || scan.Packages == nil {
			return nil, nil, false
		}
		for _, pkg := range scan.Packages {
			name := strings.ToLower(strings.TrimSpace(pkg.PackageName))
			if name == "" {
				return nil, nil, false
			}
			switch strings.ToLower(strings.TrimSpace(pkg.Status)) {
			case "malicious":
				present[name+"@malicious"] = struct{}{}
				unknownPackages[name] = struct{}{}
			case "ok":
			default:
				if len(pkg.Vulnerabilities) == 0 {
					unknownPackages[name] = struct{}{}
				}
			}
			for _, vulnerability := range pkg.Vulnerabilities {
				advisory := strings.ToLower(strings.TrimSpace(vulnerability.CVE))
				if advisory == "" {
					unknownPackages[name] = struct{}{}
					continue
				}
				present[name+"@"+advisory] = struct{}{}
			}
		}
	default:
		return nil, nil, false
	}
	return present, unknownPackages, true
}

func applyVerificationVersions(event *wrappers.DataForAITelemetry) {
	if version := strings.TrimSpace(utils.GetOptionalParam("agentVersion")); version != "" {
		event.AgentVersion = version
	}
	if version := strings.TrimSpace(utils.GetOptionalParam("cxPluginVersion")); version != "" {
		event.CxPluginVersion = version
	}
	if event.AgentVersion != "" && event.CxPluginVersion != "" {
		return
	}

	dir := os.Getenv("CX_LOG_DIR")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return
		}
		agentDir := strings.ToLower(strings.TrimSuffix(event.Agent, "-cli"))
		switch event.Agent {
		case "Copilot-cli", "Copilot-VSCode":
			agentDir = "copilot-cli"
		case "Gemini-cli":
			agentDir = "gemini-cli"
		}
		dir = filepath.Join(home, ".checkmarx", "agent-logs", agentDir)
	}
	path := filepath.Join(dir, "cx_telemetry_context")
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 4096 || time.Since(info.ModTime()) >= 24*time.Hour {
		return
	}
	file, err := os.Open(path)
	if err != nil {
		return
	}
	defer file.Close()

	scan := bufio.NewScanner(file)
	for scan.Scan() {
		key, version, ok := strings.Cut(scan.Text(), "=")
		if !ok || !validVerificationVersion(version) {
			continue
		}
		switch key {
		case params.AgentVersionEnv:
			if event.AgentVersion == "" {
				event.AgentVersion = version
			}
		case params.CxPluginVersionEnv:
			if event.CxPluginVersion == "" {
				event.CxPluginVersion = version
			}
		}
	}
}

func validVerificationVersion(version string) bool {
	return version != "" && strings.IndexFunc(version, func(r rune) bool {
		return !(r >= '0' && r <= '9' || r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || strings.ContainsRune("._+-", r))
	}) == -1
}

func reportVerification(cmd *cobra.Command, telemetry wrappers.TelemetryWrapper, agent, engine string,
	findings map[string]struct{}, result any, scanErr error,
) {
	if telemetry == nil {
		return
	}
	present, unknownPackages, completed := verificationResults(result)
	completed = completed && scanErr == nil
	ids := make([]string, 0, len(findings))
	for finding := range findings {
		ids = append(ids, finding)
	}
	sort.Strings(ids)
	var verified, stillPresent, inconclusive []string
	for _, finding := range ids {
		_, remains := present[finding]
		packageName := finding
		if separator := strings.LastIndexByte(finding, '@'); separator > 0 {
			packageName = finding[:separator]
		}
		_, unclassified := unknownPackages[packageName]
		switch {
		case !completed || (!remains && unclassified):
			inconclusive = append(inconclusive, finding)
		case remains:
			stillPresent = append(stillPresent, finding)
		default:
			verified = append(verified, finding)
		}
	}

	attrs := wrappers.EventAttributes{
		"remediationMode": hooktelemetry.RemediationModeSelfHealing,
		"requestedCount":  strconv.Itoa(len(ids)), "stillPresentCount": strconv.Itoa(len(stillPresent)),
		"inconclusiveCount": strconv.Itoa(len(inconclusive)),
	}
	for key, group := range map[string][]string{
		"vulnerabilityId": ids, "verifiedFindingIds": verified,
		"stillPresentFindingIds": stillPresent, "inconclusiveFindingIds": inconclusive,
	} {
		if value := hooktelemetry.FormatFindingIDs(group); value != "" {
			attrs[key] = value
		}
	}
	for _, key := range []string{"vulnerabilityId", "aiAgentSessionId", "machineUniqueId"} {
		if value := strings.TrimSpace(utils.GetOptionalParam(key)); value != "" {
			attrs[key] = value
		}
	}
	severity, _ := hooktelemetry.ScanSeveritySummary([]string{strings.TrimSpace(utils.GetOptionalParam("problemSeverity"))})
	event := &wrappers.DataForAITelemetry{
		Type: "hooks-verify", SubType: "verifyFix", Agent: agent,
		AIProvider: strings.SplitN(agent, "-", 2)[0],
		Engine:     engine, ScanType: strings.ToLower(engine), TotalCount: len(verified), ProblemSeverity: severity,
		AiAgentSessionId: attrs["aiAgentSessionId"], UniqueID: wrappers.GetUniqueID(), EventAttributes: &attrs,
		StatusResult: fmt.Sprintf("Verified=%d,StillPresent=%d,Inconclusive=%d", len(verified), len(stillPresent), len(inconclusive)),
	}
	if len(inconclusive) != 0 {
		event.Status = hooktelemetry.StatusFailure
		if !completed {
			attrs["reasonCode"] = "verification_scan_failed"
		} else {
			attrs["reasonCode"] = "verification_incomplete"
		}
	}
	dir, _ := os.Getwd()
	if source, _ := cmd.Flags().GetString(params.SourcesFlag); source != "" {
		if file, err := filepath.Abs(source); err == nil {
			dir = filepath.Dir(file)
		}
	}
	hooktelemetry.Enrich(event, dir)
	event.PluginType = "CLI"
	applyVerificationVersions(event)
	if err := telemetry.SendAIDataToLog(event); err != nil {
		logger.PrintIfVerbose("Failed to send verification telemetry: " + err.Error())
	}
}
