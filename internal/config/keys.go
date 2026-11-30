package config

import (
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Err is a user-facing configuration error. MsgKey names a message in
// internal/i18n; the cli package translates it.
type Err struct {
	MsgKey string
	Args   []any
}

func (e *Err) Error() string { return e.MsgKey }

var nameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// ValidName reports whether s may be used as an account or mailbox name.
// Names appear in refs ("work/12"), so they cannot contain "/".
func ValidName(s string) bool { return nameRe.MatchString(s) }

// ValidTimezone reports whether s names a real IANA zone. "" and "Local"
// are refused: LoadLocation accepts them, but they mean UTC and whatever the
// machine is set to, and neither can go into Graph's timezone preference.
func ValidTimezone(s string) bool {
	if s == "" || s == "Local" {
		return false
	}
	_, err := time.LoadLocation(s)
	return err == nil
}

// ValidKeys lists the key patterns `config set` and `config unset` accept.
var ValidKeys = []string{
	"default_account",
	"timezone",
	"lang",
	"account.<name>.login",
	"account.<name>.client_id",
	"account.<name>.storage",
	"account.<name>.policy.send",
	"account.<name>.policy.read_only",
	"account.<name>.policy.signoff",
	"account.<name>.mailboxes.<alias>",
}

func unknownKey(key string) error {
	return &Err{MsgKey: "config.unknown_key", Args: []any{key, strings.Join(ValidKeys, ", ")}}
}

// splitAccountKey parses account.<name>.<field...>.
func splitAccountKey(key string) (name, field string, ok bool) {
	rest, found := strings.CutPrefix(key, "account.")
	if !found {
		return "", "", false
	}
	name, field, found = strings.Cut(rest, ".")
	if !found || name == "" || field == "" {
		return "", "", false
	}
	return name, field, true
}

func parseBool(key, v string) (bool, error) {
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, &Err{MsgKey: "config.bad_bool", Args: []any{key, v}}
	}
	return b, nil
}

// Set applies key=value to c.
func Set(c *Config, key, value string) error {
	switch key {
	case "default_account":
		if c.Accounts[value] == nil {
			return &Err{MsgKey: "config.no_such_account", Args: []any{value}}
		}
		c.DefaultAccount = value
		return nil
	case "timezone":
		if !ValidTimezone(value) {
			return &Err{MsgKey: "config.bad_timezone", Args: []any{value}}
		}
		c.Timezone = value
		return nil
	case "lang":
		if value != "en" && value != "de" {
			return &Err{MsgKey: "config.bad_lang", Args: []any{value}}
		}
		c.Lang = value
		return nil
	}
	name, field, ok := splitAccountKey(key)
	if !ok {
		return unknownKey(key)
	}
	if !ValidName(name) {
		return &Err{MsgKey: "config.bad_name", Args: []any{name}}
	}
	// Validate before creating the account so a typo leaves no trace.
	var apply func(a *Account)
	switch {
	case field == "login":
		if !strings.Contains(value, "@") {
			return &Err{MsgKey: "config.bad_address", Args: []any{key}}
		}
		apply = func(a *Account) {
			if a.Login != "" && !strings.EqualFold(a.Login, value) {
				// A different person: the stored sign-in no longer applies.
				a.Tenant, a.HomeAccountID = "", ""
			}
			a.Login = value
		}
	case field == "client_id":
		if strings.TrimSpace(value) == "" {
			return &Err{MsgKey: "config.empty_value", Args: []any{key}}
		}
		apply = func(a *Account) { a.ClientID = value }
	case field == "storage":
		if value != StorageAuto && value != StorageKeychain && value != StorageFile {
			return &Err{MsgKey: "config.bad_storage", Args: []any{value}}
		}
		apply = func(a *Account) { a.Storage = value }
	case field == "policy.send":
		b, err := parseBool(key, value)
		if err != nil {
			return err
		}
		apply = func(a *Account) { a.Policy.Send = b }
	case field == "policy.read_only":
		b, err := parseBool(key, value)
		if err != nil {
			return err
		}
		apply = func(a *Account) { a.Policy.ReadOnly = b }
	case field == "policy.signoff":
		apply = func(a *Account) { a.Policy.Signoff = value }
	case strings.HasPrefix(field, "mailboxes."):
		alias := strings.TrimPrefix(field, "mailboxes.")
		if !ValidName(alias) {
			return &Err{MsgKey: "config.bad_name", Args: []any{alias}}
		}
		if alias == name {
			// Refs show mailbox items as <alias>/<n>; it must differ from
			// the account's own <account>/<n>.
			return &Err{MsgKey: "config.alias_is_account", Args: []any{alias}}
		}
		if !strings.Contains(value, "@") {
			return &Err{MsgKey: "config.bad_address", Args: []any{key}}
		}
		apply = func(a *Account) {
			if a.Mailboxes == nil {
				a.Mailboxes = map[string]string{}
			}
			a.Mailboxes[alias] = value
		}
	default:
		return unknownKey(key)
	}
	apply(c.EnsureAccount(name))
	return nil
}

// Unset removes key from c. Removing a key that is not set is a no-op.
// "account.<name>" removes the whole account.
func Unset(c *Config, key string) error {
	switch key {
	case "default_account":
		c.DefaultAccount = ""
		return nil
	case "timezone":
		c.Timezone = ""
		return nil
	case "lang":
		c.Lang = ""
		return nil
	}
	if rest, ok := strings.CutPrefix(key, "account."); ok && rest != "" && !strings.Contains(rest, ".") {
		delete(c.Accounts, rest)
		if c.DefaultAccount == rest {
			c.DefaultAccount = ""
		}
		return nil
	}
	name, field, ok := splitAccountKey(key)
	if !ok {
		return unknownKey(key)
	}
	a := c.Accounts[name]
	var clear func(a *Account)
	switch {
	case field == "login":
		clear = func(a *Account) { a.Login = "" }
	case field == "client_id":
		clear = func(a *Account) { a.ClientID = "" }
	case field == "storage":
		clear = func(a *Account) { a.Storage = "" }
	case field == "policy.send":
		clear = func(a *Account) { a.Policy.Send = false }
	case field == "policy.read_only":
		clear = func(a *Account) { a.Policy.ReadOnly = false }
	case field == "policy.signoff":
		clear = func(a *Account) { a.Policy.Signoff = "" }
	case strings.HasPrefix(field, "mailboxes.") && len(field) > len("mailboxes."):
		alias := strings.TrimPrefix(field, "mailboxes.")
		clear = func(a *Account) { delete(a.Mailboxes, alias) }
	default:
		return unknownKey(key)
	}
	if a != nil {
		clear(a)
	}
	return nil
}
