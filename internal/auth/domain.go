// Package auth owns user accounts and token-based authentication:
// registration, login, token refresh with rotation, and logout.
//
// Token model:
//   - Access token: a short-lived JWT, verified statelessly by signature.
//   - Refresh token: an opaque random string, stored hashed in the
//     database, long-lived, revocable, and rotated on every use.
//
// Logging out revokes the refresh token. An already-issued access token
// stays valid until it expires (minutes) — the standard stateless-JWT
// tradeoff; shortening the access TTL bounds the exposure window.
package auth

import (
	"errors"
	"time"
)

var (
	// ErrValidation marks any business-rule violation on input.
	ErrValidation = errors.New("validation failed")
	// ErrUsernameTaken is returned when registering an existing username.
	ErrUsernameTaken = errors.New("username already taken")
	// ErrUserNotFound is an internal repository error. The service never
	// exposes it to callers: login failures always become
	// ErrInvalidCredentials so attackers cannot enumerate usernames.
	ErrUserNotFound = errors.New("user not found")
	// ErrInvalidCredentials is returned for any failed login, regardless
	// of whether the username or the password was wrong.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrTokenNotFound is an internal repository error for unknown
	// refresh tokens.
	ErrTokenNotFound = errors.New("refresh token not found")
	// ErrInvalidToken is returned for any unusable token: malformed,
	// expired, revoked, or bad signature.
	ErrInvalidToken = errors.New("invalid or expired token")
)

type User struct {
	ID           string
	Username     string
	PasswordHash string
	CreatedAt    time.Time
}

// RefreshToken is the stored form of a refresh token. Only the SHA-256
// hash is persisted: a database leak must not leak usable tokens.
type RefreshToken struct {
	TokenHash string
	UserID    string
	ExpiresAt time.Time
	RevokedAt *time.Time
	CreatedAt time.Time
}

// TokenPair is what a successful login or refresh returns.
type TokenPair struct {
	AccessToken     string
	RefreshToken    string
	AccessExpiresAt time.Time
}
