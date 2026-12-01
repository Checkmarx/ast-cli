//go:build !integration

package commands

import (
	"errors"
	"testing"

	"github.com/checkmarx/ast-cli/internal/wrappers"
	"github.com/checkmarx/ast-cli/internal/wrappers/mock"
	"gotest.tools/assert"
)

type tenantIDErrorJWTWrapper struct {
	mock.JWTMockWrapper
	err error
}

func (w *tenantIDErrorJWTWrapper) ExtractTenantIDFromToken() (string, error) {
	return "", w.err
}

func TestHasOverridePolicyManagementPermission_PassesExpectedParameters(t *testing.T) {
	var gotResourceID, gotAction, gotResourceType string
	jwtWrapper := &mock.JWTMockWrapper{
		CustomCheckPermission: func(resourceID, action, resourceType string) (bool, error) {
			gotResourceID, gotAction, gotResourceType = resourceID, action, resourceType
			return true, nil
		},
	}

	granted, err := hasOverridePolicyManagementPermission(jwtWrapper)

	assert.NilError(t, err)
	assert.Assert(t, granted)
	assert.Equal(t, gotResourceID, "test-tenant-id")
	assert.Equal(t, gotAction, OverridePolicyManagement)
	assert.Equal(t, gotResourceType, wrappers.PermissionResourceTypeTenant)
}

func TestHasOverridePolicyManagementPermission_Denied(t *testing.T) {
	jwtWrapper := &mock.JWTMockWrapper{
		CustomCheckPermission: func(string, string, string) (bool, error) { return false, nil },
	}

	granted, err := hasOverridePolicyManagementPermission(jwtWrapper)

	assert.NilError(t, err)
	assert.Assert(t, !granted)
}

func TestHasOverridePolicyManagementPermission_PermissionCheckError(t *testing.T) {
	jwtWrapper := &mock.JWTMockWrapper{
		CustomCheckPermission: func(string, string, string) (bool, error) { return false, errors.New("check failed") },
	}

	granted, err := hasOverridePolicyManagementPermission(jwtWrapper)

	assert.ErrorContains(t, err, "check failed")
	assert.Assert(t, !granted)
}

func TestHasOverridePolicyManagementPermission_TenantIDError(t *testing.T) {
	called := false
	jwtWrapper := &tenantIDErrorJWTWrapper{
		JWTMockWrapper: mock.JWTMockWrapper{
			CustomCheckPermission: func(string, string, string) (bool, error) {
				called = true
				return true, nil
			},
		},
		err: errors.New("no tenant id"),
	}

	granted, err := hasOverridePolicyManagementPermission(jwtWrapper)

	assert.ErrorContains(t, err, "no tenant id")
	assert.Assert(t, !granted)
	assert.Assert(t, !called)
}
