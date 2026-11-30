package kics

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	agenthooks "github.com/Checkmarx/ast-cx-hooks"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hooktelemetry"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hostenv"
	"github.com/checkmarx/ast-cli/internal/logger"
	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/iacrealtime"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/ignore"
	"github.com/checkmarx/ast-cli/internal/wrappers"
)

// isSupportedByKICS returns true when the file matches a KICS-supported extension or basename.
// Mirrors params.KicsBaseFilters: basename match for Dockerfile/.dockerfile,
// extension match for .tf/.yaml/.yml/.json/.auto.tfvars/.terraform.tfvars/.proto.
func isSupportedByKICS(filePath string) bool {
	base := filepath.Base(filePath)
	baseLower := strings.ToLower(base)

	// Check basenames (Dockerfile and .dockerfile are basenames, not extensions)
	for _, filter := range params.KicsBaseFilters {
		filterLower := strings.ToLower(filter)
		// Basename matches (no dot prefix means it's a filename, not an extension)
		if !strings.HasPrefix(filterLower, ".") {
			if baseLower == filterLower {
				return true
			}
			continue
		}
		// Extension matches — check if the file path ends with the filter string
		// (handles compound extensions like .auto.tfvars and .terraform.tfvars)
		if strings.HasSuffix(strings.ToLower(filePath), filterLower) {
			return true
		}
	}
	return false
}

// BelowThreshold is set by the hook dispatcher and reports whether a finding's severity is under the
// developer's cx_severity_threshold. Such findings are dropped from the deny, so the agent is never
// told to remediate them. Nil (the default) keeps every finding.
var BelowThreshold func(severity string) bool

// ScanFileEdit runs KICS on the proposed post-edit content.
// Returns blocked=true with a formatted reason, remediation context, and highest severity when KICS
// finds *new* vulnerabilities introduced by ev.Changes (delta-detection for edits;
// any-vuln for new writes). Findings the user already suppressed via
// `cx ignore-vulnerability` (the realtime ignore file) are filtered out before the
// verdict. Fail-open on infrastructure errors (Docker unavailable, image pull fail, panic),
// returning a skippedNote so the skipped check is visible.
func ScanFileEdit(ev *agenthooks.FileEditEvent, svc *Scanner, telemetryWrapper wrappers.TelemetryWrapper, agent string) (blocked bool, reason, context, note, severity string) {
	findingCount := 0
	var severities []string

	defer func() {
		if r := recover(); r != nil {
			logger.PrintfIfVerbose("kics guardrail: recovered from panic, failing open: %v", r)
			blocked = false
			reason = ""
			context = ""
			note = skippedNote(ev.FilePath, fmt.Errorf("internal error: %v", r))
			severity = ""
		}
		logKicsTelemetry(telemetryWrapper, agent, ev.SessionID, ev.WorkDir, findingCount, severities)
	}()

	if !isSupportedByKICS(ev.FilePath) {
		return false, "", "", "", ""
	}

	newContent, originalContent, err := proposedContent(ev.FilePath, ev.Changes)
	if err != nil {
		return false, "", "", skippedNote(ev.FilePath, err), ""
	}
	if newContent == "" {
		return false, "", "", "", ""
	}

	// Stage and scan the proposed (new) content
	stagedNew, cleanupNew, err := stageForScan(ev.FilePath, newContent, ev.SessionID)
	if err != nil {
		hooktelemetry.LogScanFailure(telemetryWrapper, agent, "IaC", ev.SessionID, ev.WorkDir, err)
		return false, "", "", skippedNote(ev.FilePath, err), ""
	}
	defer cleanupNew()

	ignoreFilePath := existingIgnoreFilePath(ev.WorkDir)
	newResults, err := svc.scan(stagedNew, ignoreFilePath)
	if err != nil {
		// Fail open: Docker unavailable, image pull failure, feature flag disabled, etc.
		logger.PrintfIfVerbose("kics guardrail: scan of proposed content failed, failing open: %v", err)
		hooktelemetry.LogScanFailure(telemetryWrapper, agent, "IaC", ev.SessionID, ev.WorkDir, err)
		return false, "", "", skippedNote(ev.FilePath, err), ""
	}
	if len(newResults) == 0 {
		return false, "", "", "", ""
	}

	// For new files (no original content), every finding is new
	if originalContent == "" {
		detected := newResults
		findingCount = len(detected)
		severities = resultSeverities(detected)
		newResults = aboveThreshold(newResults)
		if len(newResults) == 0 {
			return false, "", "", "", ""
		}
		r, c := formatFindings(ev.FilePath, newResults, ev.Agent, ev.WorkDir, ev.SessionID)
		hooktelemetry.SetRemediationFindings(resultIDs(newResults), len(newResults))
		return true, r, c, "", highestSeverity(newResults)
	}

	// Delta: scan original content and find only newly introduced findings
	stagedOrig, cleanupOrig, err := stageForScan(ev.FilePath, originalContent, ev.SessionID)
	if err != nil {
		hooktelemetry.LogScanFailure(telemetryWrapper, agent, "IaC", ev.SessionID, ev.WorkDir, err)
		return false, "", "", skippedNote(ev.FilePath, err), ""
	}
	defer cleanupOrig()

	origResults, err := svc.scan(stagedOrig, ignoreFilePath)
	if err != nil {
		// Fail open on original scan error
		logger.PrintfIfVerbose("kics guardrail: scan of original content failed, failing open: %v", err)
		hooktelemetry.LogScanFailure(telemetryWrapper, agent, "IaC", ev.SessionID, ev.WorkDir, err)
		return false, "", "", skippedNote(ev.FilePath, err), ""
	}

	// Telemetry reports what was DETECTED; the threshold only decides what is denied.
	detected := NewFindings(origResults, newResults)
	findingCount = len(detected)
	severities = resultSeverities(detected)
	newFindings := aboveThreshold(detected)
	if len(newFindings) == 0 {
		return false, "", "", "", ""
	}

	r, c := formatFindings(ev.FilePath, newFindings, ev.Agent, ev.WorkDir, ev.SessionID)
	hooktelemetry.SetRemediationFindings(resultIDs(newFindings), len(newFindings))
	return true, r, c, "", highestSeverity(newFindings)
}

