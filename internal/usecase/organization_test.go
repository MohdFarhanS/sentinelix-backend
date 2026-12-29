package usecase_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/license"
)

type mockOrganizationRepo struct {
	mock.Mock
}

func (m *mockOrganizationRepo) CreateWithOwner(ctx context.Context, org *domain.Organization, ownerUserID string) error {
	args := m.Called(ctx, org, ownerUserID)
	if args.Error(0) == nil && org.ID == "" {
		org.ID = "org-generated-id"
		org.Role = domain.RoleOwner
	}
	return args.Error(0)
}

func (m *mockOrganizationRepo) GetByID(ctx context.Context, id string) (*domain.Organization, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.Organization), args.Error(1)
}

func (m *mockOrganizationRepo) ListByUserID(ctx context.Context, userID string) ([]*domain.Organization, error) {
	args := m.Called(ctx, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*domain.Organization), args.Error(1)
}

func (m *mockOrganizationRepo) GetMember(ctx context.Context, orgID, userID string) (*domain.OrganizationMember, error) {
	args := m.Called(ctx, orgID, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.OrganizationMember), args.Error(1)
}

func (m *mockOrganizationRepo) ListMembers(ctx context.Context, orgID string) ([]*domain.OrganizationMember, error) {
	args := m.Called(ctx, orgID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*domain.OrganizationMember), args.Error(1)
}

func (m *mockOrganizationRepo) AddMember(ctx context.Context, orgID, userID, role string) error {
	args := m.Called(ctx, orgID, userID, role)
	return args.Error(0)
}

func (m *mockOrganizationRepo) UpdateMemberRole(ctx context.Context, orgID, userID, role string) error {
	args := m.Called(ctx, orgID, userID, role)
	return args.Error(0)
}

func (m *mockOrganizationRepo) RemoveMember(ctx context.Context, orgID, userID string) error {
	args := m.Called(ctx, orgID, userID)
	return args.Error(0)
}

func (m *mockOrganizationRepo) CountMembers(ctx context.Context, orgID string) (int, error) {
	args := m.Called(ctx, orgID)
	return args.Int(0), args.Error(1)
}

func (m *mockOrganizationRepo) CountDistinctMembers(ctx context.Context) (int, error) {
	args := m.Called(ctx)
	return args.Int(0), args.Error(1)
}

func (m *mockOrganizationRepo) IsMemberOfAnyOrganization(ctx context.Context, userID string) (bool, error) {
	args := m.Called(ctx, userID)
	return args.Bool(0), args.Error(1)
}

func (m *mockOrganizationRepo) CreateInvitation(ctx context.Context, inv *domain.OrganizationInvitation) error {
	args := m.Called(ctx, inv)
	if args.Error(0) == nil && inv.ID == "" {
		inv.ID = "inv-generated-id"
	}
	return args.Error(0)
}

func (m *mockOrganizationRepo) FindInvitationByTokenHash(ctx context.Context, tokenHash string) (*domain.OrganizationInvitation, error) {
	args := m.Called(ctx, tokenHash)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.OrganizationInvitation), args.Error(1)
}

func (m *mockOrganizationRepo) ListPendingInvitations(ctx context.Context, orgID string) ([]*domain.OrganizationInvitation, error) {
	args := m.Called(ctx, orgID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*domain.OrganizationInvitation), args.Error(1)
}

func (m *mockOrganizationRepo) CountPendingInvitations(ctx context.Context, orgID string) (int, error) {
	args := m.Called(ctx, orgID)
	return args.Int(0), args.Error(1)
}

func (m *mockOrganizationRepo) DeleteInvitation(ctx context.Context, orgID, invitationID string) error {
	args := m.Called(ctx, orgID, invitationID)
	return args.Error(0)
}

func (m *mockOrganizationRepo) AcceptInvitation(ctx context.Context, invitationID, userID string) error {
	args := m.Called(ctx, invitationID, userID)
	return args.Error(0)
}

