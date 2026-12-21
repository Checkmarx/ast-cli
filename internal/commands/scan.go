package commands

import (
	"archive/zip"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"io/fs"
	"io/ioutil"
	"log"
	"math"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	syftExtractor "github.com/Checkmarx/containers-syft-packages-extractor/pkg/syftPackagesExtractor"
	"github.com/Checkmarx/containers-types/types"
	"github.com/checkmarx/ast-cli/internal/commands/asca"
	"github.com/checkmarx/ast-cli/internal/commands/scarealtime"
	"github.com/checkmarx/ast-cli/internal/commands/util"
	"github.com/checkmarx/ast-cli/internal/commands/util/printer"
	"github.com/checkmarx/ast-cli/internal/constants"
	exitCodes "github.com/checkmarx/ast-cli/internal/constants/exit-codes"
	"github.com/checkmarx/ast-cli/internal/filtering"
	"github.com/checkmarx/ast-cli/internal/logger"
	"github.com/checkmarx/ast-cli/internal/services"
	"github.com/checkmarx/ast-cli/internal/services/osinstaller"
	"github.com/checkmarx/ast-cli/internal/wrappers/utils"
	"github.com/google/uuid"
	"github.com/pkg/errors"

	"github.com/MakeNowJust/heredoc"
	"github.com/checkmarx/ast-cli/internal/kicsshutdown"
	commonParams "github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/mssola/user_agent"
	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

// maxDefaultFilterFileSizeMB is the size limit for files picked up by the default include filter.
const maxDefaultFilterFileSizeMB = 100

const (
	failedCreating           = "Failed creating a scan"
	failedGetting            = "Failed showing a scan"
	failedGettingTags        = "Failed getting tags"
	failedDeleting           = "Failed deleting a scan"
	failedCanceling          = "Failed canceling a scan"
	failedGettingAll         = "Failed listing"
	thresholdLog             = "%s: Limit = %d, Current = %v"
	thresholdMsgLog          = "Threshold check finished with status %s : %s"
	mbBytes                  = 1024.0 * 1024.0
	notExploitable           = "NOT_EXPLOITABLE"
	ignored                  = "IGNORED"
	minWindowsPathLength     = 3
	containerImagesFlagError = "--container-images flag error"

	git                                     = "git"
	gitFolderName                           = ".git"
	invalidSSHSource                        = "provided source does not need a key. Make sure you are defining the right source or remove the flag --ssh-key"
	errorUnzippingFile                      = "an error occurred while unzipping file. Reason: "
	containerRun                            = "run"
	containerVolumeFlag                     = "-v"
	containerNameFlag                       = "--name"
	containerRemove                         = "--rm"
	containerImage                          = "checkmarx/kics@sha256:ef29dbac14b046b1ef65f3280646112e927a61781c5f01bca1aeb723e0b96003" // v2.2.0
	containerScan                           = "scan"
	containerScanPathFlag                   = "-p"
	containerScanPath                       = "/path"
	containerScanOutputFlag                 = "-o"
	containerScanOutput                     = "/path"
	containerScanFormatFlag                 = "--report-formats"
	containerScanFormatOutput               = "json"
	containerStarting                       = "Starting kics container"
	containerFormatInfo                     = "The report format and output path cannot be overridden."
	containerFolderRemoving                 = "Removing folder in temp"
	containerCreateFolderError              = "Error creating temporary directory"
	containerWriteFolderError               = " Error writing file to temporary directory"
	containerFileSourceMissing              = "--file is required for kics-realtime command"
	containerFileSourceIncompatible         = ". Provided file is not supported by kics"
	containerFileSourceError                = " Error reading file"
	containerResultsFileFormat              = "%s/results.json"
	containerVolumeFormat                   = "%s:/path"
	containerTempDirPattern                 = "kics"
	kicsContainerPrefixName                 = "cli-kics-realtime-"
	cleanupMaxRetries                       = 3
	cleanupRetryWaitSeconds                 = 15
	DanglingSymlinkError                    = "Skipping dangling symbolic link"
	configFilterKey                         = "filter"
	configFilterPlatforms                   = "platforms"
	configIncremental                       = "incremental"
	configBaseBranch                        = "baseBranch"
	configFastScan                          = "fastScanMode"
	configLightQueries                      = "lightQueries"
	configRecommendedExclusions             = "recommendedExclusions"
	configPresetName                        = "presetName"
	configPresetID                          = "presetId"
	configEngineVerbose                     = "engineVerbose"
	configLanguageMode                      = "languageMode"
	ConfigContainersFilesFilterKey          = "filesFilter"
	ConfigContainersImagesFilterKey         = "imagesFilter"
	ConfigContainersPackagesFilterKey       = "packagesFilter"
	ConfigContainersNonFinalStagesFilterKey = "nonFinalStagesFilter"
	ConfigUserCustomImagesKey               = "userCustomImages"
	resultsMapValue                         = "value"
	resultsMapType                          = "type"
	trueString                              = "true"
	configTwoms                             = "2ms"
	falseString                             = "false"
	maxPollingWaitTime                      = 60
	engineNotAllowed                        = "It looks like the \"%s\" scan type does not exist or you are trying to run a scan without the \"%s\" package license." +
		"\nTo use this feature, you would need to purchase a license." +
		"\nPlease contact our support team for assistance if you believe you have already purchased a license." +
		"\nLicensed packages: %s"
	engineScsNotAllowed = "You are trying to run a scan with the \"scs\" scan type. This requires either the \"repository‑health\" or the \"secret‑detection\" package license, depending on which scanner you are running." +
		"\nTo use this feature, you need to purchase the appropriate license." +
		"\nIf you think that you have already purchased the relevant license, please contact our support team for assistance." +
		"\nLicensed packages: %s"
	containerResolutionFileName = "containers-resolution.json"
	// containerResolutionStatusFailed is the status the resolver writes into
	// containers-resolution.json for an image it could not analyze.
	containerResolutionStatusFailed = "Failed"
	directoryCreationPrefix         = "cx-"
	ScsScoreCardType                = "scorecard"
	ScsSecretDetectionType          = "secret-detection"
	ScsRepoRequiredMsg              = "SCS scan failed to start: Scorecard scan is missing required flags, please include in the ast-cli arguments: " +
		"--scs-repo-url your_repo_url --scs-repo-token your_repo_token"
	ScsRepoWarningMsg = "SCS scan warning: Unable to start Scorecard scan due to missing required flags, please include in the ast-cli arguments: " +
		"--scs-repo-url your_repo_url --scs-repo-token your_repo_token"
	ScsScorecardUnsupportedHostWarningMsg = "SCS scan warning: Unable to run Scorecard scanner due to unsupported repo host. Currently, Scorecard can only run on GitHub Cloud repos."

	gitCommitHistoryInvalidValueErrorMsg      = "Invalid value for --git-commit-history. Valid values are: 'true' or 'false'"
	gitCommitHistoryNotAvailableWarningMsg    = "Secret Detection scan warning: --git-commit-history flag ignored because git commit history scanning is not available."
	gitCommitHistoryNotSelectedWarningMsg     = "Secret Detection scan warning: --git-commit-history flag ignored because scs was not specified in scan types."
	gitCommitHistoryNotApplicableWarningMsg   = "Secret Detection scan warning: --git-commit-history flag ignored because secret detection wasn't run on this scan."
	gitCommitHistoryNoGitRepositoryWarningMsg = "Secret Detection scan warning: No Git history found. Secret Detection will scan the working tree only."

	jsonExt                      = ".json"
	xmlExt                       = ".xml"
	sbomScanTypeErrMsg           = "The --sbom-only flag can only be used when the scan type is sca"
	sbomFirstResolverFlag        = "--sbom-first"
	sbomOutputPathResolverFlag   = "--sbom-output-path"
	sbomOutputNameResolverFlag   = "--sbom-output-name"
	defaultSbomOutputName        = "cx-sbom.json"
	BranchPrimaryPrefix          = "--branch-primary="
	OverridePolicyManagement     = "override-policy-management"
	defaultScanEnqueueRetryDelay = 5
	scaResolverCxOneAuthToken    = "CXONE_AUTH_TOKEN"
)

var (
	scaResolverResultsFile  = ""
	sbomAbsoluteExcludes    []string
	actualScanTypes         = "sast,kics,sca,scs"
	filterScanListFlagUsage = fmt.Sprintf(
		"Filter the list of scans. Use ';' as the delimeter for arrays. Available filters are: %s",
		strings.Join(
			[]string{
				commonParams.LimitQueryParam,
				commonParams.OffsetQueryParam,
				commonParams.ScanIDsQueryParam,
				commonParams.TagsKeyQueryParam,
				commonParams.TagsValueQueryParam,
				commonParams.StatusesQueryParam,
				commonParams.ProjectIDQueryParam,
				commonParams.FromDateQueryParam,
				commonParams.ToDateQueryParam,
			}, ",",
		),
	)
	aditionalParameters []string
	kicsErrorCodes      = []string{"60", "50", "40", "30", "20"}
	containerResolver   wrappers.ContainerResolverWrapper
	MaxSizeBytes        int64 = 5 * 1024 * 1024 * 1024 // 5 GB in bytes
	// MaxDefaultFilterFileSizeBytes caps files picked up by the default include filter; larger ones are left out of the zip.
	MaxDefaultFilterFileSizeBytes int64 = maxDefaultFilterFileSizeMB * mbBytes
)

func hasOverridePolicyManagementPermission(jwtWrapper wrappers.JWTWrapper) (bool, error) {
	tenantID, err := jwtWrapper.ExtractTenantIDFromToken()
	if err != nil {
		return false, err
	}
	return jwtWrapper.CheckPermission(tenantID, OverridePolicyManagement, wrappers.PermissionResourceTypeGlobal)
}

func NewScanCommand(
	applicationsWrapper wrappers.ApplicationsWrapper,
	scansWrapper wrappers.ScansWrapper,
	exportWrapper wrappers.ExportWrapper,
	resultsPdfReportsWrapper wrappers.ResultsPdfWrapper,
	resultsJSONReportsWrapper wrappers.ResultsJSONWrapper,
	uploadsWrapper wrappers.UploadsWrapper,
	resultsWrapper wrappers.ResultsWrapper,
	projectsWrapper wrappers.ProjectsWrapper,
	logsWrapper wrappers.LogsWrapper,
	groupsWrapper wrappers.GroupsWrapper,
	riskOverviewWrapper wrappers.RisksOverviewWrapper,
	scsScanOverviewWrapper wrappers.ScanOverviewWrapper,
	scanSummaryWrapper wrappers.ScanSummaryWrapper,
	jwtWrapper wrappers.JWTWrapper,
	scaRealTimeWrapper wrappers.ScaRealTimeWrapper,
	policyWrapper wrappers.PolicyWrapper,
	sastMetadataWrapper wrappers.SastMetadataWrapper,
	accessManagementWrapper wrappers.AccessManagementWrapper,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	containerResolverWrapper wrappers.ContainerResolverWrapper,
	realtimeScannerWrapper wrappers.RealtimeScannerWrapper,
	tenantWrapper wrappers.TenantConfigurationWrapper,
) *cobra.Command {
	scanCmd := &cobra.Command{
		Use:   "scan",
		Short: "Manage scans",
		Long:  "The scan command enables the ability to manage scans in Checkmarx One",
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://checkmarx.com/resource/documents/en/34965-68643-scan.html
			`,
			),
		},
	}

	createScanCmd := scanCreateSubCommand(
		scansWrapper,
		exportWrapper,
		resultsPdfReportsWrapper,
		resultsJSONReportsWrapper,
		uploadsWrapper,
		resultsWrapper,
		projectsWrapper,
		groupsWrapper,
		riskOverviewWrapper,
		scsScanOverviewWrapper,
		scanSummaryWrapper,
		jwtWrapper,
		policyWrapper,
		accessManagementWrapper,
		applicationsWrapper,
		featureFlagsWrapper,
		tenantWrapper,
	)
	containerResolver = containerResolverWrapper

	listScansCmd := scanListSubCommand(scansWrapper, sastMetadataWrapper)

	showScanCmd := scanShowSubCommand(scansWrapper, sastMetadataWrapper)

	scanASCACmd := scanASCASubCommand(jwtWrapper, featureFlagsWrapper)

	workflowScanCmd := scanWorkflowSubCommand(scansWrapper)

	deleteScanCmd := scanDeleteSubCommand(scansWrapper)

	cancelScanCmd := scanCancelSubCommand(scansWrapper)

	tagsCmd := scanTagsSubCommand(scansWrapper)

	logsCmd := scanLogsSubCommand(logsWrapper)

	kicsRealtimeCmd := scanRealtimeSubCommand()

	scaRealtimeCmd := scarealtime.NewScaRealtimeCommand(scaRealTimeWrapper)

	ossRealtimeCmd := scanOssRealtimeSubCommand(realtimeScannerWrapper, jwtWrapper, featureFlagsWrapper)

	containersRealtimeCmd := scanContainersRealtimeSubCommand(realtimeScannerWrapper, jwtWrapper, featureFlagsWrapper)

	secretsRealtimeCmd := scanSecretsRealtimeSubCommand(jwtWrapper, featureFlagsWrapper)

	iacRealtimeCmd := scanIacRealtimeSubCommand(jwtWrapper, featureFlagsWrapper)

	addFormatFlagToMultipleCommands(
		[]*cobra.Command{listScansCmd, showScanCmd, workflowScanCmd},
		printer.FormatTable, printer.FormatList, printer.FormatJSON,
	)
	addScanInfoFormatFlag(
		createScanCmd, printer.FormatList, printer.FormatTable, printer.FormatJSON,
	)
	scanCmd.AddCommand(
		createScanCmd,
		scanASCACmd,
		showScanCmd,
		workflowScanCmd,
		listScansCmd,
		deleteScanCmd,
		cancelScanCmd,
		tagsCmd,
		logsCmd,
		kicsRealtimeCmd,
		scaRealtimeCmd,
		ossRealtimeCmd,
		containersRealtimeCmd,
		secretsRealtimeCmd,
		iacRealtimeCmd,
	)
	return scanCmd
}

func scanRealtimeSubCommand() *cobra.Command {
	kicsContainerID := uuid.New()
	kicsName := kicsContainerPrefixName + kicsContainerID.String()
	viper.Set(commonParams.KicsContainerNameKey, kicsName)
	kicsshutdown.SetKicsContainerName(kicsName)
	realtimeScanCmd := &cobra.Command{
		Use:   "kics-realtime",
		Short: "Create and run kics scan",
		Long:  "The kics-realtime command enables the ability to create, run and retrieve results from a kics scan using a docker image",
		Example: heredoc.Doc(
			`
			$ cx scan kics-realtime --file <file> --additional-params <additional-params> --engine <engine>
		`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
			https://checkmarx.com/resource/documents/en/34965-68643-scan.html#UUID-350af120-85fa-9f20-7051-6d605524b4fc
			`,
			),
		},
		RunE: runKicksRealtime(),
	}
	realtimeScanCmd.PersistentFlags().
		StringSliceVar(
			&aditionalParameters, commonParams.KicsRealtimeAdditionalParams, []string{},
			"Additional scan options supported by kics. "+
				"Should follow comma separated format. For example : --additional-params -v, --exclude-results,fec62a97d569662093dbb9739360942f",
		)
	realtimeScanCmd.PersistentFlags().String(
		commonParams.KicsRealtimeFile,
		"",
		"Path to input file for kics realtime scanner",
	)
	realtimeScanCmd.PersistentFlags().String(
		commonParams.KicsRealtimeEngine,
		"docker",
		"Name in the $PATH for the container engine to run kics. Example:podman.",
	)
	markFlagAsRequired(realtimeScanCmd, commonParams.KicsRealtimeFile)
	return realtimeScanCmd
}

func scanLogsSubCommand(logsWrapper wrappers.LogsWrapper) *cobra.Command {
	logsCmd := &cobra.Command{
		Use:   "logs",
		Short: "Download scan log for selected scan type",
		Long:  "Accepts a scan-id and scan type (sast, iac-security) and downloads the related scan log",
		Example: heredoc.Doc(
			`
			$ cx scan logs --scan-id <scan Id> --scan-type <sast | iac-security>
		`,
		),
		RunE: runDownloadLogs(logsWrapper),
	}
	logsCmd.PersistentFlags().String(commonParams.ScanIDFlag, "", "Scan ID to retrieve log for.")
	logsCmd.PersistentFlags().String(commonParams.ScanTypeFlag, "", "Scan type to pull log for, ex: sast, iac-security")
	markFlagAsRequired(logsCmd, commonParams.ScanIDFlag)
	markFlagAsRequired(logsCmd, commonParams.ScanTypeFlag)

	return logsCmd
}

func scanTagsSubCommand(scansWrapper wrappers.ScansWrapper) *cobra.Command {
	tagsCmd := &cobra.Command{
		Use:   "tags",
		Short: "Get a list of all available tags to filter by",
		Long:  "The tags command enables the ability to provide a list of all the available tags in Checkmarx One",
		Example: heredoc.Doc(
			`
			$ cx scan tags
		`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://checkmarx.com/resource/documents/en/34965-68643-scan.html#UUID-d1d53a56-197a-6a16-95e5-c437e6dc060a
			`,
			),
		},
		RunE: runGetTagsCommand(scansWrapper),
	}
	return tagsCmd
}

func scanCancelSubCommand(scansWrapper wrappers.ScansWrapper) *cobra.Command {
	cancelScanCmd := &cobra.Command{
		Use:   "cancel",
		Short: "Cancel one or more scans from running",
		Long:  "The cancel command enables the ability to cancel one or more running scans in Checkmarx One",
		Example: heredoc.Doc(
			`
			$ cx scan cancel --scan-id <scan ID>
		`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://checkmarx.com/resource/documents/en/34965-68643-scan.html#UUID-800f2022-3609-3f40-6f77-9371e54f8b71
			`,
			),
		},
		RunE: runCancelScanCommand(scansWrapper),
	}
	addScanIDFlag(cancelScanCmd, "One or more scan IDs to cancel, ex: <scan-id>,<scan-id>,...")
	return cancelScanCmd
}

func scanDeleteSubCommand(scansWrapper wrappers.ScansWrapper) *cobra.Command {
	deleteScanCmd := &cobra.Command{
		Use:   "delete",
		Short: "Deletes one or more scans",
		Example: heredoc.Doc(
			`
			$ cx scan delete --scan-id <scan Id>
		`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://checkmarx.com/resource/documents/en/34965-68643-scan.html#UUID-851aa940-0454-ec17-4d29-42a2fa1352e0
			`,
			),
		},
		RunE: runDeleteScanCommand(scansWrapper),
	}
	addScanIDFlag(deleteScanCmd, "One or more scan IDs to delete, ex: <scan-id>,<scan-id>,...")
	return deleteScanCmd
}

func scanWorkflowSubCommand(scansWrapper wrappers.ScansWrapper) *cobra.Command {
	workflowScanCmd := &cobra.Command{
		Use:   "workflow <scan id>",
		Short: "Show information about a scan workflow",
		Long:  "The workflow command enables the ability to provide information about a requested scan workflow in Checkmarx One",
		Example: heredoc.Doc(
			`
			$ cx scan workflow --scan-id <scan Id>
		`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://checkmarx.com/resource/documents/en/34965-68643-scan.html#UUID-9a524fb7-0dba-314d-9068-ccea184bc8d9
			`,
			),
		},
		RunE: runScanWorkflowByIDCommand(scansWrapper),
	}
	addScanIDFlag(workflowScanCmd, "Scan ID to workflow")
	return workflowScanCmd
}

func scanShowSubCommand(scansWrapper wrappers.ScansWrapper, sastMetadataWrapper wrappers.SastMetadataWrapper) *cobra.Command {
	showScanCmd := &cobra.Command{
		Use:   "show",
		Short: "Show information about a scan",
		Long:  "The show command enables the ability to show information about a requested scan in Checkmarx One",
		Example: heredoc.Doc(
			`
			$ cx scan show --scan-id <scan Id>
		`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://checkmarx.com/resource/documents/en/34965-68643-scan.html#UUID-c073d85b-7605-0c89-909c-7d5b9caaec16
			`,
			),
		},
		RunE: runGetScanByIDCommand(scansWrapper, sastMetadataWrapper),
	}
	addScanIDFlag(showScanCmd, "Scan ID to show")
	return showScanCmd
}

func scanASCASubCommand(jwtWrapper wrappers.JWTWrapper, featureFlagsWrapper wrappers.FeatureFlagsWrapper) *cobra.Command {
	scanASCACmd := &cobra.Command{
		Hidden: true,
		Use:    "asca",
		Short:  "Run a ASCA scan",
		Long:   "Running a ASCA scan is a fast and efficient way to identify vulnerabilities in a specific file",
		Example: heredoc.Doc(
			`
			$ cx scan asca --file-source <path to a single file> --asca-latest-version
			$ cx scan asca --file-source <path to a single file> --ignored-file-path <path to ignored in file>
			$ cx scan asca --file-source <path to a single file> --severity-threshold high
		`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://docs.checkmarx.com/en/34965-68625-checkmarx-one-cli-commands.html
			`,
			),
		},
		RunE: asca.RunScanASCACommand(jwtWrapper),
	}

	scanASCACmd.PersistentFlags().Bool(commonParams.ASCALatestVersion, false,
		"Use this flag to update to the latest version of the ASCA scanner."+
			"Otherwise, we will check if there is an existing installation that can be used.")
	scanASCACmd.PersistentFlags().StringP(
		commonParams.SourcesFlag,
		commonParams.SourcesFlagSh,
		"",
		"The file source should be the path to a single file",
	)

	scanASCACmd.PersistentFlags().String(commonParams.IgnoredFilePathFlag, "", "Path to a JSON file listing ignored ASCA findings")
	scanASCACmd.PersistentFlags().String(commonParams.SeverityThresholdFlag, "", commonParams.SeverityThresholdFlagUsage)
	scanASCACmd.PersistentFlags().String(commonParams.ASCALocationFlag, "", "Path to custom location where ASCA engine is installed")
	_ = viper.BindPFlag(commonParams.ASCALocationKey, scanASCACmd.PersistentFlags().Lookup(commonParams.ASCALocationFlag))

	return scanASCACmd
}

func scanOssRealtimeSubCommand(
	realtimeScannerWrapper wrappers.RealtimeScannerWrapper,
	jwtWrapper wrappers.JWTWrapper,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
) *cobra.Command {
	scanOssRealtimeCmd := &cobra.Command{
		Hidden: true,
		Use:    "oss-realtime",
		Short:  "Run a OSS-Realtime scan",
		Long:   "Running a OSS-Realtime scan is a fast and efficient way to identify malicious packages in a manifest file",
		Example: heredoc.Doc(
			`
			$ cx scan oss-realtime -s <path to a manifest file> --ignored-file-path <path to ignored packages JSON>
			$ cx scan oss-realtime -s <path to a manifest file> --severity-threshold high
			`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://docs.checkmarx.com/en/34965-68625-checkmarx-one-cli-commands.html
				`,
			),
		},
		RunE: RunScanOssRealtimeCommand(realtimeScannerWrapper, jwtWrapper, featureFlagsWrapper),
	}

	scanOssRealtimeCmd.PersistentFlags().StringP(
		commonParams.SourcesFlag,
		commonParams.SourcesFlagSh,
		"",
		"The file source should be the path to a single file or multiple files separated by commas",
	)

	scanOssRealtimeCmd.Flags().String(
		commonParams.IgnoredFilePathFlag,
		"",
		"Path to a JSON file listing ignored packages",
	)

	scanOssRealtimeCmd.Flags().String(commonParams.SeverityThresholdFlag, "", commonParams.SeverityThresholdFlagUsage+commonParams.SeverityThresholdMaliciousNote)

	return scanOssRealtimeCmd
}

func scanIacRealtimeSubCommand(
	jwtWrapper wrappers.JWTWrapper,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
) *cobra.Command {
	scanIacRealtimeCmd := &cobra.Command{
		Hidden: true,
		Use:    "iac-realtime",
		Short:  "Run a IaC-Realtime scan",
		Long:   "Running a IaC-Realtime scan is a fast and efficient way to identify Infrustructure as Code vulnerabilities in a file.",
		Example: heredoc.Doc(
			`
			$ cx scan iac-realtime -s <path to a manifest file> --ignored-file-path <path to ignored iac vulnerabilities JSON file>
			$ cx scan iac-realtime -s <path to a manifest file> --severity-threshold high
			`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://docs.checkmarx.com/en/34965-68625-checkmarx-one-cli-commands.html
				`,
			),
		},
		RunE: RunScanIacRealtimeCommand(jwtWrapper, featureFlagsWrapper),
	}

	scanIacRealtimeCmd.PersistentFlags().StringP(
		commonParams.SourcesFlag,
		commonParams.SourcesFlagSh,
		"",
		"The file source should be the path to a single file",
	)

	scanIacRealtimeCmd.Flags().String(
		commonParams.IgnoredFilePathFlag,
		"",
		"Path to a JSON file listing ignored iac vulnerabilities",
	)

	scanIacRealtimeCmd.Flags().String(
		commonParams.EngineFlag,
		"docker",
		"Name of the container engine to run IaC-Realtime. (ex. docker, podman)",
	)

	scanIacRealtimeCmd.Flags().String(commonParams.SeverityThresholdFlag, "", commonParams.SeverityThresholdFlagUsage)

	return scanIacRealtimeCmd
}