// resultIDs lists each finding's similarity id, the identifier reported as vulnerabilityId.
func resultIDs(findings []iacrealtime.IacRealtimeResult) []string {
	out := make([]string, 0, len(findings))
	for i := range findings {
		out = append(out, findings[i].SimilarityID)
	}
	return out
}

// resultSeverities lists each finding's severity, for the scan event's per-severity counts.
func resultSeverities(findings []iacrealtime.IacRealtimeResult) []string {
	out := make([]string, 0, len(findings))
	for i := range findings {
		out = append(out, findings[i].Severity)
	}
	return out
}

// aboveThreshold drops findings below the developer's severity threshold.
func aboveThreshold(findings []iacrealtime.IacRealtimeResult) []iacrealtime.IacRealtimeResult {
	if BelowThreshold == nil {
		return findings
	}
	kept := make([]iacrealtime.IacRealtimeResult, 0, len(findings))
	for i := range findings {
		if !BelowThreshold(findings[i].Severity) {
			kept = append(kept, findings[i])
		}
	}
	return kept
}

// highestSeverity returns the highest severity level across the given KICS findings.
// Order: Critical > High > Medium > Low > (anything else).
func highestSeverity(findings []iacrealtime.IacRealtimeResult) string {
	rank := map[string]int{"critical": 4, "high": 3, "medium": 2, "low": 1}
	best := ""
	bestRank := -1
	for i := range findings {
		sevLower := strings.ToLower(findings[i].Severity)
		if r, ok := rank[sevLower]; ok && r > bestRank {
			bestRank = r
			best = findings[i].Severity
		}
	}
	return best
}

// logKicsTelemetry sends a telemetry event for KICS scan results.
// Called once after KICS scan is performed with the actual finding count.
func logKicsTelemetry(telemetryWrapper wrappers.TelemetryWrapper, agent, sessionID, workDir string, totalCount int, severities []string) {
	if telemetryWrapper == nil || totalCount == 0 {
		return
	}

	severity, statusResult := hooktelemetry.ScanSeveritySummary(severities)
	telemetryData := &wrappers.DataForAITelemetry{
		Agent:            hostenv.TelemetryAgent(agent),
		AIProvider:       agent,
		Engine:           "IaC",
		TotalCount:       totalCount,
		UniqueID:         wrappers.GetUniqueID(),
		Type:             "hooks-detect",
		SubType:          "scan",
		ScanType:         "iac",
		ProblemSeverity:  severity,
		StatusResult:     statusResult,
		AiAgentSessionId: sessionID,
	}
	hooktelemetry.Enrich(telemetryData, workDir)

	if err := telemetryWrapper.SendAIDataToLog(telemetryData); err != nil {
		// fail-open: telemetry is best-effort and must never block the guardrail
		logger.PrintfIfVerbose("kics guardrail: failed to send telemetry: %v", err)
	}
}

// skippedNote is what the user sees when the guardrail fails open. Without it a
// file edited with no container engine running is indistinguishable from a file
// that scanned clean — the edit is allowed either way, and nothing says why.
func skippedNote(filePath string, err error) string {
	return fmt.Sprintf("Checkmarx IaC guardrail skipped %s: %v. The edit was allowed without an IaC security check.",
		filepath.Base(filePath), err)
}

// existingIgnoreFilePath returns the realtime ignore-file path anchored at workDir only
// when it exists on disk. Mirrors the ASCA pattern: anchor to workDir so the hook reads
// from the same absolute path that `cx ignore-vulnerability` writes to when run from the
// project root. Returns "" (no filtering) until the user creates the file.
func existingIgnoreFilePath(workDir string) string {
	p := ignore.PathFor(workDir)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}