type stubLicenseProvider struct {
	state *license.State
}

func (s *stubLicenseProvider) CurrentState() *license.State {
	return s.state
}

func activeLicense(maxSeats int) *stubLicenseProvider {
	return &stubLicenseProvider{
		state: &license.State{
			Valid:    true,
			Status:   license.StatusActive,
			Tier:     license.TierPro,
			MaxSeats: maxSeats,
		},
	}
}

func missingLicense() *stubLicenseProvider {
	return &stubLicenseProvider{
		state: &license.State{
			Valid:  false,
			Status: license.StatusMissing,
			Tier:   license.TierNone,
		},
	}
}

func TestOrganizationUsecase_Create_Success(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	userRepo := newMockUserRepository()
	auditRepo := new(mockAuditLogRepo)

	orgRepo.On("CreateWithOwner", mock.Anything, mock.AnythingOfType("*domain.Organization"), "user-1").Return(nil)
	auditRepo.On("Create", mock.Anything, mock.MatchedBy(func(l *domain.AuditLog) bool {
		return l.Action == domain.ActionOrgCreated && l.ResourceType == domain.ResourceTypeOrganization
	})).Return(nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, userRepo, auditRepo, activeLicense(10), nil, "https://app.example.com", zerolog.Nop())
	org, err := uc.Create(context.Background(), usecase.CreateOrganizationInput{
		UserID: "user-1",
		Name:   "Nusantara Pay",
	})

	require.NoError(t, err)
	assert.Equal(t, "org-generated-id", org.ID)
	assert.Equal(t, domain.RoleOwner, org.Role)
	assert.True(t, strings.HasPrefix(org.Slug, "nusantara-pay-"))
	auditRepo.AssertExpectations(t)
}

func TestOrganizationUsecase_Create_EmptyName(t *testing.T) {
	uc := usecase.NewOrganizationUsecase(new(mockOrganizationRepo), newMockUserRepository(), nil, activeLicense(10), nil, "", zerolog.Nop())
	_, err := uc.Create(context.Background(), usecase.CreateOrganizationInput{UserID: "user-1", Name: "   "})
	assert.ErrorIs(t, err, domain.ErrOrganizationNameRequired)
}

func TestOrganizationUsecase_CreateInvitation_Success_AndAuditLogRedactsToken(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	userRepo := newMockUserRepository()
	auditRepo := new(mockAuditLogRepo)

	orgRepo.On("GetMember", mock.Anything, "org-1", "owner-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "owner-1", Role: domain.RoleOwner,
	}, nil)
	orgRepo.On("CountDistinctMembers", mock.Anything).Return(2, nil)
	orgRepo.On("CountPendingInvitations", mock.Anything, "org-1").Return(1, nil)
	orgRepo.On("CreateInvitation", mock.Anything, mock.AnythingOfType("*domain.OrganizationInvitation")).Return(nil)

	var recordedMetadata map[string]any
	auditRepo.On("Create", mock.Anything, mock.MatchedBy(func(l *domain.AuditLog) bool {
		recordedMetadata = l.Metadata
		return l.Action == domain.ActionOrgMemberInvited
	})).Return(nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, userRepo, auditRepo, activeLicense(10), nil, "https://app.example.com/", zerolog.Nop())
	out, err := uc.CreateInvitation(context.Background(), usecase.CreateInvitationInput{
		ActorUserID:    "owner-1",
		OrganizationID: "org-1",
		Email:          "  Dev@Example.com ",
		Role:           domain.RoleMember,
	})

	require.NoError(t, err)
	assert.Equal(t, "dev@example.com", out.Invitation.Email)
	assert.Len(t, out.Token, 64)
	assert.Equal(t, "https://app.example.com/invitations/"+out.Token, out.InviteURL)
	assert.NotEqual(t, out.Token, out.Invitation.TokenHash)
	for _, v := range recordedMetadata {
		if s, ok := v.(string); ok {
			assert.NotContains(t, s, out.Token, "raw invite token must never appear in audit logs")
			assert.NotContains(t, s, out.Invitation.TokenHash, "token hash must never appear in audit logs")
		}
	}
}

