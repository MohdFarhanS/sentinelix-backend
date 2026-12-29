package usecase_test

import (
	"context"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
)

func (m *mockProjectRepo) Create(ctx context.Context, p *domain.Project) error {
	args := m.Called(ctx, p)
	p.ID = "generated-id"
	return args.Error(0)
}

func (m *mockProjectRepo) GetByID(ctx context.Context, id string) (*domain.Project, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.Project), args.Error(1)
}

func (m *mockProjectRepo) ListByUserID(ctx context.Context, userID string) ([]*domain.Project, error) {
	args := m.Called(ctx, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*domain.Project), args.Error(1)
}

func (m *mockProjectRepo) ListByOrganizationID(ctx context.Context, orgID string) ([]*domain.Project, error) {
	args := m.Called(ctx, orgID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*domain.Project), args.Error(1)
}

func (m *mockProjectRepo) UpdateAPIKey(ctx context.Context, id, apiKeyHash, apiKeyPrefix string) error {
	args := m.Called(ctx, id, apiKeyHash, apiKeyPrefix)
	return args.Error(0)
}

func (m *mockProjectRepo) Delete(ctx context.Context, id string) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

type mockAPIKeyCacheInvalidator struct{ mock.Mock }

func (m *mockAPIKeyCacheInvalidator) InvalidateAPIKeyCache(ctx context.Context, apiKeyHash string) error {
	return m.Called(ctx, apiKeyHash).Error(0)
}

func TestProjectUsecase_Create_DefaultOrg(t *testing.T) {
	repo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditLogRepo := new(mockAuditLogRepo)

	orgRepo.On("ListByUserID", mock.Anything, "user-1").Return([]*domain.Organization{
		{ID: "org-1", Name: "Personal Workspace", Role: domain.RoleOwner},
	}, nil)
	repo.On("Create", mock.Anything, mock.MatchedBy(func(p *domain.Project) bool {
		return p.OrganizationID == "org-1" && strings.HasPrefix(p.APIKeyPrefix, usecase.APIKeyPrefix) && len(p.APIKeyPrefix) == 14
	})).Return(nil)
	auditLogRepo.On("Create", mock.Anything, mock.Anything).Return(nil)

	uc := usecase.NewProjectUsecase(repo, orgRepo, auditLogRepo, nil, zerolog.Nop())
	out, err := uc.Create(context.Background(), usecase.CreateProjectInput{
		UserID: "user-1",
		Name:   "NewsPortal Prod",
	})

	assert.NoError(t, err)
	assert.Equal(t, "generated-id", out.ID)
	assert.Equal(t, "org-1", out.OrganizationID)
	assert.True(t, strings.HasPrefix(out.Slug, "newsportal-prod-"))
	assert.True(t, strings.HasPrefix(out.APIKey, usecase.APIKeyPrefix))
	assert.Len(t, out.APIKey, len(usecase.APIKeyPrefix)+32)
	assert.Equal(t, out.APIKey[:14], out.APIKeyPrefix)
}

