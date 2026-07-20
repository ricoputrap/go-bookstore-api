package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ricoputrapradana/go-rest-gin/internal/auth"
)

// fakeUserRepo is an in-memory implementation of auth.UserRepository.
type fakeUserRepo struct {
	byUsername map[string]auth.User
}

func newFakeUserRepo() *fakeUserRepo {
	return &fakeUserRepo{byUsername: map[string]auth.User{}}
}

func (f *fakeUserRepo) Create(_ context.Context, u auth.User) error {
	if _, exists := f.byUsername[u.Username]; exists {
		return auth.ErrUsernameTaken
	}
	f.byUsername[u.Username] = u
	return nil
}

func (f *fakeUserRepo) GetByUsername(_ context.Context, username string) (auth.User, error) {
	u, ok := f.byUsername[username]
	if !ok {
		return auth.User{}, auth.ErrUserNotFound
	}
	return u, nil
}

// fakeTokenRepo is an in-memory implementation of auth.RefreshTokenRepository.
type fakeTokenRepo struct {
	tokens map[string]auth.RefreshToken // keyed by token hash
}

func newFakeTokenRepo() *fakeTokenRepo {
	return &fakeTokenRepo{tokens: map[string]auth.RefreshToken{}}
}

func (f *fakeTokenRepo) Store(_ context.Context, t auth.RefreshToken) error {
	f.tokens[t.TokenHash] = t
	return nil
}

func (f *fakeTokenRepo) Get(_ context.Context, tokenHash string) (auth.RefreshToken, error) {
	t, ok := f.tokens[tokenHash]
	if !ok {
		return auth.RefreshToken{}, auth.ErrTokenNotFound
	}
	return t, nil
}

func (f *fakeTokenRepo) Revoke(_ context.Context, tokenHash string, at time.Time) error {
	t, ok := f.tokens[tokenHash]
	if !ok {
		return auth.ErrTokenNotFound
	}
	t.RevokedAt = &at
	f.tokens[tokenHash] = t
	return nil
}

const testSecret = "test-secret-at-least-32-bytes-long!!"

func newService() (*auth.Service, *fakeUserRepo, *fakeTokenRepo) {
	users := newFakeUserRepo()
	tokens := newFakeTokenRepo()
	svc := auth.NewService(users, tokens, auth.Config{
		JWTSecret:       []byte(testSecret),
		AccessTokenTTL:  15 * time.Minute,
		RefreshTokenTTL: 7 * 24 * time.Hour,
	})
	return svc, users, tokens
}

func register(t *testing.T, svc *auth.Service, username, password string) auth.User {
	t.Helper()
	u, err := svc.Register(context.Background(), auth.RegisterInput{Username: username, Password: password})
	if err != nil {
		t.Fatalf("register %s: %v", username, err)
	}
	return u
}

func TestLogin_ValidCredentials_ReturnsWorkingTokenPair(t *testing.T) {
	svc, _, _ := newService()
	u := register(t, svc, "alice", "s3cret-password")

	pair, err := svc.Login(context.Background(), "alice", "s3cret-password")
	if err != nil {
		t.Fatalf("Login returned error: %v", err)
	}

	if pair.RefreshToken == "" {
		t.Error("expected non-empty refresh token")
	}
	// The access token must identify the user when verified — this is the
	// same call the HTTP middleware makes.
	userID, err := svc.VerifyAccess(pair.AccessToken)
	if err != nil {
		t.Fatalf("VerifyAccess on fresh token: %v", err)
	}
	if userID != u.ID {
		t.Errorf("VerifyAccess userID = %q, want %q", userID, u.ID)
	}
}