func scanContainersRealtimeSubCommand(realtimeScannerWrapper wrappers.RealtimeScannerWrapper, jwtWrapper wrappers.JWTWrapper, featureFlagsWrapper wrappers.FeatureFlagsWrapper) *cobra.Command {
	scanContainersRealtimeCmd := &cobra.Command{
		Hidden: true,
		Use:    "containers-realtime",
		Short:  "Run a Containers-Realtime scan",
		Long:   "Running a Containers-Realtime scan is a fast and efficient way to identify vulnerabilities in container images",
		Example: heredoc.Doc(
			`
			$ cx scan containers-realtime -s <path to containers file>
			$ cx scan containers-realtime -s <path to file> --ignored-file-path <path to ignored containers file>
			$ cx scan containers-realtime -s <path to file> --severity-threshold high
		`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://docs.checkmarx.com/en/34965-68625-checkmarx-one-cli-commands.html
			`,
			),
		},
		RunE: RunScanContainersRealtimeCommand(realtimeScannerWrapper, jwtWrapper, featureFlagsWrapper),
	}

	scanContainersRealtimeCmd.PersistentFlags().StringP(
		commonParams.SourcesFlag,
		commonParams.SourcesFlagSh,
		"",
		"The file source should be the path to a single containers file (Dockerfile, docker-compose.yml, or Helm template)",
	)
	scanContainersRealtimeCmd.Flags().String(commonParams.IgnoredFilePathFlag, "", "Path to ignored containers file")
	scanContainersRealtimeCmd.Flags().String(commonParams.SeverityThresholdFlag, "", commonParams.SeverityThresholdFlagUsage+commonParams.SeverityThresholdMaliciousNote)

	return scanContainersRealtimeCmd
}

func scanSecretsRealtimeSubCommand(
	jwtWrapper wrappers.JWTWrapper,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
) *cobra.Command {
	scanSecretsRealtimeCmd := &cobra.Command{
		Hidden: true,
		Use:    "secrets-realtime",
		Short:  "Run a Secrets-Realtime scan",
		Long:   "Running a Secrets-Realtime scan is a fast and efficient way to identify exposed secrets in a file.",
		Example: heredoc.Doc(`
			$ cx scan secrets-realtime -s <path to file>
			$ cx scan secrets-realtime -s <path to file> --ignored-file-path <path to ignored secrets file>
			$ cx scan secrets-realtime -s <path to file> --severity-threshold high
		`),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(`
				https://docs.checkmarx.com/en/34965-68625-checkmarx-one-cli-commands.html
			`),
		},
		RunE: RunScanSecretsRealtimeCommand(jwtWrapper, featureFlagsWrapper),
	}

	scanSecretsRealtimeCmd.Flags().StringP(commonParams.SourcesFlag, "s", "", "Path to the file to scan")
	scanSecretsRealtimeCmd.Flags().String(commonParams.IgnoredFilePathFlag, "", "Path to ignored secrets file")
	scanSecretsRealtimeCmd.Flags().String(commonParams.SeverityThresholdFlag, "", commonParams.SeverityThresholdFlagUsage)

	return scanSecretsRealtimeCmd
}

func scanListSubCommand(scansWrapper wrappers.ScansWrapper, sastMetadataWrapper wrappers.SastMetadataWrapper) *cobra.Command {
	listScansCmd := &cobra.Command{
		Use:   "list",
		Short: "List all scans in Checkmarx One",
		Long:  "The list command provides a list of all the scans in Checkmarx One",
		Example: heredoc.Doc(
			`
			$ cx scan list
		`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://checkmarx.com/resource/documents/en/34965-68643-scan.html#UUID-f92335a6-5b1c-e158-7914-2a4e72a2ada5
			`,
			),
		},
		RunE: runListScansCommand(scansWrapper, sastMetadataWrapper),
	}
	listScansCmd.PersistentFlags().StringSlice(commonParams.FilterFlag, []string{}, filterScanListFlagUsage)
	return listScansCmd
}

func scanCreateSubCommand(
	scansWrapper wrappers.ScansWrapper,
	exportWrapper wrappers.ExportWrapper,
	resultsPdfReportsWrapper wrappers.ResultsPdfWrapper,
	resultsJSONReportsWrapper wrappers.ResultsJSONWrapper,
	uploadsWrapper wrappers.UploadsWrapper,
	resultsWrapper wrappers.ResultsWrapper,
	projectsWrapper wrappers.ProjectsWrapper,
	groupsWrapper wrappers.GroupsWrapper,
	risksOverviewWrapper wrappers.RisksOverviewWrapper,
	scsScanOverviewWrapper wrappers.ScanOverviewWrapper,
	scanSummaryWrapper wrappers.ScanSummaryWrapper,
	jwtWrapper wrappers.JWTWrapper,
	policyWrapper wrappers.PolicyWrapper,
	accessManagementWrapper wrappers.AccessManagementWrapper,
	applicationsWrapper wrappers.ApplicationsWrapper,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	tenantWrapper wrappers.TenantConfigurationWrapper,
) *cobra.Command {
	createScanCmd := &cobra.Command{
		Use:   "create",
		Short: "Create and run a new scan",
		Long:  "The create command enables the ability to create and run a new scan in Checkmarx One",
		Example: heredoc.Doc(
			`
			$ cx scan create --project-name <Project Name> -s <path or repository url>
		`,
		),
		Annotations: map[string]string{
			"command:doc": heredoc.Doc(
				`
				https://checkmarx.com/resource/documents/en/34965-68643-scan.html#UUID-a0bb20d5-5182-3fb4-3da0-0e263344ffe7
			`,
			),
		},
		RunE: runCreateScanCommand(
			scansWrapper,
			exportWrapper,
			resultsPdfReportsWrapper,
			resultsJSONReportsWrapper,
			uploadsWrapper,
			resultsWrapper,
			projectsWrapper,
			groupsWrapper,
			risksOverviewWrapper,
			scsScanOverviewWrapper,
			scanSummaryWrapper,
			jwtWrapper,
			policyWrapper,
			accessManagementWrapper,
			applicationsWrapper,
			featureFlagsWrapper,
			tenantWrapper,
		),
	}
	createScanCmd.PersistentFlags().Bool(commonParams.AsyncFlag, false, "Do not wait for scan completion")
	createScanCmd.PersistentFlags().IntP(
		commonParams.WaitDelayFlag,
		"",
		commonParams.WaitDelayDefault,
		"Polling wait time in seconds",
	)
	createScanCmd.PersistentFlags().Int(
		commonParams.ScanTimeoutFlag,
		0,
		"Cancel the scan and fail after the timeout in minutes",
	)
	createScanCmd.PersistentFlags().Int(
		commonParams.ScanEnqueueRetriesFlag,
		0,
		"Number of retry attempts for scan enqueue failures due to queue capacity (default: 0, no retries)",
	)
	createScanCmd.PersistentFlags().Int(
		commonParams.ScanEnqueueRetryDelayFlag,
		defaultScanEnqueueRetryDelay,
		"Base delay in seconds between scan enqueue retry attempts with exponential backoff (default: 5)",
	)
	createScanCmd.PersistentFlags().StringP(
		commonParams.SourcesFlag,
		commonParams.SourcesFlagSh,
		"",
		"Sources like: directory, zip file or git URL",
	)
	createScanCmd.PersistentFlags().StringP(
		commonParams.SourceDirFilterFlag,
		commonParams.SourceDirFilterFlagSh,
		"",
		"Source file filtering pattern",
	)
	createScanCmd.PersistentFlags().StringP(
		commonParams.IncludeFilterFlag,
		commonParams.IncludeFilterFlagSh,
		"",
		"Only files scannable by AST are included by default."+
			" Add a comma separated list of extra inclusions, ex: *zip,file.txt",
	)
	createScanCmd.PersistentFlags().String(commonParams.ProjectName, "", "Name of the project")
	err := createScanCmd.MarkPersistentFlagRequired(commonParams.ProjectName)
	if err != nil {
		log.Fatal(err)
	}
	createScanCmd.PersistentFlags().Bool(
		commonParams.IncrementalSast,
		false,
		"Incremental SAST scan should be performed.",
	)
	createScanCmd.PersistentFlags().String(
		commonParams.BaseBranch,
		"",
		"Base branch for incremental scan comparison.",
	)

	createScanCmd.PersistentFlags().String(commonParams.PresetName, "", "The name of the Checkmarx preset to use.")
	createScanCmd.PersistentFlags().String(commonParams.IacsPresetIDFlag, "", commonParams.IacsPresetIDUsage)

	createScanCmd.PersistentFlags().String(
		commonParams.ScaResolverFlag,
		"",
		"Resolve SCA project dependencies (path to SCA Resolver executable)",
	)
	createScanCmd.PersistentFlags().String(
		commonParams.ScaResolverParamsFlag,
		"",
		fmt.Sprintf("Parameters to use in SCA resolver (requires --%s)", commonParams.ScaResolverFlag),
	)
	createScanCmd.PersistentFlags().Bool(commonParams.ContainerResolveLocallyFlag, false, "Execute container resolver locally.")
	createScanCmd.PersistentFlags().String(commonParams.ContainerImagesFlag, "", "List of container images to scan, ex: manuelbcd/vulnapp:latest,debian:10")
	createScanCmd.PersistentFlags().String(commonParams.ScanTypes, "", "Scan types, ex: (sast,iac-security,sca,api-security,aisc)")

	createScanCmd.PersistentFlags().String(commonParams.TagList, "", "List of tags, ex: (tagA,tagB:val,etc)")
	createScanCmd.PersistentFlags().StringP(
		commonParams.BranchFlag, commonParams.BranchFlagSh,
		commonParams.Branch, commonParams.BranchFlagUsage,
	)
	createScanCmd.PersistentFlags().String(commonParams.SastFilterFlag, "", commonParams.SastFilterUsage)
	createScanCmd.PersistentFlags().StringSlice(commonParams.IacsFilterFlag, []string{}, commonParams.IacsFilterUsage)
	createScanCmd.PersistentFlags().StringSlice(commonParams.KicsFilterFlag, []string{}, commonParams.KicsFilterUsage)

	err = createScanCmd.PersistentFlags().MarkDeprecated(commonParams.KicsFilterFlag, "please use the replacement flag --iac-security-filter")
	if err != nil {
		return nil
	}

	createScanCmd.PersistentFlags().StringSlice(
		commonParams.KicsPlatformsFlag,
		[]string{},
		commonParams.KicsPlatformsFlagUsage,
	)
	createScanCmd.PersistentFlags().Bool(
		commonParams.SastFastScanFlag,
		false,
		"Enable SAST Fast Scan configuration",
	)

	createScanCmd.PersistentFlags().Bool(
		commonParams.SastLightQueriesFlag,
		false,
		"Enable SAST scan using light query configuration",
	)

	createScanCmd.PersistentFlags().Bool(
		commonParams.BranchPrimaryFlag,
		false,
		"This flag sets the branch specified in --branch as the PRIMARY branch for the project")

	createScanCmd.PersistentFlags().Bool(
		commonParams.SastRecommendedExclusionsFlags,
		false,
		"Enable recommended exclusions configuration for SAST scan",
	)

	createScanCmd.PersistentFlags().StringSlice(
		commonParams.IacsPlatformsFlag,
		[]string{},
		commonParams.IacsPlatformsFlagUsage,
	)
	err = createScanCmd.PersistentFlags().MarkDeprecated(commonParams.KicsPlatformsFlag, "please use the replacement flag --iac-security-platforms")
	if err != nil {
		return nil
	}
	createScanCmd.PersistentFlags().String(commonParams.ScaFilterFlag, "", commonParams.ScaFilterUsage)
	createScanCmd.PersistentFlags().Bool(commonParams.SastRedundancyFlag, false, fmt.Sprintf(
		"Populate SAST results 'data.redundancy' with values '%s' (to fix) or '%s' (no need to fix)", fixLabel, redundantLabel))

	addResultFormatFlag(
		createScanCmd,
		printer.FormatSummaryConsole,
		printer.FormatJSON,
		printer.FormatJSONv2,
		printer.FormatSummary,
		printer.FormatSarif,
		printer.FormatSbom,
		printer.FormatPDF,
		printer.FormatSummaryMarkdown,
		printer.FormatGLSast,
		printer.FormatGLSca,
	)
	createScanCmd.PersistentFlags().String(commonParams.APIDocumentationFlag, "", apiDocumentationFlagDescription)
	createScanCmd.PersistentFlags().String(commonParams.ExploitablePathFlag, "", exploitablePathFlagDescription)
	createScanCmd.PersistentFlags().String(commonParams.LastSastScanTime, "", scaLastScanTimeFlagDescription)
	createScanCmd.PersistentFlags().String(commonParams.ProjecPrivatePackageFlag, "", projectPrivatePackageFlagDescription)
	createScanCmd.PersistentFlags().String(commonParams.ScaPrivatePackageVersionFlag, "", scaPrivatePackageVersionFlagDescription)
	createScanCmd.PersistentFlags().String(commonParams.ReportFormatPdfToEmailFlag, "", pdfToEmailFlagDescription)
	createScanCmd.PersistentFlags().String(commonParams.ReportSbomFormatFlag, services.DefaultSbomOption, sbomReportFlagDescription)
	createScanCmd.PersistentFlags().String(commonParams.ReportFormatPdfOptionsFlag, defaultPdfOptionsDataSections, pdfOptionsFlagDescription)
	createScanCmd.PersistentFlags().String(commonParams.TargetFlag, "cx_result", "Output file")
	createScanCmd.PersistentFlags().String(commonParams.TargetPathFlag, ".", "Output Path")
	createScanCmd.PersistentFlags().StringSlice(commonParams.FilterFlag, []string{}, filterResultsListFlagUsage)
	createScanCmd.PersistentFlags().String(commonParams.ProjectGroupList, "", "List of groups to associate to project")
	createScanCmd.PersistentFlags().String(commonParams.ProjectTagList, "", "List of tags to associate to project")
	createScanCmd.PersistentFlags().String(
		commonParams.Threshold,
		"",
		commonParams.ThresholdFlagUsage,
	)
	createScanCmd.PersistentFlags().Bool(
		commonParams.ScanResubmit,
		false,
		"Create a scan with the configurations used in the most recent scan in the project",
	)
	createScanCmd.PersistentFlags().Int(
		commonParams.PolicyTimeoutFlag,
		commonParams.ScanPolicyDefaultTimeout,
		"Cancel the policy evaluation and fail after the timeout in minutes",
	)
	createScanCmd.PersistentFlags().Bool(commonParams.IgnorePolicyFlag, false, "Skip policy evaluation. Requires override-policy-management permission.")

	createScanCmd.PersistentFlags().String(commonParams.ApplicationName, "", "Name of the application to assign with the project")
	// Link the environment variables to the CLI argument(s).
	err = viper.BindPFlag(commonParams.BranchKey, createScanCmd.PersistentFlags().Lookup(commonParams.BranchFlag))
	if err != nil {
		log.Fatal(err)
	}
	err = viper.BindPFlag(commonParams.ScanEnqueueRetriesKey, createScanCmd.PersistentFlags().Lookup(commonParams.ScanEnqueueRetriesFlag))
	if err != nil {
		log.Fatal(err)
	}
	err = viper.BindPFlag(commonParams.ScanEnqueueRetryDelayKey, createScanCmd.PersistentFlags().Lookup(commonParams.ScanEnqueueRetryDelayFlag))
	if err != nil {
		log.Fatal(err)
	}

	createScanCmd.PersistentFlags().String(commonParams.SSHKeyFlag, "", "Path to ssh private key")

	createScanCmd.PersistentFlags().String(commonParams.SCSRepoTokenFlag, "", "Provide a token with read permission for the repo that you are scanning (for scorecard scans)")
	createScanCmd.PersistentFlags().String(commonParams.SCSRepoURLFlag, "", "The URL of the repo that you are scanning with scs (for scorecard scans)")
	createScanCmd.PersistentFlags().String(commonParams.SCSEnginesFlag, "", "Specify which scs engines will run (default: all licensed engines)")
	createScanCmd.PersistentFlags().String(commonParams.GitCommitHistoryFlag, "", commonParams.GitCommitHistoryFlagDescription)
	createScanCmd.PersistentFlags().Bool(commonParams.ScaHideDevAndTestDepFlag, false, scaHideDevAndTestDepFlagDescription)

	// Container config flags
	createScanCmd.PersistentFlags().String(commonParams.ContainersFileFolderFilterFlag, "", "Specify files and folders to be included or excluded from scans, ex: \"!*.log\"")
	createScanCmd.PersistentFlags().String(commonParams.ContainersPackageFilterFlag, "", "Exclude packages by package name or file path using regex, ex: \"^internal-.*\"")
	createScanCmd.PersistentFlags().Bool(commonParams.ContainersExcludeNonFinalStagesFlag, false, "Scan only the final deployable image")
	createScanCmd.PersistentFlags().String(commonParams.ContainersImageTagFilterFlag, "", "Exclude images by image name and/or tag, ex: \"*dev\"")

	// reading sbom-only flag
	createScanCmd.PersistentFlags().Bool(commonParams.SbomFlag, false, "Scan only the specified SBOM file (supported formats xml or json)")
	createScanCmd.PersistentFlags().Bool(commonParams.NoScanFlag, false, "Prevents CxOne scan from running after SBOM is generated locally. Relevant only when --sbom-first is submitted under --sca-resolver-params. Submitting this flag without --sbom-first causes an error.")
	createScanCmd.PersistentFlags().Bool(commonParams.GitIgnoreFileFilterFlag, false, commonParams.GitIgnoreFileFilterUsage)
	createScanCmd.PersistentFlags().StringSlice(commonParams.AntFilterFlag, []string{}, commonParams.AntFilterUsage)
	createScanCmd.PersistentFlags().Bool(commonParams.SkipDefaultFilterFlag, false, commonParams.SkipDefaultFilterFlagUsage)
	createScanCmd.PersistentFlags().Bool(commonParams.ExcludeGitFolderFlag, false, commonParams.ExcludeGitFolderFlagUsage)

	return createScanCmd
}

func setupScanTags(input *[]byte, cmd *cobra.Command) {
	tagListStr, _ := cmd.Flags().GetString(commonParams.TagList)
	tags := strings.Split(tagListStr, ",")
	var info map[string]interface{}
	_ = json.Unmarshal(*input, &info)
	if _, ok := info["tags"]; !ok {
		var tagMap map[string]interface{}
		_ = json.Unmarshal([]byte("{}"), &tagMap)
		info["tags"] = tagMap
	}
	for _, tag := range tags {
		if tag != "" {
			value := ""
			keyValuePair := strings.Split(tag, ":")
			if len(keyValuePair) > 1 {
				value = keyValuePair[1]
			}
			info["tags"].(map[string]interface{})[keyValuePair[0]] = value
		}
	}
	*input, _ = json.Marshal(info)
}

func setupScanTypeProjectAndConfig(
	input *[]byte,
	cmd *cobra.Command,
	projectsWrapper wrappers.ProjectsWrapper,
	groupsWrapper wrappers.GroupsWrapper,
	scansWrapper wrappers.ScansWrapper,
	applicationsWrapper wrappers.ApplicationsWrapper,
	accessManagementWrapper wrappers.AccessManagementWrapper,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	jwtWrapper wrappers.JWTWrapper,
	tenantWrapper wrappers.TenantConfigurationWrapper,
) error {
	userAllowedEngines, _ := jwtWrapper.GetAllowedEngines(featureFlagsWrapper)
	var info map[string]interface{}
	newProjectName, _ := cmd.Flags().GetString(commonParams.ProjectName)

	_ = json.Unmarshal(*input, &info)
	info[resultsMapType] = getUploadType(cmd)
	// Handle the project settings
	if _, ok := info["project"]; !ok {
		var projectMap map[string]interface{}
		_ = json.Unmarshal([]byte("{}"), &projectMap)
		info["project"] = projectMap
	}
	if newProjectName != "" {
		info["project"].(map[string]interface{})["id"] = newProjectName
	} else {
		return errors.New("Project name is required")
	}

	// We need to convert the project name into an ID
	projectID, findProjectErr := services.FindProject(
		info["project"].(map[string]interface{})["id"].(string),
		cmd,
		projectsWrapper,
		groupsWrapper,
		accessManagementWrapper,
		applicationsWrapper,
		featureFlagsWrapper,
		tenantWrapper,
	)
	if findProjectErr != nil {
		return findProjectErr
	}

	info["project"].(map[string]interface{})["id"] = projectID
	// Handle the scan configuration
	var configArr []interface{}
	resubmit, _ := cmd.Flags().GetBool(commonParams.ScanResubmit)
	var resubmitConfig []wrappers.Config
	if resubmit {
		logger.PrintIfVerbose(
			fmt.Sprintf(
				"using latest scan configuration due to --%s flag",
				commonParams.ScanResubmit,
			),
		)
		userScanTypes, _ := cmd.Flags().GetString(commonParams.ScanTypes)
		// Get the latest scan configuration
		resubmitConfig, _ = getResubmitConfiguration(scansWrapper, projectID, userScanTypes)
	} else if _, ok := info["config"]; !ok {
		err := json.Unmarshal([]byte("[]"), &configArr)
		if err != nil {
			return err
		}
	}

	sastConfig := addSastScan(cmd, resubmitConfig)
	if sastConfig != nil {
		configArr = append(configArr, sastConfig)
	}
	var kicsConfig = addKicsScan(cmd, resubmitConfig)
	if kicsConfig != nil {
		configArr = append(configArr, kicsConfig)
	}
	var scaConfig = addScaScan(cmd, resubmitConfig, userAllowedEngines[commonParams.ContainersType])
	if scaConfig != nil {
		configArr = append(configArr, scaConfig)
	}
	var apiSecConfig = addAPISecScan(cmd)
	if apiSecConfig != nil {
		configArr = append(configArr, apiSecConfig)
	}
	var containersConfig, containersErr = addContainersScan(cmd, resubmitConfig)
	if containersErr != nil {
		return containersErr
	} else if containersConfig != nil {
		configArr = append(configArr, containersConfig)
	}

	var SCSConfig, scsErr = addSCSScan(cmd, resubmitConfig, userAllowedEngines[commonParams.RepositoryHealthType],
		userAllowedEngines[commonParams.SecretDetectionType], userAllowedEngines[commonParams.EnterpriseSecretsType], featureFlagsWrapper)
	if scsErr != nil {
		return scsErr
	} else if SCSConfig != nil {
		configArr = append(configArr, SCSConfig)
	}

	var aiscConfig = addAiscScan(featureFlagsWrapper, resubmitConfig)
	if aiscConfig != nil {
		configArr = append(configArr, aiscConfig)
	}

	info["config"] = configArr
	var err2 error
	*input, err2 = json.Marshal(info)
	if err2 != nil {
		return err2
	}

	return nil
}

func getResubmitConfiguration(scansWrapper wrappers.ScansWrapper, projectID, userScanTypes string) (
	[]wrappers.Config,
	error,
) {
	var allScansModel *wrappers.ScansCollectionResponseModel
	var errorModel *wrappers.ErrorModel
	var err error
	var config []wrappers.Config
	params := make(map[string]string)
	params["project-id"] = projectID
	allScansModel, errorModel, err = scansWrapper.Get(params)
	if err != nil {
		return nil, errors.Wrapf(err, "get %s\n", failedGettingAll)
	}
	// Checking the response for errors
	if errorModel != nil {
		return nil, errors.Errorf(services.ErrorCodeFormat, failedGettingAll, errorModel.Code, errorModel.Message)
	}

	if len(allScansModel.Scans) > 0 {
		scanModelResponse := allScansModel.Scans[0]
		scanModelResponse.ReplaceMicroEnginesWithSCS()
		config = scanModelResponse.Metadata.Configs
		engines := scanModelResponse.Engines
		// Check if there are no scan types sent using the flags, and use the latest scan engine types
		if userScanTypes == "" {
			actualScanTypes = strings.Join(toScanTypes(engines), ",")
		}
	}

	return config, nil
}