func TestProjectUsecase_Create_ExplicitOrg_ForbiddenForNonMember(t *testing.T) {
	repo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditLogRepo := new(mockAuditLogRepo)

	orgRepo.On("GetMember", mock.Anything, "org-other", "user-1").Return(nil, domain.ErrNotOrganizationMember)

	uc := usecase.NewProjectUsecase(repo, orgRepo, auditLogRepo, nil, zerolog.Nop())
	_, err := uc.Create(context.Background(), usecase.CreateProjectInput{
		UserID:         "user-1",
		OrganizationID: "org-other",
		Name:           "Unauthorized App",
	})

	assert.ErrorIs(t, err, usecase.ErrForbidden)
	repo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestProjectUsecase_Create_WritesAuditLog_WithoutCredential(t *testing.T) {
	repo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditLogRepo := new(mockAuditLogRepo)

	orgRepo.On("ListByUserID", mock.Anything, "user-1").Return([]*domain.Organization{
		{ID: "org-1", Role: domain.RoleOwner},
	}, nil)
	repo.On("Create", mock.Anything, mock.AnythingOfType("*domain.Project")).Return(nil)
	auditLogRepo.On("Create", mock.Anything, mock.MatchedBy(func(log *domain.AuditLog) bool {
		if log.Action != domain.ActionProjectAPIKeyCreated || log.ResourceID != "generated-id" {
			return false
		}
		for _, v := range log.Metadata {
			if s, ok := v.(string); ok && strings.HasPrefix(s, usecase.APIKeyPrefix) {
				return false
			}
		}
		return true
	})).Return(nil)

	uc := usecase.NewProjectUsecase(repo, orgRepo, auditLogRepo, nil, zerolog.Nop())
	_, err := uc.Create(context.Background(), usecase.CreateProjectInput{
		UserID: "user-1",
		Name:   "NewsPortal Prod",
	})

	assert.NoError(t, err)
	auditLogRepo.AssertExpectations(t)
}

func TestProjectUsecase_Create_AuditLogFailure_StillSucceeds(t *testing.T) {
	repo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditLogRepo := new(mockAuditLogRepo)

	orgRepo.On("ListByUserID", mock.Anything, "user-1").Return([]*domain.Organization{
		{ID: "org-1", Role: domain.RoleOwner},
	}, nil)
	repo.On("Create", mock.Anything, mock.AnythingOfType("*domain.Project")).Return(nil)
	auditLogRepo.On("Create", mock.Anything, mock.Anything).Return(errAuditLogWrite)

	uc := usecase.NewProjectUsecase(repo, orgRepo, auditLogRepo, nil, zerolog.Nop())
	out, err := uc.Create(context.Background(), usecase.CreateProjectInput{
		UserID: "user-1",
		Name:   "NewsPortal Prod",
	})

	assert.NoError(t, err)
	assert.Equal(t, "generated-id", out.ID)
}

func TestProjectUsecase_List(t *testing.T) {
	repo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditLogRepo := new(mockAuditLogRepo)
	repo.On("ListByUserID", mock.Anything, "user-1").Return([]*domain.Project{
		{ID: "p1", OrganizationID: "org-1", Name: "Project A", Slug: "project-a-abc123", APIKeyPrefix: "si_live_123456"},
	}, nil)

	uc := usecase.NewProjectUsecase(repo, orgRepo, auditLogRepo, nil, zerolog.Nop())
	out, err := uc.List(context.Background(), "user-1")

	assert.NoError(t, err)
	assert.Len(t, out, 1)
	assert.Equal(t, "Project A", out[0].Name)
	assert.Equal(t, "org-1", out[0].OrganizationID)
}

func TestProjectUsecase_List_ByOrgID(t *testing.T) {
	repo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditLogRepo := new(mockAuditLogRepo)

	orgRepo.On("GetMember", mock.Anything, "org-1", "user-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "user-1", Role: domain.RoleMember,
	}, nil)
	repo.On("ListByOrganizationID", mock.Anything, "org-1").Return([]*domain.Project{
		{ID: "p1", OrganizationID: "org-1", Name: "Org Project"},
	}, nil)

	uc := usecase.NewProjectUsecase(repo, orgRepo, auditLogRepo, nil, zerolog.Nop())
	out, err := uc.List(context.Background(), "user-1", "org-1")

	assert.NoError(t, err)
	assert.Len(t, out, 1)
}

func TestProjectUsecase_VerifyOwnership_MemberAllowed_NonMemberForbidden(t *testing.T) {
	repo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditLogRepo := new(mockAuditLogRepo)

	repo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID: "proj-1", OrganizationID: "org-1",
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "outsider-1").Return(nil, domain.ErrNotOrganizationMember)

	uc := usecase.NewProjectUsecase(repo, orgRepo, auditLogRepo, nil, zerolog.Nop())

	assert.NoError(t, uc.VerifyOwnership(context.Background(), "member-1", "proj-1"))
	assert.ErrorIs(t, uc.VerifyOwnership(context.Background(), "outsider-1", "proj-1"), usecase.ErrForbidden)
}

func TestProjectUsecase_Delete_AdminAndOwnerAllowed_MemberForbidden(t *testing.T) {
	repo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditLogRepo := new(mockAuditLogRepo)

	repo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID: "proj-1", OrganizationID: "org-1", Name: "NewsPortal Prod",
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "admin-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "admin-1", Role: domain.RoleAdmin,
	}, nil)
	repo.On("Delete", mock.Anything, "proj-1").Return(nil)
	auditLogRepo.On("Create", mock.Anything, mock.MatchedBy(func(log *domain.AuditLog) bool {
		return log.Action == domain.ActionProjectDeleted && log.ResourceID == "proj-1"
	})).Return(nil)

	uc := usecase.NewProjectUsecase(repo, orgRepo, auditLogRepo, nil, zerolog.Nop())

	// Member cannot delete project (RBAC 403)
	err := uc.Delete(context.Background(), "member-1", "proj-1")
	assert.ErrorIs(t, err, usecase.ErrForbidden)
	repo.AssertNotCalled(t, "Delete", mock.Anything, mock.Anything)

	// Admin can delete project
	err = uc.Delete(context.Background(), "admin-1", "proj-1")
	assert.NoError(t, err)
	repo.AssertCalled(t, "Delete", mock.Anything, "proj-1")
	auditLogRepo.AssertExpectations(t)
}

