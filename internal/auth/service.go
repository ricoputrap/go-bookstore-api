package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
)

// UserRepository is the auth module's storage contract for users.
type UserRepository interface {
	// Create persists a user, failing with ErrUsernameTaken on duplicates.
	Create(ctx context.Context, u User) error
	GetByUsername(ctx context.Context, username string) (User, error)
}

// RefreshTokenRepository stores hashed refresh tokens.
type RefreshTokenRepository interface {
	Store(ctx context.Context, t RefreshToken) error
	Get(ctx context.Context, tokenHash string) (RefreshToken, error)
	Revoke(ctx context.Context, tokenHash string, at time.Time) error
}

// Config carries the tunables of the auth module.
type Config struct {
	JWTSecret       []byte
	AccessTokenTTL  time.Duration
	RefreshTokenTTL time.Duration
}

type Service struct {
	users  UserRepository
	tokens RefreshTokenRepository
	cfg    Config
	now    func() time.Time
}

// Option customizes a Service; used by tests to control time.
type Option func(*Service)

// WithClock replaces the service's time source, letting tests move time
// forward to exercise token expiry deterministically.
func WithClock(now func() time.Time) Option {
	return func(s *Service) { s.now = now }
}

func NewService(users UserRepository, tokens RefreshTokenRepository, cfg Config, opts ...Option) *Service {
	s := &Service{users: users, tokens: tokens, cfg: cfg, now: time.Now}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

type RegisterInput struct {
	Username string
	Password string
}

func (in RegisterInput) validate() error {
	switch {
	case len(in.Username) < 3:
		return fmt.Errorf("%w: username must be at least 3 characters", ErrValidation)
	case len(in.Password) < 8:
		return fmt.Errorf("%w: password must be at least 8 characters", ErrValidation)
	}
	return nil
}

// Register creates a new user account. The password is hashed with bcrypt,
// which salts automatically and is deliberately slow to brute-force.
func (s *Service) Register(ctx context.Context, in RegisterInput) (User, error) {
	if err := in.validate(); err != nil {
		return User{}, err
	}

	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return User{}, fmt.Errorf("hash password: %w", err)
	}

	u := User{
		ID:           uuid.NewString(),
		Username:     in.Username,
		PasswordHash: string(hash),
		CreatedAt:    s.now().UTC(),
	}
	if err := s.users.Create(ctx, u); err != nil {
		return User{}, err
	}
	return u, nil
}

// Login checks credentials and issues a token pair. Unknown username and
// wrong password return the identical error so the API cannot be used to
// enumerate accounts.
func (s *Service) Login(ctx context.Context, username, password string) (TokenPair, error) {
	u, err := s.users.GetByUsername(ctx, username)
	if err != nil {
		// Hash a dummy password anyway so the unknown-user path takes as
		// long as the wrong-password path (resists timing probes).
		_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
		return TokenPair{}, ErrInvalidCredentials
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) != nil {
		return TokenPair{}, ErrInvalidCredentials
	}
	return s.issuePair(ctx, u.ID)
}

// dummyHash is a valid bcrypt hash of an unguessable value, used only to
// equalize timing between the login failure paths.
var dummyHash = func() []byte {
	h, _ := bcrypt.GenerateFromPassword([]byte("timing-equalizer"), bcrypt.DefaultCost)
	return h
}()
