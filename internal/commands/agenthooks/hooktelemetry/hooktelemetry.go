// Package hooktelemetry adds the Dev Assist analytics fields to the telemetry events the agent hooks
// send (scan and remediation). The plugin that launches `cx hooks` passes what only it knows (agent
// version, plugin version, plugin type) through environment variables; the session id comes from the
// CLI config, and the repository URL from the hook's working directory.
package hooktelemetry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"

	gogit "github.com/go-git/go-git/v5"
	"github.com/spf13/viper"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/checkmarx/ast-cli/internal/commands/agenthooks/hostenv"
	errorconstants "github.com/checkmarx/ast-cli/internal/constants/errors"
	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/wrappers"
)

const (
	// StatusSuccess is the status sent for an event whose operation completed.
	StatusSuccess = "Success"
	// StatusFailure is the status of an operation that could not complete.
	StatusFailure = "Failure"
	// EngineOSS identifies dependency scan, remediation, and ignore events.
	EngineOSS = "oss"
	// RemediationModeSelfHealing marks a remediation driven by a hook deny (the agent fixes its own edit).
	RemediationModeSelfHealing = "SelfHealing"
	// RemediationSucceeded is the design's statusResult for a successful remediation event.
	RemediationSucceeded = "Remediation completed successfully."
	// ErrorCodeNone is the error code of a failure that has no underlying error.
	ErrorCodeNone = "None"
	// APIVersionV2 marks scan events whose severity counts are in statusResult.
	APIVersionV2 = "v2"

	scanEventType    = "hooks-detect"
	scanEventSubType = "scan"
	errorCodeUnknown = "Unknown"

	remoteName      = "origin"
	schemeSeparator = "://"

	pluginContextFile     = "cx_telemetry_context"
	pluginContextMaxBytes = 4096

	failedLoginsFile      = "cx_failed_logins.json"
	maxQueuedFailedLogins = 3
)

// severityOrder is the order severities appear in a scan event's statusResult.
var severityOrder = []string{"Critical", "High", "Medium", "Low", "Info"}

// maxFindingIDs caps how many IDs one remediation event carries.
const maxFindingIDs = 10

var (
	repoURLMu    sync.Mutex
	repoURLCache = map[string]string{}

	remediationMu    sync.Mutex
	remediationIDs   string
	remediationCount int
)

// FormatFindingIDs returns a comma-separated list of up to maxFindingIDs unique, nonempty IDs.
func FormatFindingIDs(ids []string) string {
	seen := make(map[string]bool, len(ids))
	kept := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		kept = append(kept, id)
		if len(kept) == maxFindingIDs {
			break
		}
	}
	return strings.Join(kept, ",")
}

// SetRemediationFindings records the findings covered by the current hook's remediation instructions.
// The count includes every covered finding even if its ID is missing, repeated, or omitted by the cap.
func SetRemediationFindings(ids []string, count int) {
	formattedIDs := FormatFindingIDs(ids)
	remediationMu.Lock()
	defer remediationMu.Unlock()
	remediationIDs = formattedIDs
	remediationCount = count
}

// TakeRemediationFindings returns and clears the recorded IDs and count.
func TakeRemediationFindings() (ids string, count int) {
	remediationMu.Lock()
	defer remediationMu.Unlock()
	ids, count = remediationIDs, remediationCount
	remediationIDs, remediationCount = "", 0
	return ids, count
}

// ignoreFlagValue keeps values safe in the optional flag parser and in generated shell commands.
var ignoreFlagValue = regexp.MustCompile(`^[A-Za-z0-9._:/+@-]+$`)

// IgnoreFlags carries the hook's attribution to the separate ignore command.
func IgnoreFlags(agent, sessionID string) string {
	if !ignoreFlagValue.MatchString(agent) {
		return ""
	}
	pairs := []string{"aiProvider=" + agent, "agent=" + hostenv.TelemetryAgent(agent)}
	for _, field := range []struct{ key, value string }{
		{"aiAgentSessionId", sessionID},
		{contextKeyAgentVersion, os.Getenv(params.AgentVersionEnv)},
		{contextKeyCxPluginVersion, os.Getenv(params.CxPluginVersionEnv)},
		{contextKeyPluginType, os.Getenv(params.PluginTypeEnv)},
	} {
		value := strings.TrimSpace(field.value)
		if ignoreFlagValue.MatchString(value) {
			pairs = append(pairs, field.key+"="+value)
		}
	}
	return fmt.Sprintf(" --optional-flags %q", strings.Join(pairs, ";"))
}

