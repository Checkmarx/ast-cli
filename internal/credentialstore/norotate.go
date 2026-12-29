package credentialstore

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"github.com/checkmarx/ast-cli/internal/configfile"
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