// toScanTypes maps engine names returned by the scans API to scan type names (apisec -> api-security).
func toScanTypes(engines []string) []string {
	scanTypes := make([]string, len(engines))
	for i, engine := range engines {
		if strings.EqualFold(engine, commonParams.APISecType) {
			engine = commonParams.APISecurityType
		}
		scanTypes[i] = engine
	}
	return scanTypes
}

func addSastScan(cmd *cobra.Command, resubmitConfig []wrappers.Config) map[string]interface{} {
	// Check if SAST is enabled
	if !scanTypeEnabled(commonParams.SastType) {
		return nil
	}

	sastMapConfig := make(map[string]interface{})
	sastConfig := wrappers.SastConfig{}
	sastMapConfig[resultsMapType] = commonParams.SastType

	sastFastScanChanged := cmd.Flags().Changed(commonParams.SastFastScanFlag)
	sastLightQueryChanged := cmd.Flags().Changed(commonParams.SastLightQueriesFlag)
	sastRecommendedExclusionsChanged := cmd.Flags().Changed(commonParams.SastRecommendedExclusionsFlags)

	sastIncrementalChanged := cmd.Flags().Changed(commonParams.IncrementalSast)
	sastBaseBranchChanged := cmd.Flags().Changed(commonParams.BaseBranch)

	if sastFastScanChanged {
		fastScan, _ := cmd.Flags().GetBool(commonParams.SastFastScanFlag)
		sastConfig.FastScanMode = strconv.FormatBool(fastScan)
	}

	if sastLightQueryChanged {
		lightQuery, _ := cmd.Flags().GetBool(commonParams.SastLightQueriesFlag)
		sastConfig.LightQueries = strconv.FormatBool(lightQuery)
	}

	if sastRecommendedExclusionsChanged {
		recommendedExclusions, _ := cmd.Flags().GetBool(commonParams.SastRecommendedExclusionsFlags)
		sastConfig.RecommendedExclusions = strconv.FormatBool(recommendedExclusions)
	}

	if sastIncrementalChanged {
		incrementalVal, _ := cmd.Flags().GetBool(commonParams.IncrementalSast)
		sastConfig.Incremental = strconv.FormatBool(incrementalVal)
	}

	if sastBaseBranchChanged {
		sastConfig.BaseBranch, _ = cmd.Flags().GetString(commonParams.BaseBranch)
	}

	sastConfig.PresetName, _ = cmd.Flags().GetString(commonParams.PresetName)
	sastConfig.Filter, _ = cmd.Flags().GetString(commonParams.SastFilterFlag)

	for _, config := range resubmitConfig {
		if config.Type != commonParams.SastType {
			continue
		}

		overrideSastConfigValue(sastFastScanChanged, sastIncrementalChanged, sastBaseBranchChanged, sastLightQueryChanged, sastRecommendedExclusionsChanged, &sastConfig, config)
	}

	sastMapConfig[resultsMapValue] = &sastConfig
	return sastMapConfig
}

func overrideSastConfigValue(sastFastScanChanged, sastIncrementalChanged, sastBaseBranchChanged, sastLightQueryChanged, sastRecommendedExclusionsChanged bool, sastConfig *wrappers.SastConfig, config wrappers.Config) {
	setIfEmpty := func(configValue *string, resubmitValue interface{}) {
		if *configValue == "" && resubmitValue != nil {
			*configValue = resubmitValue.(string)
		}
	}

	if resubmitIncremental := config.Value[configIncremental]; resubmitIncremental != nil && !sastIncrementalChanged {
		sastConfig.Incremental = resubmitIncremental.(string)
	}
	if resubmitBaseBranch := config.Value[configBaseBranch]; resubmitBaseBranch != nil && !sastBaseBranchChanged {
		sastConfig.BaseBranch = resubmitBaseBranch.(string)
	}
	if resubmitFastScan := config.Value[configFastScan]; resubmitFastScan != nil && !sastFastScanChanged {
		sastConfig.FastScanMode = resubmitFastScan.(string)
	}

	if resubmitLightQuery := config.Value[configLightQueries]; resubmitLightQuery != nil && !sastLightQueryChanged {
		sastConfig.LightQueries = resubmitLightQuery.(string)
	}

	if resubmitRecommendedExclusions := config.Value[configRecommendedExclusions]; resubmitRecommendedExclusions != nil && !sastRecommendedExclusionsChanged {
		sastConfig.RecommendedExclusions = resubmitRecommendedExclusions.(string)
	}

	setIfEmpty(&sastConfig.PresetName, config.Value[configPresetName])
	setIfEmpty(&sastConfig.Filter, config.Value[configFilterKey])

	if resubmitEngineVerbose := config.Value[configEngineVerbose]; resubmitEngineVerbose != nil {
		sastConfig.EngineVerbose = resubmitEngineVerbose.(string)
	}
	if resubmitLanguageMode := config.Value[configLanguageMode]; resubmitLanguageMode != nil {
		sastConfig.LanguageMode = resubmitLanguageMode.(string)
	}
}

func addAiscScan(featureFlagWrapper wrappers.FeatureFlagsWrapper, resubmitConfig []wrappers.Config) map[string]interface{} {
	//  Add the aisc resubmit config, currently no value is passed in config
	aiSupplyChainGAEnabled, _ := wrappers.GetSpecificFeatureFlag(featureFlagWrapper, wrappers.AISupplyChainGAEnabled)
	if scanTypeEnabled(commonParams.AiscType) && aiSupplyChainGAEnabled.Status {
		aiscMapConfig := make(map[string]interface{})
		aiscConfig := wrappers.AISCConfig{}
		aiscMapConfig[resultsMapType] = commonParams.AiscType
		aiscMapConfig[resultsMapValue] = &aiscConfig
		for _, config := range resubmitConfig {
			if config.Type == commonParams.AiscType && config.Value == nil {
				continue
			}
		}
		return aiscMapConfig
	}
	return nil
}

func addKicsScan(cmd *cobra.Command, resubmitConfig []wrappers.Config) map[string]interface{} {
	if scanTypeEnabled(commonParams.KicsType) {
		kicsMapConfig := make(map[string]interface{})
		kicsConfig := wrappers.KicsConfig{}
		kicsMapConfig[resultsMapType] = commonParams.KicsType
		kicsConfig.Filter = deprecatedFlagValue(cmd, commonParams.KicsFilterFlag, commonParams.IacsFilterFlag)
		kicsConfig.Platforms = deprecatedFlagValue(cmd, commonParams.KicsPlatformsFlag, commonParams.IacsPlatformsFlag)
		kicsConfig.PresetID, _ = cmd.Flags().GetString(commonParams.IacsPresetIDFlag)
		for _, config := range resubmitConfig {
			if config.Type == commonParams.KicsType {
				resubmitFilter := config.Value[configFilterKey]
				if resubmitFilter != nil && kicsConfig.Filter == "" {
					kicsConfig.Filter = resubmitFilter.(string)
				}
				resubmitPlatforms := config.Value[configFilterPlatforms]
				if resubmitPlatforms != nil && kicsConfig.Platforms == "" {
					kicsConfig.Platforms = resubmitPlatforms.(string)
				}
				resubmitPresetID := config.Value[configPresetID]
				if resubmitPresetID != nil && kicsConfig.PresetID == "" {
					kicsConfig.PresetID = resubmitPresetID.(string)
				}
			}
		}
		kicsMapConfig[resultsMapValue] = &kicsConfig
		return kicsMapConfig
	}
	return nil
}

func addScaScan(cmd *cobra.Command, resubmitConfig []wrappers.Config, hasContainerLicense bool) map[string]interface{} {
	if scanTypeEnabled(commonParams.ScaType) {
		scaMapConfig := make(map[string]interface{})
		scaConfig := wrappers.ScaConfig{}
		scaMapConfig[resultsMapType] = commonParams.ScaType
		isSbom, _ := cmd.PersistentFlags().GetBool(commonParams.SbomFlag)
		scaConfig.Filter, _ = cmd.Flags().GetString(commonParams.ScaFilterFlag)
		scaConfig.LastSastScanTime, _ = cmd.Flags().GetString(commonParams.LastSastScanTime)
		scaConfig.PrivatePackageVersion, _ = cmd.Flags().GetString(commonParams.ScaPrivatePackageVersionFlag)
		if hasContainerLicense {
			scaConfig.EnableContainersScan = false
		}
		exploitablePath, _ := cmd.Flags().GetString(commonParams.ExploitablePathFlag)
		if exploitablePath != "" {
			scaConfig.ExploitablePath = strings.ToLower(exploitablePath)
		}
		for _, config := range resubmitConfig {
			if config.Type == commonParams.ScaType {
				resubmitFilter := config.Value[configFilterKey]
				if resubmitFilter != nil && scaConfig.Filter == "" {
					scaConfig.Filter = resubmitFilter.(string)
				}
			}
		}
		scaConfig.SBom = strconv.FormatBool(isSbom)
		scaMapConfig[resultsMapValue] = &scaConfig
		return scaMapConfig
	}
	return nil
}

// addContainersScan creates the container security scan configuration with validation.
// Container-security scan-type related function.
// This function validates all --container-images inputs including tar files, image:tag formats,
// and various prefixed formats (docker:, podman:, file:, etc.) before creating the scan config.
func addContainersScan(cmd *cobra.Command, resubmitConfig []wrappers.Config) (map[string]interface{}, error) {
	if !scanTypeEnabled(commonParams.ContainersType) {
		return nil, nil
	}
	containerMapConfig := make(map[string]interface{})
	containerMapConfig[resultsMapType] = commonParams.ContainersType
	containerConfig := wrappers.ContainerConfig{}

	containerResolveLocally, _ := cmd.Flags().GetBool(commonParams.ContainerResolveLocallyFlag)
	isGitScan := getUploadType(cmd) == git
	initializeContainersConfigWithResubmitValues(resubmitConfig, &containerConfig, containerResolveLocally, isGitScan)

	fileFolderFilter, _ := cmd.PersistentFlags().GetString(commonParams.ContainersFileFolderFilterFlag)
	if fileFolderFilter != "" {
		containerConfig.FilesFilter = fileFolderFilter
	}
	packageFilter, _ := cmd.PersistentFlags().GetString(commonParams.ContainersPackageFilterFlag)
	if packageFilter != "" {
		containerConfig.PackagesFilter = packageFilter
	}
	excludeNonFinalStages, _ := cmd.PersistentFlags().GetBool(commonParams.ContainersExcludeNonFinalStagesFlag)
	if cmd.PersistentFlags().Changed(commonParams.ContainersExcludeNonFinalStagesFlag) {
		containerConfig.NonFinalStagesFilter = strconv.FormatBool(excludeNonFinalStages)
	}
	imageTagFilter, _ := cmd.Flags().GetString(commonParams.ContainersImageTagFilterFlag)
	if imageTagFilter != "" {
		containerConfig.ImagesFilter = imageTagFilter
	}
	userCustomImages, _ := cmd.Flags().GetString(commonParams.ContainerImagesFlag)
	if userCustomImages != "" {
		containerImagesList := strings.Split(strings.TrimSpace(userCustomImages), ",")

		// Validate all inputs and collect errors
		var validationErrors []string
		for _, containerImageName := range containerImagesList {
			// Normalize input: trim spaces and quotes
			containerImageName = strings.TrimSpace(containerImageName)
			containerImageName = strings.Trim(containerImageName, "'\"")

			// Skip empty entries
			if containerImageName == "" {
				continue
			}
			if containerImagesErr := validateContainerImageFormat(containerImageName); containerImagesErr != nil {
				errorMsg := strings.TrimPrefix(containerImagesErr.Error(), containerImagesFlagError+": ")
				validationErrors = append(validationErrors, fmt.Sprintf("User input: '%s' error: %s", containerImageName, errorMsg))
			}
		}

		// Return consolidated error message if validation failed
		if len(validationErrors) > 0 {
			errorHeader := "User input error for --container-images flag. Expected format: <image-name>:<image-tag> or <filename>.tar, or use a supported prefix (docker:, podman:, containerd:, registry:, docker-archive:, oci-archive:, oci-dir:, file:)"
			formattedErrors := make([]string, len(validationErrors))
			for i, err := range validationErrors {
				formattedErrors[i] = "- " + err
			}
			return nil, errors.Errorf("%s\n%s", errorHeader, strings.Join(formattedErrors, "\n"))
		}
		logger.PrintIfVerbose(fmt.Sprintf("User input container images identified: %v", strings.Join(containerImagesList, ", ")))
		if !containerResolveLocally || isGitScan {
			containerConfig.UserCustomImages = userCustomImages
		}
	}

	containerMapConfig[resultsMapValue] = &containerConfig
	return containerMapConfig, nil
}

// initializeContainersConfigWithResubmitValues populates container config from previous scan settings.
// Container-security scan-type related function.
func initializeContainersConfigWithResubmitValues(resubmitConfig []wrappers.Config, containerConfig *wrappers.ContainerConfig, containerResolveLocally, isGitScan bool) {
	for _, config := range resubmitConfig {
		if config.Type != commonParams.ContainersType {
			continue
		}
		resubmitFilesFilter := config.Value[ConfigContainersFilesFilterKey]
		if resubmitFilesFilter != nil && resubmitFilesFilter != "" {
			containerConfig.FilesFilter = resubmitFilesFilter.(string)
		}
		resubmitPackagesFilter := config.Value[ConfigContainersPackagesFilterKey]
		if resubmitPackagesFilter != nil && resubmitPackagesFilter != "" {
			containerConfig.PackagesFilter = resubmitPackagesFilter.(string)
		}
		resubmitNonFinalStagesFilter := config.Value[ConfigContainersNonFinalStagesFilterKey]
		if resubmitNonFinalStagesFilter != nil && resubmitNonFinalStagesFilter != "" {
			containerConfig.NonFinalStagesFilter = resubmitNonFinalStagesFilter.(string)
		}
		resubmitImagesFilter := config.Value[ConfigContainersImagesFilterKey]
		if resubmitImagesFilter != nil && resubmitImagesFilter != "" {
			containerConfig.ImagesFilter = resubmitImagesFilter.(string)
		}
		resubmitUserCustomImages := config.Value[ConfigUserCustomImagesKey]
		if resubmitUserCustomImages != nil && resubmitUserCustomImages != "" && (!containerResolveLocally || isGitScan) {
			containerConfig.UserCustomImages = resubmitUserCustomImages.(string)
		}
	}
}

func addAPISecScan(cmd *cobra.Command) map[string]interface{} {
	if scanTypeEnabled(commonParams.APISecurityType) {
		apiSecMapConfig := make(map[string]interface{})
		apiSecConfig := wrappers.APISecConfig{}
		apiSecMapConfig[resultsMapType] = commonParams.APISecType
		apiDocumentation, _ := cmd.Flags().GetString(commonParams.APIDocumentationFlag)
		if apiDocumentation != "" {
			apiSecConfig.SwaggerFilter = apiDocumentation
		}
		apiSecMapConfig[resultsMapValue] = &apiSecConfig
		return apiSecMapConfig
	}
	return nil
}

func createResubmitConfig(resubmitConfig []wrappers.Config, scsRepoToken, scsRepoURL string, isScsSecretDetectionAllowed,
	isScsScorecardAllowed bool) wrappers.SCSConfig {
	scsConfig := wrappers.SCSConfig{}
	for _, config := range resubmitConfig {
		resubmitTwoms := config.Value[configTwoms]
		if resubmitTwoms != nil && isScsSecretDetectionAllowed {
			scsConfig.Twoms = resubmitTwoms.(string)
		}
		scsConfig.RepoURL = scsRepoURL
		scsConfig.RepoToken = scsRepoToken
		resubmitScoreCard := config.Value[ScsScoreCardType]
		if resubmitScoreCard == trueString && scsRepoToken != "" && scsRepoURL != "" && isScsScorecardAllowed {
			scsConfig.Scorecard = trueString
		} else {
			scsConfig.Scorecard = falseString
		}
	}
	return scsConfig
}

func getSCSEnginesSelected(scsEngines string) (isScorecardSelected, isSecretDetectionSelected bool) {
	if scsEngines == "" {
		return true, true
	}

	scsEnginesTypes := strings.Split(scsEngines, ",")
	for _, engineType := range scsEnginesTypes {
		engineType = strings.TrimSpace(engineType)
		switch engineType {
		case ScsSecretDetectionType:
			isSecretDetectionSelected = true
		case ScsScoreCardType:
			isScorecardSelected = true
		}
	}

	return isScorecardSelected, isSecretDetectionSelected
}

func isURLSupportedByScorecard(scsRepoURL string) bool {
	// only for https; currently our scorecard solution doesn't support GitHub Enterprise Server hosts
	githubURLPattern := regexp.MustCompile(`(?:https?://)?(?:^|[^.])github\.com/.+`)
	isGithubURL := githubURLPattern.MatchString(scsRepoURL)
	if scsRepoURL != "" && !isGithubURL {
		fmt.Println(ScsScorecardUnsupportedHostWarningMsg)
	}
	return isGithubURL
}

func isScorecardRunnable(isScsEnginesFlagSet, scsScorecardSelected bool, scsRepoToken, scsRepoURL, userScanTypes string) (bool, error) {
	if scsRepoToken == "" || scsRepoURL == "" {
		// with --scs-engine "scorecard" set, if flags not defined, scorecard will launch an error
		if userScanTypes != "" && isScsEnginesFlagSet && scsScorecardSelected {
			return false, errors.New(ScsRepoRequiredMsg)
		}

		// with no --scan-types flag or --scan-types "scs", if flags not defined, scorecard will launch a warning, otherwise will run
		fmt.Println(ScsRepoWarningMsg)
		return false, nil
	}

	return isURLSupportedByScorecard(scsRepoURL), nil
}

func addSCSScan(cmd *cobra.Command, resubmitConfig []wrappers.Config, hasRepositoryHealthLicense,
	hasSecretDetectionLicense, hasEnterpriseSecretsLicense bool, featureFlagsWrapper wrappers.FeatureFlagsWrapper) (map[string]interface{}, error) {
	scsLicensingV2Flag, _ := wrappers.GetSpecificFeatureFlag(featureFlagsWrapper, wrappers.ScsLicensingV2Enabled)
	scsEnabled := isScsEnabled(scsLicensingV2Flag.Status)
	if !scsEnabled {
		return nil, nil
	}
	scsScorecardAllowed := isScsScorecardAllowed(scsLicensingV2Flag.Status, hasRepositoryHealthLicense)
	scsSecretDetectionAllowed := isScsSecretDetectionAllowed(scsLicensingV2Flag.Status, hasSecretDetectionLicense, hasEnterpriseSecretsLicense)
	if !scsScorecardAllowed && !scsSecretDetectionAllowed {
		return nil, nil
	}
	scsConfig := wrappers.SCSConfig{}
	scsMapConfig := make(map[string]interface{})

	scsMapConfig[resultsMapType] = commonParams.MicroEnginesType // scs is still microengines in the scans API
	userScanTypes, _ := cmd.Flags().GetString(commonParams.ScanTypes)

	scsRepoToken := viper.GetString(commonParams.ScsRepoTokenKey)
	if token, _ := cmd.Flags().GetString(commonParams.SCSRepoTokenFlag); token != "" {
		scsRepoToken = token
	}

	viper.Set(commonParams.SCSRepoTokenFlag, scsRepoToken)
	scsRepoURL, _ := cmd.Flags().GetString(commonParams.SCSRepoURLFlag)

	viper.Set(commonParams.SCSRepoURLFlag, scsRepoURL)
	scsEngines, _ := cmd.Flags().GetString(commonParams.SCSEnginesFlag)

	if resubmitConfig != nil {
		scsConfig = createResubmitConfig(resubmitConfig, scsRepoToken, scsRepoURL, scsSecretDetectionAllowed, scsScorecardAllowed)
		scsMapConfig[resultsMapValue] = &scsConfig
		return scsMapConfig, nil
	}

	scsScoreCardSelected, scsSecretDetectionSelected := getSCSEnginesSelected(scsEngines) // secret-detection or scorecard

	if scsSecretDetectionSelected && scsSecretDetectionAllowed {
		scsConfig.Twoms = trueString

		// Set git commit history based on FF and validations
		commitHistoryFlag, _ := wrappers.GetSpecificFeatureFlag(featureFlagsWrapper, wrappers.SscsCommitHistoryEnabled)
		if gitCommitHistoryValue := getGitCommitHistoryValue(cmd, commitHistoryFlag.Status); gitCommitHistoryValue != "" {
			scsConfig.GitCommitHistory = gitCommitHistoryValue
		}
	}

	isScsEnginesFlagSet := scsEngines != ""

	if scsScoreCardSelected && scsScorecardAllowed {
		canRunScorecard, err := isScorecardRunnable(isScsEnginesFlagSet, scsScoreCardSelected, scsRepoToken, scsRepoURL, userScanTypes)
		if err != nil {
			return nil, err
		}

		if canRunScorecard {
			scsConfig.Scorecard = trueString
			scsConfig.RepoToken = scsRepoToken
			scsConfig.RepoURL = strings.ToLower(scsRepoURL)
		}
	}

	if scsConfig.Scorecard != trueString && scsConfig.Twoms != trueString {
		return nil, nil
	}

	scsMapConfig[resultsMapValue] = &scsConfig
	return scsMapConfig, nil
}

func isScsEnabled(scsLicensingV2 bool) bool {
	if scsLicensingV2 {
		return scanTypeEnabled(commonParams.ScsType) || scanTypeEnabled(commonParams.SecretDetectionType) ||
			scanTypeEnabled(commonParams.RepositoryHealthType)
	}
	return scanTypeEnabled(commonParams.ScsType)
}

func isScsScorecardAllowed(scsLicensingV2, hasRepositoryHealthLicense bool) bool {
	if scsLicensingV2 {
		return hasRepositoryHealthLicense
	}
	return true
}

func isScsSecretDetectionAllowed(scsLicensingV2, hasSecretDetectionLicense, hasEnterpriseSecretsLicense bool) bool {
	if scsLicensingV2 {
		return hasSecretDetectionLicense
	}
	return hasEnterpriseSecretsLicense
}

func validateScanTypes(cmd *cobra.Command, jwtWrapper wrappers.JWTWrapper, featureFlagsWrapper wrappers.FeatureFlagsWrapper) error {
	var scanTypes []string

	scsLicensingV2Flag, _ := wrappers.GetSpecificFeatureFlag(featureFlagsWrapper, wrappers.ScsLicensingV2Enabled)

	allowedEngines, err := jwtWrapper.GetAllowedEngines(featureFlagsWrapper)
	logger.PrintIfVerbose(fmt.Sprintf("Allowed scan types: %v", allowedEngines))

	isSbomScan, _ := cmd.PersistentFlags().GetBool(commonParams.SbomFlag)

	if err != nil {
		err = errors.Errorf("Error validating scan types: %v", err)
		return err
	}

	userScanTypes, _ := cmd.Flags().GetString(commonParams.ScanTypes)
	if len(userScanTypes) > 0 {
		userScanTypes = strings.ReplaceAll(strings.ToLower(userScanTypes), " ", "")
		userScanTypes = strings.Replace(strings.ToLower(userScanTypes), commonParams.KicsType, commonParams.IacType, 1)
		userScanTypes = strings.Replace(strings.ToLower(userScanTypes), commonParams.ContainersTypeFlag, commonParams.ContainersType, 1)

		scanTypes = strings.Split(userScanTypes, ",")

		// check scan-types, when sbom-only flag is used
		if isSbomScan {
			if len(scanTypes) > 1 {
				err = errors.Errorf(sbomScanTypeErrMsg)
				return err
			}

			if scanTypes[0] != "sca" {
				err = errors.Errorf(sbomScanTypeErrMsg)
				return err
			}
		}

		for _, scanType := range scanTypes {
			if scanType == commonParams.ScsType && scsLicensingV2Flag.Status {
				// the SCS scan type is a special case because it contains two engines.
				// Before the new licensing model, the main license was named "scs".
				// Licenses are now separated for each engine, so this validation no longer makes sense.
				// See validateSCSEngines.
				continue
			}
			if !allowedEngines[scanType] {
				keys := reflect.ValueOf(allowedEngines).MapKeys()
				err = errors.Errorf(engineNotAllowed, scanType, scanType, keys)
				return err
			}
		}

		userSCSScanTypes, _ := cmd.Flags().GetString(commonParams.SCSEnginesFlag)
		if slices.Contains(scanTypes, commonParams.ScsType) {
			err = validateSCSEngines(allowedEngines, userSCSScanTypes, scsLicensingV2Flag.Status)
			if err != nil {
				return err
			}
		}
	} else {
		if isSbomScan {
			if allowedEngines["sca"] {
				// for sbom-flag, setting scan-type as only "sca"
				scanTypes = append(scanTypes, "sca")
			} else {
				return errors.Errorf("sbom needs sca engine to be allowed")
			}
		} else {
			for k := range allowedEngines {
				scanTypes = append(scanTypes, k)
			}
		}
	}
	actualScanTypes = strings.Join(scanTypes, ",")
	actualScanTypes = strings.Replace(strings.ToLower(actualScanTypes), commonParams.IacType, commonParams.KicsType, 1)

	return nil
}