// Enrich fills the fields every hook telemetry event shares. It never fails: a value that cannot be
// determined is left empty and the JSON omits it.
func Enrich(data *wrappers.DataForAITelemetry, workDir string) {
	if data == nil {
		return
	}
	data.AgentVersion = strings.TrimSpace(os.Getenv(params.AgentVersionEnv))
	data.CxPluginVersion = strings.TrimSpace(os.Getenv(params.CxPluginVersionEnv))
	data.PluginType = strings.TrimSpace(os.Getenv(params.PluginTypeEnv))
	data.SessionID = viper.GetString(params.SessionIDConfigKey)
	data.RepoURL = RepoURL(workDir)
	if data.Status == "" {
		data.Status = StatusSuccess
	}
}

// FailureResult is the design's statusResult for a failed operation:
// "<operation> failed. Reason: <reason>, Error Code: <code>".
func FailureResult(operation, reason, code string) string {
	return fmt.Sprintf("%s failed. Reason: %s, Error Code: %s", operation, reason, code)
}

// ErrorCode names the cause of err for a failure statusResult: the gRPC status code when there is
// one, DeadlineExceeded for a timeout, otherwise Unknown.
func ErrorCode(err error) string {
	if err == nil {
		return ErrorCodeNone
	}
	var networkError net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &networkError) && networkError.Timeout()) {
		return codes.DeadlineExceeded.String()
	}
	if s, ok := status.FromError(err); ok && s.Code() != codes.Unknown {
		return s.Code().String()
	}
	return errorCodeUnknown
}

func scanAttributes(sessionID string) wrappers.EventAttributes {
	attrs := wrappers.EventAttributes{"apiVersion": APIVersionV2}
	if sessionID != "" {
		attrs["aiAgentSessionId"] = sessionID
	}
	return attrs
}

// LogScan reports a completed scan. Every completed scan is reported, a clean one too: the counts per
// severity go in statusResult ("Critical=0, High=0, ...") and the highest detected severity in
// problemSeverity. Fail-open.
func LogScan(telemetry wrappers.TelemetryWrapper, agent, engine, sessionID, workDir string, severities []string) {
	if telemetry == nil {
		return
	}
	severity, statusResult := ScanSeveritySummary(severities)
	attrs := scanAttributes(sessionID)
	data := &wrappers.DataForAITelemetry{
		Type: scanEventType, SubType: scanEventSubType, APIVersion: APIVersionV2,
		AIProvider: agent, Agent: hostenv.TelemetryAgent(agent),
		Engine: engine, ScanType: strings.ToLower(engine),
		TotalCount: countKnownSeverities(severities), ProblemSeverity: severity, StatusResult: statusResult,
		UniqueID: wrappers.GetUniqueID(), AiAgentSessionId: sessionID,
		EventAttributes: &attrs,
	}
	Enrich(data, workDir)
	_ = telemetry.SendAIDataToLog(data)
}

// LogScanFailure reports an attempted scan that did not produce results. V2 scan events can
// carry a failure status without a finding count or severity.
func LogScanFailure(telemetry wrappers.TelemetryWrapper, agent, engine, sessionID, workDir string, err error) {
	if telemetry == nil || err == nil {
		return
	}
	// Realtime services represent tenant feature switches and missing licenses as errors.
	// These represent skipped scans in the hook.
	if strings.Contains(err.Error(), errorconstants.RealtimeEngineNotAvailable) ||
		strings.Contains(err.Error(), errorconstants.ErrMissingAIFeatureLicense) {
		return
	}
	code := ErrorCode(err)
	reason := "scanner_error"
	if code == codes.DeadlineExceeded.String() {
		reason = "scanner_timeout"
	}
	attrs := scanAttributes(sessionID)
	attrs["reasonCode"] = reason
	data := &wrappers.DataForAITelemetry{
		Type: scanEventType, SubType: scanEventSubType, APIVersion: APIVersionV2,
		AIProvider: agent, Agent: hostenv.TelemetryAgent(agent),
		Engine: engine, ScanType: strings.ToLower(engine),
		Status: StatusFailure, StatusResult: FailureResult("Scan", reason, code),
		UniqueID: wrappers.GetUniqueID(), AiAgentSessionId: sessionID,
		EventAttributes: &attrs,
	}
	Enrich(data, workDir)
	_ = telemetry.SendAIDataToLog(data)
}

