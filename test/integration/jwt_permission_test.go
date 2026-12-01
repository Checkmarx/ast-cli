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

func TestCheckPermissionForTenant(t *testing.T) {
	jwtWrapper := wrappers.NewJwtWrapper()
	tenantID, err := jwtWrapper.ExtractTenantIDFromToken()
	assert.NilError(t, err)

	_, err = jwtWrapper.CheckPermission(tenantID, overridePolicyManagementAction, wrappers.PermissionResourceTypeGlobal)

	assert.NilError(t, err)
}

func TestCheckPermissionUnknownActionIsNotGranted(t *testing.T) {
	jwtWrapper := wrappers.NewJwtWrapper()
	tenantID, err := jwtWrapper.ExtractTenantIDFromToken()
	assert.NilError(t, err)

	granted, err := jwtWrapper.CheckPermission(tenantID, "non-existing-action-role", wrappers.PermissionResourceTypeGlobal)

	if err == nil {
		assert.Assert(t, !granted)
	}
}

func TestCheckPermissionInvalidResourceType(t *testing.T) {
	jwtWrapper := wrappers.NewJwtWrapper()
	tenantID, err := jwtWrapper.ExtractTenantIDFromToken()
	assert.NilError(t, err)

	granted, err := jwtWrapper.CheckPermission(tenantID, overridePolicyManagementAction, "invalid-resource-type")

	assert.Assert(t, err != nil)
	assert.Assert(t, !granted)
}

func TestCheckPermissionMissingParameters(t *testing.T) {
	jwtWrapper := wrappers.NewJwtWrapper()

	for _, args := range [][3]string{
		{"", overridePolicyManagementAction, wrappers.PermissionResourceTypeGlobal},
		{"tenant", "", wrappers.PermissionResourceTypeGlobal},
		{"tenant", overridePolicyManagementAction, ""},
	} {
		granted, err := jwtWrapper.CheckPermission(args[0], args[1], args[2])
		assert.Assert(t, err != nil)
		assert.Assert(t, !granted)
	}
}
