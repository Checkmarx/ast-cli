// Package scannerconfig reads the per-scanner on/off switches a developer sets in
// ~/.checkmarx/cx-onboarding.properties (seeded by the agent plugins). Every scanner is ENABLED
// unless its key is explicitly set to a false-like value, and any read problem also means enabled:
// the switches can only narrow what the hooks do, never make them block.
//
// GitHub Copilot agent mode in VS Code has its own state file,
// ~/.checkmarx/cx-onboarding-ide.properties, written by the VS Code extension: the Self-Healing
// switch (cx_self_healing_enabled) and the scanner switches the VS Code settings set. It is read
// only for events from VS Code; the terminal hosts never read it.
package scannerconfig

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hostenv"
)

// Scanner identifies one guardrail engine.
type Scanner string

const (
	// ASCA is the key for the ASCA (source code) scanner switch.
	ASCA Scanner = "cx_asca_scanner_enabled"
	// SCA is the key for the SCA (open source packages) scanner switch.
	SCA Scanner = "cx_sca_scanner_enabled"
	// KICS is the key for the KICS (IaC) scanner switch.
	KICS Scanner = "cx_kics_scanner_enabled"
	// Secrets is the key for the secrets scanner switch.
	Secrets Scanner = "cx_secret_scanner_enabled"
)

const (
	fileName = "cx-onboarding.properties"
	// ideFileName is the VS Code extension's state file (see IDEPath).
	ideFileName = "cx-onboarding-ide.properties"
	// jetBrainsFileName is the JetBrains plugin's state file (see JetBrainsPath).
	jetBrainsFileName = "cx-onboarding-jetbrains.properties"
	// maxBytes mirrors the plugins' reader: an oversized file is treated as unreadable (all enabled).
	maxBytes = 8192
	utf8BOM  = "\xef\xbb\xbf"

	ideSchemaKey      = "cx_schema_version"
	ideSchemaVersion  = "1"
	ideSelfHealingKey = "cx_self_healing_enabled"
)

// Path returns ~/.checkmarx/cx-onboarding.properties, or "" when the home directory is unknown.
func Path() string {
	return homeFile(fileName)
}

// IDEPath returns ~/.checkmarx/cx-onboarding-ide.properties, or "" when the home directory is unknown.
func IDEPath() string {
	return homeFile(ideFileName)
}

// JetBrainsPath returns ~/.checkmarx/cx-onboarding-jetbrains.properties, or "" when the home directory is
// unknown. It is written by the Checkmarx plugin for JetBrains IDEs, with the same schema as the VS Code file.
func JetBrainsPath() string {
	return homeFile(jetBrainsFileName)
}

// IDEPathFor is the IDE state file for a host (hostenv.HostVSCode or hostenv.HostJetBrains). Each IDE has its
// own file, so they never overwrite or read each other; anything that is not JetBrains reads the VS Code file.
func IDEPathFor(host string) string {
	if host == hostenv.HostJetBrains {
		return JetBrainsPath()
	}
	return IDEPath()
}

func homeFile(name string) string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ""
	}
	return filepath.Join(home, ".checkmarx", name)
}

// Enabled reports whether the scanner is switched on in the user's config file.
func Enabled(s Scanner) bool {
	return enabledIn(Path(), s)
}

func enabledIn(path string, s Scanner) bool {
	value, found := valueIn(path, string(s))
	return !found || !isFalse(value)
}

// valueIn returns the last `key=value` for key in the file, or found=false when the file is missing,
// unreadable, oversized or does not set the key. Same parsing rules as the plugins' readers.
func valueIn(path, key string) (value string, found bool) {
	props, ok := readProps(path)
	if !ok {
		return "", false
	}
	value, found = props[key]
	return value, found
}

// readProps parses the file's `key=value` lines (last occurrence wins, # comments, BOM stripped).
// ok is false when the file is missing, unreadable or oversized.
func readProps(path string) (props map[string]string, ok bool) {
	if path == "" {
		return nil, false
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, false
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil || len(raw) > maxBytes {
		return nil, false
	}
	props = map[string]string{}
	sc := bufio.NewScanner(strings.NewReader(strings.TrimPrefix(string(raw), utf8BOM)))
	for sc.Scan() { // last occurrence wins
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		k, v, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		props[strings.TrimSpace(k)] = v
	}
	return props, true
}

// ideProps returns the VS Code state file's keys when the file is valid: it exists, is readable, is at
// most 8 KB, and its cx_schema_version is absent or 1. An invalid file returns ok=false.
func ideProps(path string) (props map[string]string, ok bool) {
	props, ok = readProps(path)
	if !ok {
		return nil, false
	}
	if v, set := props[ideSchemaKey]; set && strings.TrimSpace(v) != ideSchemaVersion {
		return nil, false
	}
	return props, true
}

// SelfHealingEnabled reports whether Checkmarx Self-Healing is on in VS Code. It is OFF BY DEFAULT: it is
// on only when the VS Code state file is valid and sets cx_self_healing_enabled to anything but a
// false-like value; a missing, unreadable, oversized or unknown-schema file or a missing key means OFF.
func SelfHealingEnabled() bool {
	return SelfHealingEnabledFor(hostenv.HostVSCode)
}

// SelfHealingEnabledFor is SelfHealingEnabled for the IDE host's own state file: VS Code or a JetBrains IDE.
// Same rules for both: OFF BY DEFAULT, on only when that IDE's valid file turns it on.
func SelfHealingEnabledFor(host string) bool {
	return selfHealingIn(IDEPathFor(host))
}

func selfHealingIn(path string) bool {
	props, ok := ideProps(path)
	if !ok {
		return false
	}
	v, set := props[ideSelfHealingKey]
	return set && !isFalse(v)
}

// IDEEnabled is Enabled for events from VS Code: when the VS Code state file is valid its
// cx_*_scanner_enabled keys decide (a missing key means enabled); otherwise it falls back to the
// terminal's ~/.checkmarx/cx-onboarding.properties, exactly like Enabled.
func IDEEnabled(s Scanner) bool {
	return IDEEnabledFor(hostenv.HostVSCode, s)
}

// IDEEnabledFor is IDEEnabled for the IDE host's own state file.
func IDEEnabledFor(host string, s Scanner) bool {
	return ideEnabledIn(IDEPathFor(host), Path(), s)
}

func ideEnabledIn(idePath, cliPath string, s Scanner) bool {
	props, ok := ideProps(idePath)
	if !ok {
		return enabledIn(cliPath, s)
	}
	v, set := props[string(s)]
	return !set || !isFalse(v)
}

func isFalse(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "false", "0", "no", "off", "disabled":
		return true
	}
	return false
}

