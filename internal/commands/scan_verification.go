package commands

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hooktelemetry"
	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/iacrealtime"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/ossrealtime"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/secretsrealtime"
	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/checkmarx/ast-cli/internal/wrappers/grpcs"
	"github.com/spf13/cobra"
)

const (
	verifyFixFlag            = "verify-fix"
	verificationContextLimit = 64 * 1024
)

type verificationFinding struct {
	RuleID          uint32 `json:"ruleId,omitempty"`
	Title           string `json:"title,omitempty"`
	SimilarityID    string `json:"similarityId,omitempty"`
	PackageName     string `json:"packageName,omitempty"`
	PackageVersion  string `json:"packageVersion,omitempty"`
	CVE             string `json:"cve,omitempty"`
	Malicious       bool   `json:"malicious,omitempty"`
	VulnerabilityID string `json:"vulnerabilityId,omitempty"`
	Severity        string `json:"severity,omitempty"`
}

type verificationContext struct {
	Findings         []verificationFinding `json:"findings"`
	AIAgentSessionID string                `json:"aiAgentSessionId,omitempty"`
	AgentVersion     string                `json:"agentVersion,omitempty"`
	PluginVersion    string                `json:"cxPluginVersion,omitempty"`
	MachineUniqueID  string                `json:"machineUniqueId,omitempty"`
}

type verificationKey struct {
	name   string
	detail string
}

type verificationOutcome string

const (
	findingVerified     verificationOutcome = "verified"
	findingStillPresent verificationOutcome = "stillPresent"
	findingInconclusive verificationOutcome = "inconclusive"
)

func enableScanVerification(scan *cobra.Command, sender wrappers.TelemetryWrapper) {
	engines := map[string]string{
		"asca": "Asca", "iac-realtime": "IaC", "oss-realtime": hooktelemetry.EngineOSS, "secrets-realtime": "Secrets",
	}
	for _, cmd := range scan.Commands() {
		if engine, ok := engines[cmd.Name()]; ok {
			addScanVerification(cmd, engine, sender)
		}
	}
}

func addScanVerification(cmd *cobra.Command, engine string, sender wrappers.TelemetryWrapper) {
	flags := cmd.Flags()
	flags.String(verifyFixFlag, "", "Path to the original Dev Assist finding context")
	_ = flags.MarkHidden(verifyFixFlag)
	run := cmd.RunE
	cmd.RunE = func(cmd *cobra.Command, args []string) error {
		if !cmd.Flags().Changed(verifyFixFlag) {
			return run(cmd, args)
		}
		agent := loginTelemetryAgent(cmd)
		rawAgent, _ := cmd.Flags().GetString(params.AgentFlag)
		if cmd.Flags().Changed(params.AgentFlag) && strings.EqualFold(strings.TrimSpace(rawAgent), "copilot-vscode") {
			agent = "Copilot-VSCode"
		}
		if agent == "" {
			return fmt.Errorf("--%s requires an explicit --agent for a supported Dev Assist hook client", verifyFixFlag)
		}
		if path, _ := cmd.Flags().GetString(params.IgnoredFilePathFlag); path != "" {
			return fmt.Errorf("--%s requires a scan without --%s", verifyFixFlag, params.IgnoredFilePathFlag)
		}

		path, _ := cmd.Flags().GetString(verifyFixFlag)
		context, original, err := readVerificationContext(path)
		if err != nil {
			return fmt.Errorf("--%s: %w", verifyFixFlag, err)
		}
		if len(context.Findings) == 0 {
			return run(cmd, args)
		}
		for _, finding := range context.Findings {
			if finding.key(engine).name == "" {
				return fmt.Errorf("--%s: context contains a finding without a valid %s identity", verifyFixFlag, engine)
			}
		}
		source, _ := cmd.Flags().GetString(params.SourcesFlag)
		if contextInfo, ctxErr := os.Stat(path); ctxErr == nil {
			if sourceInfo, sourceErr := os.Stat(source); sourceErr == nil && os.SameFile(contextInfo, sourceInfo) {
				return fmt.Errorf("--%s context must be separate from the file being scanned", verifyFixFlag)
			}
		}

		var output bytes.Buffer
		stdout := cmd.OutOrStdout()
		cmd.SetOut(io.MultiWriter(stdout, &output))
		defer cmd.SetOut(stdout)
		scanErr := run(cmd, args)
		pending, event := buildVerificationEvent(context, agent, engine, source, output.Bytes(), scanErr)
		fmt.Fprintln(cmd.ErrOrStderr(), "Verification: "+event.StatusResult)

		if err := sendVerificationTelemetry(sender, event); err != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), "Verification telemetry was not confirmed.")
		} else if len(pending) < len(context.Findings) {
			context.Findings = pending
			if err := saveVerificationContext(path, original, context); err != nil {
				fmt.Fprintln(cmd.ErrOrStderr(), "Could not save pending findings for the next verification attempt.")
			}
		}
		return scanErr
	}
}

