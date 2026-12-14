package config

import (
	"sort"
	"strings"
)

// Delegated Microsoft Graph scopes. MSAL adds openid, profile and
// offline_access on its own.
const (
	ScopeUserRead            = "User.Read"
	ScopeMailReadWrite       = "Mail.ReadWrite"
	ScopeMailSend            = "Mail.Send"
	ScopeCalendarsReadWrite  = "Calendars.ReadWrite"
	ScopeContactsRead        = "Contacts.Read"
	ScopePeopleRead          = "People.Read"
	ScopeMailReadWriteShared = "Mail.ReadWrite.Shared"
	ScopeCalendarsRWShared   = "Calendars.ReadWrite.Shared"
	ScopeMailSendShared      = "Mail.Send.Shared"
	// ScopeMailboxSettingsRW covers inbox rules and the category list.
	ScopeMailboxSettingsRW = "MailboxSettings.ReadWrite"
)

// Scopes returns the delegated scopes an account needs, sorted. Sending is
// requested only with policy.send, and the .Shared scopes only when shared
// mailboxes are configured. A nil account gets the defaults of a new one.
func Scopes(a *Account) []string {
	s := []string{ScopeUserRead, ScopeMailReadWrite, ScopeMailboxSettingsRW, ScopeCalendarsReadWrite, ScopeContactsRead, ScopePeopleRead}
	send := a != nil && a.Policy.Send
	shared := a != nil && len(a.Mailboxes) > 0
	if send {
		s = append(s, ScopeMailSend)
	}
	if shared {
		s = append(s, ScopeMailReadWriteShared, ScopeCalendarsRWShared)
		if send {
			s = append(s, ScopeMailSendShared)
		}
	}
	sort.Strings(s)
	return s
}

// MissingScopes returns the scopes in want that granted does not contain,
// compared case-insensitively as Entra does.
func MissingScopes(want, granted []string) []string {
	have := map[string]bool{}
	for _, g := range granted {
		have[lower(g)] = true
	}
	var missing []string
	for _, w := range want {
		if !have[lower(w)] {
			missing = append(missing, w)
		}
	}
	return missing
}

// lower normalises a scope for comparison: case-insensitive, and without
// the Graph resource prefix Entra sometimes adds.
func lower(s string) string {
	return strings.ToLower(strings.TrimPrefix(s, "https://graph.microsoft.com/"))
}
