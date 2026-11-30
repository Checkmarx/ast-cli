package asca

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	agenthooks "github.com/Checkmarx/ast-cx-hooks"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hooktelemetry"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hostenv"
	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/services"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/ignore"
	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/checkmarx/ast-cli/internal/wrappers/grpcs"
	"github.com/spf13/viper"
)

// ascaSupportedExtensions lists file extensions for languages ASCA can scan:
// Java, JavaScript (Node.js), C#, Go, and Python.
var ascaSupportedExtensions = map[string]struct{}{
	".java": {}, ".js": {}, ".jsx": {}, ".ts": {}, ".tsx": {}, ".mjs": {}, ".cjs": {},
	".cs": {}, ".go": {}, ".py": {}, ".pyw": {},
}

// isSupportedByASCA returns true when the file's extension is one ASCA can scan.
func isSupportedByASCA(filePath string) bool {
	ext := strings.ToLower(filepath.Ext(filePath))
	_, ok := ascaSupportedExtensions[ext]
	return ok
}

// BelowThreshold is set by the hook dispatcher and reports whether a finding's severity is under the
// developer's cx_severity_threshold. Such findings are dropped from the deny, so the agent is never
// told to remediate them. Nil (the default) keeps every finding.
var BelowThreshold func(severity string) bool

// ScanFileEdit runs ASCA on the proposed post-edit content.
// Returns blocked=true with a formatted reason, remediation context, and highest severity when ASCA
// finds *new* vulnerabilities introduced by ev.Changes (delta-detection for edits;
// any-vuln for new writes). Findings the user already suppressed via
// `cx ignore-vulnerability` (the realtime ignore file) are filtered out before the
// verdict. Fail-open on infrastructure errors (ASCA install fail, engine unavailable, panic).
func ScanFileEdit(ev *agenthooks.FileEditEvent, telemetryWrapper wrappers.TelemetryWrapper, agent string) (blocked bool, reason, context, severity string) {
	findingCount := 0
	var severities []string

	defer func() {
		if r := recover(); r != nil {
			blocked = false
			reason = ""
			context = ""
		}
		logASCATelemetry(telemetryWrapper, agent, ev.SessionID, ev.WorkDir, findingCount, severities)
	}()

	if !isSupportedByASCA(ev.FilePath) {
		return false, "", "", ""
	}

	newContent, originalContent, err := ProposedContent(ev.FilePath, ev.Changes, ev.Agent)
	if err != nil || newContent == "" {
		return false, "", "", ""
	}

	wrapperParams := services.AscaWrappersParam{
		JwtWrapper:  wrappers.NewJwtWrapper(),
		ASCAWrapper: grpcs.NewASCAGrpcWrapper(viper.GetInt(params.ASCAPortKey)),
	}

	ascaParams := services.AscaScanParams{
		ASCAUpdateVersion: shouldUpdateVersion(),
		IsDefaultAgent:    true, // license already verified upstream in agenthooks.go
		// Honor findings the user suppressed via `cx ignore-vulnerability` so the hook
		// stops blocking them. Only set when the file exists: the ASCA service treats a
		// configured-but-missing ignore path as a scan error, which would fail-open the
		// guardrail entirely.
		IgnoredFilePath: existingIgnoreFilePath(ev.WorkDir),
	}

	// Stage and scan the proposed (new) content
	stagedNew, cleanupNew, err := stageForScan(ev.FilePath, newContent, ev.SessionID, ev.Agent)
	if err != nil {
		hooktelemetry.LogScanFailure(telemetryWrapper, agent, "Asca", ev.SessionID, ev.WorkDir, err)
		return false, "", "", ""
	}
	defer cleanupNew()

	ascaParams.FilePath = stagedNew
	newResult, err := services.CreateASCAScanRequest(ascaParams, wrapperParams)
	if err == nil && (newResult == nil || newResult.Error != nil) {
		err = errors.New("ASCA did not return successful results")
	}
	if err != nil {
		hooktelemetry.LogScanFailure(telemetryWrapper, agent, "Asca", ev.SessionID, ev.WorkDir, err)
		return false, "", "", ""
	}
	if len(newResult.ScanDetails) == 0 {
		return false, "", "", ""
	}

	// For new files (no original content), every finding is new
	newFindings := newResult.ScanDetails
	if originalContent != "" {
		var err error
		newFindings, err = deltaFindings(ev, originalContent, ascaParams, wrapperParams, newResult.ScanDetails)
		if err != nil {
			hooktelemetry.LogScanFailure(telemetryWrapper, agent, "Asca", ev.SessionID, ev.WorkDir, err)
			return false, "", "", ""
		}
	}
	// Telemetry reports what was DETECTED; the threshold only decides what is denied.
	detected := newFindings
	findingCount = len(detected)
	for i := range detected {
		severities = append(severities, detected[i].Severity)
	}
	newFindings = aboveThreshold(newFindings)
	if len(newFindings) == 0 {
		return false, "", "", ""
	}

	ids := make([]string, 0, len(newFindings))
	for i := range newFindings {
		ids = append(ids, strconv.FormatUint(uint64(newFindings[i].RuleID), 10))
	}
	r, c := formatFindings(ev.FilePath, newFindings, ev.WorkDir, agent, ev.SessionID)
	hooktelemetry.SetRemediationFindings(ids, len(newFindings))
	return true, r, c, highestSeverity(newFindings)
}