func TestOrganizationUsecase_CreateInvitation_MemberForbidden(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
	}, nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, newMockUserRepository(), nil, activeLicense(10), nil, "", zerolog.Nop())
	_, err := uc.CreateInvitation(context.Background(), usecase.CreateInvitationInput{
		ActorUserID:    "member-1",
		OrganizationID: "org-1",
		Email:          "new@example.com",
		Role:           domain.RoleMember,
	})

	assert.ErrorIs(t, err, usecase.ErrForbidden)
	orgRepo.AssertNotCalled(t, "CreateInvitation", mock.Anything, mock.Anything)
}

func TestOrganizationUsecase_CreateInvitation_SeatLimitReached(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("GetMember", mock.Anything, "org-1", "admin-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "admin-1", Role: domain.RoleAdmin,
	}, nil)
	// 2 active + 1 pending = 3 projected seats, max_seats = 3 -> cannot add 4th seat.
	orgRepo.On("CountDistinctMembers", mock.Anything).Return(2, nil)
	orgRepo.On("CountPendingInvitations", mock.Anything, "org-1").Return(1, nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, newMockUserRepository(), nil, activeLicense(3), nil, "", zerolog.Nop())
	_, err := uc.CreateInvitation(context.Background(), usecase.CreateInvitationInput{
		ActorUserID:    "admin-1",
		OrganizationID: "org-1",
		Email:          "fourth@example.com",
		Role:           domain.RoleMember,
	})

	assert.ErrorIs(t, err, domain.ErrSeatLimitReached)
	orgRepo.AssertNotCalled(t, "CreateInvitation", mock.Anything, mock.Anything)
}

func TestOrganizationUsecase_CreateInvitation_MissingLicenseBlocked(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("GetMember", mock.Anything, "org-1", "owner-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "owner-1", Role: domain.RoleOwner,
	}, nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, newMockUserRepository(), nil, missingLicense(), nil, "", zerolog.Nop())
	_, err := uc.CreateInvitation(context.Background(), usecase.CreateInvitationInput{
		ActorUserID:    "owner-1",
		OrganizationID: "org-1",
		Email:          "dev@example.com",
		Role:           domain.RoleMember,
	})

	assert.ErrorIs(t, err, domain.ErrSeatLimitReached)
}

func TestOrganizationUsecase_CreateInvitation_AgencyUnlimitedSeats(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("GetMember", mock.Anything, "org-1", "owner-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "owner-1", Role: domain.RoleOwner,
	}, nil)
	orgRepo.On("CreateInvitation", mock.Anything, mock.AnythingOfType("*domain.OrganizationInvitation")).Return(nil)

	// max_seats == 0 means unlimited (Agency tier) — should not even need seat counting.
	uc := usecase.NewOrganizationUsecase(orgRepo, newMockUserRepository(), nil, activeLicense(0), nil, "", zerolog.Nop())
	out, err := uc.CreateInvitation(context.Background(), usecase.CreateInvitationInput{
		ActorUserID:    "owner-1",
		OrganizationID: "org-1",
		Email:          "agency-dev@example.com",
		Role:           domain.RoleAdmin,
	})

	require.NoError(t, err)
	assert.Equal(t, domain.RoleAdmin, out.Invitation.Role)
}

