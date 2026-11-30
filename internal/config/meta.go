package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// AuthMeta is non-secret sign-in metadata kept in the state directory, so
// `auth status` can answer without the network and without the keychain.
type AuthMeta struct {
	LoginScopes     []string  `json:"login_scopes,omitempty"`
	GrantedScopes   []string  `json:"granted_scopes,omitempty"`
	SignedInAt      time.Time `json:"signed_in_at"`
	LastTokenAt     time.Time `json:"last_token_at"`
	AccessExpiresAt time.Time `json:"access_expires_at"`
}

// RefreshLifetime is how long Entra keeps an unused refresh token alive.
const RefreshLifetime = 90 * 24 * time.Hour

// MetaPath is the metadata file of an account.
func MetaPath(configPath, account string) string {
	return filepath.Join(StateDir(configPath), "auth-"+account+".json")
}

// LoadMeta reads an account's metadata; missing or corrupt yields nil.
func LoadMeta(path string) *AuthMeta {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var m AuthMeta
	if json.Unmarshal(raw, &m) != nil {
		return nil
	}
	return &m
}

// SaveMeta writes an account's metadata.
func SaveMeta(path string, m *AuthMeta) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, append(raw, '\n'))
}

// RemoveMeta deletes an account's metadata.
func RemoveMeta(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