func validateSCSEngines(allowedEngines map[string]bool, userSCSScanTypes string, scsLicensingV2 bool) error {
	licensesAvailable := reflect.ValueOf(allowedEngines).MapKeys()
	scsScanTypes := strings.Split(userSCSScanTypes, ",")
	if scsLicensingV2 {
		secretDetectionAllowed := allowedEngines[commonParams.SecretDetectionType]
		repositoryHeatlhAllowed := allowedEngines[commonParams.RepositoryHealthType]
		if userSCSScanTypes == "" && !secretDetectionAllowed && !repositoryHeatlhAllowed {
			return errors.Errorf(engineScsNotAllowed, licensesAvailable)
		} else if slices.Contains(scsScanTypes, ScsSecretDetectionType) && !secretDetectionAllowed {
			return errors.Errorf(engineNotAllowed, commonParams.SecretDetectionType, commonParams.SecretDetectionType, licensesAvailable)
		} else if slices.Contains(scsScanTypes, ScsScoreCardType) && !repositoryHeatlhAllowed {
			return errors.Errorf(engineNotAllowed, commonParams.RepositoryHealthType, commonParams.RepositoryHealthType, licensesAvailable)
		}
	} else if slices.Contains(scsScanTypes, ScsSecretDetectionType) && !allowedEngines[commonParams.EnterpriseSecretsType] {
		return errors.Errorf(engineNotAllowed, ScsSecretDetectionType, ScsSecretDetectionType, licensesAvailable)
	}
	return nil
}

func scanTypeEnabled(scanType string) bool {
	scanTypes := strings.Split(actualScanTypes, ",")
	for _, a := range scanTypes {
		if strings.EqualFold(strings.TrimSpace(a), scanType) {
			return true
		}
	}
	return false
}

// compressFolder zips sourceDir. defaultIncludeFilters is the default include filter in effect: the SAST patterns,
// plus the Linguist patterns when LLM-based scanning is enabled. Files matched by the default filter or by
// --file-include are subject to the size limit, except SCA files.
func compressFolder(
	sourceDir, filter, userIncludeFilter, scaResolver string,
	antMatcher filtering.Matcher,
	skipDefaultFilter, includeGeneratedCsvJson, excludeGitFolder bool,
	defaultIncludeFilters []string,
) (string, error) {
	scaToolPath := scaResolver
	outputFile, err := os.CreateTemp(os.TempDir(), "cx-*.zip")
	if err != nil {
		return "", errors.Wrapf(err, "Cannot source code temp file.")
	}
	defer outputFile.Close()
	zipWriter := zip.NewWriter(outputFile)

	excludeFilters := getExcludeFilters(filter, skipDefaultFilter)
	includeFilters := getIncludeFilters(userIncludeFilter, skipDefaultFilter, defaultIncludeFilters)

	// The size limit applies to files matched by the default filter or --file-include, unless --skip-default-filter is set.
	applySizeLimit := !skipDefaultFilter
	// Build output directories (target, dist, bin/obj ...) are excluded by default, together with the other default filters.
	excludeBuildOutput := !skipDefaultFilter

	// First check if the directory is empty or all files are filtered out
	isEmpty, err := isDirEmpty(sourceDir, excludeFilters, includeFilters, applySizeLimit, antMatcher, excludeBuildOutput)
	if err != nil {
		return "", err
	}

	// If directory is effectively empty, add a placeholder file
	if isEmpty {
		logger.PrintIfVerbose("Directory is empty or all files are filtered out, adding placeholder file")
		f, err := zipWriter.Create(".container-scan")
		if err != nil {
			return "", errors.Wrapf(err, "Cannot create placeholder file in zip")
		}
		_, err = f.Write([]byte("1"))
		if err != nil {
			return "", errors.Wrapf(err, "Cannot write to placeholder file")
		}
	} else {
		// Add directory files normally
		err = addDirFiles(zipWriter, "", sourceDir, excludeFilters, includeFilters, applySizeLimit, antMatcher, excludeGitFolder, excludeBuildOutput)
		if err != nil {
			return "", err
		}
	}

	if len(scaToolPath) > 0 && len(scaResolverResultsFile) > 0 {
		err = addScaResults(zipWriter)
		if err != nil {
			return "", err
		}
	}

	// Add contributors.csv/metadata.json only if they were just freshly generated without error.
	if includeGeneratedCsvJson {
		if err := addGeneratedContributorsFiles(zipWriter, sourceDir); err != nil {
			return "", err
		}
	}

	// Close the file
	err = zipWriter.Close()
	if err != nil {
		return "", err
	}
	stat, err := outputFile.Stat()
	if err != nil {
		return "", err
	}
	logger.PrintIfVerbose(fmt.Sprintf("Zip size:  %.2fMB\n", float64(stat.Size())/mbBytes))
	return outputFile.Name(), err
}

func isSingleContainerScanTriggered() bool {
	scanTypeList := strings.Split(actualScanTypes, ",")
	return len(scanTypeList) == 1 && scanTypeList[0] == commonParams.ContainersType
}

// isDirEmpty checks if a directory is empty or if all files are filtered out. When the only matching files are over
// the size limit, they are logged here, because addDirFiles (which logs them otherwise) does not run for an empty folder.
func isDirEmpty(
	dir string,
	excludeFilters, includeFilters []string,
	applySizeLimit bool,
	antMatcher filtering.Matcher,
	excludeBuildOutput bool,
) (bool, error) {
	empty := true
	type oversizedFile struct {
		path string
		size int64
	}
	var oversized []oversizedFile

	err := filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}

		// Skip the root directory itself
		if path == dir {
			return nil
		}

		// Get relative path
		relPath, err := filepath.Rel(dir, path)
		if err != nil {
			return err
		}
		relPathSlash := filepath.ToSlash(relPath)

		if info.IsDir() {
			if excludeBuildOutput && isBuildOutputDir(filepath.Dir(path), info.Name()) {
				return filepath.SkipDir
			}
			return pruneExcludedDir(info.Name(), relPathSlash, excludeFilters, antMatcher)
		}

		// Check if file passes filters
		filename := filepath.Base(relPath)
		if filterMatched(includeFilters, filename) && filterMatched(excludeFilters, filename) &&
			!antMatcher.Excluded(relPathSlash, false) {
			if size := targetFileSize(path, info); exceedsDefaultFilterSizeLimit(applySizeLimit, filename, size) {
				oversized = append(oversized, oversizedFile{path: path, size: size})
				return nil
			}
			empty = false
			return filepath.SkipAll // We found at least one file that will be included
		}

		return nil
	})

	if err == nil && empty {
		for _, f := range oversized {
			logSizeLimitExclusion(f.path, f.size)
		}
	}
	return empty, err
}

// pruneExcludedDir returns filepath.SkipDir for an excluded directory so the walk does not descend into it.
func pruneExcludedDir(name, relPathSlash string, excludeFilters []string, antMatcher filtering.Matcher) error {
	legacyFiltered, err := isDirFiltered(name, excludeFilters)
	if err != nil {
		return err
	}
	if legacyFiltered {
		return filepath.SkipDir
	}
	if antMatcher.Excluded(relPathSlash, true) && !antMatcher.MustDescend(relPathSlash) {
		return filepath.SkipDir
	}
	return nil
}

// logSizeLimitExclusion reports a file left out of the zip because it is over the default filter size limit.
func logSizeLimitExclusion(fileName string, size int64) {
	logger.Printf("Excluded (larger than %dMB): %s (%.2fMB)", maxDefaultFilterFileSizeMB, fileName, float64(size)/mbBytes)
}

func getIncludeFilters(userIncludeFilter string, skipDefaultFilter bool, defaultIncludeFilters []string) []string {
	if skipDefaultFilter {
		logger.PrintIfVerbose("--skip-default-filter set: skipping default base include file filter.")
		return buildFilters([]string{}, userIncludeFilter)
	}
	return buildFilters(defaultIncludeFilters, userIncludeFilter)
}

// exceedsDefaultFilterSizeLimit reports whether a file is too large for the source zip. Callers only use it for files
// already matched by the include filter (default filter plus --file-include); applySizeLimit is false with
// --skip-default-filter. SCA files are exempt. The size is compared first so the SCA check only runs for the rare
// oversized file.
func exceedsDefaultFilterSizeLimit(applySizeLimit bool, fileName string, size int64) bool {
	return applySizeLimit && size > MaxDefaultFilterFileSizeBytes && !isScaFile(fileName)
}

// isScaFile reports whether the file belongs to the SCA (OSS) engine: a manifest, lock file, SCA Resolver output
// or packaged binary.
func isScaFile(fileName string) bool {
	return filterMatched(commonParams.ScaFilePatterns, fileName)
}

// targetFileSize returns the size of the file, following a symlink to its target. A size that cannot be read is
// reported as 0 so the file is handled as it was before the size limit (e.g. a dangling symlink).
func targetFileSize(filePath string, info fs.FileInfo) int64 {
	if info.Mode()&fs.ModeSymlink == 0 {
		return info.Size()
	}
	target, err := os.Stat(filePath)
	if err != nil {
		return 0
	}
	return target.Size()
}

func getExcludeFilters(userExcludeFilter string, skipDefaultFilter bool) []string {
	if skipDefaultFilter {
		logger.PrintIfVerbose("--skip-default-filter set: skipping default base exclude file filter.")
		return buildFilters([]string{}, userExcludeFilter)
	}
	return buildFilters(commonParams.BaseExcludeFilters, userExcludeFilter)
}

func buildFilters(base []string, extra string) []string {
	if len(extra) > 0 {
		return append(base, strings.Split(extra, ",")...)
	}
	return base
}