func TestOrganizationUsecase_CreateInvitation_RejectsOwnerRoleAndInvalidEmail(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("GetMember", mock.Anything, "org-1", "owner-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "owner-1", Role: domain.RoleOwner,
	}, nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, newMockUserRepository(), nil, activeLicense(10), nil, "", zerolog.Nop())

	_, err := uc.CreateInvitation(context.Background(), usecase.CreateInvitationInput{
		ActorUserID:    "owner-1",
		OrganizationID: "org-1",
		Email:          "dev@example.com",
		Role:           domain.RoleOwner,
	})
	assert.ErrorIs(t, err, domain.ErrInvalidRole)

	_, err = uc.CreateInvitation(context.Background(), usecase.CreateInvitationInput{
		ActorUserID:    "owner-1",
		OrganizationID: "org-1",
		Email:          "not-an-email",
		Role:           domain.RoleMember,
	})
	assert.ErrorIs(t, err, domain.ErrInvalidEmail)
}

func TestOrganizationUsecase_UpdateMemberRole_OwnerOnly(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("GetMember", mock.Anything, "org-1", "admin-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "admin-1", Role: domain.RoleAdmin,
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "owner-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "owner-1", Role: domain.RoleOwner,
	}, nil)
	orgRepo.On("UpdateMemberRole", mock.Anything, "org-1", "member-1", domain.RoleAdmin).Return(nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, newMockUserRepository(), nil, activeLicense(10), nil, "", zerolog.Nop())

	// Admin cannot change roles
	err := uc.UpdateMemberRole(context.Background(), usecase.UpdateMemberRoleInput{
		ActorUserID:    "admin-1",
		OrganizationID: "org-1",
		TargetUserID:   "member-1",
		Role:           domain.RoleAdmin,
	})
	assert.ErrorIs(t, err, usecase.ErrForbidden)

	// Owner can promote member to admin
	err = uc.UpdateMemberRole(context.Background(), usecase.UpdateMemberRoleInput{
		ActorUserID:    "owner-1",
		OrganizationID: "org-1",
		TargetUserID:   "member-1",
		Role:           domain.RoleAdmin,
	})
	assert.NoError(t, err)
}

func TestOrganizationUsecase_RemoveMember_AdminCannotRemoveOwner(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("GetMember", mock.Anything, "org-1", "admin-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "admin-1", Role: domain.RoleAdmin,
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "owner-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "owner-1", Role: domain.RoleOwner,
	}, nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, newMockUserRepository(), nil, activeLicense(10), nil, "", zerolog.Nop())
	err := uc.RemoveMember(context.Background(), usecase.RemoveMemberInput{
		ActorUserID:    "admin-1",
		OrganizationID: "org-1",
		TargetUserID:   "owner-1",
	})

	assert.ErrorIs(t, err, usecase.ErrForbidden)
	orgRepo.AssertNotCalled(t, "RemoveMember", mock.Anything, mock.Anything, mock.Anything)
}

func TestOrganizationUsecase_AcceptInvitation_NewUser_Success(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	userRepo := newMockUserRepository()
	auditRepo := new(mockAuditLogRepo)
	limiter := new(mockRateLimiter)

	limiter.On("Allow", mock.Anything, "1.2.3.4").Return(true, nil)
	orgRepo.On("FindInvitationByTokenHash", mock.Anything, mock.AnythingOfType("string")).Return(&domain.OrganizationInvitation{
		ID:             "inv-1",
		OrganizationID: "org-1",
		Email:          "newdev@example.com",
		Role:           domain.RoleMember,
		ExpiresAt:      time.Now().UTC().Add(time.Hour),
	}, nil)
	orgRepo.On("CountDistinctMembers", mock.Anything).Return(1, nil)
	orgRepo.On("AcceptInvitation", mock.Anything, "inv-1", "mock-id-123").Return(nil)
	auditRepo.On("Create", mock.Anything, mock.MatchedBy(func(l *domain.AuditLog) bool {
		return l.Action == domain.ActionOrgMemberJoined
	})).Return(nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, userRepo, auditRepo, activeLicense(5), limiter, "", zerolog.Nop())
	out, err := uc.AcceptInvitation(context.Background(), usecase.AcceptInvitationInput{
		Token:    "raw-invite-token",
		Password: validPassword,
		IP:       "1.2.3.4",
	})

	require.NoError(t, err)
	assert.Equal(t, "org-1", out.OrganizationID)
	assert.Equal(t, "newdev@example.com", out.Email)
	assert.Equal(t, domain.RoleMember, out.Role)
	auditRepo.AssertExpectations(t)
}

