package secrets

import (
	"os"

	agenthooks "github.com/Checkmarx/ast-cx-hooks"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hooktelemetry"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hostenv"
	"github.com/checkmarx/ast-cli/internal/logger"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/ignore"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/secretsrealtime"
	"github.com/checkmarx/ast-cli/internal/wrappers"
)

const (
	unresolvedEditReason = "Checkmarx secret detection could not verify this edit: the text being " +
		"replaced was not found uniquely in the file, so the result cannot be scanned reliably."
	unresolvedEditContext = "Retry with an edit whose Before/old_string text matches exactly one " +
		"location in the file (add more surrounding context if the target text repeats), then the " +
		"edit can be scanned and applied."
)

// BelowThreshold is set by the hook dispatcher and reports whether a finding's severity is under the
// developer's cx_severity_threshold. Such findings are dropped from the deny, so the agent is never
// told to remediate them. Nil (the default) keeps every finding.
var BelowThreshold func(severity string) bool

// ScanFileEdit runs secret detection on the proposed post-edit content.
// Returns blocked=true with a formatted reason, remediation context, and highest severity when the
// edit introduces a secret (delta-detection for edits; any secret for new writes). Findings the
// user already suppressed via `cx ignore-vulnerability` are filtered by the scanner. Fail-open on
// infrastructure errors. Fail closed when the post-edit content cannot be reconstructed.
// The user-visible reason never contains the secret value.
func ScanFileEdit(ev *agenthooks.FileEditEvent, svc *Scanner, telemetryWrapper wrappers.TelemetryWrapper, agent string) (blocked bool, reason, context, severity string) {
	if svc == nil || svc.scan == nil || ev == nil {
		return false, "", "", ""
	}

	findingCount := 0
	var severities []string
	defer func() {
		if r := recover(); r != nil {
			logger.PrintfIfVerbose("secrets guardrail: recovered from panic, failing open: %v", r)
			blocked = false
			reason = ""
			context = ""
			severity = ""
		}
		logSecretsTelemetry(telemetryWrapper, agent, ev.SessionID, ev.WorkDir, findingCount, severities)
	}()

	newContent, originalContent, ok := proposedContent(ev.FilePath, ev.Changes)
	if !ok {
		return true, provenanceTag() + " " + unresolvedEditReason, provenanceTag() + " " + unresolvedEditContext, ""
	}
	if newContent == "" {
		return false, "", "", ""
	}

	ignoreFilePath := existingIgnoreFilePath(ev.WorkDir)
	newResults, err := svc.scan(ev.FilePath, newContent, ignoreFilePath)
	if err != nil {
		hooktelemetry.LogScanFailure(telemetryWrapper, agent, "Secrets", ev.SessionID, ev.WorkDir, err)
		logger.PrintfIfVerbose("secrets guardrail: scan of proposed content failed, failing open: %v", err)
		return false, "", "", ""
	}
	if len(newResults) == 0 {
		return false, "", "", ""
	}

	findings := newResults
	if originalContent != "" {
		origResults, origErr := svc.scan(ev.FilePath, originalContent, ignoreFilePath)
		if origErr != nil {
			hooktelemetry.LogScanFailure(telemetryWrapper, agent, "Secrets", ev.SessionID, ev.WorkDir, origErr)
			logger.PrintfIfVerbose("secrets guardrail: scan of original content failed, failing open: %v", origErr)
			return false, "", "", ""
		}
		findings = NewFindings(origResults, newResults)
		if len(findings) == 0 {
			return false, "", "", ""
		}
	}

	// Telemetry reports what was DETECTED; the threshold only decides what is denied.
	detected := findings
	findingCount = len(detected)
	for i := range detected {
		severities = append(severities, detected[i].Severity)
	}
	findings = aboveThreshold(findings)
	if len(findings) == 0 {
		return false, "", "", ""
	}

	ids := make([]string, 0, len(findings))
	for i := range findings {
		ids = append(ids, findings[i].Title)
	}
	r, c := formatFindings(ev.FilePath, findings, ev.Agent, ev.WorkDir, ev.SessionID)
	hooktelemetry.SetRemediationFindings(ids, len(findings))
	return true, r, c, highestSeverity(findings)
}

// aboveThreshold drops findings under the developer's severity threshold.
func aboveThreshold(findings []secretsrealtime.SecretsRealtimeResult) []secretsrealtime.SecretsRealtimeResult {
	if BelowThreshold == nil {
		return findings
	}
	kept := make([]secretsrealtime.SecretsRealtimeResult, 0, len(findings))
	for i := range findings {
		if !BelowThreshold(findings[i].Severity) {
			kept = append(kept, findings[i])
		}
	}
	return kept
}

func highestSeverity(findings []secretsrealtime.SecretsRealtimeResult) string {
	rank := map[string]int{"Critical": 4, "High": 3, "Medium": 2, "Low": 1}
	best := ""
	bestRank := -1
	for i := range findings {
		if r, ok := rank[findings[i].Severity]; ok && r > bestRank {
			bestRank = r
			best = findings[i].Severity
		}
	}
	return best
}

func logSecretsTelemetry(telemetryWrapper wrappers.TelemetryWrapper, agent, sessionID, workDir string, totalCount int, severities []string) {
	if telemetryWrapper == nil || totalCount == 0 {
		return
	}

	severity, statusResult := hooktelemetry.ScanSeveritySummary(severities)
	telemetryData := &wrappers.DataForAITelemetry{
		Agent:            hostenv.TelemetryAgent(agent),
		AIProvider:       agent,
		Engine:           "Secrets",
		TotalCount:       totalCount,
		UniqueID:         wrappers.GetUniqueID(),
		Type:             "hooks-detect",
		SubType:          "scan",
		ScanType:         "secrets",
		ProblemSeverity:  severity,
		StatusResult:     statusResult,
		AiAgentSessionId: sessionID,
	}
	hooktelemetry.Enrich(telemetryData, workDir)

	if err := telemetryWrapper.SendAIDataToLog(telemetryData); err != nil {
		logger.PrintfIfVerbose("secrets guardrail: failed to send telemetry: %v", err)
	}
}

// existingIgnoreFilePath returns the realtime ignore-file path anchored at workDir only
// when it exists on disk. A missing file means the user has not suppressed anything yet.
func existingIgnoreFilePath(workDir string) string {
	p := ignore.PathFor(workDir)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}
