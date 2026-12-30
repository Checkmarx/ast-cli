package credentialstore

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/checkmarx/ast-cli/internal/configfile"
	"github.com/stretchr/testify/assert"
	"github.com/zalando/go-keyring"
)

func markerInFile(t *testing.T, resolver *Resolver) (interface{}, bool) {
	config, err := configfile.Load(resolver.filePath)
	assert.NoError(t, err)
	value, ok := config[noRotateKeyFor(CredentialAPIKey)]
	return value, ok
}

func TestRotateSkipsUserProvidedKey(t *testing.T) {
	resolver := newRotateResolver(t)
	ctx := context.Background()
	assert.NoError(t, resolver.Store(ctx, CredentialAPIKey, rotateOldToken))
	assert.NoError(t, resolver.MarkNoRotate(CredentialAPIKey, rotateOldToken))

	saved, err := resolver.Rotate(ctx, CredentialAPIKey, rotateOldToken, rotateNewToken)

	assert.NoError(t, err)
	assert.False(t, saved)
	assertStored(t, resolver, rotateOldToken)
}

func TestRotateSkipsUserProvidedKeyInConfigFile(t *testing.T) {
	resolver, path := newConfigFileResolver(t, PolicyDisabled, nil, rotateOldToken)
	assert.NoError(t, resolver.MarkNoRotate(CredentialAPIKey, rotateOldToken))

	saved, err := resolver.Rotate(context.Background(), CredentialAPIKey, rotateOldToken, rotateNewToken)

	assert.NoError(t, err)
	assert.False(t, saved)
	assert.Equal(t, rotateOldToken, storedInFile(t, path))
}

func TestRotateResumesWhenMarkerIsStale(t *testing.T) {
	resolver := newRotateResolver(t)
	ctx := context.Background()
	assert.NoError(t, resolver.Store(ctx, CredentialAPIKey, rotateOldToken))
	assert.NoError(t, resolver.MarkNoRotate(CredentialAPIKey, rotateOldToken))
	// A login from a CLI that does not know the marker replaces the credential.
	assert.NoError(t, resolver.Store(ctx, CredentialAPIKey, "login-token"))

	saved, err := resolver.Rotate(ctx, CredentialAPIKey, "login-token", rotateNewToken)

	assert.NoError(t, err)
	assert.True(t, saved)
	assertStored(t, resolver, rotateNewToken)
}

func TestMarkNoRotateStoresFingerprintNotKey(t *testing.T) {
	resolver := newRotateResolver(t)
	assert.NoError(t, resolver.MarkNoRotate(CredentialAPIKey, rotateOldToken))

	marker, ok := markerInFile(t, resolver)

	assert.True(t, ok)
	assert.Equal(t, noRotateFingerprint(rotateOldToken), marker)
	assert.NotContains(t, marker, rotateOldToken)
}

func TestMarkNoRotateIgnoresOtherCredentialsAndEmptyValue(t *testing.T) {
	resolver := newRotateResolver(t)

	assert.NoError(t, resolver.MarkNoRotate(CredentialClientSecret, "secret"))
	assert.NoError(t, resolver.MarkNoRotate(CredentialAPIKey, ""))
	assert.ErrorIs(t, resolver.MarkNoRotate("bogus", "x"), ErrInvalidName)

	_, ok := markerInFile(t, resolver)
	assert.False(t, ok)
}

func TestClearRemovesNoRotateMarker(t *testing.T) {
	resolver := newRotateResolver(t)
	ctx := context.Background()
	assert.NoError(t, resolver.Store(ctx, CredentialAPIKey, rotateOldToken))
	assert.NoError(t, resolver.MarkNoRotate(CredentialAPIKey, rotateOldToken))

	assert.NoError(t, resolver.Clear(ctx, CredentialAPIKey))

	_, ok := markerInFile(t, resolver)
	assert.False(t, ok)
}

func TestClearNoRotateWithoutMarkerIsNoOp(t *testing.T) {
	resolver := newRotateResolver(t)
	assert.NoError(t, resolver.ClearNoRotate(CredentialAPIKey))
	assert.NoError(t, resolver.ClearNoRotate(CredentialClientSecret))
}

func newFailingStoreResolver(t *testing.T, storeErr error) *Resolver {
	return NewResolver(filepath.Join(t.TempDir(), "checkmarxcli.yaml"), PolicyRequired, failingStore{err: storeErr})
}

func TestStoreUserProvidedMarksAndStoresKey(t *testing.T) {
	resolver := newRotateResolver(t)
	ctx := context.Background()

	assert.NoError(t, resolver.StoreUserProvided(ctx, CredentialAPIKey, rotateOldToken))

	assertStored(t, resolver, rotateOldToken)
	saved, err := resolver.Rotate(ctx, CredentialAPIKey, rotateOldToken, rotateNewToken)
	assert.NoError(t, err)
	assert.False(t, saved)
}

func TestStoreUserProvidedDoesNotStoreWhenMarkerCannotBeWritten(t *testing.T) {
	keyring.MockInit()
	t.Cleanup(keyring.MockInit)
	store := NewCredentialStore(CanonicalConfigPath(t.TempDir()))
	missingDir := filepath.Join(t.TempDir(), "missing", "checkmarxcli.yaml")
	resolver := NewResolver(missingDir, PolicyRequired, store)

	err := resolver.StoreUserProvided(context.Background(), CredentialAPIKey, rotateOldToken)

	assert.Error(t, err)
	_, resolveErr := store.Get(context.Background(), CredentialAPIKey)
	assert.ErrorIs(t, resolveErr, ErrNotFound)
}

func TestStoreUserProvidedRestoresPreviousMarkerWhenStoreFails(t *testing.T) {
	resolver := newFailingStoreResolver(t, errors.New("keyring write failed"))
	assert.NoError(t, resolver.MarkNoRotate(CredentialAPIKey, rotateOldToken))

	err := resolver.StoreUserProvided(context.Background(), CredentialAPIKey, rotateNewToken)

	assert.Error(t, err)
	marker, ok := markerInFile(t, resolver)
	assert.True(t, ok)
	assert.Equal(t, noRotateFingerprint(rotateOldToken), marker)
}

func TestStoreUserProvidedLeavesNoMarkerWhenStoreFailsWithoutPrevious(t *testing.T) {
	resolver := newFailingStoreResolver(t, errors.New("keyring write failed"))

	err := resolver.StoreUserProvided(context.Background(), CredentialAPIKey, rotateNewToken)

	assert.Error(t, err)
	_, ok := markerInFile(t, resolver)
	assert.False(t, ok)
}

func TestClearKeepsMarkerWhenDeleteFails(t *testing.T) {
	resolver := newFailingStoreResolver(t, errors.New("keyring delete failed"))
	assert.NoError(t, resolver.MarkNoRotate(CredentialAPIKey, rotateOldToken))

	err := resolver.Clear(context.Background(), CredentialAPIKey)

	assert.Error(t, err)
	marker, ok := markerInFile(t, resolver)
	assert.True(t, ok)
	assert.Equal(t, noRotateFingerprint(rotateOldToken), marker)
}

func TestClearRemovesMarkerWhenCredentialWasNotFound(t *testing.T) {
	resolver := newFailingStoreResolver(t, ErrNotFound)
	assert.NoError(t, resolver.MarkNoRotate(CredentialAPIKey, rotateOldToken))

	err := resolver.Clear(context.Background(), CredentialAPIKey)

	assert.ErrorIs(t, err, ErrNotFound)
	_, ok := markerInFile(t, resolver)
	assert.False(t, ok)
}
