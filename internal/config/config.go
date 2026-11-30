// Package config loads, edits and saves the m365 configuration file and
// overlays the environment. Environment variables always win over the file.
package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// DefaultClientID is the Entra application (client) ID used when neither the
// account nor M365_CLIENT_ID names one. It is set at build time via -ldflags
// and is empty in development builds.
var DefaultClientID = ""

// Defaults.
const (
	DefaultTimezone  = "Europe/Zurich"
	DefaultGraphBase = "https://graph.microsoft.com"
	DefaultAuthority = "https://login.microsoftonline.com"
)

// Storage kinds for the token cache.
const (
	StorageAuto     = "auto"
	StorageKeychain = "keychain"
	StorageFile     = "file"
)

// Access modes.
const (
	ModeLocal = "local"
	ModeProxy = "proxy"
)

// Policy holds the per-account guardrails.
type Policy struct {
	Send     bool   `json:"send"`
	ReadOnly bool   `json:"read_only"`
	Signoff  string `json:"signoff"`
}

// Account is one configured Microsoft 365 identity.
type Account struct {
	Login         string            `json:"login,omitempty"`
	Tenant        string            `json:"tenant,omitempty"`
	HomeAccountID string            `json:"home_account_id,omitempty"`
	ClientID      string            `json:"client_id,omitempty"`
	Mailboxes     map[string]string `json:"mailboxes,omitempty"`
	Storage       string            `json:"storage,omitempty"`
	Policy        Policy            `json:"policy"`
}

// StorageKind returns the configured storage, defaulting to auto.
func (a *Account) StorageKind() string {
	if a == nil || a.Storage == "" {
		return StorageAuto
	}
	return a.Storage
}

// Config is the on-disk configuration.
type Config struct {
	DefaultAccount string              `json:"default_account,omitempty"`
	Timezone       string              `json:"timezone,omitempty"`
	Lang           string              `json:"lang,omitempty"`
	Accounts       map[string]*Account `json:"accounts,omitempty"`
}

// AccountNames returns the configured account names, sorted.
func (c *Config) AccountNames() []string {
	names := make([]string, 0, len(c.Accounts))
	for n := range c.Accounts {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

// EnsureAccount returns the named account, creating it when missing. The
// first account ever created becomes the default.
func (c *Config) EnsureAccount(name string) *Account {
	if c.Accounts == nil {
		c.Accounts = map[string]*Account{}
	}
	a, ok := c.Accounts[name]
	if !ok {
		a = &Account{}
		c.Accounts[name] = a
	}
	if c.DefaultAccount == "" {
		c.DefaultAccount = name
	}
	return a
}

// userConfigDir is swapped in tests.
var userConfigDir = os.UserConfigDir

// Path returns the config file location: M365_CONFIG when set, else
// <os.UserConfigDir()>/m365/config.json.
func Path(getenv func(string) string) (string, error) {
	if p := getenv("M365_CONFIG"); p != "" {
		return filepath.Abs(p)
	}
	dir, err := userConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "m365", "config.json"), nil
}

// Dir is the directory holding the config file. Token caches and the state
// directory live below it, so M365_CONFIG relocates everything together.
func Dir(configPath string) string { return filepath.Dir(configPath) }

// StateDir holds refs, remembered throttling and sign-in metadata.
func StateDir(configPath string) string { return filepath.Join(Dir(configPath), "state") }

// TokenDir holds the token caches.
func TokenDir(configPath string) string { return filepath.Join(Dir(configPath), "tokens") }

// Load reads the config file. A missing file yields an empty Config; a
// corrupt file is an error naming the path.
func Load(path string) (*Config, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return &Config{}, nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, &Err{MsgKey: "config.corrupt", Args: []any{path, err.Error()}}
	}
	// Names end up in file paths (tokens, refs); a hand-edited file must not
	// smuggle in "..", slashes or other surprises.
	for name, a := range c.Accounts {
		if !ValidName(name) || a == nil {
			return nil, &Err{MsgKey: "config.bad_name_in_file", Args: []any{path, name}}
		}
		for alias := range a.Mailboxes {
			if !ValidName(alias) {
				return nil, &Err{MsgKey: "config.bad_name_in_file", Args: []any{path, alias}}
			}
		}
	}
	return &c, nil
}

// Save writes the config with 0600 permissions inside a 0700 directory.
func Save(path string, c *Config) error {
	raw, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return WriteFileAtomic(path, append(raw, '\n'))
}

// WriteFileAtomic writes data to path via a temp file in the same directory,
// fsync and rename, so a concurrent reader never sees a partial file. The
// directory is created 0700 and the file is 0600.
func WriteFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // no-op after a successful rename
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil && !isWindows() {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := rename(tmp.Name(), path); err != nil {
		return err
	}
	// Best effort: make the rename itself durable. Windows cannot open a
	// directory for this, which is fine.
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return nil
}

func isWindows() bool { return runtime.GOOS == "windows" }

// rename replaces to with from. On Windows a rename fails while another
// process has the target open (a concurrent reader), so it is retried for a
// short while there.
func rename(from, to string) error {
	err := os.Rename(from, to)
	for i := 1; err != nil && isWindows() && i <= 10; i++ {
		time.Sleep(time.Duration(i) * 20 * time.Millisecond)
		err = os.Rename(from, to)
	}
	return err
}

// PrivateDir creates dir 0700 and tightens it to 0700 if it already exists
// (on Unix; Windows relies on the profile's ACLs). Only for directories that
// belong to m365 alone: tokens, state, and the default config directory.
func PrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if isWindows() {
		return nil
	}
	return os.Chmod(dir, 0o700)
}

// WritePrivate is WriteFileAtomic into a directory made private first.
func WritePrivate(path string, data []byte) error {
	if err := PrivateDir(filepath.Dir(path)); err != nil {
		return err
	}
	return WriteFileAtomic(path, data)
}

// NormalizeLang maps a locale such as "de_CH.UTF-8" to "de" or "en". Anything
// that is not German is English.
func NormalizeLang(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.HasPrefix(s, "de") {
		return "de"
	}
	return "en"
}

// GraphVersion is appended to the Graph root (default, M365_GRAPH_BASE_URL
// or M365_URL).
const GraphVersion = "/v1.0"