func TestOrganizationUsecase_AcceptInvitation_ExistingUserMustAuthenticate(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	userRepo := newMockUserRepository()
	require.NoError(t, userRepo.Create(context.Background(), &domain.User{
		Email:        "existing@example.com",
		PasswordHash: "existing-hash",
	}))

	orgRepo.On("FindInvitationByTokenHash", mock.Anything, mock.AnythingOfType("string")).Return(&domain.OrganizationInvitation{
		ID:             "inv-1",
		OrganizationID: "org-1",
		Email:          "existing@example.com",
		Role:           domain.RoleMember,
		ExpiresAt:      time.Now().UTC().Add(time.Hour),
	}, nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, userRepo, nil, activeLicense(5), nil, "", zerolog.Nop())
	_, err := uc.AcceptInvitation(context.Background(), usecase.AcceptInvitationInput{
		Token:    "raw-invite-token",
		Password: validPassword,
	})

	assert.ErrorIs(t, err, domain.ErrEmailAlreadyExist)
	orgRepo.AssertNotCalled(t, "AcceptInvitation", mock.Anything, mock.Anything, mock.Anything)
}

func TestOrganizationUsecase_AcceptInvitation_AuthenticatedEmailMismatch(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	userRepo := newMockUserRepository()
	require.NoError(t, userRepo.Create(context.Background(), &domain.User{
		Email:        "other@example.com",
		PasswordHash: "hash",
	}))

	orgRepo.On("FindInvitationByTokenHash", mock.Anything, mock.AnythingOfType("string")).Return(&domain.OrganizationInvitation{
		ID:             "inv-1",
		OrganizationID: "org-1",
		Email:          "invited@example.com",
		Role:           domain.RoleMember,
		ExpiresAt:      time.Now().UTC().Add(time.Hour),
	}, nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, userRepo, nil, activeLicense(5), nil, "", zerolog.Nop())
	_, err := uc.AcceptInvitation(context.Background(), usecase.AcceptInvitationInput{
		Token:               "raw-invite-token",
		AuthenticatedUserID: "mock-id-123",
	})

	assert.ErrorIs(t, err, domain.ErrInvitationEmailMismatch)
	orgRepo.AssertNotCalled(t, "AcceptInvitation", mock.Anything, mock.Anything, mock.Anything)
}

func TestOrganizationUsecase_AcceptInvitation_SeatLimitBlocksBeforeUserCreation(t *testing.T) {
	orgRepo := new(mockOrganizationRepo)
	userRepo := newMockUserRepository()

	orgRepo.On("FindInvitationByTokenHash", mock.Anything, mock.AnythingOfType("string")).Return(&domain.OrganizationInvitation{
		ID:             "inv-1",
		OrganizationID: "org-1",
		Email:          "overlimit@example.com",
		Role:           domain.RoleMember,
		ExpiresAt:      time.Now().UTC().Add(time.Hour),
	}, nil)
	orgRepo.On("CountDistinctMembers", mock.Anything).Return(5, nil)

	uc := usecase.NewOrganizationUsecase(orgRepo, userRepo, nil, activeLicense(5), nil, "", zerolog.Nop())
	_, err := uc.AcceptInvitation(context.Background(), usecase.AcceptInvitationInput{
		Token:    "raw-invite-token",
		Password: validPassword,
	})

	assert.ErrorIs(t, err, domain.ErrSeatLimitReached)
	_, findErr := userRepo.FindByEmail(context.Background(), "overlimit@example.com")
	assert.ErrorIs(t, findErr, domain.ErrUserNotFound, "user must not be created when seat limit rejects invitation")
}
