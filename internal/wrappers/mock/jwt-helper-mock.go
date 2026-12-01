package mock

import (
	"strconv"
	"strings"

	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/checkmarx/ast-cli/internal/wrappers"
)

type JWTMockWrapper struct {
	AIEnabled                 int
	EnterpriseSecretsEnabled  int
	SecretDetectionEnabled    int
	CheckmarxOneAssistEnabled int
	DastEnabled               bool
	CustomGetAllowedEngines   func(wrappers.FeatureFlagsWrapper) (map[string]bool, error)
	CustomIsAllowedEngine     func(engine string) (bool, error)
	CustomCheckPermission     func(resourceID, action, resourceType string) (bool, error)
}

const AIProtectionDisabled = 1
const CheckmarxOneAssistDisabled = 1
const EnterpriseSecretsDisabled = 1
const SecretDetectionDisabled = 1

var engines = []string{"sast", "sca", "api-security", "iac-security", "scs", "containers", "enterprise-secrets"}

const licenseEnabledValue = "true"

// GetAllowedEngines mock for tests
func (j *JWTMockWrapper) GetAllowedEngines(featureFlagsWrapper wrappers.FeatureFlagsWrapper) (allowedEngines map[string]bool, err error) {
	if j.CustomGetAllowedEngines != nil {
		allowedEngines, err = j.CustomGetAllowedEngines(featureFlagsWrapper)
		return allowedEngines, err
	}
	allowedEngines = make(map[string]bool)

	for _, value := range engines {
		allowedEngines[strings.ToLower(value)] = true
	}
	return allowedEngines, nil
}

func (*JWTMockWrapper) ExtractTenantFromToken() (tenant string, err error) {
	return "test-tenant", nil
}

// IsAllowedEngine mock for tests
func (j *JWTMockWrapper) IsAllowedEngine(engine string) (bool, error) {
	if j.CustomIsAllowedEngine != nil {
		return j.CustomIsAllowedEngine(engine)
	}
	if engine == params.AiProviderFlag {
		if j.AIEnabled == AIProtectionDisabled {
			return false, nil
		}
		return true, nil
	}

	if engine == params.EnterpriseSecretsLabel {
		if j.EnterpriseSecretsEnabled == EnterpriseSecretsDisabled {
			return false, nil
		}
		return true, nil
	}

	if engine == params.SecretDetectionLabel {
		if j.SecretDetectionEnabled == SecretDetectionDisabled {
			return false, nil
		}
		return true, nil
	}

	if engine == params.CheckmarxOneAssistType {
		if j.CheckmarxOneAssistEnabled == CheckmarxOneAssistDisabled {
			return false, nil
		}
		return true, nil
	}
	return true, nil
}

// ExtractTenantIDFromToken mock for tests
func (*JWTMockWrapper) ExtractTenantIDFromToken() (tenantID string, err error) {
	return "test-tenant-id", nil
}

// CheckPermissionByAccessToken mock for tests
func (j *JWTMockWrapper) CheckPermissionByAccessToken(resourceID, action, resourceType string) (permission bool, err error) {
	if j.CustomCheckPermission != nil {
		return j.CustomCheckPermission(resourceID, action, resourceType)
	}
	return true, nil
}

func (j *JWTMockWrapper) GetLicenseDetails() (licenseDetails map[string]string, err error) {
	licenseDetails = make(map[string]string)

	assistEnabled := (j.CheckmarxOneAssistEnabled != CheckmarxOneAssistDisabled) || (j.AIEnabled != AIProtectionDisabled)
	licenseDetails[params.CxOneAssistEnabledKey] = strconv.FormatBool(assistEnabled)

	standaloneEnabled := true
	licenseDetails[params.CxDevAssistEnabledKey] = strconv.FormatBool(standaloneEnabled)
	licenseDetails[params.DastEnabledKey] = strconv.FormatBool(j.DastEnabled)

	for _, engine := range engines {
		licenseDetails[engine] = licenseEnabledValue
	}

	return licenseDetails, nil
}
