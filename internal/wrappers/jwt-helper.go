package wrappers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/user"
	"runtime"
	"strconv"
	"strings"

	"github.com/checkmarx/ast-cli/internal/logger"
	commonParams "github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/wrappers/configuration"
	"github.com/checkmarx/ast-cli/internal/wrappers/utils"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/pkg/errors"
	"github.com/spf13/viper"
	"golang.org/x/sys/windows/registry"
)

// JWTStruct model used to get all jwt fields
type JWTStruct struct {
	Tenant     string `json:"tenant_name"`
	AstLicense struct {
		LicenseData struct {
			AllowedEngines []string `json:"allowedEngines"`
			DastEnabled    bool     `json:"dastEnabled"`
		} `json:"LicenseData"`
	} `json:"ast-license"`
	ASTRoles             []string `json:"roles_ast"`
	jwt.RegisteredClaims          // Embedding the standard claims
}

type JWTWrapper interface {
	GetAllowedEngines(featureFlagsWrapper FeatureFlagsWrapper) (allowedEngines map[string]bool, err error)
	GetLicenseDetails() (licenseDetails map[string]string, err error)
	IsAllowedEngine(engine string) (bool, error)
	ExtractTenantFromToken() (tenant string, err error)
	ExtractTenantIDFromToken() (tenantID string, err error)
	CheckPermission(resourceID, action, resourceType string) (permission bool, err error)
}

// Resource types accepted when checking a permission.
const (
	PermissionResourceTypeGlobal      = "global"
	PermissionResourceTypeProject     = "project"
	PermissionResourceTypeApplication = "application"

	tenantIDSeparator         = "::"
	hasAccessPath             = "has-access"
	hasAccessActionParam      = "action"
	hasAccessResourceIDParam  = "resource-id"
	hasAccessResourceTypeParm = "resource-type"
)

var sendPermissionRequest = SendHTTPRequest

func NewJwtWrapper() JWTWrapper {
	return &JWTStruct{}
}

func getEnabledEngines(scsLicensingV2 bool) (enabledEngines []string) {
	enabledEngines = []string{"sast", "sca", "api-security", "iac-security", "containers", "aisc"}
	if scsLicensingV2 {
		enabledEngines = append(enabledEngines, commonParams.RepositoryHealthType, commonParams.SecretDetectionType)
	} else {
		enabledEngines = append(enabledEngines, commonParams.ScsType, commonParams.EnterpriseSecretsType)
	}
	return enabledEngines
}

func getDefaultEngines(scsLicensingV2 bool) (defaultEngines map[string]bool) {
	defaultEngines = map[string]bool{
		"sast":         true,
		"sca":          true,
		"api-security": true,
		"iac-security": true,
		"containers":   true,
		"aisc":         true,
	}
	if scsLicensingV2 {
		defaultEngines[commonParams.RepositoryHealthType] = true
		defaultEngines[commonParams.SecretDetectionType] = true
	} else {
		defaultEngines[commonParams.ScsType] = true
		defaultEngines[commonParams.EnterpriseSecretsType] = true
	}
	return defaultEngines
}

// GetAllowedEngines will return a map with user allowed engines
func (*JWTStruct) GetAllowedEngines(featureFlagsWrapper FeatureFlagsWrapper) (allowedEngines map[string]bool, err error) {
	scsLicensingV2Flag, _ := GetSpecificFeatureFlag(featureFlagsWrapper, ScsLicensingV2Enabled)
	flagResponse, _ := GetSpecificFeatureFlag(featureFlagsWrapper, PackageEnforcementEnabled)
	if flagResponse.Status {
		jwtStruct, err := getJwtStruct()
		if err != nil {
			return nil, err
		}
		allowedEngines = prepareEngines(jwtStruct.AstLicense.LicenseData.AllowedEngines, scsLicensingV2Flag.Status)
		return allowedEngines, nil
	}

	return getDefaultEngines(scsLicensingV2Flag.Status), nil
}

func (*JWTStruct) GetLicenseDetails() (licenseDetails map[string]string, err error) {
	jwtStruct, err := getJwtStruct()
	if err != nil {
		return nil, err
	}
	return buildLicenseDetailsFromJWT(jwtStruct), nil
}

func buildLicenseDetailsFromJWT(jwtStruct *JWTStruct) map[string]string {
	licenseDetails := make(map[string]string)

	assistEnabled := containsIgnoreCase(jwtStruct.AstLicense.LicenseData.AllowedEngines, commonParams.CheckmarxOneAssistType) ||
		containsIgnoreCase(jwtStruct.AstLicense.LicenseData.AllowedEngines, commonParams.AIProtectionType)
	devAssistEnabled := containsIgnoreCase(jwtStruct.AstLicense.LicenseData.AllowedEngines, commonParams.CheckmarxDevAssistType)

	licenseDetails[commonParams.CxOneAssistEnabledKey] = strconv.FormatBool(assistEnabled)
	licenseDetails[commonParams.CxDevAssistEnabledKey] = strconv.FormatBool(devAssistEnabled)
	licenseDetails[commonParams.DastEnabledKey] = strconv.FormatBool(jwtStruct.AstLicense.LicenseData.DastEnabled)

	return licenseDetails
}