const thresholdKey = "cx_severity_threshold"

// severityRank orders the severities the guardrails report. Anything not listed (an empty string, a
// package status such as "Malicious", an unexpected label) has no rank and is never relaxed.
var severityRank = map[string]int{"low": 1, "medium": 2, "high": 3, "critical": 4}

// unratedSeverity lists the labels for a finding that has no severity rating (a CVE without a score).
// Such a finding is unknown, not dangerous, so it is below every threshold, low included, and never blocks.
var unratedSeverity = map[string]bool{"none": true, "unknown": true}

// RankLow and RankHigh are the severity ranks callers pass as a default when cx_severity_threshold is
// blank, missing or invalid. RankLow filters nothing; RankHigh lets low/medium findings through.
const (
	RankLow  = 1
	RankHigh = 3
)

// Threshold returns the minimum severity rank (1 low … 4 critical) a finding needs to block.
// Blank, missing or invalid falls back to defaultRank (pass RankLow or RankHigh).
func Threshold(defaultRank int) int {
	return thresholdIn(Path(), defaultRank)
}

func thresholdIn(path string, defaultRank int) int {
	value, _ := valueIn(path, thresholdKey)
	return thresholdRank(value, defaultRank)
}

// thresholdRank is the rank of a cx_severity_threshold value; blank or invalid falls back to defaultRank.
func thresholdRank(value string, defaultRank int) int {
	if rank, ok := severityRank[strings.ToLower(strings.TrimSpace(value))]; ok {
		return rank
	}
	return defaultRank
}

// IDEThreshold is Threshold for events from VS Code. The VS Code extension writes cx_severity_threshold=low
// to the VS Code state file, so only that file's cx_severity_threshold counts; a missing file, key or invalid
// value falls back to defaultRank. The terminal's ~/.checkmarx/cx-onboarding.properties threshold never
// applies to VS Code.
func IDEThreshold(defaultRank int) int {
	return IDEThresholdFor(hostenv.HostVSCode, defaultRank)
}

// IDEThresholdFor is IDEThreshold for the IDE host's own state file. The JetBrains plugin writes the IDE's own
// severity setting (high by default) as cx_severity_threshold; a missing file, key or invalid value falls back
// to defaultRank.
func IDEThresholdFor(host string, defaultRank int) int {
	return ideThresholdIn(IDEPathFor(host), defaultRank)
}

func ideThresholdIn(path string, defaultRank int) int {
	props, ok := ideProps(path)
	if !ok {
		return defaultRank
	}
	return thresholdRank(props[thresholdKey], defaultRank)
}

// BelowThreshold reports whether a deny whose highest severity is `severity` should be let through
// because it is under cx_severity_threshold. An unrated severity ("None", "Unknown") is under every
// threshold and returns true; any other unranked severity returns false (keep blocking).
// defaultRank is used when the threshold is blank, missing or invalid.
func BelowThreshold(severity string, defaultRank int) bool {
	return belowRank(severity, Threshold(defaultRank))
}

// IDEBelowThreshold is BelowThreshold for events from VS Code, against IDEThreshold.
func IDEBelowThreshold(severity string, defaultRank int) bool {
	return IDEBelowThresholdFor(hostenv.HostVSCode, severity, defaultRank)
}

// IDEBelowThresholdFor is IDEBelowThreshold against the IDE host's own threshold.
func IDEBelowThresholdFor(host, severity string, defaultRank int) bool {
	return belowRank(severity, IDEThresholdFor(host, defaultRank))
}

func belowRank(severity string, threshold int) bool {
	label := strings.ToLower(strings.TrimSpace(severity))
	if unratedSeverity[label] {
		return true
	}
	rank, ok := severityRank[label]
	return ok && rank < threshold
}
