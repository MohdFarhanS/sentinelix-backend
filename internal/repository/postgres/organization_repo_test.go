package postgres_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	"github.com/golang-migrate/migrate/v4/source/iofs"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/testcontainers/testcontainers-go"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/repository/postgres"
	"github.com/MohdFarhanS/sentinelix-backend/internal/testutil"
)

func repoMigrationsDir() string {
	_, thisFile, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(thisFile), "..", "..", "..", "migrations")
}

// TestMigrations_000010_000011_ZeroDataLossBackfillAndRollback verifies the full
// expand -> backfill -> verify -> rollback lifecycle against a real Postgres 16 container:
// 1. Migrates to version 9 (pre-organization schema).
// 2. Seeds existing users, projects, and issues.
// 3. Migrates up to version 11 and verifies zero-data-loss backfill of organizations,
//    owner memberships, project organization_id bindings, workspace_settings, and
//    password_reset_tokens table creation.
// 4. Rolls back 2 steps to version 9 and verifies original users/projects/issues remain intact.
// 5. Re-applies migrations up to latest cleanly (idempotent repeatability).
func TestMigrations_000010_000011_ZeroDataLossBackfillAndRollback(t *testing.T) {
	ctx := context.Background()

	container, err := tcpostgres.Run(ctx,
		"postgres:16-alpine",
		tcpostgres.WithDatabase("sentinelix_mig_test"),
		tcpostgres.WithUsername("sentinelix"),
		tcpostgres.WithPassword("sentinelix"),
		testcontainers.WithWaitStrategy(
			wait.ForLog("database system is ready to accept connections").
				WithOccurrence(2).
				WithStartupTimeout(30*time.Second),
		),
	)
	require.NoError(t, err)
	t.Cleanup(func() { _ = container.Terminate(context.Background()) })

	connStr, err := container.ConnectionString(ctx, "sslmode=disable")
	require.NoError(t, err)

	sourceDriver, err := iofs.New(os.DirFS(repoMigrationsDir()), ".")
	require.NoError(t, err)

	m, err := migrate.NewWithSourceInstance("iofs", sourceDriver, connStr)
	require.NoError(t, err)
	t.Cleanup(func() { _, _ = m.Close() })

	// Step 1: Migrate only up to version 9 (before 000010).
	require.NoError(t, m.Migrate(9))

	pool, err := pgxpool.New(ctx, connStr)
	require.NoError(t, err)
	t.Cleanup(pool.Close)

	// Step 2: Seed legacy pre-v2 users, projects, and issues.
	var user1ID, user2ID string
	require.NoError(t, pool.QueryRow(ctx,
		`INSERT INTO users (email, password_hash) VALUES ('legacy1@example.com', 'hash1') RETURNING id`,
	).Scan(&user1ID))
	require.NoError(t, pool.QueryRow(ctx,
		`INSERT INTO users (email, password_hash) VALUES ('legacy2@example.com', 'hash2') RETURNING id`,
	).Scan(&user2ID))

	var proj1ID, proj2ID, proj3ID string
	require.NoError(t, pool.QueryRow(ctx,
		`INSERT INTO projects (user_id, name, slug, api_key_hash) VALUES ($1, 'App 1', 'app-1', 'keyhash1') RETURNING id`, user1ID,
	).Scan(&proj1ID))
	require.NoError(t, pool.QueryRow(ctx,
		`INSERT INTO projects (user_id, name, slug, api_key_hash) VALUES ($1, 'App 2', 'app-2', 'keyhash2') RETURNING id`, user1ID,
	).Scan(&proj2ID))
	require.NoError(t, pool.QueryRow(ctx,
		`INSERT INTO projects (user_id, name, slug, api_key_hash) VALUES ($1, 'App 3', 'app-3', 'keyhash3') RETURNING id`, user2ID,
	).Scan(&proj3ID))

	_, err = pool.Exec(ctx,
		`INSERT INTO issues (project_id, fingerprint, title) VALUES ($1, 'fp-legacy', 'Legacy Panic')`, proj1ID,
	)
	require.NoError(t, err)

	// Step 3: Apply migrations 000010 and 000011.
	require.NoError(t, m.Migrate(11))

	var orgCount, memberCount, settingsCount int
	require.NoError(t, pool.QueryRow(ctx, `SELECT COUNT(*) FROM organizations`).Scan(&orgCount))
	require.NoError(t, pool.QueryRow(ctx, `SELECT COUNT(*) FROM organization_members WHERE role = 'owner'`).Scan(&memberCount))
	require.NoError(t, pool.QueryRow(ctx, `SELECT COUNT(*) FROM workspace_settings`).Scan(&settingsCount))
	assert.Equal(t, 2, orgCount, "each legacy user should get one default Personal Workspace")
	assert.Equal(t, 2, memberCount, "each legacy user should be owner of their default workspace")
	assert.Equal(t, 2, settingsCount, "each backfilled organization should have workspace_settings")

	// Verify projects were mapped to their respective owner's organization without loss.
	var p1Org, p2Org, p3Org string
	require.NoError(t, pool.QueryRow(ctx, `SELECT organization_id FROM projects WHERE id = $1`, proj1ID).Scan(&p1Org))
	require.NoError(t, pool.QueryRow(ctx, `SELECT organization_id FROM projects WHERE id = $1`, proj2ID).Scan(&p2Org))
	require.NoError(t, pool.QueryRow(ctx, `SELECT organization_id FROM projects WHERE id = $1`, proj3ID).Scan(&p3Org))
	assert.Equal(t, p1Org, p2Org, "both projects of user1 must belong to user1's backfilled org")
	assert.NotEqual(t, p1Org, p3Org, "user2's project must belong to user2's distinct backfilled org")

	// Verify password_reset_tokens table exists and accepts rows.
	_, err = pool.Exec(ctx,
		`INSERT INTO password_reset_tokens (user_id, token_hash, expires_at) VALUES ($1, 'reset-hash-1', now() + interval '30 minutes')`,
		user1ID,
	)
	require.NoError(t, err)

	// Step 4: Rollback 000011 and 000010 back to version 9.
	require.NoError(t, m.Steps(-2))

	var legacyUserCount, legacyProjCount, legacyIssueCount int
	require.NoError(t, pool.QueryRow(ctx, `SELECT COUNT(*) FROM users`).Scan(&legacyUserCount))
	require.NoError(t, pool.QueryRow(ctx, `SELECT COUNT(*) FROM projects`).Scan(&legacyProjCount))
	require.NoError(t, pool.QueryRow(ctx, `SELECT COUNT(*) FROM issues`).Scan(&legacyIssueCount))
	assert.Equal(t, 2, legacyUserCount, "users must survive rollback intact")
	assert.Equal(t, 3, legacyProjCount, "projects must survive rollback intact")
	assert.Equal(t, 1, legacyIssueCount, "issues must survive rollback intact")

	// Step 5: Re-apply up to version 11 to prove clean repeatability.
	require.NoError(t, m.Migrate(11))
	require.NoError(t, pool.QueryRow(ctx, `SELECT COUNT(*) FROM organizations`).Scan(&orgCount))
	assert.Equal(t, 2, orgCount)
}

