//go:build integration

package integration

import (
	"testing"

	"github.com/checkmarx/ast-cli/internal/wrappers"
	"gotest.tools/assert"
)

const overridePolicyManagementAction = "override-policy-management"

func TestExtractTenantIDFromToken(t *testing.T) {
	tenantID, err := wrappers.NewJwtWrapper().ExtractTenantIDFromToken()

	assert.NilError(t, err)
	assert.Assert(t, tenantID != "")
}

func TestCheckPermissionByAccessTokenForTenant(t *testing.T) {
	jwtWrapper := wrappers.NewJwtWrapper()
	tenantID, err := jwtWrapper.ExtractTenantIDFromToken()
	assert.NilError(t, err)

	_, err = jwtWrapper.CheckPermissionByAccessToken(tenantID, overridePolicyManagementAction, wrappers.PermissionResourceTypeTenant)

	assert.NilError(t, err)
}

func TestCheckPermissionByAccessTokenUnknownActionIsNotGranted(t *testing.T) {
	jwtWrapper := wrappers.NewJwtWrapper()
	tenantID, err := jwtWrapper.ExtractTenantIDFromToken()
	assert.NilError(t, err)

	granted, err := jwtWrapper.CheckPermissionByAccessToken(tenantID, "non-existing-action-role", wrappers.PermissionResourceTypeTenant)

	if err == nil {
		assert.Assert(t, !granted)
	}
}

func TestCheckPermissionByAccessTokenInvalidResourceType(t *testing.T) {
	jwtWrapper := wrappers.NewJwtWrapper()
	tenantID, err := jwtWrapper.ExtractTenantIDFromToken()
	assert.NilError(t, err)

	granted, err := jwtWrapper.CheckPermissionByAccessToken(tenantID, overridePolicyManagementAction, "invalid-resource-type")

	assert.Assert(t, err != nil)
	assert.Assert(t, !granted)
}

func TestCheckPermissionByAccessTokenMissingParameters(t *testing.T) {
	jwtWrapper := wrappers.NewJwtWrapper()

	for _, args := range [][3]string{
		{"", overridePolicyManagementAction, wrappers.PermissionResourceTypeTenant},
		{"tenant", "", wrappers.PermissionResourceTypeTenant},
		{"tenant", overridePolicyManagementAction, ""},
	} {
		granted, err := jwtWrapper.CheckPermissionByAccessToken(args[0], args[1], args[2])
		assert.Assert(t, err != nil)
		assert.Assert(t, !granted)
	}
}
