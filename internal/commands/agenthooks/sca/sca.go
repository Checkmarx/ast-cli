package sca

import (
	"os"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hooktelemetry"
	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hostenv"
	"github.com/checkmarx/ast-cli/internal/services/realtimeengine/ossrealtime"
	"github.com/checkmarx/ast-cli/internal/wrappers"
)

// BelowThreshold is set by the hook dispatcher and reports whether a finding's severity is under the
// developer's cx_severity_threshold. Such findings are dropped from the deny, so the agent is never
// told to remediate them. Nil (the default) keeps every finding.
var BelowThreshold func(severity string) bool

// CheckBashInstall is the entry point for the pre-Bash-tool guardrail. It
// returns ("", "", "") to allow the command, or (finding, remediation, severity) to block.
// Errors fail open — we never block on infrastructure failures.
//
// Compound commands produce multiple install requests; we scan each and
// return on the first finding (malicious takes precedence over vulnerable).
func (s *Scanner) CheckBashInstall(command, workDir, agent, sessionID string) (finding, remediation, severity string) {
	s.workDir = workDir
	for _, req := range ParseInstall(command) {
		mal, vuln, err := s.scanRequest(req, workDir)
		if err != nil {
			hooktelemetry.LogScanFailure(s.Telemetry, agent, hooktelemetry.EngineOSS, sessionID, workDir, err)
			continue
		}
		s.logScan(agent, sessionID, workDir, mal, vuln)
		if f, r, sev := denyFrom(mal, vuln, workDir, agent, sessionID); f != "" {
			return f, r, sev
		}
	}
	return "", "", ""
}

func (s *Scanner) scanRequest(req InstallRequest, workDir string) (malicious, vulnerable []ossrealtime.OssPackage, err error) {
	if req.ManifestRef != "" {
		path := resolveRef(req.ManifestRef, workDir)
		if _, statErr := os.Stat(path); statErr != nil {
			return nil, nil, nil
		}
		return s.ScanFile(path)
	}
	if len(req.Packages) == 0 {
		return nil, nil, nil
	}
	return s.ScanPackages(req.Manager.Format(), req.Packages)
}

// CheckManifestEdit is the entry point for the pre-file-edit guardrail. It
// returns ("", "", "") to accept the edit, or (finding, remediation, severity) to reject.
//
// Non-manifest paths are a no-op. For manifest paths we diff before/after,
// scan only the newly-added packages, and reject if any are malicious or
// vulnerable.
func (s *Scanner) CheckManifestEdit(filePath string, afterContent []byte, workDir, agent, sessionID string) (finding, remediation, severity string) {
	s.workDir = workDir
	format, ok := IsManifest(filePath)
	if !ok {
		return "", "", ""
	}
	before, _ := os.ReadFile(filePath) // missing → empty before
	added, err := AddedPackages(filePath, before, afterContent)
	if err != nil || len(added) == 0 {
		return "", "", ""
	}
	mal, vuln, err := s.ScanPackages(format, added)
	if err != nil {
		hooktelemetry.LogScanFailure(s.Telemetry, agent, hooktelemetry.EngineOSS, sessionID, workDir, err)
		return "", "", ""
	}
	s.logScan(agent, sessionID, workDir, mal, vuln)
	return denyFrom(mal, vuln, workDir, agent, sessionID)
}

// denyFrom builds the (finding, remediation, severity) triple. workDir anchors the
// `cx ignore-vulnerability` suppression command emitted for vulnerable packages
// to the workspace ignore file so the agent writes where the hook later reads.
func denyFrom(malicious, vulnerable []ossrealtime.OssPackage, workDir, agent, sessionID string) (finding, remediation, severity string) {
	tag := provenanceTag(agent)
	if len(malicious) > 0 {
		f, r := DenyMalicious(malicious, agent)
		hooktelemetry.SetRemediationFindings(maliciousPackageIDs(malicious), len(malicious))
		return tag + " " + f, tag + " " + r, statusMalicious
	}
	vulnerable = aboveThreshold(vulnerable)
	if len(vulnerable) > 0 {
		f, r := DenyVulnerable(vulnerable, workDir, agent, sessionID)
		ids := vulnerableCVEs(vulnerable)
		hooktelemetry.SetRemediationFindings(ids, len(ids))
		return tag + " " + f, tag + " " + r, highestVulnSeverity(vulnerable)
	}
	return "", "", ""
}

