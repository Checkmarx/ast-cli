package configuration

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/checkmarx/ast-cli/internal/configfile"
	"github.com/checkmarx/ast-cli/internal/credentialstore"
	"github.com/checkmarx/ast-cli/internal/params"
	"github.com/stretchr/testify/assert"
	"github.com/zalando/go-keyring"
)

const noRotateConfigKey = "cx_apikey_no_rotate"

func installConfigResolver(t *testing.T) (resolver *credentialstore.Resolver, path string) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	store := credentialstore.NewCredentialStore(credentialstore.CanonicalConfigPath(t.TempDir()))
	path = filepath.Join(t.TempDir(), "checkmarxcli.yaml")
	resolver = credentialstore.NewResolver(path, credentialstore.PolicyRequired, store)
	credentialstore.SetDefaultResolverForTest(resolver)
	t.Cleanup(credentialstore.ResetForTest)
	return resolver, path
}

func TestSetConfigPropertyMarksAPIKeyAsUserProvided(t *testing.T) {
	_, path := installConfigResolver(t)

	assert.NoError(t, SetConfigProperty(params.AstAPIKey, "user-api-key"))

	config, err := configfile.Load(path)
	assert.NoError(t, err)
	assert.NotEmpty(t, config[noRotateConfigKey])
	assert.NotContains(t, config[noRotateConfigKey], "user-api-key")
}

func TestSetConfigPropertyAPIKeyIsNotRotated(t *testing.T) {
	resolver, _ := installConfigResolver(t)
	assert.NoError(t, SetConfigProperty(params.AstAPIKey, "user-api-key"))

	saved, err := resolver.Rotate(context.Background(), credentialstore.CredentialAPIKey, "user-api-key", "refresh-token")

	assert.NoError(t, err)
	assert.False(t, saved)
	stored, err := resolver.Resolve(context.Background(), credentialstore.CredentialAPIKey)
	assert.NoError(t, err)
	assert.Equal(t, "user-api-key", stored)
}

func TestSetConfigPropertyEmptyValueRemovesMarker(t *testing.T) {
	_, path := installConfigResolver(t)
	assert.NoError(t, SetConfigProperty(params.AstAPIKey, "user-api-key"))

	assert.NoError(t, SetConfigProperty(params.AstAPIKey, ""))

	config, err := configfile.Load(path)
	assert.NoError(t, err)
	_, ok := config[noRotateConfigKey]
	assert.False(t, ok)
}

func TestSetConfigPropertyClientSecretHasNoMarker(t *testing.T) {
	_, path := installConfigResolver(t)

	assert.NoError(t, SetConfigProperty(params.AccessKeySecretConfigKey, "secret"))

	config, err := configfile.Load(path)
	assert.NoError(t, err)
	_, ok := config[noRotateConfigKey]
	assert.False(t, ok)
}