// containsIgnoreCase returns true if target exists in arr using case-insensitive comparison
func containsIgnoreCase(arr []string, target string) bool {
	for _, s := range arr {
		if strings.EqualFold(s, target) {
			return true
		}
	}
	return false
}

func getJwtStruct() (*JWTStruct, error) {
	accessToken, err := GetAccessToken()
	if err != nil {
		return nil, err
	}
	return extractFromTokenToJwtStruct(accessToken)
}

// IsAllowedEngine will return if the engine is allowed in the user license
func (*JWTStruct) IsAllowedEngine(engine string) (bool, error) {
	jwtStruct, err := getJwtStruct()
	if err != nil {
		return false, err
	}

	for _, allowedEngine := range jwtStruct.AstLicense.LicenseData.AllowedEngines {
		if strings.EqualFold(allowedEngine, engine) {
			return true, nil
		}
	}
	return false, nil
}

func prepareEngines(engines []string, scsLicensingV2 bool) map[string]bool {
	m := make(map[string]bool)
	for _, value := range engines {
		engine := strings.Replace(strings.ToLower(value), strings.ToLower(commonParams.APISecurityLabel), commonParams.APISecurityType, 1)
		engine = strings.Replace(strings.ToLower(engine), commonParams.KicsType, commonParams.IacType, 1)
		if scsLicensingV2 {
			engine = strings.Replace(strings.ToLower(engine), strings.ToLower(commonParams.RepositoryHealthLabel), commonParams.RepositoryHealthType, 1)
			engine = strings.Replace(strings.ToLower(engine), strings.ToLower(commonParams.SecretDetectionLabel), commonParams.SecretDetectionType, 1)
		} else {
			engine = strings.Replace(strings.ToLower(engine), strings.ToLower(commonParams.EnterpriseSecretsLabel), commonParams.EnterpriseSecretsType, 1)
		}

		// Current limitation, CxOne is including non-engines in the JWT
		enabledEngines := getEnabledEngines(scsLicensingV2)
		if utils.Contains(enabledEngines, strings.ToLower(engine)) {
			m[strings.ToLower(engine)] = true
		}
	}
	return m
}

func extractFromTokenToJwtStruct(accessToken string) (*JWTStruct, error) {
	// Create a new Parser instance
	parser := jwt.NewParser(jwt.WithoutClaimsValidation())

	token, _, err := parser.ParseUnverified(accessToken, &JWTStruct{})
	if err != nil {
		return nil, errors.Errorf(APIKeyDecodeErrorFormat, err)
	}

	claims, ok := token.Claims.(*JWTStruct)
	if !ok {
		return nil, errors.Errorf(APIKeyDecodeErrorFormat, err)
	}

	return claims, nil
}

func (*JWTStruct) ExtractTenantFromToken() (tenant string, err error) {
	jwtStruct, err := getJwtStruct()
	if err != nil {
		return "", err
	}
	return jwtStruct.Tenant, nil
}

// ExtractTenantIDFromToken returns the tenant id claim of the access token
func (*JWTStruct) ExtractTenantIDFromToken() (tenantID string, err error) {
	accessToken, err := GetAccessToken()
	if err != nil {
		return "", err
	}
	return GetTenantIDFromToken(accessToken)
}

// GetTenantIDFromToken returns the tenant id claim of the given token, without the realm prefix
func GetTenantIDFromToken(accessToken string) (string, error) {
	tenantID, err := ExtractFromTokenClaims(accessToken, tenantIDClaimKey)
	if err != nil {
		return "", err
	}
	return normalizeTenantID(tenantID), nil
}

func normalizeTenantID(tenantID string) string {
	if idx := strings.LastIndex(tenantID, tenantIDSeparator); idx >= 0 {
		return tenantID[idx+len(tenantIDSeparator):]
	}
	return tenantID
}

// CheckPermission checks if the action is granted on the given resource
func (*JWTStruct) CheckPermission(resourceID, action, resourceType string) (hasPermission bool, err error) {
	resourceID = strings.TrimSpace(resourceID)
	action = strings.TrimSpace(action)
	resourceType = strings.TrimSpace(resourceType)
	if resourceID == "" || action == "" || resourceType == "" {
		return false, errors.Errorf("resource id, action and resource type are required to check permission")
	}

	query := url.Values{}
	query.Set(hasAccessActionParam, action)
	query.Set(hasAccessResourceIDParam, resourceID)
	query.Set(hasAccessResourceTypeParm, resourceType)
	path := fmt.Sprintf("%s/%s?%s", viper.GetString(commonParams.AccessManagementPathKey), hasAccessPath, query.Encode())

	resp, err := sendPermissionRequest(http.MethodGet, path, nil, true, viper.GetUint(commonParams.ClientTimeoutKey))
	if err != nil {
		return false, errors.Wrapf(err, "failed to check permission '%s'", action)
	}
	defer func() {
		_ = resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return false, errors.Errorf("failed to check permission '%s', status code: %d", action, resp.StatusCode)
	}

	var response HasAccessResponse
	if err = json.NewDecoder(resp.Body).Decode(&response); err != nil {
		return false, errors.Wrapf(err, "failed to parse permission response")
	}
	return response.HasAccess, nil
}

