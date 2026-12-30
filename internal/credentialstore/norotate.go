package credentialstore

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/checkmarx/ast-cli/internal/configfile"
	"github.com/checkmarx/ast-cli/internal/logger"
)

const (
	// noRotateKeySuffix is appended to a credential's config key to name its no-rotate marker.
	noRotateKeySuffix = "_no_rotate"
	// noRotateHashBytes is how many bytes of the SHA-256 digest the marker keeps.
	noRotateHashBytes = 16
)

func noRotateKeyFor(credentialName string) string {
	return viperKeyFor(credentialName) + noRotateKeySuffix
}

// noRotateFingerprint is a short, non-reversible digest of value. It lets the marker
// refer to one specific stored credential, so a marker left behind after the
// credential is replaced (for example by a login from an older CLI) never matches.
func noRotateFingerprint(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:noRotateHashBytes])
}

// MarkNoRotate records that value, the credential just stored under
// credentialName, was supplied by the user (a classic API key) and must not be
// replaced by a refresh token that the identity provider rotates. Only the
// cx_apikey slot has a marker; other credentials are left alone.
func (r *Resolver) MarkNoRotate(credentialName, value string) error {
	if !IsValidCredentialName(credentialName) {
		return ErrInvalidName
	}
	if credentialName != CredentialAPIKey || value == "" {
		return nil
	}
	return configfile.SetKey(r.filePath, noRotateKeyFor(credentialName), noRotateFingerprint(value))
}

// StoreUserProvided stores a credential the user supplied and marks it as
// non-rotating. The marker is written first: a fingerprint for a value that was
// not stored yet only matches that exact value, whereas a marker written after
// the store could fail and leave a stored key that rotation then replaces. If
// the store fails, the previous marker is restored so the credential that is
// still stored keeps its protection.
func (r *Resolver) StoreUserProvided(ctx context.Context, credentialName, value string) error {
	if !IsValidCredentialName(credentialName) {
		return ErrInvalidName
	}
	previous, hadPrevious := r.noRotateMarker(credentialName)
	if err := r.MarkNoRotate(credentialName, value); err != nil {
		return err
	}
	err := r.Store(ctx, credentialName, value)
	if err != nil {
		r.restoreNoRotate(credentialName, previous, hadPrevious)
	}
	return err
}

func (r *Resolver) noRotateMarker(credentialName string) (interface{}, bool) {
	config, err := configfile.Load(r.filePath)
	if err != nil {
		return nil, false
	}
	marker, ok := config[noRotateKeyFor(credentialName)]
	return marker, ok
}

// restoreNoRotate puts the marker back as it was; best effort, since it only
// runs while another error is already being returned.
func (r *Resolver) restoreNoRotate(credentialName string, previous interface{}, hadPrevious bool) {
	if credentialName != CredentialAPIKey {
		return
	}
	var err error
	if hadPrevious {
		err = configfile.SetKey(r.filePath, noRotateKeyFor(credentialName), previous)
	} else {
		err = r.ClearNoRotate(credentialName)
	}
	if err != nil {
		logger.PrintfIfVerbose("credentialstore: could not restore %s marker: %v", credentialName, err)
	}
}

// ClearNoRotate removes the marker, for a credential that rotation may replace again.
func (r *Resolver) ClearNoRotate(credentialName string) error {
	if credentialName != CredentialAPIKey {
		return nil
	}
	return configfile.RemoveKey(r.filePath, noRotateKeyFor(credentialName))
}

// isNoRotate reports whether value is the credential the marker was written for.
func (r *Resolver) isNoRotate(credentialName, value string) bool {
	if credentialName != CredentialAPIKey || value == "" {
		return false
	}
	config, err := configfile.Load(r.filePath)
	if err != nil {
		return false
	}
	marker, ok := config[noRotateKeyFor(credentialName)]
	return ok && fmt.Sprint(marker) == noRotateFingerprint(value)
}