// deltaFindings scans the original (pre-edit) content and returns only the findings
// newly introduced by ev.Changes relative to newDetails.
func deltaFindings(ev *agenthooks.FileEditEvent, originalContent string, ascaParams services.AscaScanParams,
	wrapperParams services.AscaWrappersParam, newDetails []grpcs.ScanDetail) ([]grpcs.ScanDetail, error) {
	stagedOrig, cleanupOrig, err := stageForScan(ev.FilePath, originalContent, ev.SessionID, ev.Agent)
	if err != nil {
		return nil, err
	}
	defer cleanupOrig()

	ascaParams.FilePath = stagedOrig
	origResult, err := services.CreateASCAScanRequest(ascaParams, wrapperParams)
	if err != nil || origResult == nil {
		return nil, err
	}
	var origDetails []grpcs.ScanDetail
	if origResult.Error == nil {
		origDetails = origResult.ScanDetails
	}

	return NewFindings(origDetails, newDetails), nil
}

// aboveThreshold drops findings below the developer's severity threshold.
func aboveThreshold(findings []grpcs.ScanDetail) []grpcs.ScanDetail {
	if BelowThreshold == nil {
		return findings
	}
	kept := make([]grpcs.ScanDetail, 0, len(findings))
	for i := range findings {
		if !BelowThreshold(findings[i].Severity) {
			kept = append(kept, findings[i])
		}
	}
	return kept
}

// highestSeverity returns the highest severity level across the given ASCA findings.
// Order: Critical > High > Medium > Low > (anything else).
func highestSeverity(findings []grpcs.ScanDetail) string {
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

// existingIgnoreFilePath returns the default realtime ignore-file path only when it
// exists on disk. The ASCA service short-circuits the scan with an error when a
// configured ignore path is missing, so we pass it only once the user has created it
// via `cx ignore-vulnerability`; otherwise the scan runs without ignore filtering.
func existingIgnoreFilePath(workDir string) string {
	p := ignore.PathFor(workDir)
	if _, err := os.Stat(p); err == nil {
		return p
	}
	return ""
}

// shouldUpdateVersion returns whether ASCA should check for a newer version.
func shouldUpdateVersion() bool {
	v := viper.GetString(params.DisableASCALatestVersionKey)
	return v != "true"
}

// logASCATelemetry sends a telemetry event for ASCA scan results.
// Called once after ASCA scan is performed with the actual finding count.
func logASCATelemetry(telemetryWrapper wrappers.TelemetryWrapper, agent, sessionID, workDir string, totalCount int, severities []string) {
	if telemetryWrapper == nil || totalCount == 0 {
		return
	}

	severity, statusResult := hooktelemetry.ScanSeveritySummary(severities)
	telemetryData := &wrappers.DataForAITelemetry{
		Agent:            hostenv.TelemetryAgent(agent),
		AIProvider:       agent,
		Engine:           "Asca",
		TotalCount:       totalCount,
		UniqueID:         wrappers.GetUniqueID(),
		Type:             "hooks-detect",
		SubType:          "scan",
		ScanType:         "asca",
		ProblemSeverity:  severity,
		StatusResult:     statusResult,
		AiAgentSessionId: sessionID,
	}
	hooktelemetry.Enrich(telemetryData, workDir)

	if err := telemetryWrapper.SendAIDataToLog(telemetryData); err != nil {
		// fail-open
	}
}
