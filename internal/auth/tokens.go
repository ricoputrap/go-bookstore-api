package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// issuePair creates a fresh access + refresh token pair for a user and
// persists the (hashed) refresh token.
func (s *Service) issuePair(ctx context.Context, userID string) (TokenPair, error) {
	now := s.now().UTC()
	accessExpiry := now.Add(s.cfg.AccessTokenTTL)

	claims := jwt.RegisteredClaims{
		Subject:   userID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(accessExpiry),
	}
	access, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.cfg.JWTSecret)
	if err != nil {
		return TokenPair{}, fmt.Errorf("sign access token: %w", err)
	}

	// The refresh token is 32 bytes of crypto-random data. The client gets
	// the raw value; we store only its hash (see hashToken).
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return TokenPair{}, fmt.Errorf("generate refresh token: %w", err)
	}
	refresh := base64.RawURLEncoding.EncodeToString(raw)

	err = s.tokens.Store(ctx, RefreshToken{
		TokenHash: hashToken(refresh),
		UserID:    userID,
		ExpiresAt: now.Add(s.cfg.RefreshTokenTTL),
		CreatedAt: now,
	})
	if err != nil {
		return TokenPair{}, fmt.Errorf("store refresh token: %w", err)
	}

	return TokenPair{
		AccessToken:     access,
		RefreshToken:    refresh,
		AccessExpiresAt: accessExpiry,
	}, nil
}

// VerifyAccess validates an access token's signature and expiry and
// returns the user ID it was issued to. It is stateless — no database
// call — which is the point of JWTs: every request can be authenticated
// cheaply.
func (s *Service) VerifyAccess(tokenString string) (string, error) {
	token, err := jwt.ParseWithClaims(tokenString, &jwt.RegisteredClaims{},
		func(t *jwt.Token) (any, error) { return s.cfg.JWTSecret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithTimeFunc(func() time.Time { return s.now() }),
	)
	if err != nil || !token.Valid {
		return "", ErrInvalidToken
	}
	claims := token.Claims.(*jwt.RegisteredClaims)
	if claims.Subject == "" {
		return "", ErrInvalidToken
	}
	return claims.Subject, nil
}

// Refresh exchanges a valid refresh token for a brand-new token pair and
// revokes the used token (rotation). Rotation means a stolen refresh token
// stops working the moment its legitimate owner uses theirs — and vice
// versa — which bounds the damage of a leak.
func (s *Service) Refresh(ctx context.Context, rawToken string) (TokenPair, error) {
	stored, err := s.validRefreshToken(ctx, rawToken)
	if err != nil {
		return TokenPair{}, err
	}
	if err := s.tokens.Revoke(ctx, stored.TokenHash, s.now().UTC()); err != nil {
		return TokenPair{}, fmt.Errorf("revoke rotated token: %w", err)
	}
	return s.issuePair(ctx, stored.UserID)
}

// Logout revokes a refresh token, ending the session. It is idempotent:
// revoking an already-revoked or unknown token is a success, because the
// state the caller wants ("token unusable") already holds. The paired
// access token stays valid until it expires — clients must also discard it.
func (s *Service) Logout(ctx context.Context, rawToken string) error {
	stored, err := s.validRefreshToken(ctx, rawToken)
	if err != nil {
		return nil // already unusable — nothing to do
	}
	if err := s.tokens.Revoke(ctx, stored.TokenHash, s.now().UTC()); err != nil {
		return fmt.Errorf("revoke token: %w", err)
	}
	return nil
}

// validRefreshToken looks up a raw refresh token and enforces expiry and
// revocation. All failures collapse into ErrInvalidToken: clients get no
// hint whether a token is unknown, expired, or revoked.
func (s *Service) validRefreshToken(ctx context.Context, rawToken string) (RefreshToken, error) {
	stored, err := s.tokens.Get(ctx, hashToken(rawToken))
	if err != nil {
		return RefreshToken{}, ErrInvalidToken
	}
	if stored.RevokedAt != nil || s.now().After(stored.ExpiresAt) {
		return RefreshToken{}, ErrInvalidToken
	}
	return stored, nil
}

// hashToken maps a raw refresh token to its storage key. SHA-256 (not
// bcrypt) is fine here: the input is 256 bits of random data, not a
// guessable password.
func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}