func addDirFilesIgnoreFilter(zipWriter *zip.Writer, baseDir, parentDir string) error {
	files, err := ioutil.ReadDir(parentDir)
	if err != nil {
		return err
	}
	for _, file := range files {
		if file.IsDir() {
			logger.PrintIfVerbose("Directory: " + file.Name())
			newParent := parentDir + file.Name() + "/"
			newBase := baseDir + file.Name() + "/"
			err = addDirFilesIgnoreFilter(zipWriter, newBase, newParent)
		} else {
			fileName := parentDir + file.Name()
			logger.PrintIfVerbose("Included: " + fileName)
			dat, _ := ioutil.ReadFile(fileName)

			f, _ := zipWriter.Create(baseDir + file.Name())

			_, err = f.Write(dat)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func addDirFiles(
	zipWriter *zip.Writer,
	baseDir, parentDir string,
	filters, includeFilters []string,
	applySizeLimit bool,
	antMatcher filtering.Matcher,
	excludeGitFolder, excludeBuildOutput bool,
) error {
	fileEntries, err := os.ReadDir(parentDir)
	if err != nil {
		return err
	}

	for _, entry := range fileEntries {
		fileInfo, err := entry.Info()
		if err != nil {
			return err
		}

		if util.IsDirOrSymLinkToDir(parentDir, fileInfo) {
			err = handleDir(zipWriter, baseDir, parentDir, filters, includeFilters, applySizeLimit, fileInfo, antMatcher,
				excludeGitFolder, excludeBuildOutput)
		} else {
			err = handleFile(zipWriter, baseDir, parentDir, filters, includeFilters, applySizeLimit, fileInfo, antMatcher)
		}

		if err != nil {
			return err
		}
	}
	return nil
}

func handleFile(
	zipWriter *zip.Writer,
	baseDir,
	parentDir string,
	filters,
	includeFilters []string,
	applySizeLimit bool,
	file fs.FileInfo,
	antMatcher filtering.Matcher,
) error {
	fileName := parentDir + file.Name()
	absFilePath := filepath.Clean(fileName)
	for _, exclude := range sbomAbsoluteExcludes {
		if strings.EqualFold(absFilePath, exclude) {
			logger.PrintIfVerbose("Excluded SBOM file from zip: " + absFilePath)
			return nil
		}
	}
	// relPath is forward-slash path from source root, used by antMatcher.
	relPath := filepath.ToSlash(baseDir + file.Name())
	// Exclude .checkmarx files from normal walk; re-add only if successfully generated in compressFolder
	if isGeneratedContributorsFile(relPath) {
		logger.PrintIfVerbose("Excluded (added separately): " + fileName)
		return nil
	}
	if filterMatched(includeFilters, file.Name()) && filterMatched(filters, file.Name()) && !antMatcher.Excluded(relPath, false) {
		if size := targetFileSize(fileName, file); exceedsDefaultFilterSizeLimit(applySizeLimit, file.Name(), size) {
			logSizeLimitExclusion(fileName, size)
			return nil
		}
		logger.PrintIfVerbose("Included: " + fileName)
		dat, err := ioutil.ReadFile(parentDir + file.Name())
		if err != nil {
			if os.IsNotExist(err) {
				logger.PrintfIfVerbose("%s: %s: %v", DanglingSymlinkError, fileName, err)
				return nil
			}
			return err
		}
		f, err := zipWriter.Create(baseDir + file.Name())
		if err != nil {
			return err
		}
		_, err = f.Write(dat)
		if err != nil {
			return err
		}
	} else {
		logger.PrintIfVerbose("Excluded: " + fileName)
	}
	return nil
}

func handleDir(
	zipWriter *zip.Writer,
	baseDir,
	parentDir string,
	filters,
	includeFilters []string,
	applySizeLimit bool,
	file fs.FileInfo,
	antMatcher filtering.Matcher,
	excludeGitFolder, excludeBuildOutput bool,
) error {
	// Check if folder belongs to the disabled exclusions
	if commonParams.DisabledExclusions[file.Name()] {
		// Exclude .git folder when --exclude-git-folder flag is passed
		if excludeGitFolder && file.Name() == gitFolderName {
			logger.PrintIfVerbose("The folder " + file.Name() + " is being excluded (--exclude-git-folder flag passed)")
			return nil
		}
		logger.PrintIfVerbose("The folder " + file.Name() + " is being included")
		newParent, newBase := GetNewParentAndBase(parentDir, file, baseDir)
		return addDirFilesIgnoreFilter(zipWriter, newBase, newParent)
	}

	// Legacy exclude filter (e.g. !node_modules from BaseExcludeFilters).
	isFiltered, err := isDirFiltered(file.Name(), filters)
	if err != nil {
		return err
	}
	if isFiltered {
		logger.PrintIfVerbose("Excluded: " + parentDir + file.Name() + "/")
		return nil
	}

	// Build output directories (target, dist, bin/obj ...), confirmed by a marker file in the parent directory.
	if excludeBuildOutput && isBuildOutputDir(parentDir, file.Name()) {
		logger.PrintIfVerbose("Excluded (build output): " + parentDir + file.Name() + "/")
		return nil
	}

	// Ant-style pattern exclusion with negation support.
	// relPath is the forward-slash path from the source root.
	relPath := filepath.ToSlash(baseDir + file.Name())
	if antMatcher.Excluded(relPath, true) {
		// Before pruning the entire sub-tree, check whether a later negation
		// rule may re-include a descendant. If so, descend and evaluate each
		// child individually rather than skipping wholesale.
		if !antMatcher.MustDescend(relPath) {
			logger.PrintIfVerbose("Excluded (ant-filter): " + parentDir + file.Name() + "/")
			return nil
		}
		logger.PrintIfVerbose("Descending into ant-excluded dir (negation may re-include): " + parentDir + file.Name() + "/")
	}

	newParent, newBase := GetNewParentAndBase(parentDir, file, baseDir)
	return addDirFiles(zipWriter, newBase, newParent, filters, includeFilters, applySizeLimit, antMatcher, excludeGitFolder, excludeBuildOutput)
}

func isDirFiltered(filename string, filters []string) (bool, error) {
	for _, filter := range filters {
		if filter[0] == '!' {
			filterStr := strings.TrimSuffix(filepath.ToSlash(filter[1:]), "/")
			match, err := path.Match(filterStr, filename)
			if err != nil {
				return false, err
			}
			if match {
				return true, nil
			}
		}
	}

	return false, nil
}

func GetNewParentAndBase(parentDir string, file fs.FileInfo, baseDir string) (newParent, newBase string) {
	logger.PrintIfVerbose("Directory: " + parentDir + file.Name())
	newParent = parentDir + file.Name() + "/"
	newBase = baseDir + file.Name() + "/"
	return newParent, newBase
}

func filterMatched(filters []string, fileName string) bool {
	firstMatch := true
	matched := true
	// Normalise to lowercase for case-insensitive matching on all platforms.
	fileNameLower := strings.ToLower(fileName)
	for _, filter := range filters {
		filterLower := strings.ToLower(filter)
		if filterLower[0] == '!' {
			// it just needs to match one exclusion to be excluded.
			excluded, _ := path.Match(filterLower[1:], fileNameLower)
			if excluded {
				return false
			}
		} else {
			// If there are no inclusions everything is considered included
			if firstMatch {
				// Inclusion filter found so reset the match flag and search for a match
				firstMatch = false
				matched = false
			}
			// We can't immediately return as we can still find an exclusion further down the slice
			// So we store the match result and never try again
			if !matched {
				matched, _ = path.Match(filterLower, fileNameLower)
			}
		}
	}
	return matched
}

// parseSbomResolverArgs extracts --sbom-first, --sbom-output-path, and --sbom-output-name
// from the raw scaResolverParams string that is forwarded to the SCA Resolver executable.
func parseSbomResolverArgs(scaResolverParams string) (sbomFirst bool, outputPath, outputName string) {
	outputName = defaultSbomOutputName
	args := parseArgs(scaResolverParams)
	for i, arg := range args {
		switch arg {
		case sbomFirstResolverFlag:
			sbomFirst = true
		case sbomOutputPathResolverFlag:
			if i+1 < len(args) {
				outputPath = args[i+1]
			}
		case sbomOutputNameResolverFlag:
			if i+1 < len(args) {
				outputName = args[i+1]
			}
		}
	}
	return
}

// validateSbomOutputPath returns an error if sbomOutputPath exists and is not a directory.
func validateSbomOutputPath(sbomOutputPath string) error {
	if sbomOutputPath == "" {
		return nil
	}
	info, err := os.Stat(sbomOutputPath)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return errors.Errorf("--sbom-output-path %q: %v", sbomOutputPath, err)
	}
	if !info.IsDir() {
		return errors.Errorf("--sbom-output-path %q must be a directory, not a file", sbomOutputPath)
	}
	return nil
}

// computeSbomExclusions builds the list of absolute paths that the SCA Resolver may have
// written the SBOM to. All candidates that fall inside directoryPath are returned so that
// compressFolder can exclude them from the upload zip.
// Multiple candidates are needed because the SCA Resolver is an external binary and may
// interpret --sbom-output-path as a directory, a full file path, or fall back to defaults.
func computeSbomExclusions(directoryPath, sbomOutputPath, sbomOutputName string) []string {
	dirPath := filepath.Clean(directoryPath)

	resolveDir := func(p string) string {
		if p == "" {
			return dirPath
		}
		if !filepath.IsAbs(p) {
			return filepath.Clean(filepath.Join(dirPath, p))
		}
		return filepath.Clean(p)
	}

	outDir := resolveDir(sbomOutputPath)

	candidates := []string{
		// resolver treats --sbom-output-path as directory and honours --sbom-output-name
		filepath.Join(outDir, sbomOutputName),
		// resolver treats --sbom-output-path as directory but uses default name
		filepath.Join(outDir, defaultSbomOutputName),
		// resolver ignores --sbom-output-path and writes to project dir with given name
		filepath.Join(dirPath, sbomOutputName),
		// hard default: always exclude cx-sbom.json from project root
		filepath.Join(dirPath, defaultSbomOutputName),
	}

	seen := make(map[string]bool)
	var result []string
	for _, c := range candidates {
		c = filepath.Clean(c)
		if seen[c] {
			continue
		}
		seen[c] = true
		rel, err := filepath.Rel(dirPath, c)
		if err == nil && !strings.HasPrefix(rel, "..") {
			result = append(result, c)
		}
	}
	return result
}

func runScaResolver(sourceDir, scaResolver, scaResolverParams, projectName string, featureFlagsWrapper wrappers.FeatureFlagsWrapper) error {
	if scaResolver != "" {
		scaFile, err := ioutil.TempFile("", "sca")
		scaResolverResultsFile = scaFile.Name() + ".json"
		if err != nil {
			return err
		}
		args := []string{
			"offline",
			"-s",
			sourceDir,
			"-n",
			projectName,
			"-r",
			scaResolverResultsFile,
		}
		if scaResolverParams != "" {
			parsedscaResolverParams := parseArgs(scaResolverParams)
			args = append(args, parsedscaResolverParams...)
		}
		log.Println(fmt.Sprintf("Using SCA resolver: %s %v", scaResolver, args))
		cmd := exec.Command(scaResolver, args...)
		scaDeltaScanEnabled, _ := wrappers.GetSpecificFeatureFlag(featureFlagsWrapper, wrappers.ScaDeltaScanEnabled)
		if scaDeltaScanEnabled.Status {
			accessToken, err := wrappers.GetAccessToken()
			if err != nil {
				return err
			}
			if accessToken != "" {
				logger.PrintIfVerbose("Setting authorization token for SCA Delta Scan")
				cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%s", scaResolverCxOneAuthToken, accessToken))
			}
		}
		out, err := cmd.Output()
		logger.PrintIfVerbose(string(out))
		if err != nil {
			return errors.Errorf("%s", err)
		}
	}
	return nil
}

func addScaResults(zipWriter *zip.Writer) error {
	logger.PrintIfVerbose("Included SCA Results: " + ".cxsca-results.json")
	dat, err := ioutil.ReadFile(scaResolverResultsFile)
	scaResultsFile := strings.TrimSuffix(scaResolverResultsFile, ".json")
	_ = os.Remove(scaResolverResultsFile)
	if err != nil {
		return err
	}
	removeErr := os.Remove(scaResultsFile)
	if removeErr != nil {
		log.Printf("Failed to remove file %s: %v", scaResultsFile, removeErr)
	} else {
		log.Printf("Successfully removed file %s", scaResultsFile)
	}
	f, err := zipWriter.Create(".cxsca-results.json")
	if err != nil {
		return err
	}
	_, err = f.Write(dat)
	if err != nil {
		return err
	}
	return nil
}

// getUploadURLFromSource prepares the scan source (SBOM file, zip or directory), applies filters,
// runs the SCA/container resolvers when needed, compresses the result and uploads it.
// Its length and cyclomatic complexity predate the default include filter changes.
//
//nolint:gocyclo,funlen
func getUploadURLFromSource(
	cmd *cobra.Command,
	uploadsWrapper wrappers.UploadsWrapper,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	defaultIncludeFilters []string,
) (url, zipFilePath string, err error) {
	var preSignedURL string

	sourceDirFilter, _ := cmd.Flags().GetString(commonParams.SourceDirFilterFlag)
	userIncludeFilter, _ := cmd.Flags().GetString(commonParams.IncludeFilterFlag)
	projectName, _ := cmd.Flags().GetString(commonParams.ProjectName)
	containerScanTriggered := strings.Contains(actualScanTypes, commonParams.ContainersType)
	containerImagesFlag, _ := cmd.Flags().GetString(commonParams.ContainerImagesFlag)
	containerResolveLocally, _ := cmd.Flags().GetBool(commonParams.ContainerResolveLocallyFlag)
	scaResolverPath, _ := cmd.Flags().GetString(commonParams.ScaResolverFlag)
	skipDefaultFilter, _ := cmd.Flags().GetBool(commonParams.SkipDefaultFilterFlag)

	scaResolverParams, scaResolver := getScaResolverFlags(cmd)
	isSbom, _ := cmd.PersistentFlags().GetBool(commonParams.SbomFlag)
	isGitIgnoreFilter, _ := cmd.Flags().GetBool(commonParams.GitIgnoreFileFilterFlag)
	if !isGitIgnoreFilter && utils.GetOptionalParam("use-gitignore") == "true" {
		isGitIgnoreFilter = true
	}
	excludeGitFolder, _ := cmd.Flags().GetBool(commonParams.ExcludeGitFolderFlag)
	if !excludeGitFolder && utils.GetOptionalParam(commonParams.ExcludeGitFolderFlag) == "true" {
		excludeGitFolder = true
	}

	// Build the Ant-style matcher from --file-filter-ext patterns.
	// Construction errors are surfaced immediately so the user gets clear
	// feedback (e.g. if they accidentally used a "!" negation prefix).
	antPatterns, _ := cmd.Flags().GetStringSlice(commonParams.AntFilterFlag)
	antMatcher, antErr := filtering.NewAntMatcher(antPatterns)
	if antErr != nil {
		return "", "", errors.Wrapf(antErr, failedCreating)
	}

	var directoryPath string
	if isSbom {
		sbomFile, _ := cmd.Flags().GetString(commonParams.SourcesFlag)
		isValid, err := isValidJSONOrXML(sbomFile)
		if err != nil {
			return "", "", errors.Wrapf(err, "%s: Input in bad format", failedCreating)
		}
		if !isValid {
			return "", "", errors.Wrapf(err, "%s: Input in bad format", failedCreating)
		}
		zipFilePath, err = util.CompressFile(sbomFile, "sbomFileCompress", directoryCreationPrefix)
		if err != nil {
			return "", "", errors.Wrapf(err, "%s: Input in bad format", failedCreating)
		}
	} else {
		zipFilePath, directoryPath, err = definePathForZipFileOrDirectory(cmd)
		if isGitIgnoreFilter {
			gitIgnoreFilter, err := getGitignorePatterns(directoryPath, zipFilePath)
			if err != nil {
				return "", "", err
			}

			if len(gitIgnoreFilter) > 0 {
				if sourceDirFilter == "" {
					sourceDirFilter = gitIgnoreFilter[0]
					for i := 1; i < len(gitIgnoreFilter); i++ {
						if !strings.Contains(sourceDirFilter, gitIgnoreFilter[i]) {
							sourceDirFilter += "," + gitIgnoreFilter[i]
						}
					}
				} else {
					for _, pattern := range gitIgnoreFilter {
						if !strings.Contains(sourceDirFilter, pattern) {
							sourceDirFilter += "," + pattern
						}
					}
				}
			}
		}
	}

	if zipFilePath != "" && scaResolverPath != "" {
		return "", "", errors.New("Scanning Zip files is not supported by ScaResolver.Please use non-zip source")
	}
	if err != nil {
		return "", "", errors.Wrapf(err, "%s: Input in bad format", failedCreating)
	}

	var errorUnzippingFile error
	userProvidedZip := len(zipFilePath) > 0

	// containerScanTriggered must stay in this condition: without it, a container scan
	// run with --containers-local-resolution and --skip-default-filter (and no
	// --file-filter/--file-include) would never unzip the zip source, so local container
	// resolution would never run. Keeping it here ensures the zip is still unzipped in that case.
	unzip := ((sourceDirFilter != "" || userIncludeFilter != "" || len(antPatterns) > 0) || containerScanTriggered || !skipDefaultFilter) && userProvidedZip
	if unzip {
		directoryPath, errorUnzippingFile = UnzipFile(zipFilePath)
		if errorUnzippingFile != nil {
			return "", "", errorUnzippingFile
		}
	}

	if directoryPath != "" {
		var dirPathErr error

		// Compute SBOM exclusions before zipping so the generated SBOM file is not
		// bundled into the upload even if it lands inside the project directory.
		// The default cx-sbom.json is always excluded as a safety net even when
		// --sbom-first is not passed, because the SCA Resolver may still write it.
		sbomFirst, sbomOutputPath, sbomOutputName := parseSbomResolverArgs(scaResolverParams)
		if err := validateSbomOutputPath(sbomOutputPath); err != nil {
			return "", "", err
		}
		sbomAbsoluteExcludes = computeSbomExclusions(directoryPath, sbomOutputPath, sbomOutputName)
		logger.PrintIfVerbose(fmt.Sprintf("SBOM exclusion paths: %v", sbomAbsoluteExcludes))

		var expectedSbomPath string
		if sbomFirst {
			absDirPath, absErr := filepath.Abs(directoryPath)
			if absErr != nil {
				absDirPath = directoryPath
			}
			expectedSbomDir := sbomOutputPath
			if expectedSbomDir == "" {
				expectedSbomDir = absDirPath
			} else if !filepath.IsAbs(expectedSbomDir) {
				expectedSbomDir = filepath.Join(absDirPath, expectedSbomDir)
			}
			expectedSbomPath = filepath.Clean(filepath.Join(expectedSbomDir, sbomOutputName))
			logger.PrintIfVerbose(fmt.Sprintf("SBOM will be generated and saved to: %s", expectedSbomPath))
		}

		// execute scaResolver only in sca type of scans
		if strings.Contains(actualScanTypes, commonParams.ScaType) {
			scaErr := runScaResolver(directoryPath, scaResolver, scaResolverParams, projectName, featureFlagsWrapper)
			if scaErr != nil {
				if unzip {
					_ = cleanTempUnzipDirectory(directoryPath)
				}
				return "", "", errors.Wrapf(scaErr, "ScaResolver error")
			}
		}

		if sbomFirst {
			if _, statErr := os.Stat(expectedSbomPath); statErr == nil {
				logger.Print(fmt.Sprintf("SBOM generated and saved to: %s", expectedSbomPath))
			} else {
				logger.PrintIfVerbose(fmt.Sprintf("SBOM file not found at expected path after resolver ran: %s", expectedSbomPath))
			}
		}

		// --no-scan: the SBOM has already been produced locally by the resolver above.
		// Skip source compression and upload entirely. No scan will be submitted, so zipping
		// and uploading the source would be wasted work and would needlessly send source code
		// to the server. We still clean up any temporary unzip directory.
		if noScan, _ := cmd.Flags().GetBool(commonParams.NoScanFlag); noScan {
			logger.PrintIfVerbose("--no-scan set: skipping source compression and upload.")
			if unzip {
				if cleanupErr := cleanTempUnzipDirectory(directoryPath); cleanupErr != nil {
					return "", "", cleanupErr
				}
			}
			return "", "", nil
		}

		if containerScanTriggered && containerResolveLocally {
			containerResolverError := runContainerResolver(cmd, directoryPath, containerImagesFlag, containerResolveLocally)
			if containerResolverError != nil {
				if unzip {
					_ = cleanTempUnzipDirectory(directoryPath)
				}
				// Clean up .checkmarx/containers directory on container scan error
				_ = cleanCheckmarxContainersDirectory(directoryPath)
				return "", "", containerResolverError
			}
		}

		if isSingleContainerScanTriggered() && containerResolveLocally {
			logger.PrintIfVerbose("Single container scan triggered: compressing only the container resolution file")
			containerResolutionFilePath := filepath.Join(directoryPath, ".checkmarx", "containers", containerResolutionFileName)
			zipFilePath, dirPathErr = util.CompressFile(containerResolutionFilePath, containerResolutionFileName, directoryCreationPrefix)

			// Clean up .checkmarx/containers directory after successful container scan compression
			if dirPathErr == nil {
				_ = cleanCheckmarxContainersDirectory(directoryPath)
			}
		} else {
			if !isSbom {
				// True only if contributors.csv/metadata.json were just generated successfully without error.
				includeGeneratedCsvJson := false
				if !userProvidedZip {
					httpClient := wrappers.GetClient(privacyDetectionTimeout)
					isPrivate := detectRepositoryPrivacy(directoryPath, httpClient)
					if genErr := GenerateAndWrite(directoryPath, isPrivate); genErr != nil {
						logger.PrintIfVerbose("Skipping contributors.csv/metadata.json generation: " + genErr.Error())
					} else {
						includeGeneratedCsvJson = true
					}
				}
				zipFilePath, dirPathErr = compressFolder(directoryPath, sourceDirFilter, userIncludeFilter, scaResolver, antMatcher,
					skipDefaultFilter, includeGeneratedCsvJson, excludeGitFolder, defaultIncludeFilters)

				// Clean up generated contributors files after successful zip creation
				if dirPathErr == nil && includeGeneratedCsvJson {
					cleanGeneratedContributorsFiles(directoryPath)
				}
			}

			// Clean up .checkmarx/containers directory after successful mixed scan (including containers) compression
			if dirPathErr == nil && containerScanTriggered && containerResolveLocally {
				_ = cleanCheckmarxContainersDirectory(directoryPath)
			}
		}
		if dirPathErr != nil {
			// Clean up .checkmarx/containers directory on compression error if container scan was involved
			if containerScanTriggered && containerResolveLocally {
				_ = cleanCheckmarxContainersDirectory(directoryPath)
			}
			return "", "", dirPathErr
		}

		if unzip {
			dirRemovalErr := cleanTempUnzipDirectory(directoryPath)
			if dirRemovalErr != nil {
				return "", "", dirRemovalErr
			}
		}
	}

	if zipFilePath != "" && !isSbom {
		return uploadZip(uploadsWrapper, zipFilePath, unzip, userProvidedZip, featureFlagsWrapper)
	} else if zipFilePath != "" && isSbom {
		return uploadZip(uploadsWrapper, zipFilePath, unzip, false, featureFlagsWrapper)
	}
	return preSignedURL, zipFilePath, nil
}

// cleanCheckmarxContainersDirectory removes only the .checkmarx/containers directory after container scan completion.
// Container-security scan-type related function.
// This function performs cleanup of temporary container scan artifacts.
func cleanCheckmarxContainersDirectory(directoryPath string) error {
	containersPath := filepath.Join(directoryPath, ".checkmarx", "containers")
	if _, err := os.Stat(containersPath); os.IsNotExist(err) {
		logger.PrintIfVerbose("No .checkmarx/containers directory found to clean up")
		return nil
	}

	logger.PrintIfVerbose("Cleaning up .checkmarx/containers directory after container scan")
	err := os.RemoveAll(containersPath)
	if err != nil {
		logger.PrintIfVerbose(fmt.Sprintf("Warning: Failed to clean up .checkmarx/containers directory: %s", err.Error()))
		return errors.Wrapf(err, "Failed to clean up .checkmarx/containers directory")
	}
	logger.PrintIfVerbose("Successfully cleaned up .checkmarx/containers directory")
	return nil
}

// runContainerResolver executes the container resolver to analyze container images locally.
// Container-security scan-type related function.
// This function processes and normalizes container image inputs before passing them to the resolver.
func runContainerResolver(cmd *cobra.Command, directoryPath, containerImageFlag string, containerResolveLocally bool) error {
	debug, _ := cmd.Flags().GetBool(commonParams.DebugFlag)
	var containerImagesList []string

	if containerImageFlag != "" {
		rawImagesList := strings.Split(strings.TrimSpace(containerImageFlag), ",")

		// Normalize input: trim spaces and quotes from each image name
		for _, img := range rawImagesList {
			img = strings.TrimSpace(img)
			img = strings.Trim(img, "'\"")
			if img != "" {
				containerImagesList = append(containerImagesList, img)
			}
		}

		logger.PrintIfVerbose(fmt.Sprintf("User input container images identified: %v", strings.Join(containerImagesList, ", ")))

		// Pass images as-is to syft - it needs the prefixes to determine the image source
		// Examples: "oci-dir:my-alpine-image", "docker:nginx:latest", "file:alpine.tar"
		logger.PrintIfVerbose(fmt.Sprintf("Container images will be passed to syft: %v", strings.Join(containerImagesList, ", ")))
	}
	if containerResolveLocally || len(containerImagesList) > 0 {
		containerResolverErr := containerResolver.Resolve(directoryPath, directoryPath, containerImagesList, debug)
		if containerResolverErr != nil {
			return containerResolverErr
		}
		// Resolve returns nil even when individual images could not be analyzed, so the
		// resolution file has to be inspected before the scan is allowed to continue.
		return reportUnresolvedContainerImages(directoryPath)
	}
	return nil
}

// reportUnresolvedContainerImages surfaces the images the resolver could not analyze.
//
// The resolver records an unresolvable image as a "Failed" entry and still returns nil, so without
// this check the CLI uploads a resolution file carrying no package data and the scan completes with
// 0 findings - byte for byte indistinguishable from a genuinely clean scan, with exit code 0
// (AST-165915).
//
// Images named explicitly through --container-images are treated as an error: the user asked for
// those by name, so failing to scan one has to fail the pipeline. Images merely discovered inside
// the scanned sources only warn, which preserves the deliberate warn-rather-than-fail behaviour
// chosen in AST-146648 for private images the CLI cannot reach.
func reportUnresolvedContainerImages(directoryPath string) error {
	resolutionFilePath := filepath.Join(directoryPath, ".checkmarx", "containers", containerResolutionFileName)

	content, err := os.ReadFile(resolutionFilePath)
	if err != nil {
		// Nothing was resolved, so there is nothing to report here. Any real failure of the
		// resolution step itself was already returned by Resolve.
		logger.PrintIfVerbose(fmt.Sprintf("Could not read container resolution file %s: %s", resolutionFilePath, err.Error()))
		return nil
	}

	// Decoded with the producer's own type, so the CLI cannot drift from the format the
	// resolver writes.
	var entries []syftExtractor.ContainerResolution
	if unmarshalErr := json.Unmarshal(content, &entries); unmarshalErr != nil {
		logger.PrintIfVerbose(fmt.Sprintf("Could not parse container resolution file %s: %s", resolutionFilePath, unmarshalErr.Error()))
		return nil
	}

	var requested, discovered []string
	for i := range entries {
		image := entries[i].ContainerImage
		if !strings.EqualFold(image.Status, containerResolutionStatusFailed) {
			continue
		}

		description := fmt.Sprintf("  %s - %s", containerImageDisplayName(image.ImageName, image.ImageTag), containerImageFailureReason(image.ScanError))
		if isUserRequestedContainerImage(&entries[i]) {
			requested = append(requested, description)
		} else {
			discovered = append(discovered, description)
		}
	}

	if len(discovered) > 0 {
		logger.Print(fmt.Sprintf("WARNING: %s discovered in the scanned sources could not be resolved and %s NOT scanned:\n%s",
			containerImageCount(len(discovered)), wasOrWere(len(discovered)), strings.Join(discovered, "\n")))
	}

	if len(requested) > 0 {
		return errors.Errorf("%s could not be resolved and %s NOT scanned:\n%s",
			containerImageCount(len(requested)), wasOrWere(len(requested)), strings.Join(requested, "\n"))
	}

	return nil
}

// isUserRequestedContainerImage reports whether the image was named explicitly through
// --container-images. An image can be reached from several locations at once, so a single
// UserInput origin is enough to treat it as explicitly requested.
func isUserRequestedContainerImage(entry *syftExtractor.ContainerResolution) bool {
	for _, location := range entry.ContainerImage.ImageLocations {
		if strings.EqualFold(location.Origin, types.UserInput) {
			return true
		}
	}
	return false
}

func containerImageDisplayName(name, tag string) string {
	if tag == "" {
		return name
	}
	return name + ":" + tag
}

func containerImageFailureReason(scanError string) string {
	if scanError == "" {
		return "the image could not be resolved"
	}
	return scanError
}

func containerImageCount(count int) string {
	if count == 1 {
		return "1 container image"
	}
	return fmt.Sprintf("%d container images", count)
}

func wasOrWere(count int) string {
	if count == 1 {
		return "was"
	}
	return "were"
}

func uploadZip(uploadsWrapper wrappers.UploadsWrapper, zipFilePath string, unzip, userProvidedZip bool, featureFlagsWrapper wrappers.FeatureFlagsWrapper) (
	url, zipPath string,
	err error,
) {
	var zipFilePathErr error
	// Send a request to uploads service
	var preSignedURL *string

	fileInfo, err := os.Stat(zipFilePath)
	if err != nil {
		return "", zipFilePath, errors.Wrapf(err, "Failed to check the size - %s", zipFilePath)
	}
	logger.PrintIfVerbose(fmt.Sprintf("Zip size before upload:  %.2fMB\n", float64(fileInfo.Size())/mbBytes))

	if fileInfo.Size() > MaxSizeBytes {
		logger.PrintIfVerbose("Uploading source code in multiple parts.")
		preSignedURL, zipFilePathErr = uploadsWrapper.UploadFileInMultipart(zipFilePath, featureFlagsWrapper)
	} else {
		preSignedURL, zipFilePathErr = uploadsWrapper.UploadFile(zipFilePath, featureFlagsWrapper)
	}
	if zipFilePathErr != nil {
		if unzip || !userProvidedZip {
			return "", zipFilePath, errors.Wrapf(zipFilePathErr, "%s: Failed to upload sources file\n", failedCreating)
		}
		return "", "", errors.Wrapf(zipFilePathErr, "%s: Failed to upload sources file\n", failedCreating)
	}
	if unzip || !userProvidedZip {
		return *preSignedURL, zipFilePath, zipFilePathErr
	}
	return *preSignedURL, "", zipFilePathErr
}

func getScaResolverFlags(cmd *cobra.Command) (scaResolverParams, scaResolver string) {
	scaResolverParams, dirPathErr := cmd.Flags().GetString(commonParams.ScaResolverParamsFlag)
	if dirPathErr != nil {
		scaResolverParams = ""
	}
	scaResolver, dirPathErr = cmd.Flags().GetString(commonParams.ScaResolverFlag)
	if dirPathErr != nil {
		scaResolver = ""
		scaResolverParams = ""
	}
	logger.PrintfIfVerbose("Sca-Resolver params:: %v", scaResolverParams)
	return scaResolverParams, scaResolver
}

func UnzipFile(f string) (string, error) {
	tempDir := filepath.Join(os.TempDir(), "cx-unzipped-temp-dir-") + uuid.New().String() + string(os.PathSeparator)

	err := os.Mkdir(tempDir, directoryPermission)
	if err != nil {
		return "", errors.Errorf("%s %s", errorUnzippingFile, err.Error())
	}

	archive, err := zip.OpenReader(f)
	if err != nil {
		return "", errors.Errorf("%s %s", errorUnzippingFile, err.Error())
	}
	defer func() {
		_ = archive.Close()
	}()
	for _, f := range archive.File {
		filePath := filepath.Join(tempDir, f.Name)
		logger.PrintIfVerbose("unzipping file " + filePath + "...")

		if !strings.HasPrefix(filePath, filepath.Clean(tempDir)+string(os.PathSeparator)) {
			return "", errors.New("invalid file path " + filePath)
		}
		if f.FileInfo().IsDir() {
			logger.PrintIfVerbose("creating directory...")
			err = os.MkdirAll(filePath, os.ModePerm)
			if err != nil {
				return "", errors.Errorf("%s %s", errorUnzippingFile, err.Error())
			}
			continue
		}

		if err = os.MkdirAll(filepath.Dir(filePath), os.ModePerm); err != nil {
			return "", errors.Errorf("%s %s", errorUnzippingFile, err.Error())
		}

		dstFile, err := os.OpenFile(filePath, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, f.Mode())
		if err != nil {
			return "", errors.Errorf("%s %s", errorUnzippingFile, err.Error())
		}

		fileInArchive, err := f.Open()
		if err != nil {
			return "", errors.Errorf("%s %s", errorUnzippingFile, err.Error())
		}

		if _, err = io.Copy(dstFile, fileInArchive); err != nil {
			return "", errors.Errorf("%s %s", errorUnzippingFile, err.Error())
		}

		err = dstFile.Close()
		if err != nil {
			return "", errors.Errorf("%s %s", errorUnzippingFile, err.Error())
		}
		err = fileInArchive.Close()
		if err != nil {
			return "", errors.Errorf("%s %s", errorUnzippingFile, err.Error())
		}
	}

	return tempDir, nil
}

func definePathForZipFileOrDirectory(cmd *cobra.Command) (zipFile, sourceDir string, err error) {
	source, _ := cmd.Flags().GetString(commonParams.SourcesFlag)
	sourceTrimmed := strings.TrimSpace(source)

	info, statErr := os.Stat(sourceTrimmed)
	if !os.IsNotExist(statErr) {
		if filepath.Ext(sourceTrimmed) == constants.ZipExtension {
			zipFile = sourceTrimmed
		} else if info != nil && info.IsDir() {
			sourceDir = filepath.ToSlash(sourceTrimmed)
			if !strings.HasSuffix(sourceDir, "/") {
				sourceDir += "/"
			}
		} else {
			msg := fmt.Sprintf("Sources input has bad format: %v", sourceTrimmed)
			err = errors.New(msg)
		}
	} else {
		msg := fmt.Sprintf("Sources input has bad format: %v", sourceTrimmed)
		err = errors.New(msg)
	}

	return zipFile, sourceDir, err
}

// enforceLocalResolutionForTarFiles checks if any container image is a tar file or oci-dir
// and enforces local resolution by setting the --containers-local-resolution flag.
// Container-security scan-type related function.
func enforceLocalResolutionForTarFiles(cmd *cobra.Command) error {
	containerImagesFlag, _ := cmd.Flags().GetString(commonParams.ContainerImagesFlag)

	// If no container images specified, nothing to check
	if containerImagesFlag == "" {
		return nil
	}

	// Check if --containers-local-resolution is already set
	containerResolveLocally, _ := cmd.Flags().GetBool(commonParams.ContainerResolveLocallyFlag)

	// If already set to true, we're good
	if containerResolveLocally {
		return nil
	}

	// Parse container images list
	containerImagesList := strings.Split(strings.TrimSpace(containerImagesFlag), ",")
	needsLocalResolution := false

	for _, containerImageName := range containerImagesList {
		// Normalize input: trim spaces and quotes
		containerImageName = strings.TrimSpace(containerImageName)
		containerImageName = strings.Trim(containerImageName, "'\"")

		// Skip empty entries
		if containerImageName == "" {
			continue
		}

		// Check if this is a tar file by checking if it contains a tar file reference
		if isTarFileReference(containerImageName) {
			needsLocalResolution = true
			break
		}

		// Check if this is an oci-dir reference - these also require local resolution
		if strings.HasPrefix(containerImageName, ociDirPrefix) {
			needsLocalResolution = true
			break
		}
	}

	// If at least one tar file or oci-dir is found, enforce local resolution
	if needsLocalResolution {
		logger.PrintIfVerbose("Detected tar file(s) or oci-dir in --container-images flag")
		fmt.Println("Warning: Tar file(s) or oci-dir detected in --container-images. Automatically enabling --containers-local-resolution flag.")

		// Set the flag to true
		err := cmd.Flags().Set(commonParams.ContainerResolveLocallyFlag, "true")
		if err != nil {
			return errors.Wrapf(err, "Failed to set --containers-local-resolution flag")
		}
	}

	return nil
}

// isTarFileReference checks if a container image reference points to a tar file.
// Handles both Unix and Windows paths (e.g., C:\path\file.tar).
func isTarFileReference(imageRef string) bool {
	knownPrefixes := []string{dockerArchivePrefix, ociArchivePrefix, filePrefix, ociDirPrefix}

	actualRef := strings.Trim(imageRef, "'\"")
	for _, prefix := range knownPrefixes {
		if strings.HasPrefix(actualRef, prefix) {
			actualRef = strings.TrimPrefix(actualRef, prefix)
			actualRef = strings.Trim(actualRef, "'\"")
			break
		}
	}

	lowerRef := strings.ToLower(actualRef)
	if strings.HasSuffix(lowerRef, ".tar") {
		return true
	}

	if isWindowsAbsolutePath(actualRef) {
		return strings.Contains(lowerRef, ".tar")
	}

	if strings.Contains(actualRef, ":") {
		parts := strings.Split(actualRef, ":")
		if len(parts) >= 2 && strings.HasSuffix(strings.ToLower(parts[0]), ".tar") {
			return false
		}
	}

	return false
}

// isWindowsAbsolutePath checks for Windows drive letter paths (e.g., C:\, D:/).
func isWindowsAbsolutePath(path string) bool {
	if len(path) < minWindowsPathLength {
		return false
	}
	firstChar := path[0]
	isLetter := (firstChar >= 'A' && firstChar <= 'Z') || (firstChar >= 'a' && firstChar <= 'z')
	return isLetter && path[1] == ':' && (path[2] == '\\' || path[2] == '/')
}

func runCreateScanCommand(
	scansWrapper wrappers.ScansWrapper,
	exportWrapper wrappers.ExportWrapper,
	resultsPdfReportsWrapper wrappers.ResultsPdfWrapper,
	resultsJSONReportsWrapper wrappers.ResultsJSONWrapper,
	uploadsWrapper wrappers.UploadsWrapper,
	resultsWrapper wrappers.ResultsWrapper,
	projectsWrapper wrappers.ProjectsWrapper,
	groupsWrapper wrappers.GroupsWrapper,
	risksOverviewWrapper wrappers.RisksOverviewWrapper,
	scsScanOverviewWrapper wrappers.ScanOverviewWrapper,
	scanSummaryWrapper wrappers.ScanSummaryWrapper,
	jwtWrapper wrappers.JWTWrapper,
	policyWrapper wrappers.PolicyWrapper,
	accessManagementWrapper wrappers.AccessManagementWrapper,
	applicationsWrapper wrappers.ApplicationsWrapper,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	tenantWrapper wrappers.TenantConfigurationWrapper,
) func(cmd *cobra.Command, args []string) error {
	return func(cmd *cobra.Command, args []string) error {
		err := validateScanTypes(cmd, jwtWrapper, featureFlagsWrapper)
		if err != nil {
			return err
		}

		noScan, _ := cmd.Flags().GetBool(commonParams.NoScanFlag)
		if noScan {
			scaResolverParams, _ := cmd.Flags().GetString(commonParams.ScaResolverParamsFlag)
			sbomFirst, _, _ := parseSbomResolverArgs(scaResolverParams)
			if !sbomFirst {
				logger.PrintIfVerbose("--no-scan flag was passed without --sbom-first: No SBOM was generated and the CxOne scan was skipped. " +
					"Submit --sbom-first under --sca-resolver-params to generate an SBOM.")
				return errors.Errorf("--no-scan flag was passed without --sbom-first: No SBOM was generated and the CxOne scan was skipped. " +
					"Submit --sbom-first under --sca-resolver-params to generate an SBOM.")
			}
		}

		err = validateCreateScanFlags(cmd)
		if err != nil {
			return err
		}
		// Check if tar files are used in --container-images and enforce local resolution
		err = enforceLocalResolutionForTarFiles(cmd)
		if err != nil {
			return err
		}

		// For --no-scan (with --sbom-first), only the local SBOM generation is required.
		// Build the scan handler directly instead of calling createScanModel so that no
		// empty project is created on the server before we skip the scan submission.
		// This is handled before the policy/timeout/threshold checks below, since none of
		// those apply when the scan is not submitted (and it avoids an unnecessary policy
		// permission API call for the no-scan case).
		if noScan {
			// No project is created for --no-scan, so only the tenant-level settings apply.
			defaultIncludeFilters := getScanDefaultIncludeFilters(cmd, tenantWrapper, projectsWrapper, "")
			_, zipFilePath, handlerErr := setupScanHandler(cmd, uploadsWrapper, featureFlagsWrapper, defaultIncludeFilters)
			defer cleanUpTempZip(zipFilePath)
			if handlerErr != nil {
				return errors.Errorf("%s", handlerErr)
			}
			logger.Print("--no-scan set: skipping scan submission.")
			return nil
		}

		ignorePolicy, _ := cmd.Flags().GetBool(commonParams.IgnorePolicyFlag)

		// Check if the user has permission to override policy management if --ignore-policy is set
		ignorePolicyFlagOmit := false
		if ignorePolicy {
			overridePolicyManagementPer, err := hasOverridePolicyManagementPermission(jwtWrapper)
			if err != nil {
				return err
			}
			if !overridePolicyManagementPer {
				ignorePolicyFlagOmit = true
				ignorePolicy = false
			}
		}
		timeoutMinutes, _ := cmd.Flags().GetInt(commonParams.ScanTimeoutFlag)
		if timeoutMinutes < 0 {
			return errors.Errorf("--%s should be equal or higher than 0", commonParams.ScanTimeoutFlag)
		}
		threshold, _ := cmd.Flags().GetString(commonParams.Threshold)
		thresholdMap := parseThreshold(threshold)
		err = validateThresholds(thresholdMap)
		if err != nil {
			return err
		}
		scanModel, zipFilePath, err := createScanModel(
			cmd,
			uploadsWrapper,
			projectsWrapper,
			groupsWrapper,
			scansWrapper,
			accessManagementWrapper,
			applicationsWrapper,
			featureFlagsWrapper,
			jwtWrapper,
			tenantWrapper,
		)

		defer cleanUpTempZip(zipFilePath)
		if err != nil {
			return errors.Errorf("%s", err)
		}

		scanResponseModel, errorModel, err := scansWrapper.Create(scanModel)
		if err != nil {
			return errors.Wrapf(err, "%s", failedCreating)
		}
		// Checking the response
		if errorModel != nil {
			return errors.Errorf(services.ErrorCodeFormat, failedCreating, errorModel.Code, errorModel.Message)
		} else if scanResponseModel != nil {
			scanResponseModel = enrichScanResponseModel(cmd, scanResponseModel)
			err = printByScanInfoFormat(cmd, toScanView(scanResponseModel))
			if err != nil {
				scanInfoFormat, _ := cmd.Flags().GetString(commonParams.ScanInfoFormatFlag)
				return errors.Errorf(
					"Scan %s was created successfully and is currently running. "+
						"However, scan info won't be returned because the specified format %q is not supported. "+
						"Supported formats: list, table, json.",
					scanResponseModel.ID, scanInfoFormat)
			}
		}
		// Wait until the scan is done: Queued, Running
		AsyncFlag, _ := cmd.Flags().GetBool(commonParams.AsyncFlag)
		policyResponseModel := &wrappers.PolicyResponseModel{}
		if !AsyncFlag {
			waitDelay, _ := cmd.Flags().GetInt(commonParams.WaitDelayFlag)
			err = handleWait(
				cmd,
				scanResponseModel,
				waitDelay,
				timeoutMinutes,
				scansWrapper,
				exportWrapper,
				resultsPdfReportsWrapper,
				resultsJSONReportsWrapper,
				resultsWrapper,
				risksOverviewWrapper,
				scsScanOverviewWrapper,
				scanSummaryWrapper,
				featureFlagsWrapper,
				ignorePolicyFlagOmit)
			if err != nil {
				return err
			}

			agent, _ := cmd.Flags().GetString(commonParams.AgentFlag)
			policyTimeout, _ := cmd.Flags().GetInt(commonParams.PolicyTimeoutFlag)
			policyResponseModel, err = services.HandlePolicyEvaluation(cmd, policyWrapper, scanResponseModel, ignorePolicy, agent, waitDelay, policyTimeout)
			if err != nil {
				return err
			}

			results, reportErr := createReportsAfterScan(cmd, scanResponseModel.ID, scansWrapper, exportWrapper, resultsPdfReportsWrapper, resultsJSONReportsWrapper,
				resultsWrapper, risksOverviewWrapper, scsScanOverviewWrapper, scanSummaryWrapper, policyResponseModel, featureFlagsWrapper, ignorePolicyFlagOmit)
			if reportErr != nil {
				return reportErr
			}

			err = applyThreshold(cmd, scanResponseModel, thresholdMap, risksOverviewWrapper, results, featureFlagsWrapper)

			if err != nil {
				return err
			}
		} else {
			_, err = createReportsAfterScan(cmd, scanResponseModel.ID, scansWrapper, exportWrapper, resultsPdfReportsWrapper, resultsJSONReportsWrapper, resultsWrapper,
				risksOverviewWrapper, scsScanOverviewWrapper, scanSummaryWrapper, nil, featureFlagsWrapper, ignorePolicyFlagOmit)
			if err != nil {
				return err
			}
		}

		// verify break build from policy
		if policyResponseModel != nil && len(policyResponseModel.Policies) > 0 && policyResponseModel.BreakBuild {
			logger.PrintIfVerbose("Breaking the build due to policy violation")
			return errors.Errorf("Policy Violation - Break Build Enabled. To bypass the policy evaluation and continue with the build, you can use the `--ignore-policy` flag.")
		}
		return nil
	}
}

func enrichScanResponseModel(
	cmd *cobra.Command, scanResponseModel *wrappers.ScanResponseModel,
) *wrappers.ScanResponseModel {
	scanResponseModel.ProjectName, _ = cmd.Flags().GetString(commonParams.ProjectName)
	incrementalSast, _ := cmd.Flags().GetBool(commonParams.IncrementalSast)
	scanResponseModel.SastIncremental = strconv.FormatBool(incrementalSast)
	timeoutVal, _ := cmd.Flags().GetInt(commonParams.ScanTimeoutFlag)
	scanResponseModel.Timeout = strconv.Itoa(timeoutVal)
	return scanResponseModel
}

func createScanModel(
	cmd *cobra.Command,
	uploadsWrapper wrappers.UploadsWrapper,
	projectsWrapper wrappers.ProjectsWrapper,
	groupsWrapper wrappers.GroupsWrapper,
	scansWrapper wrappers.ScansWrapper,
	accessManagementWrapper wrappers.AccessManagementWrapper,
	applicationsWrapper wrappers.ApplicationsWrapper,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	jwtWrapper wrappers.JWTWrapper,
	tenantWrapper wrappers.TenantConfigurationWrapper,
) (*wrappers.Scan, string, error) {
	var input = []byte("{}")

	// Define type, project and config in scan model
	err := setupScanTypeProjectAndConfig(&input, cmd, projectsWrapper, groupsWrapper, scansWrapper, applicationsWrapper, accessManagementWrapper, featureFlagsWrapper, jwtWrapper, tenantWrapper)
	if err != nil {
		return nil, "", err
	}

	// set tags in scan model
	setupScanTags(&input, cmd)

	scanModel := wrappers.Scan{}
	// Try to parse to a scan model in order to manipulate the request payload
	err = json.Unmarshal(input, &scanModel)

	if err != nil {
		return nil, "", errors.Wrapf(err, "%s: Input in bad format", failedCreating)
	}

	// Set up the scan handler (either git or upload)
	defaultIncludeFilters := getScanDefaultIncludeFilters(cmd, tenantWrapper, projectsWrapper, scanModel.Project.ID)
	scanHandler, zipFilePath, err := setupScanHandler(cmd, uploadsWrapper, featureFlagsWrapper, defaultIncludeFilters)
	if err != nil {
		return nil, zipFilePath, err
	}

	scanModel.Handler, _ = json.Marshal(scanHandler)

	uploadType := getUploadType(cmd)

	if uploadType == "git" {
		log.Printf("\n\nScanning branch %s...\n", viper.GetString(commonParams.BranchKey))
	}

	return &scanModel, zipFilePath, nil
}

func getUploadType(cmd *cobra.Command) string {
	source, _ := cmd.Flags().GetString(commonParams.SourcesFlag)
	sourceTrimmed := strings.TrimSpace(source)

	if util.IsGitURL(sourceTrimmed) {
		return git
	}

	return "upload"
}

// getScanDefaultIncludeFilters resolves the default include filter for a local source; git sources and
// --skip-default-filter never build a filtered zip, so the settings are not fetched for them.
func getScanDefaultIncludeFilters(
	cmd *cobra.Command,
	tenantWrapper wrappers.TenantConfigurationWrapper,
	projectsWrapper wrappers.ProjectsWrapper,
	projectID string,
) []string {
	skipDefaultFilter, _ := cmd.Flags().GetBool(commonParams.SkipDefaultFilterFlag)
	if skipDefaultFilter || getUploadType(cmd) == git {
		return nil
	}
	return resolveDefaultIncludeFilters(tenantWrapper, projectsWrapper, projectID)
}

func setupScanHandler(
	cmd *cobra.Command,
	uploadsWrapper wrappers.UploadsWrapper,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	defaultIncludeFilters []string,
) (
	wrappers.ScanHandler,
	string,
	error,
) {
	zipFilePath := ""
	scanHandler := wrappers.ScanHandler{}
	scanHandler.Branch = strings.TrimSpace(viper.GetString(commonParams.BranchKey))

	uploadType := getUploadType(cmd)

	if uploadType == git {
		source, _ := cmd.Flags().GetString(commonParams.SourcesFlag)
		scanHandler.RepoURL = strings.TrimSpace(source)
	} else {
		var err error
		var uploadURL string
		uploadURL, zipFilePath, err = getUploadURLFromSource(cmd, uploadsWrapper, featureFlagsWrapper, defaultIncludeFilters)
		if err != nil {
			return scanHandler, zipFilePath, err
		}

		scanHandler.UploadURL = uploadURL
	}
	if zipFilePath != "" {
		logger.Print("Temporary zip file path: " + zipFilePath)
	}

	var err error

	// Define SSH credentials if flag --ssh-key is provided
	if cmd.Flags().Changed(commonParams.SSHKeyFlag) {
		sshKeyPath, _ := cmd.Flags().GetString(commonParams.SSHKeyFlag)

		if strings.TrimSpace(sshKeyPath) == "" {
			return scanHandler, "", errors.New("flag needs an argument: --ssh-key")
		}

		source, _ := cmd.Flags().GetString(commonParams.SourcesFlag)
		sourceTrimmed := strings.TrimSpace(source)

		if !util.IsSSHURL(sourceTrimmed) {
			return scanHandler, "", errors.New(invalidSSHSource)
		}

		err = defineSSHCredentials(strings.TrimSpace(sshKeyPath), &scanHandler)
	}

	return scanHandler, zipFilePath, err
}

func defineSSHCredentials(sshKeyPath string, handler *wrappers.ScanHandler) error {
	sshKey, err := util.ReadFileAsString(sshKeyPath)
	if err != nil {
		return err
	}
	viper.Set(commonParams.SSHValue, sshKey)

	credentials := wrappers.GitCredentials{}

	credentials.Type = "ssh"
	credentials.Value = sshKey

	handler.Credentials = credentials

	return nil
}

func handleWait(
	cmd *cobra.Command,
	scanResponseModel *wrappers.ScanResponseModel,
	waitDelay,
	timeoutMinutes int,
	scansWrapper wrappers.ScansWrapper,
	exportWrapper wrappers.ExportWrapper,
	resultsPdfReportsWrapper wrappers.ResultsPdfWrapper,
	resultsJSONReportsWrapper wrappers.ResultsJSONWrapper,
	resultsWrapper wrappers.ResultsWrapper,
	risksOverviewWrapper wrappers.RisksOverviewWrapper,
	scsScanOverviewWrapper wrappers.ScanOverviewWrapper,
	scanSummaryWrapper wrappers.ScanSummaryWrapper,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	ignorePolicyFlagOmit bool,
) error {
	err := waitForScanCompletion(
		scanResponseModel,
		waitDelay,
		timeoutMinutes,
		scansWrapper,
		exportWrapper,
		resultsPdfReportsWrapper,
		resultsJSONReportsWrapper,
		resultsWrapper,
		risksOverviewWrapper,
		scsScanOverviewWrapper,
		scanSummaryWrapper,
		cmd,
		featureFlagsWrapper,
		ignorePolicyFlagOmit)
	if err != nil {
		verboseFlag, _ := cmd.Flags().GetBool(commonParams.DebugFlag)
		if verboseFlag {
			log.Println("Printing workflow logs")
			taskResponseModel, _, _ := scansWrapper.GetWorkflowByID(scanResponseModel.ID)
			_ = printer.Print(cmd.OutOrStdout(), taskResponseModel, printer.FormatList)
		}
		return err
	}
	return nil
}

func createReportsAfterScan(
	cmd *cobra.Command,
	scanID string,
	scansWrapper wrappers.ScansWrapper,
	exportWrapper wrappers.ExportWrapper,
	resultsPdfReportsWrapper wrappers.ResultsPdfWrapper,
	resultsJSONReportsWrapper wrappers.ResultsJSONWrapper,
	resultsWrapper wrappers.ResultsWrapper,
	risksOverviewWrapper wrappers.RisksOverviewWrapper,
	scsScanOverviewWrapper wrappers.ScanOverviewWrapper,
	scanSummaryWrapper wrappers.ScanSummaryWrapper,
	policyResponseModel *wrappers.PolicyResponseModel,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	ignorePolicyFlagOmit bool,
) (*wrappers.ScanResultsCollection, error) {
	// Create the required reports
	targetFile, _ := cmd.Flags().GetString(commonParams.TargetFlag)
	targetPath, _ := cmd.Flags().GetString(commonParams.TargetPathFlag)
	reportFormats, _ := cmd.Flags().GetString(commonParams.TargetFormatFlag)
	formatPdfToEmail, _ := cmd.Flags().GetString(commonParams.ReportFormatPdfToEmailFlag)
	formatPdfOptions, _ := cmd.Flags().GetString(commonParams.ReportFormatPdfOptionsFlag)
	formatSbomOptions, _ := cmd.Flags().GetString(commonParams.ReportSbomFormatFlag)
	agent, _ := cmd.Flags().GetString(commonParams.AgentFlag)
	scaHideDevAndTestDep, _ := cmd.Flags().GetBool(commonParams.ScaHideDevAndTestDepFlag)

	resultsParams, err := getFilters(cmd)
	if err != nil {
		return nil, err
	}

	if scaHideDevAndTestDep {
		resultsParams[ScaExcludeResultTypesParam] = ScaDevAndTestExclusionParam
	}

	if !strings.Contains(reportFormats, printer.FormatSummaryConsole) {
		reportFormats += "," + printer.FormatSummaryConsole
	}
	scan, errorModel, scanErr := scansWrapper.GetByID(scanID)
	if scanErr != nil {
		return nil, errors.Wrapf(scanErr, "%s", failedGetting)
	}
	if errorModel != nil {
		return nil, errors.Errorf("%s: CODE: %d, %s", failedGettingScan, errorModel.Code, errorModel.Message)
	}
	return CreateScanReport(
		resultsWrapper,
		risksOverviewWrapper,
		scsScanOverviewWrapper,
		scanSummaryWrapper,
		exportWrapper,
		policyResponseModel,
		resultsPdfReportsWrapper,
		resultsJSONReportsWrapper,
		scan,
		reportFormats,
		formatPdfToEmail,
		formatPdfOptions,
		formatSbomOptions,
		targetFile,
		targetPath,
		agent,
		resultsParams,
		featureFlagsWrapper,
		ignorePolicyFlagOmit,
	)
}

func applyThreshold(
	cmd *cobra.Command,
	scanResponseModel *wrappers.ScanResponseModel,
	thresholdMap map[string]int,
	risksOverviewWrapper wrappers.RisksOverviewWrapper,
	results *wrappers.ScanResultsCollection,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
) error {
	if len(thresholdMap) == 0 {
		return nil
	}

	sastRedundancy, _ := cmd.Flags().GetBool(commonParams.SastRedundancyFlag)
	params := make(map[string]string)
	if sastRedundancy {
		params[commonParams.SastRedundancyFlag] = ""
	}

	resultsParams, err := getFilters(cmd)
	if err != nil {
		return err
	}
	summaryMap, err := getSummaryThresholdMap(scanResponseModel, risksOverviewWrapper, results, featureFlagsWrapper, resultsParams)

	if err != nil {
		return err
	}

	var errorBuilder strings.Builder
	var messageBuilder strings.Builder
	for key, thresholdLimit := range thresholdMap {
		currentValue := summaryMap[key]
		failed := currentValue >= thresholdLimit
		logMessage := fmt.Sprintf(thresholdLog, key, thresholdLimit, currentValue)
		logger.PrintIfVerbose(logMessage)

		if failed {
			errorBuilder.WriteString(fmt.Sprintf("%s | ", logMessage))
		} else {
			messageBuilder.WriteString(fmt.Sprintf("%s | ", logMessage))
		}
	}

	errorMessage := errorBuilder.String()
	if errorMessage != "" {
		return errors.Errorf(thresholdMsgLog, "Failed", errorMessage)
	}

	successMessage := messageBuilder.String()
	if successMessage != "" {
		log.Printf(thresholdMsgLog, "Success", successMessage)
	}

	return nil
}

func parseThreshold(threshold string) map[string]int {
	if strings.TrimSpace(threshold) == "" {
		return nil
	}
	thresholdMap := make(map[string]int)
	if threshold != "" {
		threshold = strings.ReplaceAll(strings.ReplaceAll(threshold, " ", ""), ",", ";")
		thresholdLimits := strings.Split(strings.ToLower(threshold), ";")
		for _, limits := range thresholdLimits {
			engineName, intLimit, err := parseThresholdLimit(limits)
			if err != nil {
				log.Printf("%s", err)
			} else {
				thresholdMap[engineName] = intLimit
			}
		}
	}

	return thresholdMap
}

func validateThresholds(thresholdMap map[string]int) error {
	var errMsgBuilder strings.Builder

	for engineName, limit := range thresholdMap {
		if limit < 1 {
			errMsgBuilder.WriteString(errors.Errorf("Invalid value for threshold limit %s. Threshold should be greater or equal to 1.\n", engineName).Error())
		}
	}

	errMsg := errMsgBuilder.String()
	if errMsg != "" {
		return errors.New(errMsg)
	}
	return nil
}

func parseThresholdLimit(limit string) (engineName string, intLimit int, err error) {
	parts := strings.Split(limit, "=")
	engineName = strings.Replace(parts[0], commonParams.KicsType, commonParams.IacType, 1)
	if len(parts) <= 1 {
		return engineName, 0, errors.New("Error parsing threshold limit: missing values\n")
	}
	intLimit, err = strconv.Atoi(parts[1])
	if err != nil {
		err = errors.Errorf("%s: Error parsing threshold limit: %v\n", engineName, err)
	}
	return engineName, intLimit, err
}

func getSummaryThresholdMap(
	scan *wrappers.ScanResponseModel,
	risksOverviewWrapper wrappers.RisksOverviewWrapper,
	results *wrappers.ScanResultsCollection,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	resultsParam map[string]string,
) (map[string]int, error) {
	summaryMap := make(map[string]int)

	for _, result := range results.Results {
		if isExploitable(result.State) {
			key := strings.ToLower(fmt.Sprintf("%s-%s", strings.Replace(result.Type, commonParams.KicsType, commonParams.IacType, 1), result.Severity))
			summaryMap[key]++
		}
	}

	if slices.Contains(scan.Engines, commonParams.APISecType) {
		apiSecFilterRisks, err := getFilterResultsForAPISecScanner(risksOverviewWrapper, scan.ID, resultsParam)
		if err != nil {
			return nil, err
		}
		if apiSecFilterRisks != nil && apiSecFilterRisks.SeverityCount != nil {
			summaryMap["api-security-high"] = apiSecFilterRisks.SeverityCount["high"]
			summaryMap["api-security-medium"] = apiSecFilterRisks.SeverityCount["medium"]
			summaryMap["api-security-low"] = apiSecFilterRisks.SeverityCount["low"]

			flagResponse, _ := wrappers.GetSpecificFeatureFlag(featureFlagsWrapper, wrappers.CVSSV3Enabled)
			criticalEnabled := flagResponse.Status
			if criticalEnabled {
				summaryMap["api-security-critical"] = apiSecFilterRisks.SeverityCount["critical"]
			}
		}
	}
	return summaryMap, nil
}

func isExploitable(state string) bool {
	return !strings.EqualFold(state, notExploitable) && !strings.EqualFold(state, ignored)
}

func waitForScanCompletion(
	scanResponseModel *wrappers.ScanResponseModel,
	waitDelay,
	timeoutMinutes int,
	scansWrapper wrappers.ScansWrapper,
	exportWrapper wrappers.ExportWrapper,
	resultsPdfReportsWrapper wrappers.ResultsPdfWrapper,
	resultsJSONReportsWrapper wrappers.ResultsJSONWrapper,
	resultsWrapper wrappers.ResultsWrapper,
	risksOverviewWrapper wrappers.RisksOverviewWrapper,
	scsScanOverviewWrapper wrappers.ScanOverviewWrapper,
	scanSummaryWrapper wrappers.ScanSummaryWrapper,
	cmd *cobra.Command,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	ignorePolicyFlagOmit bool,
) error {
	log.Println("Wait for scan to complete", scanResponseModel.ID, scanResponseModel.Status)
	timeout := time.Now().Add(time.Duration(timeoutMinutes) * time.Minute)
	fixedWait := time.Duration(waitDelay) * time.Second
	i := uint64(0)
	if !cmd.Flags().Changed(commonParams.RetryDelayFlag) {
		viper.Set(commonParams.RetryDelayFlag, commonParams.RetryDelayPollingDefault)
	}
	for {
		variableWait := time.Duration(math.Min(float64(i/uint64(waitDelay)), maxPollingWaitTime)) * time.Second
		waitDuration := fixedWait + variableWait
		logger.PrintfIfVerbose("Sleeping %v before polling", waitDuration)
		time.Sleep(waitDuration)
		running, err := isScanRunning(scansWrapper, exportWrapper, resultsPdfReportsWrapper, resultsJSONReportsWrapper, resultsWrapper,
			risksOverviewWrapper, scsScanOverviewWrapper, scanSummaryWrapper, scanResponseModel.ID, cmd, featureFlagsWrapper, ignorePolicyFlagOmit)
		if err != nil {
			return err
		}
		if !running {
			break
		}
		if timeoutMinutes > 0 && time.Now().After(timeout) {
			log.Println("Canceling scan", scanResponseModel.ID)
			errorModel, err := scansWrapper.Cancel(scanResponseModel.ID)
			if err != nil {
				return errors.Wrapf(err, "%s\n", failedCanceling)
			}
			if errorModel != nil {
				return errors.Errorf(services.ErrorCodeFormat, failedCanceling, errorModel.Code, errorModel.Message)
			}

			return wrappers.NewAstError(exitCodes.MultipleEnginesFailedExitCode, errors.Errorf("Timeout of %d minute(s) for scan reached", timeoutMinutes))
		}
		i++
	}
	return nil
}

func isScanRunning(
	scansWrapper wrappers.ScansWrapper,
	exportWrapper wrappers.ExportWrapper,
	resultsPdfReportsWrapper wrappers.ResultsPdfWrapper,
	resultsJSONReportsWrapper wrappers.ResultsJSONWrapper,
	resultsWrapper wrappers.ResultsWrapper,
	risksOverViewWrapper wrappers.RisksOverviewWrapper,
	scsScanOverviewWrapper wrappers.ScanOverviewWrapper,
	scanSummaryWrapper wrappers.ScanSummaryWrapper,
	scanID string,
	cmd *cobra.Command,
	featureFlagsWrapper wrappers.FeatureFlagsWrapper,
	ignorePolicyFlagOmit bool,
) (bool, error) {
	var scanResponseModel *wrappers.ScanResponseModel
	var errorModel *wrappers.ErrorModel
	var err error
	scanResponseModel, errorModel, err = scansWrapper.GetByID(scanID)
	if err != nil {
		log.Fatal("Cannot source code temp file.", err)
	}
	if errorModel != nil {
		log.Fatalf("%s: CODE: %d, %s", failedGetting, errorModel.Code, errorModel.Message)
	}
	if scanResponseModel == nil {
		return true, nil // Retry if response is unexpectedly nil
	}
	if scanResponseModel.Status == wrappers.ScanRunning || scanResponseModel.Status == wrappers.ScanQueued {
		log.Println("Scan status: ", scanResponseModel.Status)
		return true, nil
	}
	log.Println("Scan Finished with status: ", scanResponseModel.Status)
	if scanResponseModel.Status == wrappers.ScanPartial {
		_ = printer.Print(cmd.OutOrStdout(), scanResponseModel.StatusDetails, printer.FormatList)
		_, reportErr := createReportsAfterScan(
			cmd,
			scanResponseModel.ID,
			scansWrapper,
			exportWrapper,
			resultsPdfReportsWrapper,
			resultsJSONReportsWrapper,
			resultsWrapper,
			risksOverViewWrapper,
			scsScanOverviewWrapper,
			scanSummaryWrapper,
			nil, featureFlagsWrapper, ignorePolicyFlagOmit) // check this partial case, how to handle it
		if reportErr != nil {
			return false, errors.New("unable to create report for partial scan")
		}
		exitCode := getExitCode(scanResponseModel)
		return false, wrappers.NewAstError(exitCode, errors.New("scan completed partially"))
	} else if scanResponseModel.Status != wrappers.ScanCompleted {
		exitCode := getExitCode(scanResponseModel)
		return false, wrappers.NewAstError(exitCode, errors.New("scan did not complete successfully"))
	}
	return false, nil
}

func getExitCode(scanResponseModel *wrappers.ScanResponseModel) int {
	failedStatuses := make([]int, 0)
	for _, scanner := range scanResponseModel.StatusDetails {
		scannerNameLowerCase := strings.ToLower(scanner.Name)
		scannerErrorExitCode, errorCodeByScannerExists := errorCodesByScanner[scannerNameLowerCase]
		if scanner.Status == wrappers.ScanFailed && scanner.Name != General && errorCodeByScannerExists {
			failedStatuses = append(failedStatuses, scannerErrorExitCode)
		}
	}
	if len(failedStatuses) == 1 {
		return failedStatuses[0]
	}

	return exitCodes.MultipleEnginesFailedExitCode
}

const (
	General     = "general"
	Sast        = "sast"
	Sca         = "sca"
	IacSecurity = "iac-security" // We get 'kics' from AST. Added for forward compatibility
	Kics        = "kics"
	APISec      = "apisec"
)

var errorCodesByScanner = map[string]int{
	General:     exitCodes.MultipleEnginesFailedExitCode,
	Sast:        exitCodes.SastEngineFailedExitCode,
	Sca:         exitCodes.ScaEngineFailedExitCode,
	IacSecurity: exitCodes.IacSecurityEngineFailedExitCode,
	Kics:        exitCodes.KicsEngineFailedExitCode,
	APISec:      exitCodes.ApisecEngineFailedExitCode,
}

func runListScansCommand(scansWrapper wrappers.ScansWrapper, sastMetadataWrapper wrappers.SastMetadataWrapper) func(cmd *cobra.Command, args []string) error {
	return func(cmd *cobra.Command, args []string) error {
		var allScansModel *wrappers.ScansCollectionResponseModel
		var errorModel *wrappers.ErrorModel
		params, err := getFilters(cmd)
		if err != nil {
			return errors.Wrapf(err, "%s", failedGettingAll)
		}
		allScansModel, errorModel, err = scansWrapper.Get(params)
		if err != nil {
			return errors.Wrapf(err, "%s\n", failedGettingAll)
		}

		// Checking the response
		if errorModel != nil {
			return errors.Errorf(services.ErrorCodeFormat, failedGettingAll, errorModel.Code, errorModel.Message)
		} else if allScansModel != nil && allScansModel.Scans != nil {
			views, err := toScanViews(allScansModel.Scans, sastMetadataWrapper)
			if err != nil {
				return err
			}
			err = printByFormat(cmd, views)
			if err != nil {
				return err
			}
		}
		return nil
	}
}

func runGetScanByIDCommand(scansWrapper wrappers.ScansWrapper, sastMetadataWrapper wrappers.SastMetadataWrapper) func(cmd *cobra.Command, args []string) error {
	return func(cmd *cobra.Command, args []string) error {
		var scanResponseModel *wrappers.ScanResponseModel
		var errorModel *wrappers.ErrorModel
		var err error
		scanID, _ := cmd.Flags().GetString(commonParams.ScanIDFlag)
		if scanID == "" {
			return errors.Errorf("%s: Please provide a scan ID", failedGetting)
		}
		scanResponseModel, errorModel, err = scansWrapper.GetByID(scanID)
		if err != nil {
			return errors.Wrapf(err, "%s", failedGetting)
		}
		// Checking the response
		if errorModel != nil {
			return errors.Errorf("%s: CODE: %d, %s", failedGetting, errorModel.Code, errorModel.Message)
		} else if scanResponseModel != nil {
			sastMetadata, err := services.GetSastMetadataByIDs(sastMetadataWrapper, []string{scanID})
			if err != nil {
				logger.Printf("error getting sast metadata: %v", err)
			} else if sastMetadata != nil && len(sastMetadata.Scans) > 0 {
				scanResponseModel.SastIncremental = strconv.FormatBool(sastMetadata.Scans[0].IsIncremental)
			}
			err = printByFormat(cmd, toScanView(scanResponseModel))
			if err != nil {
				return err
			}
		}
		return nil
	}
}

func runScanWorkflowByIDCommand(scansWrapper wrappers.ScansWrapper) func(cmd *cobra.Command, args []string) error {
	return func(cmd *cobra.Command, args []string) error {
		var taskResponseModel []*wrappers.ScanTaskResponseModel
		var errorModel *wrappers.ErrorModel
		var err error
		scanID, _ := cmd.Flags().GetString(commonParams.ScanIDFlag)
		if scanID == "" {
			return errors.Errorf("Please provide a scan ID")
		}
		taskResponseModel, errorModel, err = scansWrapper.GetWorkflowByID(scanID)
		if err != nil {
			return errors.Wrapf(err, "%s", failedGetting)
		}
		// Checking the response
		if errorModel != nil {
			return errors.Errorf("%s: CODE: %d, %s", failedGetting, errorModel.Code, errorModel.Message)
		} else if taskResponseModel != nil {
			err = printByFormat(cmd, taskResponseModel)
			if err != nil {
				return err
			}
		}
		return nil
	}
}

func runDeleteScanCommand(scansWrapper wrappers.ScansWrapper) func(cmd *cobra.Command, args []string) error {
	return func(cmd *cobra.Command, args []string) error {
		scanIDs, _ := cmd.Flags().GetString(commonParams.ScanIDFlag)
		if scanIDs == "" {
			return errors.Errorf("%s: Please provide at least one scan ID", failedDeleting)
		}
		for _, scanID := range strings.Split(scanIDs, ",") {
			errorModel, err := scansWrapper.Delete(scanID)
			if err != nil {
				return errors.Wrapf(err, "%s\n", failedDeleting)
			}

			// Checking the response
			if errorModel != nil {
				return errors.Errorf(services.ErrorCodeFormat, failedDeleting, errorModel.Code, errorModel.Message)
			}
		}

		return nil
	}
}

func runCancelScanCommand(scansWrapper wrappers.ScansWrapper) func(cmd *cobra.Command, args []string) error {
	return func(cmd *cobra.Command, args []string) error {
		scanIDs, _ := cmd.Flags().GetString(commonParams.ScanIDFlag)
		if scanIDs == "" {
			return errors.Errorf("%s: Please provide at least one scan ID", failedCanceling)
		}
		for _, scanID := range strings.Split(scanIDs, ",") {
			errorModel, err := scansWrapper.Cancel(scanID)
			if err != nil {
				return errors.Wrapf(err, "%s\n", failedCanceling)
			}
			// Checking the response
			if errorModel != nil {
				return errors.Errorf(services.ErrorCodeFormat, failedCanceling, errorModel.Code, errorModel.Message)
			}
		}

		return nil
	}
}

func runGetTagsCommand(scansWrapper wrappers.ScansWrapper) func(cmd *cobra.Command, args []string) error {
	return func(cmd *cobra.Command, args []string) error {
		var tags map[string][]string
		var errorModel *wrappers.ErrorModel
		var err error
		tags, errorModel, err = scansWrapper.Tags()
		if err != nil {
			return errors.Wrapf(err, "%s", failedGettingTags)
		}
		// Checking the response
		if errorModel != nil {
			return errors.Errorf("%s: CODE: %d, %s", failedGettingTags, errorModel.Code, errorModel.Message)
		} else if tags != nil {
			var tagsJSON []byte
			tagsJSON, err = json.Marshal(tags)
			if err != nil {
				return errors.Wrapf(err, "%s: failed to serialize scan tags response ", failedGettingTags)
			}
			_, _ = fmt.Fprintln(cmd.OutOrStdout(), string(tagsJSON))
		}
		return nil
	}
}

func runDownloadLogs(logsWrapper wrappers.LogsWrapper) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		scanID, _ := cmd.Flags().GetString(commonParams.ScanIDFlag)
		scanType, _ := cmd.Flags().GetString(commonParams.ScanTypeFlag)
		scanType = strings.Replace(scanType, commonParams.IacType, commonParams.KicsType, 1)
		logText, err := logsWrapper.GetLog(scanID, scanType)
		if err != nil {
			return err
		}
		fmt.Print(logText)
		return nil
	}
}

