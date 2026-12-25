package contract

import (
	"context"
	"errors"
)

// Sentinel errors drivers wrap so callers can classify failures without
// knowing the provider.
var (
	ErrUnauthorized = errors.New("provider: unauthorized")
	ErrNotFound     = errors.New("provider: not found")
	ErrUnavailable  = errors.New("provider: unavailable")
	ErrRateLimited  = errors.New("provider: rate limited")
	// ErrAccessDenied means the login works but may not perform this one
	// operation. It is always also ErrUnauthorized; see AccessDenied.
	ErrAccessDenied = errors.New("provider: access denied")
)

// AccessDenied marks err as ErrAccessDenied and keeps its text and causes.
func AccessDenied(err error) error { return accessDenied{err} }

type accessDenied struct{ error }

func (e accessDenied) Unwrap() []error { return []error{ErrAccessDenied, ErrUnauthorized, e.error} }

// IsRetryable reports whether err is transient and the call may be retried.
func IsRetryable(err error) bool {
	return errors.Is(err, ErrUnavailable) ||
		errors.Is(err, ErrRateLimited) ||
		errors.Is(err, context.DeadlineExceeded)
}
