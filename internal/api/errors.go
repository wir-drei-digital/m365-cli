package api

import "fmt"

// Error kinds. Every error the CLI reports carries exactly one of these, and
// agents branch on them; they are part of the public API.
const (
	KindAuth            = "auth"
	KindConsentRequired = "consent_required"
	KindForbidden       = "forbidden"
	KindNotFound        = "not_found"
	KindConflict        = "conflict"
	KindValidation      = "validation"
	KindRateLimited     = "rate_limited"
	KindServer          = "server"
	KindTransport       = "transport"
	KindOutcomeUnknown  = "outcome_unknown"
	KindIncomplete      = "incomplete"
	KindRefused         = "refused"
	KindUsage           = "usage"
	// KindPartial: a bulk command finished and some items failed; stdout
	// lists what was done and what failed.
	KindPartial = "partial"
)

// Kinds lists every kind (for tests and docs).
var Kinds = []string{
	KindAuth, KindConsentRequired, KindForbidden, KindNotFound, KindConflict,
	KindValidation, KindRateLimited, KindServer, KindTransport, KindOutcomeUnknown,
	KindIncomplete, KindRefused, KindUsage, KindPartial,
}

// Error is the single error type, shaped for the one-line JSON on stderr:
// {"kind","error","status","details"}. Status is omitted when no HTTP
// response was involved.
type Error struct {
	Kind    string `json:"kind"`
	Message string `json:"error"`
	Status  int    `json:"status,omitempty"`
	Details any    `json:"details"`
}

func (e *Error) Error() string { return e.Message }

// ExitCode maps the kind to the process exit code: 2 when the caller can fix
// the invocation or a guardrail refused it (nothing was sent), 1 otherwise.
func (e *Error) ExitCode() int {
	if e.Kind == KindUsage || e.Kind == KindRefused {
		return 2
	}
	return 1
}

// Errorf builds an error of the given kind.
func Errorf(kind, format string, a ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, a...)}
}

// New builds an error of the given kind with a ready message.
func New(kind, msg string) *Error { return &Error{Kind: kind, Message: msg} }
