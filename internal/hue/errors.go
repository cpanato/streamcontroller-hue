package hue

import (
	"context"
	"errors"
	"fmt"
	"net/http"
)

// Kind classifies a failure so that callers can react without parsing messages.
type Kind string

// Failure kinds reported by this package.
const (
	KindAuth        Kind = "auth"
	KindCertificate Kind = "certificate"
	KindInvalid     Kind = "invalid"
	KindLinkButton  Kind = "link_button"
	KindNotFound    Kind = "not_found"
	KindRateLimited Kind = "rate_limited"
	KindRejected    Kind = "rejected"
	KindTimeout     Kind = "timeout"
	KindUnreachable Kind = "unreachable"
)

// Error is a classified failure.
type Error struct {
	Kind Kind
	Err  error
}

// Error implements error.
func (e *Error) Error() string { return fmt.Sprintf("%s: %v", e.Kind, e.Err) }

// Unwrap returns the underlying cause.
func (e *Error) Unwrap() error { return e.Err }

// Errorf returns an Error of the given kind.
func Errorf(kind Kind, format string, args ...any) error {
	return &Error{Kind: kind, Err: fmt.Errorf(format, args...)}
}

// KindOf returns the classification of err. Unclassified errors are treated as
// connectivity failures, which is what the transport returns.
func KindOf(err error) Kind {
	if e, ok := errors.AsType[*Error](err); ok {
		return e.Kind
	}
	if timeout, ok := errors.AsType[interface {
		error
		Timeout() bool
	}](err); errors.Is(err, context.DeadlineExceeded) || ok && timeout.Timeout() {
		return KindTimeout
	}
	return KindUnreachable
}

// classify wraps a transport error, keeping any classification it already has.
func classify(err error) error { return &Error{Kind: KindOf(err), Err: err} }

func statusError(status int, detail string) error {
	kind := KindRejected
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		kind = KindAuth
	case http.StatusNotFound:
		kind = KindNotFound
	case http.StatusTooManyRequests, http.StatusServiceUnavailable:
		kind = KindRateLimited
	}
	return Errorf(kind, "HTTP %d %s", status, detail)
}