// logScan sends the SCA scan (hooks-detect) event: every detected CVE counted by severity, plus one
// Critical per malicious package. Like the other engines it reports what was DETECTED (the severity
// threshold only decides the deny) and sends nothing for a clean scan. Fail-open.
func (s *Scanner) logScan(agent, sessionID, workDir string, malicious, vulnerable []ossrealtime.OssPackage) {
	if s.Telemetry == nil {
		return
	}
	severities := make([]string, 0, len(malicious))
	for range malicious {
		severities = append(severities, "Critical")
	}
	for i := range vulnerable {
		for _, v := range vulnerable[i].Vulnerabilities {
			severities = append(severities, v.Severity)
		}
	}
	if len(severities) == 0 {
		return
	}
	severity, statusResult := hooktelemetry.ScanSeveritySummary(severities)
	data := &wrappers.DataForAITelemetry{
		Agent:            hostenv.TelemetryAgent(agent),
		AIProvider:       agent,
		Engine:           hooktelemetry.EngineOSS,
		TotalCount:       len(severities),
		UniqueID:         wrappers.GetUniqueID(),
		Type:             "hooks-detect",
		SubType:          "scan",
		ScanType:         hooktelemetry.EngineOSS,
		ProblemSeverity:  severity,
		StatusResult:     statusResult,
		AiAgentSessionId: sessionID,
	}
	hooktelemetry.Enrich(data, workDir)
	_ = s.Telemetry.SendAIDataToLog(data)
}

// maliciousPackageIDs identifies denied malicious packages as name@version (they have no CVE),
// reported as vulnerabilityId.
func maliciousPackageIDs(pkgs []ossrealtime.OssPackage) []string {
	ids := make([]string, 0, len(pkgs))
	for i := range pkgs {
		id := pkgs[i].PackageName
		if pkgs[i].PackageVersion != "" {
			id += "@" + pkgs[i].PackageVersion
		}
		ids = append(ids, id)
	}
	return ids
}

// vulnerableCVEs lists the CVE ids of the denied vulnerable packages, reported as vulnerabilityId.
func vulnerableCVEs(pkgs []ossrealtime.OssPackage) []string {
	var ids []string
	for i := range pkgs {
		for _, v := range pkgs[i].Vulnerabilities {
			ids = append(ids, v.CVE)
		}
	}
	return ids
}

// aboveThreshold drops CVEs below the developer's severity threshold, and any package left with
// none. Malicious packages never go through here. A CVE with an unknown severity is kept.
func aboveThreshold(pkgs []ossrealtime.OssPackage) []ossrealtime.OssPackage {
	if BelowThreshold == nil {
		return pkgs
	}
	kept := make([]ossrealtime.OssPackage, 0, len(pkgs))
	for i := range pkgs {
		p := pkgs[i]
		vulns := make([]ossrealtime.Vulnerability, 0, len(p.Vulnerabilities))
		for _, v := range p.Vulnerabilities {
			if !BelowThreshold(v.Severity) {
				vulns = append(vulns, v)
			}
		}
		if len(vulns) > 0 {
			p.Vulnerabilities = vulns
			kept = append(kept, p)
		}
	}
	return kept
}

// highestVulnSeverity returns the highest CVE severity across all vulnerable packages.
func highestVulnSeverity(pkgs []ossrealtime.OssPackage) string {
	rank := map[string]int{"Critical": 4, "High": 3, "Medium": 2, "Low": 1}
	best := ""
	bestRank := -1
	for i := range pkgs {
		for _, v := range pkgs[i].Vulnerabilities {
			if r, ok := rank[v.Severity]; ok && r > bestRank {
				bestRank = r
				best = v.Severity
			}
		}
	}
	return best
}