// countKnownSeverities counts the severities ScanSeveritySummary reports, so totalCount matches statusResult.
func countKnownSeverities(severities []string) int {
	total := 0
	for _, s := range severities {
		for _, known := range severityOrder {
			if strings.EqualFold(s, known) {
				total++
				break
			}
		}
	}
	return total
}

// ScanSeveritySummary returns the highest detected severity and the counts for statusResult.
// Severities outside the known five are not counted.
func ScanSeveritySummary(severities []string) (highest, statusResult string) {
	counts := make(map[string]int, len(severityOrder))
	for _, s := range severities {
		for _, known := range severityOrder {
			if strings.EqualFold(s, known) {
				counts[known]++
				break
			}
		}
	}
	parts := make([]string, 0, len(severityOrder))
	for _, s := range severityOrder {
		count := counts[s]
		if highest == "" && count > 0 {
			highest = s
		}
		parts = append(parts, fmt.Sprintf("%s=%d", s, count))
	}
	return highest, strings.Join(parts, ", ")
}

// pluginStateDirs maps a telemetry agent label to the Dev Assist plugin's state directory under
// ~/.checkmarx/agent-logs, where the plugin keeps its cx_telemetry_context file.
var pluginStateDirs = map[string]string{
	"claude-cli":     "claude",
	copilotCLIAgent:  copilotCLIAgent,
	"copilot-vscode": copilotCLIAgent,
	"cursor-cli":     "cursor",
	"codex-cli":      "codex",
	geminiCLIAgent:   geminiCLIAgent,
}

// The keys PluginContext returns and IgnoreFlags passes on to the ignore command.
const (
	contextKeyAgentVersion    = "agentVersion"
	contextKeyCxPluginVersion = "cxPluginVersion"
	contextKeyPluginType      = "pluginType"

	copilotCLIAgent = "copilot-cli"
	geminiCLIAgent  = "gemini-cli"
)

var pluginContextKeys = map[string]string{
	"CX_AGENT_VERSION":  contextKeyAgentVersion,
	"CX_PLUGIN_VERSION": contextKeyCxPluginVersion,
	"CX_PLUGIN_TYPE":    contextKeyPluginType,
}

// PluginContext reads the agent version, plugin version and plugin type that the Dev Assist plugin
// for agent (a telemetry agent label such as Claude-CLI) last recorded. Commands the agent runs from
// its own shell do not get them through the environment. Keys are agentVersion, cxPluginVersion and
// pluginType; an unknown agent, a missing file, or an unsafe value yields no entry.
func PluginContext(agent string) map[string]string {
	values := map[string]string{}
	leaf, ok := pluginStateDirs[strings.ToLower(strings.TrimSpace(agent))]
	if !ok {
		return values
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return values
	}
	f, err := os.Open(filepath.Join(home, ".checkmarx", "agent-logs", leaf, pluginContextFile))
	if err != nil {
		return values
	}
	defer func() { _ = f.Close() }()
	raw, err := io.ReadAll(io.LimitReader(f, pluginContextMaxBytes+1))
	if err != nil || len(raw) > pluginContextMaxBytes {
		return values
	}
	for _, line := range strings.Split(string(raw), "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), "=")
		field, known := pluginContextKeys[key]
		if found && known && ignoreFlagValue.MatchString(value) {
			values[field] = value
		}
	}
	return values
}

// FailedLogin is a sign-in failure cx could not send, kept for the agent's Dev Assist plugin.
type FailedLogin struct {
	Method    string  `json:"method"`
	Reason    string  `json:"reason"`
	ErrorCode string  `json:"errorCode"`
	At        float64 `json:"at"`
}