func TestLogin_BadCredentials_ReturnsInvalidCredentials(t *testing.T) {
	svc, _, _ := newService()
	register(t, svc, "alice", "s3cret-password")

	cases := []struct{ name, username, password string }{
		{"wrong password", "alice", "wrong-password"},
		{"unknown user", "nobody", "s3cret-password"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Both failure modes must return the SAME error, so responses
			// cannot be used to probe which usernames exist.
			_, err := svc.Login(context.Background(), tc.username, tc.password)
			if !errors.Is(err, auth.ErrInvalidCredentials) {
				t.Fatalf("err = %v, want auth.ErrInvalidCredentials", err)
			}
		})
	}
}

// newServiceAt builds a service whose clock the test controls.
func newServiceAt(clock *time.Time) *auth.Service {
	return auth.NewService(newFakeUserRepo(), newFakeTokenRepo(), auth.Config{
		JWTSecret:       []byte(testSecret),
		AccessTokenTTL:  15 * time.Minute,
		RefreshTokenTTL: 7 * 24 * time.Hour,
	}, auth.WithClock(func() time.Time { return *clock }))
}

func TestVerifyAccess_ExpiredToken_ReturnsInvalidToken(t *testing.T) {
	clock := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc := newServiceAt(&clock)
	register(t, svc, "alice", "s3cret-password")
	pair, err := svc.Login(context.Background(), "alice", "s3cret-password")
	if err != nil {
		t.Fatalf("Login: %v", err)
	}

	// One second before expiry: still valid.
	clock = clock.Add(15*time.Minute - time.Second)
	if _, err := svc.VerifyAccess(pair.AccessToken); err != nil {
		t.Fatalf("token should still be valid just before expiry: %v", err)
	}

	// Just after expiry: rejected.
	clock = clock.Add(2 * time.Second)
	if _, err := svc.VerifyAccess(pair.AccessToken); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("err = %v, want auth.ErrInvalidToken after expiry", err)
	}
}

func TestVerifyAccess_GarbageOrForgedToken_ReturnsInvalidToken(t *testing.T) {
	svc, _, _ := newService()
	register(t, svc, "alice", "s3cret-password")
	pair, _ := svc.Login(context.Background(), "alice", "s3cret-password")

	// A token signed with a different secret must be rejected even though
	// its payload is well-formed.
	otherSvc := auth.NewService(newFakeUserRepo(), newFakeTokenRepo(), auth.Config{
		JWTSecret:      []byte("a-completely-different-secret-key!!"),
		AccessTokenTTL: 15 * time.Minute,
	})

	cases := []struct{ name, token string }{
		{"garbage", "not.a.jwt"},
		{"empty", ""},
		{"tampered", pair.AccessToken + "x"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := svc.VerifyAccess(tc.token); !errors.Is(err, auth.ErrInvalidToken) {
				t.Fatalf("err = %v, want auth.ErrInvalidToken", err)
			}
		})
	}
	t.Run("wrong signature", func(t *testing.T) {
		if _, err := otherSvc.VerifyAccess(pair.AccessToken); !errors.Is(err, auth.ErrInvalidToken) {
			t.Fatalf("err = %v, want auth.ErrInvalidToken", err)
		}
	})
}

func TestRefresh_ValidToken_RotatesAndReturnsNewPair(t *testing.T) {
	svc, _, _ := newService()
	u := register(t, svc, "alice", "s3cret-password")
	first, _ := svc.Login(context.Background(), "alice", "s3cret-password")

	second, err := svc.Refresh(context.Background(), first.RefreshToken)
	if err != nil {
		t.Fatalf("Refresh returned error: %v", err)
	}

	// New pair works.
	if userID, err := svc.VerifyAccess(second.AccessToken); err != nil || userID != u.ID {
		t.Errorf("new access token: userID=%q err=%v, want %q", userID, err, u.ID)
	}
	if second.RefreshToken == first.RefreshToken {
		t.Error("refresh token must be rotated, got the same token back")
	}

	// Rotation: the used refresh token is dead.
	if _, err := svc.Refresh(context.Background(), first.RefreshToken); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("reusing rotated token: err = %v, want auth.ErrInvalidToken", err)
	}
}