func runKicksRealtime() func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, _ []string) error {
		// Create temp location and add it to container volumes
		volumeMap, tempDir, err := createKicsScanEnv(cmd)
		if err != nil {
			return errors.Errorf("%s", err)
		}

		// Run kics container
		err = runKicsScan(cmd, volumeMap, tempDir, aditionalParameters)
		// Removing temporary dir
		logger.PrintIfVerbose(containerFolderRemoving)
		removeErr := os.RemoveAll(tempDir)
		if removeErr != nil {
			logger.PrintIfVerbose(removeErr.Error())
		}
		return err
	}
}

type scanView struct {
	ID              string `format:"name:Scan ID"`
	ProjectID       string `format:"name:Project ID"`
	ProjectName     string `format:"name:Project Name"`
	Status          string
	CreatedAt       time.Time `format:"name:Created at;time:01-02-06 15:04:05"`
	UpdatedAt       time.Time `format:"name:Updated at;time:01-02-06 15:04:05"`
	Branch          string
	Tags            map[string]string
	SastIncremental string `format:"name:Type"`
	Timeout         string
	Initiator       string
	Origin          string
	Engines         []string
}

func toScanViews(scans []wrappers.ScanResponseModel, sastMetadataWrapper wrappers.SastMetadataWrapper) ([]*scanView, error) {
	scanIDs := make([]string, len(scans))
	for i := range scans {
		scanIDs[i] = scans[i].ID
	}

	sastMetadata, err := services.GetSastMetadataByIDs(sastMetadataWrapper, scanIDs)
	if err != nil {
		logger.Printf("error getting sast metadata: %v", err)
		return nil, err
	}

	metadataMap := make(map[string]bool)
	if sastMetadata != nil {
		for i := range sastMetadata.Scans {
			metadataMap[sastMetadata.Scans[i].ScanID] = sastMetadata.Scans[i].IsIncremental
		}
	}
	views := make([]*scanView, len(scans))
	for i := 0; i < len(scans); i++ {
		scans[i].SastIncremental = strconv.FormatBool(metadataMap[scans[i].ID])
		views[i] = toScanView(&scans[i])
	}
	return views, nil
}