func sendVerificationTelemetry(sender wrappers.TelemetryWrapper, event *wrappers.DataForAITelemetry) error {
	if sender == nil {
		return fmt.Errorf("verification telemetry sender is unavailable")
	}
	if transport, ok := sender.(*wrappers.TelemetryHTTPWrapper); ok {
		if _, err := wrappers.GetAccessToken(); err != nil {
			return fmt.Errorf("authenticate verification telemetry: %w", err)
		}
		sender = transport.ForAgentHooks()
	}
	return sender.SendAIDataToLog(event)
}

func readVerificationContext(path string) (verificationContext, []byte, error) {
	var context verificationContext
	file, err := os.Open(path)
	if err != nil {
		return context, nil, err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, verificationContextLimit+1))
	if err != nil {
		return context, nil, err
	}
	if len(data) > verificationContextLimit {
		return context, nil, fmt.Errorf("finding context exceeds 64 KiB")
	}
	if err := json.Unmarshal(bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}), &context); err != nil {
		return context, nil, fmt.Errorf("invalid finding context: %w", err)
	}
	if context.Findings == nil {
		return context, nil, fmt.Errorf("finding context requires a findings array")
	}
	return context, data, nil
}

func saveVerificationContext(path string, original []byte, context verificationContext) error {
	_, current, err := readVerificationContext(path)
	if err != nil {
		return err
	}
	if !bytes.Equal(current, original) {
		return fmt.Errorf("finding context changed during verification")
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".cx-verification-*.json")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	writeErr := json.NewEncoder(file).Encode(context)
	closeErr := file.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(file.Name(), path)
}

func verificationValue(value string) string {
	value = strings.TrimSpace(value)
	if len(value) > 256 || strings.ContainsRune(value, ';') || strings.IndexFunc(value, unicode.IsControl) >= 0 {
		return ""
	}
	return value
}

func (finding verificationFinding) key(engine string) verificationKey {
	normalized := func(value string) string { return strings.ToLower(verificationValue(value)) }
	switch engine {
	case "Asca":
		if finding.RuleID != 0 {
			return verificationKey{name: strconv.FormatUint(uint64(finding.RuleID), 10)}
		}
	case "IaC":
		return verificationKey{name: normalized(finding.Title), detail: normalized(finding.SimilarityID)}
	case "Secrets":
		return verificationKey{name: normalized(finding.Title)}
	case hooktelemetry.EngineOSS:
		advisory := normalized(finding.CVE)
		if finding.Malicious {
			advisory = "malicious"
		}
		if advisory != "" {
			return verificationKey{name: normalized(finding.PackageName), detail: advisory}
		}
	}
	return verificationKey{}
}

func (finding verificationFinding) identifier(engine string, key verificationKey) string {
	if engine != "Secrets" {
		if id := verificationValue(finding.VulnerabilityID); id != "" {
			return id
		}
	}
	switch engine {
	case "IaC", "Secrets":
		return verificationValue(finding.Title)
	case hooktelemetry.EngineOSS:
		if version := verificationValue(finding.PackageVersion); finding.Malicious && version != "" {
			return key.name + "@" + version
		}
		return key.name + "@" + key.detail
	default:
		return key.name
	}
}

func verificationMatcher(engine string, output []byte) func(verificationKey) verificationOutcome {
	present := make(map[verificationKey]bool)
	add := func(finding verificationFinding) bool {
		key := finding.key(engine)
		if key.name == "" {
			return false
		}
		present[key] = true
		return true
	}
	switch engine {
	case "Asca":
		var scan grpcs.ScanResult
		if json.Unmarshal(output, &scan) != nil || !scan.Status || scan.Error != nil {
			return nil
		}
		for _, finding := range scan.ScanDetails {
			if !add(verificationFinding{RuleID: finding.RuleID}) {
				return nil
			}
		}
	case "IaC":
		var findings []iacrealtime.IacRealtimeResult
		if json.Unmarshal(output, &findings) != nil || findings == nil {
			return nil
		}
		for _, finding := range findings {
			if !add(verificationFinding{Title: finding.Title, SimilarityID: finding.SimilarityID}) {
				return nil
			}
		}
	case "Secrets":
		var findings []secretsrealtime.SecretsRealtimeResult
		if json.Unmarshal(output, &findings) != nil || findings == nil {
			return nil
		}
		for _, finding := range findings {
			if !add(verificationFinding{Title: finding.Title}) {
				return nil
			}
		}
	case hooktelemetry.EngineOSS:
		return ossVerificationMatcher(output)
	}
	return func(key verificationKey) verificationOutcome {
		if present[key] {
			return findingStillPresent
		}
		if engine == "IaC" {
			if key.detail != "" && present[verificationKey{name: key.name}] {
				return findingInconclusive
			}
			if key.detail == "" {
				for match := range present {
					if match.name == key.name {
						return findingStillPresent
					}
				}
			}
		}
		return findingVerified
	}
}

