package wrappers

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	commonParams "github.com/checkmarx/ast-cli/internal/params"
	"github.com/spf13/viper"
	"gotest.tools/assert"
)

type capturedRequest struct {
	method string
	path   string
	auth   bool
	called bool
}

func stubPermissionRequest(t *testing.T, statusCode int, body string, sendErr error) *capturedRequest {
	t.Helper()
	captured := &capturedRequest{}
	original := sendPermissionRequest
	originalPath := viper.GetString(commonParams.AccessManagementPathKey)
	viper.Set(commonParams.AccessManagementPathKey, "api/access-management")
	sendPermissionRequest = func(method, path string, _ io.Reader, auth bool, _ uint) (*http.Response, error) {
		captured.called = true
		captured.method = method
		captured.path = path
		captured.auth = auth
		if sendErr != nil {
			return nil, sendErr
		}
		return &http.Response{StatusCode: statusCode, Body: io.NopCloser(strings.NewReader(body))}, nil
	}
	t.Cleanup(func() {
		sendPermissionRequest = original
		viper.Set(commonParams.AccessManagementPathKey, originalPath)
	})
	return captured
}

func TestCheckPermissionByAccessToken_AccessGranted(t *testing.T) {
	captured := stubPermissionRequest(t, http.StatusOK, `{"accessGranted":true}`, nil)

	granted, err := (&JWTStruct{}).CheckPermissionByAccessToken("tenant-id", "override-policy-management", PermissionResourceTypeTenant)

	assert.NilError(t, err)
	assert.Assert(t, granted)
	assert.Equal(t, captured.method, http.MethodGet)
	assert.Assert(t, captured.auth)
}

func TestCheckPermissionByAccessToken_AccessDenied(t *testing.T) {
	stubPermissionRequest(t, http.StatusOK, `{"accessGranted":false}`, nil)

	granted, err := (&JWTStruct{}).CheckPermissionByAccessToken("tenant-id", "override-policy-management", PermissionResourceTypeTenant)

	assert.NilError(t, err)
	assert.Assert(t, !granted)
}

func TestCheckPermissionByAccessToken_BuildsQuery(t *testing.T) {
	tests := []struct {
		name         string
		resourceID   string
		action       string
		resourceType string
	}{
		{"tenant resource", "tenant-1", "override-policy-management", PermissionResourceTypeTenant},
		{"project resource", "project-1", "view-project", PermissionResourceTypeProject},
		{"application resource", "app-1", "update-application", PermissionResourceTypeApplication},
		{"values needing escaping", "id with space&x=y", "some action", PermissionResourceTypeProject},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			captured := stubPermissionRequest(t, http.StatusOK, `{"accessGranted":true}`, nil)

			_, err := (&JWTStruct{}).CheckPermissionByAccessToken(tt.resourceID, tt.action, tt.resourceType)

			assert.NilError(t, err)
			assert.Assert(t, strings.HasPrefix(captured.path, "api/access-management/has-access?"))
			parsed, parseErr := url.Parse(captured.path)
			assert.NilError(t, parseErr)
			query := parsed.Query()
			assert.Equal(t, query.Get("resource-id"), tt.resourceID)
			assert.Equal(t, query.Get("action"), tt.action)
			assert.Equal(t, query.Get("resource-type"), tt.resourceType)
		})
	}
}

func TestCheckPermissionByAccessToken_TrimsParameters(t *testing.T) {
	captured := stubPermissionRequest(t, http.StatusOK, `{"accessGranted":true}`, nil)

	_, err := (&JWTStruct{}).CheckPermissionByAccessToken("  tenant-1 ", " act ", " tenant ")

	assert.NilError(t, err)
	parsed, parseErr := url.Parse(captured.path)
	assert.NilError(t, parseErr)
	assert.Equal(t, parsed.Query().Get("resource-id"), "tenant-1")
	assert.Equal(t, parsed.Query().Get("action"), "act")
	assert.Equal(t, parsed.Query().Get("resource-type"), "tenant")
}

func TestCheckPermissionByAccessToken_MissingParameters(t *testing.T) {
	tests := []struct {
		name         string
		resourceID   string
		action       string
		resourceType string
	}{
		{"missing resource id", "", "action", "tenant"},
		{"missing action", "id", "", "tenant"},
		{"missing resource type", "id", "action", ""},
		{"all blank", "  ", " ", "  "},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			captured := stubPermissionRequest(t, http.StatusOK, `{"accessGranted":true}`, nil)

			granted, err := (&JWTStruct{}).CheckPermissionByAccessToken(tt.resourceID, tt.action, tt.resourceType)

			assert.ErrorContains(t, err, "required")
			assert.Assert(t, !granted)
			assert.Assert(t, !captured.called)
		})
	}
}

func TestCheckPermissionByAccessToken_HTTPStatusErrors(t *testing.T) {
	for _, status := range []int{http.StatusBadRequest, http.StatusNotFound, http.StatusInternalServerError, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			stubPermissionRequest(t, status, `{"message":"failure","type":"ERROR","code":1}`, nil)

			granted, err := (&JWTStruct{}).CheckPermissionByAccessToken("id", "action", PermissionResourceTypeTenant)

			assert.ErrorContains(t, err, "status code")
			assert.Assert(t, !granted)
		})
	}
}

func TestCheckPermissionByAccessToken_TransportError(t *testing.T) {
	stubPermissionRequest(t, 0, "", errors.New("connection refused"))

	granted, err := (&JWTStruct{}).CheckPermissionByAccessToken("id", "action", PermissionResourceTypeTenant)

	assert.ErrorContains(t, err, "connection refused")
	assert.Assert(t, !granted)
}

func TestCheckPermissionByAccessToken_InvalidResponseBody(t *testing.T) {
	for name, body := range map[string]string{"malformed json": `{not json`, "empty body": ``} {
		t.Run(name, func(t *testing.T) {
			stubPermissionRequest(t, http.StatusOK, body, nil)

			granted, err := (&JWTStruct{}).CheckPermissionByAccessToken("id", "action", PermissionResourceTypeTenant)

			assert.ErrorContains(t, err, "parse")
			assert.Assert(t, !granted)
		})
	}
}

func TestCheckPermissionByAccessToken_MissingAccessGrantedFieldDeniesAccess(t *testing.T) {
	stubPermissionRequest(t, http.StatusOK, `{}`, nil)

	granted, err := (&JWTStruct{}).CheckPermissionByAccessToken("id", "action", PermissionResourceTypeTenant)

	assert.NilError(t, err)
	assert.Assert(t, !granted)
}

func TestNormalizeTenantID(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected string
	}{
		{"plain id", "abc-123", "abc-123"},
		{"prefixed id", "realm::abc-123", "abc-123"},
		{"multiple separators", "a::b::abc-123", "abc-123"},
		{"empty", "", ""},
		{"trailing separator", "realm::", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, normalizeTenantID(tt.input), tt.expected)
		})
	}
}
