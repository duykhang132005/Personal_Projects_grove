package auth

import (
	"context"
	"errors"
	"testing"

	"google.golang.org/api/idtoken"
)

func TestGoogleVerifier(t *testing.T) {
	good := func() *idtoken.Payload {
		return &idtoken.Payload{
			Issuer:  "https://accounts.google.com",
			Subject: "1234567890",
			Claims:  map[string]any{"email": "khang@example.com", "email_verified": true},
		}
	}
	tests := []struct {
		name    string
		payload func() *idtoken.Payload
		valErr  error
		want    Identity
		wantErr bool
	}{
		{name: "valid https issuer", payload: good, want: Identity{Sub: "1234567890", Email: "khang@example.com"}},
		{name: "valid bare issuer", payload: func() *idtoken.Payload { p := good(); p.Issuer = "accounts.google.com"; return p }, want: Identity{Sub: "1234567890", Email: "khang@example.com"}},
		{name: "signature or audience rejected", valErr: errors.New("idtoken: audience provided does not match"), wantErr: true},
		{name: "wrong issuer", payload: func() *idtoken.Payload { p := good(); p.Issuer = "https://evil.example"; return p }, wantErr: true},
		{name: "email not verified", payload: func() *idtoken.Payload { p := good(); p.Claims["email_verified"] = false; return p }, wantErr: true},
		{name: "email_verified missing", payload: func() *idtoken.Payload { p := good(); delete(p.Claims, "email_verified"); return p }, wantErr: true},
		{name: "missing subject", payload: func() *idtoken.Payload { p := good(); p.Subject = ""; return p }, wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			v := &GoogleVerifier{
				clientID: "client-123",
				validate: func(_ context.Context, _, aud string) (*idtoken.Payload, error) {
					if aud != "client-123" {
						t.Errorf("audience = %q, want client-123", aud)
					}
					if tt.valErr != nil {
						return nil, tt.valErr
					}
					return tt.payload(), nil
				},
			}
			got, err := v.Verify(context.Background(), "token")
			if tt.wantErr {
				if !errors.Is(err, ErrInvalidToken) {
					t.Fatalf("err = %v, want ErrInvalidToken", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected err: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

func TestNewGoogleVerifierNeedsClientID(t *testing.T) {
	if _, err := NewGoogleVerifier(""); err == nil {
		t.Fatal("want error for empty client id")
	}
}

func TestFakeAndDisabledVerifier(t *testing.T) {
	ctx := context.Background()
	f := FakeVerifier{"good": {Sub: "a"}}
	if id, err := f.Verify(ctx, "good"); err != nil || id.Sub != "a" {
		t.Errorf("fake good: %+v %v", id, err)
	}
	if _, err := f.Verify(ctx, "bad"); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("fake bad: %v", err)
	}
	if _, err := (DisabledVerifier{}).Verify(ctx, "anything"); !errors.Is(err, ErrInvalidToken) {
		t.Errorf("disabled: %v", err)
	}
}

func TestContextRoundTrip(t *testing.T) {
	ctx := context.Background()
	if _, ok := FromContext(ctx); ok {
		t.Fatal("empty context should have no identity")
	}
	want := Identity{Sub: "a", Email: "a@example.com"}
	if got, ok := FromContext(WithIdentity(ctx, want)); !ok || got != want {
		t.Fatalf("got %+v %v", got, ok)
	}
}
