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

func TestIssueRepository_UpdateStatus(t *testing.T) {
	pool := testutil.NewPostgresPool(t)
	ctx := context.Background()

	projectRepo := postgres.NewProjectRepository(pool)
	issueRepo := postgres.NewIssueRepository(pool)

	user := createTestUser(t, pool)
	org := createTestOrg(t, pool, user.ID)

	project := &domain.Project{
		UserID:         user.ID,
		OrganizationID: org.ID,
		Name:           "Issue Triage Project",
		Slug:           "issue-triage-abc123",
		APIKeyHash:     "issue-test-hash",
		APIKeyPrefix:   "si_live_abcdef",
	}
	require.NoError(t, projectRepo.Create(ctx, project))

	issue, wasCreated, err := issueRepo.Upsert(ctx, project.ID, "fp-status-1", "NullPointerException", "error", time.Now().UTC())
	require.NoError(t, err)
	require.True(t, wasCreated)
	assert.Equal(t, domain.IssueStatusUnresolved, issue.Status)

	resolved, err := issueRepo.UpdateStatus(ctx, issue.ID, domain.IssueStatusResolved)
	require.NoError(t, err)
	assert.Equal(t, domain.IssueStatusResolved, resolved.Status)
	assert.Equal(t, issue.ID, resolved.ID)

	ignored, err := issueRepo.UpdateStatus(ctx, issue.ID, domain.IssueStatusIgnored)
	require.NoError(t, err)
	assert.Equal(t, domain.IssueStatusIgnored, ignored.Status)

	_, err = issueRepo.UpdateStatus(ctx, "00000000-0000-0000-0000-000000000000", domain.IssueStatusResolved)
	assert.ErrorIs(t, err, domain.ErrIssueNotFound)
}
