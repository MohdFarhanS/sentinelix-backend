package postgres_test

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/repository/postgres"
	"github.com/MohdFarhanS/sentinelix-backend/internal/testutil"
)

func TestUserRepository_Count(t *testing.T) {
	pool := testutil.NewPostgresPool(t)
	repo := postgres.NewUserRepository(pool)
	ctx := context.Background()

	count, err := repo.Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 0, count)

	require.NoError(t, repo.Create(ctx, &domain.User{
		Email:        "owner@example.com",
		PasswordHash: "hashed-pw-1",
	}))
	count, err = repo.Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1, count)

	require.NoError(t, repo.Create(ctx, &domain.User{
		Email:        "member@example.com",
		PasswordHash: "hashed-pw-2",
	}))
	count, err = repo.Count(ctx)
	require.NoError(t, err)
	assert.Equal(t, 2, count)
}
