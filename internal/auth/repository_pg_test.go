//go:build integration

package auth_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/ricoputrapradana/go-rest-gin/internal/auth"
	"github.com/ricoputrapradana/go-rest-gin/internal/platform/database/dbtest"
)

func newUser(username string) auth.User {
	return auth.User{
		ID:           uuid.NewString(),
		Username:     username,
		PasswordHash: "$2a$10$fakehashfakehashfakehashfakehash",
		CreatedAt:    time.Now().UTC().Truncate(time.Microsecond),
	}
}

func TestPGUserRepo_CreateAndGet_RoundTrips(t *testing.T) {
	repo := auth.NewPGUserRepository(dbtest.NewPool(t))
	ctx := context.Background()
	want := newUser("alice")

	if err := repo.Create(ctx, want); err != nil {
		t.Fatalf("Create: %v", err)
	}
	got, err := repo.GetByUsername(ctx, "alice")
	if err != nil {
		t.Fatalf("GetByUsername: %v", err)
	}
	if got.ID != want.ID || got.PasswordHash != want.PasswordHash {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// The UNIQUE constraint is enforced by Postgres, not by Go code — this
// test proves the error translation from pg error code 23505.
func TestPGUserRepo_DuplicateUsername_ReturnsUsernameTaken(t *testing.T) {
	repo := auth.NewPGUserRepository(dbtest.NewPool(t))
	ctx := context.Background()
	if err := repo.Create(ctx, newUser("alice")); err != nil {
		t.Fatalf("first Create: %v", err)
	}

	err := repo.Create(ctx, newUser("alice"))

	if !errors.Is(err, auth.ErrUsernameTaken) {
		t.Fatalf("err = %v, want auth.ErrUsernameTaken", err)
	}
}

func TestPGUserRepo_GetMissing_ReturnsUserNotFound(t *testing.T) {
	repo := auth.NewPGUserRepository(dbtest.NewPool(t))
	_, err := repo.GetByUsername(context.Background(), "nobody")
	if !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatalf("err = %v, want auth.ErrUserNotFound", err)
	}
}

func TestPGTokenRepo_StoreGetRevoke_Lifecycle(t *testing.T) {
	pool := dbtest.NewPool(t)
	users := auth.NewPGUserRepository(pool)
	repo := auth.NewPGTokenRepository(pool)
	ctx := context.Background()

	u := newUser("alice")
	if err := users.Create(ctx, u); err != nil {
		t.Fatalf("create user: %v", err)
	}
	tok := auth.RefreshToken{
		TokenHash: "deadbeef",
		UserID:    u.ID,
		ExpiresAt: time.Now().UTC().Add(time.Hour).Truncate(time.Microsecond),
		CreatedAt: time.Now().UTC().Truncate(time.Microsecond),
	}

	if err := repo.Store(ctx, tok); err != nil {
		t.Fatalf("Store: %v", err)
	}

	got, err := repo.Get(ctx, "deadbeef")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if got.UserID != u.ID || got.RevokedAt != nil {
		t.Errorf("got %+v, want unrevoked token for user %s", got, u.ID)
	}

	if err := repo.Revoke(ctx, "deadbeef", time.Now().UTC()); err != nil {
		t.Fatalf("Revoke: %v", err)
	}
	got, _ = repo.Get(ctx, "deadbeef")
	if got.RevokedAt == nil {
		t.Error("RevokedAt should be set after Revoke")
	}

	// Revoking again matches no live row.
	if err := repo.Revoke(ctx, "deadbeef", time.Now().UTC()); !errors.Is(err, auth.ErrTokenNotFound) {
		t.Fatalf("second Revoke: err = %v, want auth.ErrTokenNotFound", err)
	}
}

func TestPGTokenRepo_GetMissing_ReturnsTokenNotFound(t *testing.T) {
	repo := auth.NewPGTokenRepository(dbtest.NewPool(t))
	_, err := repo.Get(context.Background(), "unknown")
	if !errors.Is(err, auth.ErrTokenNotFound) {
		t.Fatalf("err = %v, want auth.ErrTokenNotFound", err)
	}
}