func TestOrganizationRepository_Lifecycle_RBAC_AndCrossOrgIsolation(t *testing.T) {
	pool := testutil.NewPostgresPool(t)
	ctx := context.Background()

	orgRepo := postgres.NewOrganizationRepository(pool)
	projectRepo := postgres.NewProjectRepository(pool)

	owner := createTestUser(t, pool)
	admin := createTestUser(t, pool)
	member := createTestUser(t, pool)
	outsider := createTestUser(t, pool)

	orgA := &domain.Organization{Name: "Agency Alpha", Slug: "agency-alpha-111"}
	require.NoError(t, orgRepo.CreateWithOwner(ctx, orgA, owner.ID))
	assert.NotEmpty(t, orgA.ID)
	assert.Equal(t, domain.RoleOwner, orgA.Role)

	// Default workspace_settings must have been created atomically.
	var brandName string
	require.NoError(t, pool.QueryRow(ctx,
		`SELECT brand_name FROM workspace_settings WHERE organization_id = $1`, orgA.ID,
	).Scan(&brandName))
	assert.Equal(t, "SentinelIX", brandName)

	orgB := &domain.Organization{Name: "Agency Beta", Slug: "agency-beta-222"}
	require.NoError(t, orgRepo.CreateWithOwner(ctx, orgB, outsider.ID))

	// Last-owner protection on single-owner org.
	assert.ErrorIs(t, orgRepo.UpdateMemberRole(ctx, orgA.ID, owner.ID, domain.RoleAdmin), domain.ErrCannotDemoteLastOwner)
	assert.ErrorIs(t, orgRepo.RemoveMember(ctx, orgA.ID, owner.ID), domain.ErrCannotRemoveLastOwner)

	// Add admin & verify duplicate returns ErrAlreadyMember.
	require.NoError(t, orgRepo.AddMember(ctx, orgA.ID, admin.ID, domain.RoleAdmin))
	assert.ErrorIs(t, orgRepo.AddMember(ctx, orgA.ID, admin.ID, domain.RoleMember), domain.ErrAlreadyMember)

	// Promote admin to owner, now original owner CAN be demoted safely.
	require.NoError(t, orgRepo.UpdateMemberRole(ctx, orgA.ID, admin.ID, domain.RoleOwner))
	require.NoError(t, orgRepo.UpdateMemberRole(ctx, orgA.ID, owner.ID, domain.RoleAdmin))
	// Restore owner for clarity.
	require.NoError(t, orgRepo.UpdateMemberRole(ctx, orgA.ID, owner.ID, domain.RoleOwner))
	require.NoError(t, orgRepo.UpdateMemberRole(ctx, orgA.ID, admin.ID, domain.RoleAdmin))

	// Invitation create -> list pending -> accept -> replay rejected.
	inv := &domain.OrganizationInvitation{
		OrganizationID: orgA.ID,
		Email:          member.Email,
		Role:           domain.RoleMember,
		TokenHash:      "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		InvitedBy:      &owner.ID,
		ExpiresAt:      time.Now().UTC().Add(24 * time.Hour),
	}
	require.NoError(t, orgRepo.CreateInvitation(ctx, inv))
	assert.NotEmpty(t, inv.ID)

	pending, err := orgRepo.ListPendingInvitations(ctx, orgA.ID)
	require.NoError(t, err)
	assert.Len(t, pending, 1)

	pendingCount, err := orgRepo.CountPendingInvitations(ctx, orgA.ID)
	require.NoError(t, err)
	assert.Equal(t, 1, pendingCount)

	found, err := orgRepo.FindInvitationByTokenHash(ctx, inv.TokenHash)
	require.NoError(t, err)
	assert.Equal(t, inv.ID, found.ID)

	require.NoError(t, orgRepo.AcceptInvitation(ctx, inv.ID, member.ID))
	// Replay must fail with ErrInvitationAlreadyUsed.
	assert.ErrorIs(t, orgRepo.AcceptInvitation(ctx, inv.ID, member.ID), domain.ErrInvitationAlreadyUsed)

	// Pending count is now 0, active members in orgA is 3, distinct seats across orgA + orgB is 4.
	pendingCount, err = orgRepo.CountPendingInvitations(ctx, orgA.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, pendingCount)

	memberCount, err := orgRepo.CountMembers(ctx, orgA.ID)
	require.NoError(t, err)
	assert.Equal(t, 3, memberCount)

	distinctSeats, err := orgRepo.CountDistinctMembers(ctx)
	require.NoError(t, err)
	assert.Equal(t, 4, distinctSeats)

	// Expired invitation must fail with ErrInvitationExpired.
	expiredInv := &domain.OrganizationInvitation{
		OrganizationID: orgA.ID,
		Email:          "expired@example.com",
		Role:           domain.RoleMember,
		TokenHash:      "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb",
		InvitedBy:      &owner.ID,
		ExpiresAt:      time.Now().UTC().Add(-time.Minute),
	}
	require.NoError(t, orgRepo.CreateInvitation(ctx, expiredInv))
	assert.ErrorIs(t, orgRepo.AcceptInvitation(ctx, expiredInv.ID, outsider.ID), domain.ErrInvitationExpired)

	// Revoke pending invitation works and second delete returns ErrInvitationNotFound.
	require.NoError(t, orgRepo.DeleteInvitation(ctx, orgA.ID, expiredInv.ID))
	assert.ErrorIs(t, orgRepo.DeleteInvitation(ctx, orgA.ID, expiredInv.ID), domain.ErrInvitationNotFound)

	// Cross-org isolation on ProjectRepository.ListByUserID:
	// Project in orgA created by owner must be visible to member of orgA, NOT to outsider in orgB.
	projA := &domain.Project{
		UserID:         owner.ID,
		OrganizationID: orgA.ID,
		Name:           "Alpha Billing API",
		Slug:           "alpha-billing-api",
		APIKeyHash:     "hash-alpha",
		APIKeyPrefix:   "si_live_aaaaaa",
	}
	require.NoError(t, projectRepo.Create(ctx, projA))

	projB := &domain.Project{
		UserID:         outsider.ID,
		OrganizationID: orgB.ID,
		Name:           "Beta Secret API",
		Slug:           "beta-secret-api",
		APIKeyHash:     "hash-beta",
		APIKeyPrefix:   "si_live_bbbbbb",
	}
	require.NoError(t, projectRepo.Create(ctx, projB))

	memberProjects, err := projectRepo.ListByUserID(ctx, member.ID)
	require.NoError(t, err)
	require.Len(t, memberProjects, 1)
	assert.Equal(t, projA.ID, memberProjects[0].ID)
	assert.Equal(t, "si_live_aaaaaa", memberProjects[0].APIKeyPrefix)

	outsiderProjects, err := projectRepo.ListByUserID(ctx, outsider.ID)
	require.NoError(t, err)
	require.Len(t, outsiderProjects, 1)
	assert.Equal(t, projB.ID, outsiderProjects[0].ID)

	// Removing member frees up their distinct seat.
	require.NoError(t, orgRepo.RemoveMember(ctx, orgA.ID, member.ID))
	distinctSeatsAfter, err := orgRepo.CountDistinctMembers(ctx)
	require.NoError(t, err)
	assert.Equal(t, 3, distinctSeatsAfter)
}
