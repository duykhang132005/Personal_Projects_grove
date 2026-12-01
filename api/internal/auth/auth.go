// Package auth turns a sign-in token into an Identity.
//
// The HTTP layer only knows the small Verifier interface below. Production
// uses GoogleVerifier; tests use FakeVerifier, so they never call Google.
// "Accept interfaces, return structs" is a common Go guideline, and this is
// what it buys us.
package auth

import (
	"context"
	"errors"
)

// Identity is who made a request. Sub is Google's stable account id and is
// what all data is keyed by; Email is informational and can change.
type Identity struct {
	Sub   string
	Email string
}

// Verifier checks a bearer token and returns the Identity inside it.
type Verifier interface {
	Verify(ctx context.Context, token string) (Identity, error)
}

// ErrInvalidToken is returned (possibly wrapped) for any rejected token.
var ErrInvalidToken = errors.New("auth: invalid token")

// ctxKey is unexported, so no other package can create the same key and
// accidentally overwrite or read our value in a context.Context.
type ctxKey struct{}

// WithIdentity returns a copy of ctx that carries id. Contexts are
// immutable; "adding" a value always makes a new child context.
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// FromContext returns the Identity stored by WithIdentity, if any. The
// "value, ok" return is the Go way to say "might be missing".
func FromContext(ctx context.Context) (Identity, bool) {
	id, ok := ctx.Value(ctxKey{}).(Identity)
	return id, ok
}

// DisabledVerifier rejects every token. main uses it when GOOGLE_CLIENT_ID
// is not set, so the server still starts (for /healthz) but no one can sign in.
// Never pass an empty audience to idtoken.Validate: it would skip the check.
type DisabledVerifier struct{}

// Verify always fails.
func (DisabledVerifier) Verify(context.Context, string) (Identity, error) {
	return Identity{}, errors.Join(ErrInvalidToken, errors.New("GOOGLE_CLIENT_ID is not set"))
}