func toScanView(scan *wrappers.ScanResponseModel) *scanView {
	var origin string
	var scanType string
	var scanTimeOut string
	if scan.UserAgent != "" {
		ua := user_agent.New(scan.UserAgent)
		name, version := ua.Browser()
		origin = name + " " + version
	}

	if strings.EqualFold(trueString, scan.SastIncremental) {
		scanType = "Incremental"
	} else {
		scanType = "Full"
	}

	intValForTimeout, err := strconv.Atoi(scan.Timeout)

	if err == nil && intValForTimeout > 0 {
		scanTimeOut = fmt.Sprintf("%s %s", scan.Timeout, "mins")
	} else {
		scanTimeOut = "NONE"
	}
	scan.ReplaceMicroEnginesWithSCS()

	return &scanView{
		ID:              scan.ID,
		Status:          string(scan.Status),
		CreatedAt:       scan.CreatedAt,
		UpdatedAt:       scan.UpdatedAt,
		ProjectName:     scan.ProjectName,
		ProjectID:       scan.ProjectID,
		Branch:          scan.Branch,
		Tags:            scan.Tags,
		SastIncremental: scanType,
		Timeout:         scanTimeOut,
		Initiator:       scan.Initiator,
		Origin:          origin,
		Engines:         scan.Engines,
	}
}

func createKicsScanEnv(cmd *cobra.Command) (volumeMap, kicsDir string, err error) {
	kicsDir, err = ioutil.TempDir("", containerTempDirPattern)
	if err != nil {
		return "", "", errors.New(containerCreateFolderError)
	}
	kicsFilePath, _ := cmd.Flags().GetString(commonParams.KicsRealtimeFile)
	if len(kicsFilePath) < 1 {
		return "", "", errors.New(containerFileSourceMissing)
	}
	if !contains(commonParams.KicsBaseFilters, kicsFilePath) {
		return "", "", errors.New(kicsFilePath + containerFileSourceIncompatible)
	}
	kicsFile, err := ioutil.ReadFile(kicsFilePath)
	if err != nil {
		return "", "", errors.New(containerFileSourceError)
	}
	_, file := filepath.Split(kicsFilePath)
	destinationFile := fmt.Sprintf("%s/%s", kicsDir, file)
	err = ioutil.WriteFile(destinationFile, kicsFile, 0666)
	if err != nil {
		return "", "", errors.New(containerWriteFolderError)
	}
	volumeMap = fmt.Sprintf(containerVolumeFormat, kicsDir)
	return volumeMap, kicsDir, nil
}

func contains(s []string, str string) bool {
	for _, v := range s {
		if v != "" && strings.Contains(str, v) {
			return true
		}
	}
	return false
}

func containsIgnoreCase(s []string, str string) bool {
	for _, v := range s {
		if strings.EqualFold(str, v) {
			return true
		}
	}
	return false
}

func readKicsResultsFile(tempDir string) (wrappers.KicsResultsCollection, error) {
	// Open and read the file from the temp folder
	var resultsModel wrappers.KicsResultsCollection
	resultsFile := fmt.Sprintf(containerResultsFileFormat, tempDir)
	jsonFile, err := os.Open(resultsFile)
	if err != nil {
		return resultsModel, err
	}
	byteValue, err := ioutil.ReadAll(jsonFile)
	if err != nil {
		return resultsModel, err
	}
	// Unmarshal into the object KicsResultsCollection
	err = json.Unmarshal(byteValue, &resultsModel)
	if err != nil {
		return wrappers.KicsResultsCollection{}, err
	}
	return resultsModel, nil
}

func runKicsScan(cmd *cobra.Command, volumeMap, tempDir string, additionalParameters []string) error {
	var errs error
	kicsRunArgs := []string{
		containerRun,
		containerRemove,
		containerVolumeFlag,
		volumeMap,
		containerNameFlag,
		viper.GetString(commonParams.KicsContainerNameKey),
		containerImage,
		containerScan,
		containerScanPathFlag,
		containerScanPath,
		containerScanOutputFlag,
		containerScanOutput,
		containerScanFormatFlag,
		containerScanFormatOutput,
	}
	// join the additional parameters
	if len(additionalParameters) > 0 {
		kicsRunArgs = append(kicsRunArgs, additionalParameters...)
	}
	logger.PrintIfVerbose(containerStarting)
	logger.PrintIfVerbose(containerFormatInfo)
	kicsCmd, _ := cmd.Flags().GetString(commonParams.KicsRealtimeEngine)
	out, err := exec.Command(kicsCmd, kicsRunArgs...).CombinedOutput()
	logger.PrintIfVerbose(string(out))
	var resultsModel wrappers.KicsResultsCollection
	/* 	NOTE: the kics container returns 40 instead of 0 when successful!! This
	definitely an incorrect behavior but the following check gets past it.
	*/
	if err == nil {
		// no results
		if resultsModel.Results == nil {
			resultsModel.Results = []wrappers.KicsQueries{}
		}
		errs = printKicsResults(&resultsModel)
		if errs != nil {
			return errors.Errorf("%s", errs)
		}
		return nil
	}

	if err != nil {
		errorMessage := err.Error()
		extractedErrorCode := errorMessage[strings.LastIndex(errorMessage, " ")+1:]

		if contains(kicsErrorCodes, extractedErrorCode) {
			resultsModel, errs = readKicsResultsFile(tempDir)
			if errs != nil {
				return errors.Errorf("%s", errs)
			}
			errs = printKicsResults(&resultsModel)
			if errs != nil {
				return errors.Errorf("%s", errs)
			}
			return nil
		}
		exitError, hasExistError := err.(*exec.ExitError)
		if hasExistError {
			if exitError.ExitCode() == util.EngineNoRunningCode {
				logger.PrintIfVerbose(errorMessage)
				return errors.Errorf(util.NotRunningEngineMessage)
			}
		} else {
			if strings.Contains(errorMessage, util.InvalidEngineError) || strings.Contains(
				errorMessage,
				util.InvalidEngineErrorWindows,
			) {
				logger.PrintIfVerbose(errorMessage)
				return errors.Errorf(util.InvalidEngineMessage)
			}
		}
		return errors.Errorf("Check container engine state. Failed: %s", errorMessage)
	}

	return nil
}

func printKicsResults(resultsModel *wrappers.KicsResultsCollection) error {
	var resultsJSON []byte
	resultsJSON, errs := json.Marshal(resultsModel)
	if errs != nil {
		return errors.Errorf("%s", errs)
	}
	fmt.Println(string(resultsJSON))
	return nil
}

func cleanTempUnzipDirectory(directoryPath string) error {
	logger.PrintIfVerbose("Cleaning up temporary directory: " + directoryPath)
	return os.RemoveAll(directoryPath)
}

func cleanUpTempZip(zipFilePath string) {
	if zipFilePath != "" {
		logger.PrintIfVerbose("Cleaning up temporary zip: " + zipFilePath)
		tries := cleanupMaxRetries
		for attempt := 1; tries > 0; attempt++ {
			zipRemoveErr := os.Remove(zipFilePath)
			if zipRemoveErr != nil {
				logger.PrintIfVerbose(
					fmt.Sprintf(
						"Failed to remove temporary zip: Attempt %d/%d: %v",
						attempt,
						cleanupMaxRetries,
						zipRemoveErr,
					),
				)
				tries--
				Wait(attempt)
			} else {
				logger.PrintIfVerbose("Removed temporary zip")
				break
			}
		}
		if tries == 0 {
			logger.PrintIfVerbose("Failed to remove temporary zip " + zipFilePath)
		}
	} else {
		logger.PrintIfVerbose("No temporary zip to clean")
	}
}

func Wait(attempt int) {
	// Calculate exponential backoff delay
	waitDuration := time.Duration(cleanupRetryWaitSeconds * (1 << (attempt - 1))) // 2^(attempt-1)
	logger.PrintIfVerbose(fmt.Sprintf("Waiting %d seconds before retrying...", waitDuration))
	time.Sleep(waitDuration * time.Second)
}

func deprecatedFlagValue(cmd *cobra.Command, deprecatedFlagKey, inUseFlagKey string) string {
	inUseValues, _ := cmd.Flags().GetStringSlice(inUseFlagKey)
	if len(inUseValues) > 0 {
		return strings.Join(inUseValues, ",")
	}

	deprecatedValues, _ := cmd.Flags().GetStringSlice(deprecatedFlagKey)
	if len(deprecatedValues) > 0 {
		return strings.Join(deprecatedValues, ",")
	}

	return ""
}

func validateCreateScanFlags(cmd *cobra.Command) error {
	reportFormats, _ := cmd.Flags().GetString(commonParams.TargetFormatFlag)
	if err := printer.ValidateReportFormats(reportFormats); err != nil {
		return err
	}

	isSbomScan, _ := cmd.PersistentFlags().GetBool(commonParams.SbomFlag)
	branch := strings.TrimSpace(viper.GetString(commonParams.BranchKey))
	if branch == "" && !isSbomScan {
		return errors.Errorf("%s: Please provide a branch", failedCreating)
	}
	exploitablePath, _ := cmd.Flags().GetString(commonParams.ExploitablePathFlag)
	lastSastScanTime, _ := cmd.Flags().GetString(commonParams.LastSastScanTime)
	exploitablePath = strings.ToLower(exploitablePath)
	if !strings.Contains(strings.ToLower(actualScanTypes), commonParams.SastType) && strings.EqualFold(exploitablePath, trueString) {
		return errors.Errorf("Please to use --sca-exploitable-path flag in SCA, " +
			"you must enable SAST scan type.")
	}
	err := validateBooleanString(exploitablePath)
	if err != nil {
		return errors.Errorf("Invalid value for --sca-exploitable-path flag. The value must be true or false.")
	}

	if lastSastScanTime != "" {
		lsst, sastErr := strconv.Atoi(lastSastScanTime)
		if sastErr != nil || lsst <= 0 {
			return errors.Errorf("Invalid value for --sca-last-sast-scan-time flag. The value must be a positive integer.")
		}
	}
	projectPrivatePackage, _ := cmd.Flags().GetString(commonParams.ProjecPrivatePackageFlag)
	err = validateBooleanString(projectPrivatePackage)
	if err != nil {
		return errors.Errorf("Invalid value for --project-private-package flag. The value must be true or false.")
	}

	if kicsPresetID, _ := cmd.Flags().GetString(commonParams.IacsPresetIDFlag); kicsPresetID != "" {
		if _, err := uuid.Parse(kicsPresetID); err != nil {
			return fmt.Errorf("invalid value for --%s flag, must be a valid UUID", commonParams.IacsPresetIDFlag)
		}
	}

	sastBaseBranch, _ := cmd.Flags().GetString(commonParams.BaseBranch)
	sastIncremental, _ := cmd.Flags().GetBool(commonParams.IncrementalSast)
	if cmd.Flags().Changed(commonParams.BaseBranch) && strings.TrimSpace(sastBaseBranch) == "" {
		return fmt.Errorf("--%s flag cannot be empty. Please provide a valid branch name", commonParams.BaseBranch)
	}
	if strings.TrimSpace(sastBaseBranch) != "" && !sastIncremental {
		return fmt.Errorf("--%s flag requires --%s to be set to true", commonParams.BaseBranch, commonParams.IncrementalSast)
	}

	// check if flag was passed as arg
	isBranchChanged := cmd.Flags().Changed(commonParams.BranchPrimaryFlag)
	if isBranchChanged {
		for _, a := range os.Args[1:] {
			if strings.HasPrefix(a, BranchPrimaryPrefix) {
				return fmt.Errorf("invalid value for --branch-primary flag. This flag is sent without any values")
			}
		}
	}

	// Validate git-commit-history flag
	err = validateGitCommitHistoryFlag(cmd)
	if err != nil {
		return err
	}

	return nil
}

