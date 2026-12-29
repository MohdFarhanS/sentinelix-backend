package postgres_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/repository/postgres"
	"github.com/MohdFarhanS/sentinelix-backend/internal/testutil"
)

func TestPasswordResetTokenRepository_ConsumeAndUpdatePassword_Atomic(t *testing.T) {
	pool := testutil.NewPostgresPool(t)
	ctx := context.Background()

	userRepo := postgres.NewUserRepository(pool)
	refreshRepo := postgres.NewRefreshTokenRepository(pool)
	resetRepo := postgres.NewPasswordResetTokenRepository(pool)

	user := createTestUser(t, pool)

	// Create two active refresh tokens that must all be revoked upon reset.
	rt1 := &domain.RefreshToken{UserID: user.ID, TokenHash: "rt-hash-1", ExpiresAt: time.Now().UTC().Add(time.Hour)}
	rt2 := &domain.RefreshToken{UserID: user.ID, TokenHash: "rt-hash-2", ExpiresAt: time.Now().UTC().Add(time.Hour)}
	require.NoError(t, refreshRepo.Create(ctx, rt1))
	require.NoError(t, refreshRepo.Create(ctx, rt2))

	// Create two reset tokens for the same user (second should also be invalidated when first is consumed).
	tok1 := &domain.PasswordResetToken{
		UserID:    user.ID,
		TokenHash: "reset-hash-1",
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute),
	}
	tok2 := &domain.PasswordResetToken{
		UserID:    user.ID,
		TokenHash: "reset-hash-2",
		ExpiresAt: time.Now().UTC().Add(30 * time.Minute),
	}
	require.NoError(t, resetRepo.Create(ctx, tok1))
	require.NoError(t, resetRepo.Create(ctx, tok2))

	found, err := resetRepo.FindByTokenHash(ctx, "reset-hash-1")
	require.NoError(t, err)
	assert.Equal(t, tok1.ID, found.ID)
	assert.Nil(t, found.UsedAt)

	// Consume tok1 and update password hash atomically.
	require.NoError(t, resetRepo.ConsumeAndUpdatePassword(ctx, tok1.ID, user.ID, "$2a$10$newpasswordhashvalue"))

	// Password hash updated
	updatedUser, err := userRepo.FindByID(ctx, user.ID)
	require.NoError(t, err)
	assert.Equal(t, "$2a$10$newpasswordhashvalue", updatedUser.PasswordHash)

	// Both reset tokens are now marked used
	after1, err := resetRepo.FindByTokenHash(ctx, "reset-hash-1")
	require.NoError(t, err)
	assert.NotNil(t, after1.UsedAt)

	after2, err := resetRepo.FindByTokenHash(ctx, "reset-hash-2")
	require.NoError(t, err)
	assert.NotNil(t, after2.UsedAt)

	// Reusing tok1 fails with ErrPasswordResetTokenInvalid
	err = resetRepo.ConsumeAndUpdatePassword(ctx, tok1.ID, user.ID, "$2a$10$secondattempt")
	assert.ErrorIs(t, err, domain.ErrPasswordResetTokenInvalid)

	// Both refresh tokens were revoked
	storedRT1, err := refreshRepo.FindByTokenHash(ctx, "rt-hash-1")
	require.NoError(t, err)
	assert.NotNil(t, storedRT1.RevokedAt)

	storedRT2, err := refreshRepo.FindByTokenHash(ctx, "rt-hash-2")
	require.NoError(t, err)
	assert.NotNil(t, storedRT2.RevokedAt)
}

func TestPasswordResetTokenRepository_ConsumeExpiredTokenRejected(t *testing.T) {
	pool := testutil.NewPostgresPool(t)
	ctx := context.Background()

	resetRepo := postgres.NewPasswordResetTokenRepository(pool)
	user := createTestUser(t, pool)

	expired := &domain.PasswordResetToken{
		UserID:    user.ID,
		TokenHash: "expired-reset-hash",
		ExpiresAt: time.Now().UTC().Add(-time.Minute),
	}
	require.NoError(t, resetRepo.Create(ctx, expired))

	err := resetRepo.ConsumeAndUpdatePassword(ctx, expired.ID, user.ID, "$2a$10$shouldnotapply")
	assert.ErrorIs(t, err, domain.ErrPasswordResetTokenInvalid)
}
