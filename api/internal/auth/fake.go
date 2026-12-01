package auth

import "context"

// FakeVerifier maps fixed token strings to identities, for tests.
//
// It lives in a normal .go file (not _test.go) because other packages'
// tests, like httpapi, need to import it; _test.go files are private to
// their own package.
type FakeVerifier map[string]Identity

// Verify returns the identity for token, or ErrInvalidToken.
func (f FakeVerifier) Verify(_ context.Context, token string) (Identity, error) {
	id, ok := f[token]
	if !ok {
		return Identity{}, ErrInvalidToken
	}
	return id, nil
}