// Container image prefix constants for validation
const (
	dockerPrefix        = "docker:"
	podmanPrefix        = "podman:"
	containerdPrefix    = "containerd:"
	registryPrefix      = "registry:"
	dockerArchivePrefix = "docker-archive:"
	ociArchivePrefix    = "oci-archive:"
	ociDirPrefix        = "oci-dir:"
	filePrefix          = "file:"
	dirPrefix           = "dir:"
)

// validateContainerImageFormat validates container image references for the --container-images flag.
// Container-security scan-type related function.
// This function implements comprehensive validation logic for all supported container image formats:
// - Standard image:tag format
// - Tar files (.tar) - including full file paths on Windows (C:\path\file.tar) and Unix (/path/file.tar)
// - Prefixed formats (docker:, podman:, containerd:, registry:, docker-archive:, oci-archive:, oci-dir:, file:)
// It provides helpful error messages and hints for common user mistakes.
func validateContainerImageFormat(containerImage string) error {
	// Define known sources (prefixes) for container image references
	knownSources := []string{
		dockerPrefix,
		podmanPrefix,
		containerdPrefix,
		registryPrefix,
		dockerArchivePrefix,
		ociArchivePrefix,
		ociDirPrefix,
		filePrefix,
	}

	// Check for explicitly forbidden prefixes first
	if strings.HasPrefix(containerImage, dirPrefix) {
		return errors.Errorf("Invalid value for --container-images flag. The 'dir:' prefix is not supported as it would scan entire directories rather than a single image")
	}

	// Step 1: Check if input has a knownSource prefix
	var sanitizedInput string
	hasKnownSource := false

	for _, prefix := range knownSources {
		if strings.HasPrefix(containerImage, prefix) {
			hasKnownSource = true
			sanitizedInput = strings.TrimPrefix(containerImage, prefix)
			// Remove any quotes after the prefix
			sanitizedInput = strings.Trim(sanitizedInput, "'\"")
			break
		}
	}

	// If no known source found, use the original input
	if !hasKnownSource {
		sanitizedInput = containerImage
	}

	// Route prefixed inputs (oci-dir:, docker:, etc.) directly to their specific validators
	if hasKnownSource {
		return validatePrefixedContainerImage(containerImage, getPrefixFromInput(containerImage, knownSources))
	}

	// Check if this looks like a file path before parsing colons
	if looksLikeFilePath(sanitizedInput) {
		return validateFilePath(sanitizedInput)
	}

	// Step 2: Look for the last colon (:) in the sanitized input
	lastColonIndex := strings.LastIndex(sanitizedInput, ":")

	if lastColonIndex != -1 {
		// Found a colon - everything after it is the image tag, everything before is the image name
		imageName := sanitizedInput[:lastColonIndex]
		imageTag := sanitizedInput[lastColonIndex+1:]

		// Validate that both image name and tag are not empty
		if imageName == "" || imageTag == "" {
			return errors.Errorf("Invalid value for --container-images flag. Image name and tag cannot be empty. Found: image='%s', tag='%s'", imageName, imageTag)
		}

		// Check if this looks like an invalid prefix attempt (e.g., "invalid-prefix:file.tar")
		// If the "tag" ends with .tar and the "image name" looks like a simple prefix (no / or .)
		// then the user likely intended to use a prefix format but used an unknown prefix
		lowerTag := strings.ToLower(imageTag)
		if strings.HasSuffix(lowerTag, ".tar") && !strings.Contains(imageName, "/") && !strings.Contains(imageName, ".") {
			return errors.Errorf("Invalid value for --container-images flag. Unknown prefix '%s:'. Supported prefixes are: docker:, podman:, containerd:, registry:, docker-archive:, oci-archive:, oci-dir:, file:", imageName)
		}

		return nil // Valid image:tag format
	}

	// Step 3: No colon found - check if it's a tar file or special prefix that doesn't require tags
	lowerInput := strings.ToLower(sanitizedInput)
	if strings.HasSuffix(lowerInput, ".tar") {
		// It's a tar file - check if it exists locally
		exists, err := osinstaller.FileExists(sanitizedInput)
		if err != nil {
			return errors.Errorf("%s: %v", containerImagesFlagError, err)
		}
		if !exists {
			return errors.Errorf("%s: file '%s' does not exist", containerImagesFlagError, sanitizedInput)
		}
		return nil // Valid tar file
	}

	// Check for compressed tar files
	if isCompressedTarFile(sanitizedInput) {
		return errors.Errorf("%s: file '%s' is compressed, use non-compressed format (tar)", containerImagesFlagError, sanitizedInput)
	}

	// Check if it looks like a tar file extension (contains ".tar." but not a valid extension)
	if strings.Contains(lowerInput, ".tar.") {
		return errors.Errorf("%s: image does not have a tag. Did you try to scan a tar file?", containerImagesFlagError)
	}

	// Step 4: Not a tar file, no special prefix, and no colon - assume user forgot to add tag (error)
	return errors.Errorf("%s: image does not have a tag", containerImagesFlagError)
}

// isCompressedTarFile checks if the given path has a compressed tar file extension.
func isCompressedTarFile(path string) bool {
	lowerPath := strings.ToLower(path)
	return strings.HasSuffix(lowerPath, ".tar.gz") || strings.HasSuffix(lowerPath, ".tar.bz2") ||
		strings.HasSuffix(lowerPath, ".tar.xz") || strings.HasSuffix(lowerPath, ".tgz")
}

// looksLikeFilePath checks if input looks like a file path rather than image:tag.
func looksLikeFilePath(input string) bool {
	lowerInput := strings.ToLower(input)

	if isWindowsAbsolutePath(input) {
		return true
	}

	// If colon exists and part before it looks like a prefix (no separators/dots), it's not a file path
	if colonIndex := strings.Index(input, ":"); colonIndex > 0 {
		beforeColon := input[:colonIndex]
		if !strings.Contains(beforeColon, "/") && !strings.Contains(beforeColon, "\\") && !strings.Contains(beforeColon, ".") {
			return false
		}
	}

	if strings.HasSuffix(lowerInput, ".tar") {
		return true
	}

	if isCompressedTarFile(input) {
		return true
	}

	hasPathSeparators := strings.Contains(input, "/") || strings.Contains(input, "\\")
	if hasPathSeparators && strings.Contains(lowerInput, ".tar") {
		return true
	}

	return false
}

// validateFilePath validates file path input for tar files.
func validateFilePath(filePath string) error {
	lowerPath := strings.ToLower(filePath)

	if isCompressedTarFile(filePath) {
		return errors.Errorf("%s: file '%s' is compressed, use non-compressed format (tar)", containerImagesFlagError, filePath)
	}

	if !strings.HasSuffix(lowerPath, ".tar") {
		return errors.Errorf("%s: file '%s' is not a valid tar file. Expected .tar extension", containerImagesFlagError, filePath)
	}

	exists, err := osinstaller.FileExists(filePath)
	if err != nil {
		return errors.Errorf("%s: %v", containerImagesFlagError, err)
	}
	if !exists {
		return errors.Errorf("%s: file '%s' does not exist", containerImagesFlagError, filePath)
	}

	return nil
}

// getPrefixFromInput extracts the prefix from a container image reference.
// Container-security scan-type related function.
// Helper function to identify which known prefix is used in the input.
func getPrefixFromInput(input string, prefixes []string) string {
	for _, prefix := range prefixes {
		if strings.HasPrefix(input, prefix) {
			return prefix
		}
	}
	return ""
}

// validatePrefixedContainerImage validates container image references with specific prefixes.
// Container-security scan-type related function.
// This function handles prefix-specific validation for archive types (file:, docker-archive:, oci-archive:),
// daemon types (docker:, podman:, containerd:), registry types, and oci-dir types.
func validatePrefixedContainerImage(containerImage, prefix string) error {
	// Remove the prefix to get the actual image reference
	imageRef := strings.TrimPrefix(containerImage, prefix)

	// Also remove any quotes that might be around the image reference after the prefix
	imageRef = strings.Trim(imageRef, "'\"")

	if imageRef == "" {
		return errors.Errorf("Invalid value for --container-images flag. After prefix '%s', the image reference cannot be empty", prefix)
	}

	// Delegate to specific validators based on prefix type
	switch prefix {
	case dockerArchivePrefix, ociArchivePrefix, filePrefix:
		return validateArchivePrefix(imageRef)
	case ociDirPrefix:
		return validateOCIDirPrefix(imageRef)
	case registryPrefix:
		return validateRegistryPrefix(imageRef)
	case dockerPrefix, podmanPrefix, containerdPrefix:
		return validateDaemonPrefix(imageRef, prefix)
	default:
		return nil
	}
}

// validateArchivePrefix validates archive-based prefixes (file:, docker-archive:, oci-archive:).
// Container-security scan-type related function.
func validateArchivePrefix(imageRef string) error {
	exists, err := osinstaller.FileExists(imageRef)
	if err != nil {
		return errors.Errorf("%s: %v", containerImagesFlagError, err)
	}
	if !exists {
		// Check if user mistakenly used archive prefix with an image name:tag format
		if strings.Contains(imageRef, ":") && !strings.HasSuffix(strings.ToLower(imageRef), ".tar") {
			return errors.Errorf("%s: file '%s' does not exist. Did you try to scan an image using image name and tag?", containerImagesFlagError, imageRef)
		}
		return errors.Errorf("%s: file '%s' does not exist", containerImagesFlagError, imageRef)
	}
	return nil
}

// validateOCIDirPrefix validates oci-dir prefix which can reference directories or files.
// Container-security scan-type related function.
func validateOCIDirPrefix(imageRef string) error {
	// oci-dir can handle:
	// 1. Directories (OCI layout directories)
	// 2. Files (like .tar files)
	// 3. Can have optional :tag suffix

	pathToCheck := imageRef

	// Handle Windows absolute paths (e.g., C:\path\to\dir) before splitting on colons
	// Windows paths have a drive letter followed by colon and path separator
	if !isWindowsAbsolutePath(imageRef) && strings.Contains(imageRef, ":") {
		// Handle case like "oci-dir:/path/to/dir:tag" or "oci-dir:name.tar:tag"
		// For Unix paths, we can safely split on colon to extract the tag
		pathParts := strings.Split(imageRef, ":")
		if len(pathParts) > 0 && pathParts[0] != "" {
			pathToCheck = pathParts[0]
		}
	}
	// For Windows absolute paths, use the entire imageRef as pathToCheck
	// since the colon is part of the drive letter (e.g., C:\path\to\dir)

	exists, err := osinstaller.FileExists(pathToCheck)
	if err != nil {
		return errors.Errorf("%s: path %s does not exist: %v", containerImagesFlagError, pathToCheck, err)
	}
	if !exists {
		return errors.Errorf("%s: path %s does not exist", containerImagesFlagError, pathToCheck)
	}
	return nil
}

// validateRegistryPrefix validates registry prefix which must specify a single image.
// Container-security scan-type related function.
func validateRegistryPrefix(imageRef string) error {
	const maxPortLength = 5
	const minImagePartsWithTag = 2
	const portPartIndex = 1

	// Registry must specify a single image, not just a registry URL
	// Valid: registry:ubuntu:latest, registry:registry.example.com/namespace/image:tag
	// Invalid: registry:registry.example.com (just registry without image)

	// Basic validation - should not be empty and should not be obviously just a registry URL
	if strings.HasSuffix(imageRef, ".com") || strings.HasSuffix(imageRef, ".io") ||
		strings.HasSuffix(imageRef, ".org") || strings.HasSuffix(imageRef, ".net") {
		return errors.Errorf("Invalid value for --container-images flag. Registry format must specify a single image, not just a registry URL. Use format: registry:<registry-url>/<image>:<tag> or registry:<image>:<tag>")
	}

	// Check for registry:host:port format (just registry URL with port)
	if strings.Contains(imageRef, ":") {
		parts := strings.Split(imageRef, ":")
		if len(parts) == minImagePartsWithTag && len(parts[portPartIndex]) <= maxPortLength && !strings.Contains(imageRef, "/") {
			// This looks like registry:port format without image
			return errors.Errorf("Invalid value for --container-images flag. Registry format must specify a single image, not just a registry URL. Use format: registry:<registry-url>/<image>:<tag>")
		}
	}

	return nil
}

// validateDaemonPrefix validates daemon-based prefixes (docker:, podman:, containerd:).
// Container-security scan-type related function.
func validateDaemonPrefix(imageRef, prefix string) error {
	const minImagePartsWithTag = 2
	const imageNameIndex = 0
	const imageTagIndex = 1

	imageParts := strings.Split(imageRef, ":")
	if len(imageParts) < minImagePartsWithTag || imageParts[imageNameIndex] == "" || imageParts[imageTagIndex] == "" {
		return errors.Errorf("Invalid value for --container-images flag. Prefix '%s' expects format <image-name>:<image-tag>", prefix)
	}
	return nil
}

func validateBooleanString(value string) error {
	if value == "" {
		return nil
	}
	lowedValue := strings.ToLower(value)
	if lowedValue != trueString && lowedValue != falseString {
		return errors.Errorf("Invalid value. The value must be true or false.")
	}
	return nil
}

// validateGitCommitHistoryFlag validates the git-commit-history flag (needed for Secret Detection)
func validateGitCommitHistoryFlag(cmd *cobra.Command) error {
	gitCommitHistory, _ := cmd.Flags().GetString(commonParams.GitCommitHistoryFlag)

	err := validateBooleanString(gitCommitHistory)
	if err != nil {
		return errors.Errorf(gitCommitHistoryInvalidValueErrorMsg)
	}

	return nil
}

// getGitCommitHistoryValue determines the value for git commit history config based on flag and validations
func getGitCommitHistoryValue(cmd *cobra.Command, isFeatureFlagEnabled bool) string {
	if !isFeatureFlagEnabled {
		fmt.Println(gitCommitHistoryNotAvailableWarningMsg)
		return ""
	}

	gitCommitHistory, _ := cmd.Flags().GetString(commonParams.GitCommitHistoryFlag)
	gitCommitHistoryValue := strings.ToLower(gitCommitHistory)

	if !validateGitCommitHistoryContext(cmd) {
		return ""
	}

	return gitCommitHistoryValue
}

// validateGitCommitHistoryContext validates if the context is appropriate for functionality
func validateGitCommitHistoryContext(cmd *cobra.Command) bool {
	userScanTypes, _ := cmd.Flags().GetString(commonParams.ScanTypes)
	if !strings.Contains(strings.ToLower(userScanTypes), commonParams.ScsType) {
		fmt.Println(gitCommitHistoryNotSelectedWarningMsg)
		return false
	}

	scsEngines, _ := cmd.Flags().GetString(commonParams.SCSEnginesFlag)
	scsScoreCardSelected, scsSecretDetectionSelected := getSCSEnginesSelected(scsEngines)
	if scsScoreCardSelected && !scsSecretDetectionSelected {
		fmt.Println(gitCommitHistoryNotApplicableWarningMsg)
		return false
	}

	source, _ := cmd.Flags().GetString(commonParams.SourcesFlag)
	if !hasGitRepository(source) {
		fmt.Println(gitCommitHistoryNoGitRepositoryWarningMsg)
		return false
	}

	return true
}

// hasGitRepository checks if the source directory contains a Git repository (skipping validation for git URLs or zip files)
func hasGitRepository(source string) bool {
	if source == "" {
		return false
	}

	sourceTrimmed := strings.TrimSpace(source)

	if util.IsGitURL(sourceTrimmed) || filepath.Ext(sourceTrimmed) == constants.ZipExtension {
		return true
	}

	info, err := os.Stat(sourceTrimmed)
	if err != nil || !info.IsDir() {
		return false
	}

	// Check if .git exists in the root directory
	gitPath := filepath.Join(sourceTrimmed, gitFolderName)
	if _, err := os.Stat(gitPath); err == nil {
		return true
	}

	// fallback: search for .git in subdirectories
	return searchGitInSubdirectories(sourceTrimmed)
}

// searchGitInSubdirectories walks through subdirectories to find a .git folder
func searchGitInSubdirectories(sourcePath string) bool {
	found := false
	_ = filepath.Walk(sourcePath, func(path string, info os.FileInfo, err error) error {
		if err != nil || found {
			return nil
		}
		if info.IsDir() && info.Name() == gitFolderName {
			found = true
			return filepath.SkipAll
		}
		return nil
	})
	return found
}

func parseArgs(input string) []string {
	var args []string
	var current strings.Builder
	var quote rune
	inQuotes := false

	for i, r := range input {
		switch {
		case (r == '\'' || r == '"') && !inQuotes:
			inQuotes = true
			quote = r
		case r == quote && inQuotes:
			inQuotes = false
		case unicode.IsSpace(r) && !inQuotes:
			if current.Len() > 0 {
				args = append(args, current.String())
				current.Reset()
			}
		default:
			current.WriteRune(r)
		}

		// Append last token if input ends
		if i == len(input)-1 && current.Len() > 0 {
			args = append(args, current.String())
		}
	}

	return args
}

func isValidJSONOrXML(path string) (bool, error) {
	ext := strings.ToLower(filepath.Ext(path))
	if ext != jsonExt && ext != xmlExt {
		return false, fmt.Errorf("not a JSON/XML file, provide valid JSON/XMl file")
	}

	data, err := ioutil.ReadFile(path)
	if err != nil {
		return false, fmt.Errorf("failed to read file: %w", err)
	}

	switch ext {
	case jsonExt:
		var js interface{}
		if err := json.Unmarshal(data, &js); err != nil {
			return false, fmt.Errorf("invalid JSON format. %w", err) // Invalid JSON
		}
	case xmlExt:
		var x interface{}
		if err := xml.Unmarshal(data, &x); err != nil {
			return false, fmt.Errorf("invalid XML format.%w", err) // Invalid XML
		}
	default:
		return false, nil
	}

	return true, nil
}

func getGitignorePatterns(directoryPath, zipFilePath string) ([]string, error) {
	var data []byte
	var err error
	if directoryPath != "" {
		gitignorePath := filepath.Join(directoryPath, ".gitignore")
		if _, err := os.Stat(gitignorePath); os.IsNotExist(err) {
			return nil, fmt.Errorf(".gitignore file not found in directory: %s", directoryPath)
		}
		data, err = os.ReadFile(gitignorePath)
		if err != nil {
			return nil, err
		}
	}
	if zipFilePath != "" {
		data, err = readGitIgnoreFromZip(zipFilePath)
		if err != nil {
			return nil, err
		}
	}
	lines := strings.Split(string(data), "\n")
	var patterns []string
	for _, line := range lines {
		line = strings.TrimSpace(line)

		// This condition skips lines that are empty, comments.
		// Excluding the lines that contain negotiation characters like !, which are used to negate patterns
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "!") {
			continue
		}
		// Convert build/** to build for path.Match() supported patterns
		if strings.HasSuffix(line, "/**") {
			line = strings.TrimSuffix(line, "/**")
		}
		// Convert **/temp/ to temp for path.Match() supported patterns
		if strings.HasPrefix(line, "**/") {
			line = strings.TrimPrefix(line, "**/")
		}
		// Convert temp/ to temp for path.Match() supported patterns
		if strings.HasSuffix(line, "/") {
			line = strings.TrimSuffix(line, "/")
		}

		// Convert LoginController[!0-3].java to LoginController[^0-3].java for path.Match() supported patterns
		if strings.Contains(line, "!") {
			line = strings.ReplaceAll(line, "!", "^")
		}
		patterns = append(patterns, "!"+line)
	}
	return patterns, nil
}

func readGitIgnoreFromZip(zipPath string) ([]byte, error) {
	r, err := zip.OpenReader(zipPath)
	if err != nil {
		return []byte(""), fmt.Errorf("failed to open zip: %s", zipPath)
	}
	defer r.Close()

	rootFolder := ""
	if len(r.File) > 0 {
		parts := strings.Split(r.File[0].Name, "/")
		if len(parts) > 1 {
			rootFolder = parts[0]
		}
	}
	expectedGitignorePath := rootFolder + "/.gitignore"

	for _, f := range r.File {
		if f.Name != expectedGitignorePath {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return []byte(""), fmt.Errorf("failed to open .gitignore inside zip: %w", err)
		}

		// Read file content
		data, err := io.ReadAll(rc)
		if err != nil {
			err := rc.Close()
			if err != nil {
				return nil, err
			}
			return []byte(""), fmt.Errorf("failed to read .gitignore content inside zip : %w", err)
		}
		// Close with error handling
		if err := rc.Close(); err != nil {
			logger.PrintfIfVerbose("Error closing .gitignore reader: %v", err)
		}
		return data, nil
	}
	return []byte(""), fmt.Errorf(".gitignore not found in zip: %s", zipPath)
}

// isGeneratedContributorsFile checks if file is contributors.csv or metadata.json to skip in zip walk.
func isGeneratedContributorsFile(relPath string) bool {
	return relPath == CheckmarxFolderName+"/"+ContributorsFileName ||
		relPath == CheckmarxFolderName+"/"+MetadataFileName
}

// addGeneratedContributorsFiles reads and writes contributors.csv/metadata.json to zip; missing files OK.
func addGeneratedContributorsFiles(zipWriter *zip.Writer, sourceDir string) error {
	for _, fileName := range []string{ContributorsFileName, MetadataFileName} {
		filePath := filepath.Join(sourceDir, CheckmarxFolderName, fileName)
		dat, err := os.ReadFile(filePath)
		if err != nil {
			if os.IsNotExist(err) {
				logger.PrintIfVerbose("Skipping " + fileName + ": not found under " + CheckmarxFolderName + "/")
				continue
			}
			return err
		}

		zipEntryName := CheckmarxFolderName + "/" + fileName
		f, err := zipWriter.Create(zipEntryName)
		if err != nil {
			return err
		}
		if _, err := f.Write(dat); err != nil {
			return err
		}
		logger.PrintIfVerbose("Included: " + zipEntryName)
	}
	return nil
}

// cleanGeneratedContributorsFiles removes contributors.csv and metadata.json after zip creation.
// Removes both files if present (either or both may exist). Preserves .checkmarx folder if other files remain.
// Only deletes .checkmarx folder if it becomes completely empty after both files are removed.
func cleanGeneratedContributorsFiles(directoryPath string) {
	checkmarxDir := filepath.Join(directoryPath, ".checkmarx")
	if _, err := os.Stat(checkmarxDir); os.IsNotExist(err) {
		return
	}

	csvPath := filepath.Join(checkmarxDir, "contributors.csv")
	jsonPath := filepath.Join(checkmarxDir, "metadata.json")
	fileRemoved := false

	// Attempt to remove contributors.csv if it exists
	if _, err := os.Stat(csvPath); err == nil {
		if rmErr := os.Remove(csvPath); rmErr != nil {
			logger.PrintIfVerbose(fmt.Sprintf("Warning: Failed to remove contributors.csv: %s", rmErr.Error()))
		} else {
			logger.PrintIfVerbose("Removed contributors.csv after zip creation")
			fileRemoved = true
		}
	}

	// Attempt to remove metadata.json if it exists
	if _, err := os.Stat(jsonPath); err == nil {
		if rmErr := os.Remove(jsonPath); rmErr != nil {
			logger.PrintIfVerbose(fmt.Sprintf("Warning: Failed to remove metadata.json: %s", rmErr.Error()))
		} else {
			logger.PrintIfVerbose("Removed metadata.json after zip creation")
			fileRemoved = true
		}
	}

	// Only remove .checkmarx folder if it's empty after both contributor files removed (either or both may have existed)
	if fileRemoved {
		entries, err := os.ReadDir(checkmarxDir)
		if err == nil && len(entries) == 0 {
			if rmErr := os.Remove(checkmarxDir); rmErr != nil {
				logger.PrintIfVerbose(fmt.Sprintf("Warning: Failed to remove empty .checkmarx directory: %s", rmErr.Error()))
				return
			}
			logger.PrintIfVerbose("Removed empty .checkmarx directory (empty after removing contributor files)")
		} else if err == nil && len(entries) > 0 {
			logger.PrintIfVerbose(fmt.Sprintf("Kept .checkmarx directory (contains %d other file(s) e.g., containers/)", len(entries)))
		}
	}
}