func TestProjectUsecase_Delete_NotFound(t *testing.T) {
	repo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditLogRepo := new(mockAuditLogRepo)

	repo.On("GetByID", mock.Anything, "proj-x").Return(nil, domain.ErrProjectNotFound)

	uc := usecase.NewProjectUsecase(repo, orgRepo, auditLogRepo, nil, zerolog.Nop())
	err := uc.Delete(context.Background(), "user-1", "proj-x")

	assert.ErrorIs(t, err, domain.ErrProjectNotFound)
	repo.AssertNotCalled(t, "Delete", mock.Anything, mock.Anything)
}

func TestProjectUsecase_Delete_RepoErrorPropagates(t *testing.T) {
	repo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditLogRepo := new(mockAuditLogRepo)

	repo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID: "proj-1", OrganizationID: "org-1",
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "owner-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "owner-1", Role: domain.RoleOwner,
	}, nil)
	repo.On("Delete", mock.Anything, "proj-1").Return(errAuditLogWrite)

	uc := usecase.NewProjectUsecase(repo, orgRepo, auditLogRepo, nil, zerolog.Nop())
	err := uc.Delete(context.Background(), "owner-1", "proj-1")

	assert.Error(t, err)
	auditLogRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestProjectUsecase_RotateAPIKey_AdminAllowed_MemberForbidden(t *testing.T) {
	repo := new(mockProjectRepo)
	orgRepo := new(mockOrganizationRepo)
	auditLogRepo := new(mockAuditLogRepo)
	cacheInv := new(mockAPIKeyCacheInvalidator)

	repo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID:             "proj-1",
		OrganizationID: "org-1",
		Name:           "Core API",
		Slug:           "core-api-abc123",
		APIKeyHash:     "old-hash-value",
		APIKeyPrefix:   "si_live_old123",
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "admin-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "admin-1", Role: domain.RoleAdmin,
	}, nil)
	repo.On("UpdateAPIKey", mock.Anything, "proj-1", mock.MatchedBy(func(h string) bool {
		return len(h) == 64 && h != "old-hash-value"
	}), mock.MatchedBy(func(p string) bool {
		return strings.HasPrefix(p, usecase.APIKeyPrefix) && len(p) == 14
	})).Return(nil)
	cacheInv.On("InvalidateAPIKeyCache", mock.Anything, "old-hash-value").Return(nil)
	auditLogRepo.On("Create", mock.Anything, mock.MatchedBy(func(log *domain.AuditLog) bool {
		if log.Action != domain.ActionProjectKeyRotated || log.ResourceID != "proj-1" {
			return false
		}
		for _, v := range log.Metadata {
			if s, ok := v.(string); ok && len(s) > 20 && strings.HasPrefix(s, usecase.APIKeyPrefix) {
				return false
			}
		}
		return true
	})).Return(nil)

	uc := usecase.NewProjectUsecase(repo, orgRepo, auditLogRepo, cacheInv, zerolog.Nop())

	// Member cannot rotate key
	_, err := uc.RotateAPIKey(context.Background(), "member-1", "proj-1")
	assert.ErrorIs(t, err, usecase.ErrForbidden)
	repo.AssertNotCalled(t, "UpdateAPIKey", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	cacheInv.AssertNotCalled(t, "InvalidateAPIKeyCache", mock.Anything, mock.Anything)

	// Admin can rotate key
	out, err := uc.RotateAPIKey(context.Background(), "admin-1", "proj-1")
	assert.NoError(t, err)
	assert.Equal(t, "proj-1", out.ID)
	assert.True(t, strings.HasPrefix(out.APIKey, usecase.APIKeyPrefix))
	assert.Len(t, out.APIKey, len(usecase.APIKeyPrefix)+32)
	assert.Equal(t, out.APIKey[:14], out.APIKeyPrefix)
	cacheInv.AssertExpectations(t)
	auditLogRepo.AssertExpectations(t)
}