func TestRefresh_ExpiredToken_ReturnsInvalidToken(t *testing.T) {
	clock := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	svc := newServiceAt(&clock)
	register(t, svc, "alice", "s3cret-password")
	pair, _ := svc.Login(context.Background(), "alice", "s3cret-password")

	clock = clock.Add(7*24*time.Hour + time.Second)

	if _, err := svc.Refresh(context.Background(), pair.RefreshToken); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("err = %v, want auth.ErrInvalidToken", err)
	}
}

func TestRefresh_UnknownToken_ReturnsInvalidToken(t *testing.T) {
	svc, _, _ := newService()
	if _, err := svc.Refresh(context.Background(), "never-issued"); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("err = %v, want auth.ErrInvalidToken", err)
	}
}

func TestLogout_RevokesRefreshToken(t *testing.T) {
	svc, _, _ := newService()
	register(t, svc, "alice", "s3cret-password")
	pair, _ := svc.Login(context.Background(), "alice", "s3cret-password")

	if err := svc.Logout(context.Background(), pair.RefreshToken); err != nil {
		t.Fatalf("Logout returned error: %v", err)
	}

	// The session is dead: the refresh token can no longer mint tokens.
	if _, err := svc.Refresh(context.Background(), pair.RefreshToken); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatalf("refresh after logout: err = %v, want auth.ErrInvalidToken", err)
	}
}

// Logging out twice (or with a token that never existed) succeeds quietly:
// the desired state — "this token is unusable" — already holds.
func TestLogout_IsIdempotent(t *testing.T) {
	svc, _, _ := newService()
	register(t, svc, "alice", "s3cret-password")
	pair, _ := svc.Login(context.Background(), "alice", "s3cret-password")

	if err := svc.Logout(context.Background(), pair.RefreshToken); err != nil {
		t.Fatalf("first Logout: %v", err)
	}
	if err := svc.Logout(context.Background(), pair.RefreshToken); err != nil {
		t.Fatalf("second Logout: %v", err)
	}
	if err := svc.Logout(context.Background(), "never-issued"); err != nil {
		t.Fatalf("Logout of unknown token: %v", err)
	}
}

func TestRegister_DuplicateUsername_ReturnsUsernameTaken(t *testing.T) {
	svc, _, _ := newService()
	ctx := context.Background()
	in := auth.RegisterInput{Username: "alice", Password: "s3cret-password"}
	if _, err := svc.Register(ctx, in); err != nil {
		t.Fatalf("first Register: %v", err)
	}

	_, err := svc.Register(ctx, in)

	if !errors.Is(err, auth.ErrUsernameTaken) {
		t.Fatalf("err = %v, want auth.ErrUsernameTaken", err)
	}
}

func TestRegister_InvalidInput_ReturnsValidationError(t *testing.T) {
	cases := []struct {
		name string
		in   auth.RegisterInput
	}{
		{"short username", auth.RegisterInput{Username: "ab", Password: "s3cret-password"}},
		{"short password", auth.RegisterInput{Username: "alice", Password: "short"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc, _, _ := newService()
			_, err := svc.Register(context.Background(), tc.in)
			if !errors.Is(err, auth.ErrValidation) {
				t.Fatalf("err = %v, want auth.ErrValidation", err)
			}
		})
	}
}

func TestRegister_ValidInput_ReturnsUser(t *testing.T) {
	svc, users, _ := newService()

	u, err := svc.Register(context.Background(), auth.RegisterInput{
		Username: "alice",
		Password: "s3cret-password",
	})
	if err != nil {
		t.Fatalf("Register returned error: %v", err)
	}

	if u.ID == "" {
		t.Error("expected generated user ID")
	}
	if u.Username != "alice" {
		t.Errorf("Username = %q, want %q", u.Username, "alice")
	}
	// The password must never be stored in plaintext.
	stored := users.byUsername["alice"]
	if stored.PasswordHash == "" || stored.PasswordHash == "s3cret-password" {
		t.Error("password must be stored as a hash, not plaintext")
	}
}