// QueueFailedLogin keeps a sign-in failure that cx could not send, usually because a signed-out cx has
// no token to post with. The Dev Assist plugin for agent (a telemetry agent label such as Claude-CLI)
// sends it after the next successful sign-in. Only the most recent failures are kept, and nothing is
// written for an unknown agent or when the plugin's state directory does not exist.
func QueueFailedLogin(agent string, failure FailedLogin) error {
	leaf, ok := pluginStateDirs[strings.ToLower(strings.TrimSpace(agent))]
	if !ok {
		return nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".checkmarx", "agent-logs", leaf)
	if info, statErr := os.Stat(dir); statErr != nil || !info.IsDir() {
		return nil
	}
	path := filepath.Join(dir, failedLoginsFile)
	var failures []FailedLogin
	if f, openErr := os.Open(path); openErr == nil {
		raw, readErr := io.ReadAll(io.LimitReader(f, pluginContextMaxBytes+1))
		_ = f.Close()
		if readErr == nil && len(raw) <= pluginContextMaxBytes && json.Unmarshal(raw, &failures) != nil {
			failures = nil
		}
	}
	failures = append(failures, failure)
	if len(failures) > maxQueuedFailedLogins {
		failures = failures[len(failures)-maxQueuedFailedLogins:]
	}
	raw, err := json.Marshal(failures)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, failedLoginsFile+".*.tmp")
	if err != nil {
		return err
	}
	_, writeErr := tmp.Write(raw)
	closeErr := tmp.Close()
	if writeErr == nil {
		writeErr = closeErr
	}
	if writeErr == nil {
		writeErr = os.Rename(tmp.Name(), path)
	}
	if writeErr != nil {
		_ = os.Remove(tmp.Name())
	}
	return writeErr
}

// RepoURL returns the credential-free "origin" URL of the git repository containing workDir, or "" when
// there is none. The result is cached per workDir for the life of the process.
func RepoURL(workDir string) string {
	if workDir == "" {
		return ""
	}
	repoURLMu.Lock()
	defer repoURLMu.Unlock()
	if u, ok := repoURLCache[workDir]; ok {
		return u
	}
	u := SanitizeRepoURL(originURL(workDir))
	repoURLCache[workDir] = u
	return u
}

func originURL(workDir string) string {
	repo, err := gogit.PlainOpenWithOptions(workDir, &gogit.PlainOpenOptions{DetectDotGit: true})
	if err != nil {
		return ""
	}
	remote, err := repo.Remote(remoteName)
	if err != nil {
		return ""
	}
	urls := remote.Config().URLs
	if len(urls) == 0 {
		return ""
	}
	return urls[0]
}

// hostWithoutPort drops a port so ssh and https remotes of the same repository match. A bracketed IPv6
// host keeps its brackets; an unbracketed one has no port to drop.
func hostWithoutPort(host string) string {
	if strings.HasPrefix(host, "[") {
		if end := strings.IndexByte(host, ']'); end >= 0 {
			return host[:end+1]
		}
		return host
	}
	if strings.Count(host, ":") == 1 {
		host, _, _ = strings.Cut(host, ":")
	}
	return host
}

// SanitizeRepoURL removes every credential from a git remote URL so it is safe to send: the userinfo of
// any scheme (tokens, passwords and usernames), the query and the fragment. An SCP-style remote
// (git@host:org/repo) becomes https://host/org/repo. A local path, or anything unrecognised, returns "".
func SanitizeRepoURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	var host, path string
	if i := strings.Index(raw, schemeSeparator); i >= 0 {
		rest := raw[i+len(schemeSeparator):]
		// Userinfo can only sit in the authority, so look for '@' before the first '/', '?' or '#'. An '@'
		// later on belongs to the path (https://host/org/repo@v1).
		authority, tail := rest, ""
		if end := strings.IndexAny(rest, "/?#"); end >= 0 {
			authority, tail = rest[:end], rest[end:]
		}
		if at := strings.LastIndexByte(authority, '@'); at >= 0 {
			authority = authority[at+1:]
		}
		host, path = authority, tail
	} else {
		// SCP-style: [user@]host:path. A Windows drive (C:\...) or a bare path has no host part.
		colon := strings.IndexByte(raw, ':')
		if colon <= 1 || strings.ContainsAny(raw[:colon], `/\`) {
			return ""
		}
		host = raw[:colon]
		if at := strings.LastIndexByte(host, '@'); at >= 0 {
			host = host[at+1:]
		}
		path = "/" + strings.TrimPrefix(raw[colon+1:], "/")
	}
	if j := strings.IndexAny(path, "?#"); j >= 0 {
		path = path[:j]
	}
	host = hostWithoutPort(host)
	if host == "" {
		return ""
	}
	path = strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git")
	return "https://" + host + path
}