func ossVerificationMatcher(output []byte) func(verificationKey) verificationOutcome {
	var scan ossrealtime.OssPackageResults
	if json.Unmarshal(output, &scan) != nil || scan.Packages == nil {
		return nil
	}
	return func(key verificationKey) verificationOutcome {
		matched, classified := false, true
		for _, pkg := range scan.Packages {
			if !strings.EqualFold(strings.TrimSpace(pkg.PackageName), key.name) {
				continue
			}
			matched = true
			status := strings.ToLower(strings.TrimSpace(pkg.Status))
			if key.detail == "malicious" {
				if status == "malicious" {
					return findingStillPresent
				}
				classified = classified && status == "ok"
				continue
			}
			validAdvisories := len(pkg.Vulnerabilities) > 0
			for _, vulnerability := range pkg.Vulnerabilities {
				advisory := strings.TrimSpace(vulnerability.CVE)
				if strings.EqualFold(advisory, key.detail) {
					return findingStillPresent
				}
				validAdvisories = validAdvisories && advisory != ""
			}
			classified = classified && (status == "ok" || (status == "vulnerable" && validAdvisories))
		}
		if matched && classified {
			return findingVerified
		}
		return findingInconclusive
	}
}

func buildVerificationEvent(context verificationContext, agent, engine, source string, output []byte, scanErr error) ([]verificationFinding, *wrappers.DataForAITelemetry) {
	var match func(verificationKey) verificationOutcome
	if scanErr == nil {
		match = verificationMatcher(engine, output)
	}
	counts := make(map[verificationKey]int)
	for _, finding := range context.Findings {
		counts[finding.key(engine)]++
	}
	pending := make([]verificationFinding, 0, len(context.Findings))
	results := make(map[verificationOutcome][]string)
	ids := make([]string, 0, len(context.Findings))
	severities := make([]string, 0, len(context.Findings))
	for _, finding := range context.Findings {
		key := finding.key(engine)
		id := finding.identifier(engine, key)
		ids = append(ids, id)
		severities = append(severities, finding.Severity)
		outcome := findingInconclusive
		if match != nil {
			outcome = match(key)
			if outcome == findingStillPresent && counts[key] > 1 {
				outcome = findingInconclusive
			}
		}
		results[outcome] = append(results[outcome], id)
		if outcome != findingVerified {
			pending = append(pending, finding)
		}
	}

	verified, stillPresent, inconclusive := results[findingVerified], results[findingStillPresent], results[findingInconclusive]
	attrs := wrappers.EventAttributes{
		"remediationMode":   hooktelemetry.RemediationModeSelfHealing,
		"requestedCount":    strconv.Itoa(len(ids)),
		"stillPresentCount": strconv.Itoa(len(stillPresent)),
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
	for key, field := range map[string]string{"aiAgentSessionId": context.AIAgentSessionID, "machineUniqueId": context.MachineUniqueID} {
		if value := verificationValue(field); value != "" {
			attrs[key] = value
		}
	}
	severity, _ := hooktelemetry.ScanSeveritySummary(severities)
	event := &wrappers.DataForAITelemetry{
		Type: verificationEventType, SubType: "verifyFix", Agent: agent, AIProvider: strings.SplitN(agent, "-", 2)[0],
		Engine: engine, ScanType: strings.ToLower(engine), TotalCount: len(verified), ProblemSeverity: severity,
		AiAgentSessionId: attrs["aiAgentSessionId"], UniqueID: wrappers.GetUniqueID(), EventAttributes: &attrs,
		StatusResult: fmt.Sprintf("Verified=%d,StillPresent=%d,Inconclusive=%d", len(verified), len(stillPresent), len(inconclusive)),
	}
	if len(inconclusive) != 0 {
		event.Status = hooktelemetry.StatusFailure
		attrs["reasonCode"] = "verification_incomplete"
		if match == nil {
			attrs["reasonCode"] = "verification_scan_failed"
		}
	}
	absolute, _ := filepath.Abs(source)
	hooktelemetry.Enrich(event, filepath.Dir(absolute))
	event.PluginType = "CLI"
	if version := verificationValue(context.AgentVersion); version != "" {
		event.AgentVersion = version
	}
	if version := verificationValue(context.PluginVersion); version != "" {
		event.CxPluginVersion = version
	}
	return pending, event
}
