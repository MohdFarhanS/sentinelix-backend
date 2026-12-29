package postgres_test

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/require"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/repository/postgres"
)

var testEntitySeq atomic.Int64

// createTestUser — helper dipakai bareng SEMUA file test di package ini
// (refresh_token_repo_test.go, audit_log_repo_test.go, project_repo_test.go)
// — semuanya butuh baris users.id valid buat FK.
func createTestUser(t *testing.T, pool *pgxpool.Pool) *domain.User {
	t.Helper()
	repo := postgres.NewUserRepository(pool)

	seq := testEntitySeq.Add(1)
	user := &domain.User{
		Email:        fmt.Sprintf("test-%d-%d@sentinelix.com", time.Now().UnixNano(), seq),
		PasswordHash: "irrelevant-for-repository-test",
	}
	err := repo.Create(context.Background(), user)
	require.NoError(t, err)

	return user
}

func createTestOrg(t *testing.T, pool *pgxpool.Pool, ownerUserID string) *domain.Organization {
	t.Helper()
	repo := postgres.NewOrganizationRepository(pool)

	seq := testEntitySeq.Add(1)
	org := &domain.Organization{
		Name: "Test Workspace",
		Slug: fmt.Sprintf("test-ws-%d-%d", time.Now().UnixNano(), seq),
	}
	err := repo.CreateWithOwner(context.Background(), org, ownerUserID)
	require.NoError(t, err)

	return org
}