func GetUniqueID() string {
	var uniqueID string
	// Check License first
	jwtWrapper := NewJwtWrapper()
	devAssistAllowed, err := jwtWrapper.IsAllowedEngine(commonParams.CheckmarxDevAssistType)
	if err != nil {
		logger.PrintIfVerbose("Failed to check engine allowance: " + err.Error())
		return ""
	}

	oneAssistAllowed, err := jwtWrapper.IsAllowedEngine(commonParams.CheckmarxOneAssistType)
	if err != nil {
		logger.PrintIfVerbose("Failed to check engine allowance: " + err.Error())
		return ""
	}

	if !devAssistAllowed && !oneAssistAllowed {
		return ""
	}

	// Check if unique id is already set
	uniqueID = viper.GetString(commonParams.UniqueIDConfigKey)
	if uniqueID != "" && isValidUniqueIDFormat(uniqueID) {
		return uniqueID
	}

	if uniqueID != "" {
		logger.PrintIfVerbose("Existing unique ID invalid format, regenerating")
	}

	// Generate new unique id
	currentUser, err := user.Current()
	if err != nil {
		logger.PrintIfVerbose("Failed to get user: " + err.Error())
		return ""
	}
	username := currentUser.Username
	username = strings.TrimSpace(username)
	if strings.Contains(username, "\\") {
		username = strings.Split(username, "\\")[1]
	}
	uniqueID = uuid.New().String() + "_" + username
	viper.Set(commonParams.UniqueIDConfigKey, uniqueID)
	configFilePath, _ := configuration.GetConfigFilePath()
	err = configuration.SafeWriteSingleConfigKeyString(configFilePath, commonParams.UniqueIDConfigKey, uniqueID)
	if err != nil {
		logger.PrintIfVerbose("Failed to write config: " + err.Error())
		return ""
	}
	return uniqueID
}

func isValidUniqueIDFormat(uniqueID string) bool {
	parts := strings.Split(uniqueID, "_")
	if len(parts) != 2 {
		return false
	}

	guid := parts[0]
	storedUsername := parts[1]

	if len(guid) != 36 {
		return false
	}

	if _, err := uuid.Parse(guid); err != nil {
		return false
	}

	if storedUsername == "" {
		return false
	}

	currentUser, err := user.Current()
	if err != nil {
		return false
	}
	currentUsername := currentUser.Username
	currentUsername = strings.TrimSpace(currentUsername)
	if strings.Contains(currentUsername, "\\") {
		currentUsername = strings.Split(currentUsername, "\\")[1]
	}

	if storedUsername != currentUsername {
		return false
	}

	return true
}

func GetSessionID() string {
	sessionID := uuid.New().String()
	viper.Set(commonParams.SessionIDConfigKey, sessionID)
	configFilePath, err := configuration.GetConfigFilePath()
	if err != nil {
		logger.PrintIfVerbose("Failed to get config file path: " + err.Error())
		return sessionID
	}

	err = configuration.SafeWriteSingleConfigKeyString(configFilePath, commonParams.SessionIDConfigKey, sessionID)
	if err != nil {
		logger.PrintIfVerbose("Failed to write session ID config: " + err.Error())
	}
	return sessionID
}

func GetMachineID() string {
	switch runtime.GOOS {
	case "windows":
		return getWindowsMachineID()
	case "darwin":
		return getMacOSMachineID()
	case "linux":
		return getLinuxMachineID()
	default:
		return ""
	}
}

func getWindowsMachineID() string {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Cryptography`, registry.QUERY_VALUE|registry.WOW64_64KEY)
	if err != nil {
		logger.PrintIfVerbose("Failed to open registry key: " + err.Error())
		return ""
	}
	defer k.Close()

	machineID, _, err := k.GetStringValue("MachineGuid")
	if err != nil {
		logger.PrintIfVerbose("Failed to read MachineGuid from registry: " + err.Error())
		return ""
	}
	return machineID
}

func getMacOSMachineID() string {
	buf := &bytes.Buffer{}
	cmd := exec.Command("ioreg", "-rd1", "-c", "IOPlatformExpertDevice")
	cmd.Stdout = buf
	err := cmd.Run()
	if err != nil {
		logger.PrintIfVerbose("Failed to run ioreg: " + err.Error())
		return ""
	}
	for _, line := range strings.Split(buf.String(), "\n") {
		if strings.Contains(line, "IOPlatformUUID") {
			parts := strings.SplitAfter(line, `" = "`)
			if len(parts) == 2 {
				machineID := strings.TrimRight(parts[1], `"`)
				return strings.TrimSpace(machineID)
			}
		}
	}
	return ""
}

func getLinuxMachineID() string {
	machineID, err := os.ReadFile("/var/lib/dbus/machine-id")
	if err == nil {
		return strings.TrimSpace(string(machineID))
	}
	machineID, err = os.ReadFile("/etc/machine-id")
	if err == nil {
		return strings.TrimSpace(string(machineID))
	}
	return ""
}
