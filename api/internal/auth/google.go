package auth

import (
	"context"
	"errors"
	"fmt"

	"google.golang.org/api/idtoken"
)

// GoogleVerifier checks Google ID tokens from the Google Identity Services
// sign-in button.
type GoogleVerifier struct {
	clientID string
	// validate is idtoken.Validate in production. It is a field so tests can
	// swap in a stub and check our extra rules without a real Google token.
	validate func(ctx context.Context, token, audience string) (*idtoken.Payload, error)
}

// NewGoogleVerifier returns a verifier that only accepts tokens issued for
// clientID (your OAuth client id, the token's "aud" claim).
func NewGoogleVerifier(clientID string) (*GoogleVerifier, error) {
	if clientID == "" {
		return nil, errors.New("auth: google client id is required")
	}
	return &GoogleVerifier{clientID: clientID, validate: idtoken.Validate}, nil
}

// Verify checks the token signature, expiry and audience (idtoken.Validate
// does those, fetching and caching Google's public keys), then our own rules:
// a Google issuer, a verified email, and a non-empty subject.
func (g *GoogleVerifier) Verify(ctx context.Context, token string) (Identity, error) {
	p, err := g.validate(ctx, token, g.clientID)
	if err != nil {
		// Two %w verbs wrap both errors: errors.Is(err, ErrInvalidToken)
		// is true, and the underlying cause is kept for logs.
		return Identity{}, fmt.Errorf("%w: %w", ErrInvalidToken, err)
	}
	if p.Issuer != "accounts.google.com" && p.Issuer != "https://accounts.google.com" {
		return Identity{}, fmt.Errorf("%w: unexpected issuer %q", ErrInvalidToken, p.Issuer)
	}
	// Claims is a map[string]any. The ", ok" type assertion avoids a panic
	// if the claim is missing or not a bool; a missing claim means false.
	if verified, _ := p.Claims["email_verified"].(bool); !verified {
		return Identity{}, fmt.Errorf("%w: email not verified", ErrInvalidToken)
	}
	if p.Subject == "" {
		return Identity{}, fmt.Errorf("%w: missing subject", ErrInvalidToken)
	}
	email, _ := p.Claims["email"].(string)
	return Identity{Sub: p.Subject, Email: email}, nil
}
