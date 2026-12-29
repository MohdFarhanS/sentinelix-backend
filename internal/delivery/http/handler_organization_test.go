package http_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	deliveryhttp "github.com/MohdFarhanS/sentinelix-backend/internal/delivery/http"
	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/jwt"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/license"
)

type mockOrgRepoHTTP struct {
	mock.Mock
}

func (m *mockOrgRepoHTTP) CreateWithOwner(ctx context.Context, org *domain.Organization, ownerUserID string) error {
	args := m.Called(ctx, org, ownerUserID)
	org.ID = "org-new"
	org.Role = domain.RoleOwner
	org.CreatedAt = time.Now().UTC()
	return args.Error(0)
}
func (m *mockOrgRepoHTTP) GetByID(ctx context.Context, id string) (*domain.Organization, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.Organization), args.Error(1)
}
func (m *mockOrgRepoHTTP) ListByUserID(ctx context.Context, userID string) ([]*domain.Organization, error) {
	args := m.Called(ctx, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*domain.Organization), args.Error(1)
}
func (m *mockOrgRepoHTTP) GetMember(ctx context.Context, orgID, userID string) (*domain.OrganizationMember, error) {
	args := m.Called(ctx, orgID, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.OrganizationMember), args.Error(1)
}
func (m *mockOrgRepoHTTP) ListMembers(ctx context.Context, orgID string) ([]*domain.OrganizationMember, error) {
	args := m.Called(ctx, orgID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*domain.OrganizationMember), args.Error(1)
}
func (m *mockOrgRepoHTTP) AddMember(ctx context.Context, orgID, userID, role string) error {
	return m.Called(ctx, orgID, userID, role).Error(0)
}
func (m *mockOrgRepoHTTP) UpdateMemberRole(ctx context.Context, orgID, userID, role string) error {
	return m.Called(ctx, orgID, userID, role).Error(0)
}
func (m *mockOrgRepoHTTP) RemoveMember(ctx context.Context, orgID, userID string) error {
	return m.Called(ctx, orgID, userID).Error(0)
}
func (m *mockOrgRepoHTTP) CountMembers(ctx context.Context, orgID string) (int, error) {
	args := m.Called(ctx, orgID)
	return args.Int(0), args.Error(1)
}
func (m *mockOrgRepoHTTP) CountDistinctMembers(ctx context.Context) (int, error) {
	args := m.Called(ctx)
	return args.Int(0), args.Error(1)
}
func (m *mockOrgRepoHTTP) IsMemberOfAnyOrganization(ctx context.Context, userID string) (bool, error) {
	args := m.Called(ctx, userID)
	return args.Bool(0), args.Error(1)
}
func (m *mockOrgRepoHTTP) CreateInvitation(ctx context.Context, inv *domain.OrganizationInvitation) error {
	args := m.Called(ctx, inv)
	inv.ID = "inv-1"
	inv.CreatedAt = time.Now().UTC()
	return args.Error(0)
}
func (m *mockOrgRepoHTTP) FindInvitationByTokenHash(ctx context.Context, tokenHash string) (*domain.OrganizationInvitation, error) {
	args := m.Called(ctx, tokenHash)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.OrganizationInvitation), args.Error(1)
}
func (m *mockOrgRepoHTTP) ListPendingInvitations(ctx context.Context, orgID string) ([]*domain.OrganizationInvitation, error) {
	args := m.Called(ctx, orgID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).([]*domain.OrganizationInvitation), args.Error(1)
}
func (m *mockOrgRepoHTTP) CountPendingInvitations(ctx context.Context, orgID string) (int, error) {
	args := m.Called(ctx, orgID)
	return args.Int(0), args.Error(1)
}
func (m *mockOrgRepoHTTP) DeleteInvitation(ctx context.Context, orgID, invitationID string) error {
	return m.Called(ctx, orgID, invitationID).Error(0)
}
func (m *mockOrgRepoHTTP) AcceptInvitation(ctx context.Context, invitationID, userID string) error {
	return m.Called(ctx, invitationID, userID).Error(0)
}

type mockUserRepoHTTP struct {
	mock.Mock
}

func (m *mockUserRepoHTTP) Create(ctx context.Context, user *domain.User) error {
	args := m.Called(ctx, user)
	user.ID = "user-new"
	return args.Error(0)
}
func (m *mockUserRepoHTTP) FindByEmail(ctx context.Context, email string) (*domain.User, error) {
	args := m.Called(ctx, email)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.User), args.Error(1)
}
func (m *mockUserRepoHTTP) FindByID(ctx context.Context, id string) (*domain.User, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.User), args.Error(1)
}
func (m *mockUserRepoHTTP) Count(ctx context.Context) (int, error) {
	args := m.Called(ctx)
	return args.Int(0), args.Error(1)
}

type stubLicenseHTTP struct{ state *license.State }

func (s *stubLicenseHTTP) CurrentState() *license.State { return s.state }

func newOrgTestRouter(orgRepo *mockOrgRepoHTTP, userRepo *mockUserRepoHTTP, lic *license.State) (*chi.Mux, *jwt.Manager) {
	jwtManager := jwt.NewManager("test-secret-key-32-chars-minimum", time.Hour)
	uc := usecase.NewOrganizationUsecase(orgRepo, userRepo, nil, &stubLicenseHTTP{state: lic}, nil, "https://app.sentinelix.test", zerolog.Nop())
	handler := deliveryhttp.NewOrganizationHandler(uc, zerolog.Nop())

	r := chi.NewRouter()
	r.Route("/api/v1", func(r chi.Router) {
		r.With(deliveryhttp.OptionalAuthMiddleware(jwtManager)).Post("/invitations/{token}/accept", handler.AcceptInvitation)
		r.Group(func(r chi.Router) {
			r.Use(deliveryhttp.AuthMiddleware(jwtManager))
			r.Get("/organizations", handler.List)
			r.Post("/organizations", handler.Create)
			r.Route("/organizations/{orgId}", func(r chi.Router) {
				r.With(deliveryhttp.RequireOrgRole(orgRepo, domain.RoleMember)).Get("/members", handler.ListMembers)
				r.With(deliveryhttp.RequireOrgRole(orgRepo, domain.RoleAdmin)).Get("/invitations", handler.ListInvitations)
				r.With(deliveryhttp.RequireOrgRole(orgRepo, domain.RoleAdmin)).Post("/invitations", handler.CreateInvitation)
				r.With(deliveryhttp.RequireOrgRole(orgRepo, domain.RoleAdmin)).Delete("/invitations/{invitationId}", handler.RevokeInvitation)
				r.With(deliveryhttp.RequireOrgRole(orgRepo, domain.RoleOwner)).Patch("/members/{userId}", handler.UpdateMemberRole)
				r.With(deliveryhttp.RequireOrgRole(orgRepo, domain.RoleAdmin)).Delete("/members/{userId}", handler.RemoveMember)
			})
		})
	})
	return r, jwtManager
}

func authCookieFor(t *testing.T, jwtManager *jwt.Manager, userID string) *http.Cookie {
	t.Helper()
	tok, _, err := jwtManager.Generate(userID)
	require.NoError(t, err)
	return &http.Cookie{Name: deliveryhttp.AccessTokenCookieName, Value: tok}
}

func TestOrganizationHandler_RBAC_MemberCannotInviteOrChangeRole(t *testing.T) {
	orgRepo := new(mockOrgRepoHTTP)
	userRepo := new(mockUserRepoHTTP)
	lic := &license.State{Valid: true, Status: license.StatusActive, Tier: license.TierPro, MaxSeats: 10}
	r, jwtMgr := newOrgTestRouter(orgRepo, userRepo, lic)

	orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
	}, nil)

	// Member tries to invite -> 403
	req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/org-1/invitations", bytes.NewBufferString(`{"email":"x@example.com","role":"member"}`))
	req.AddCookie(authCookieFor(t, jwtMgr, "member-1"))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	assert.Equal(t, http.StatusForbidden, rec.Code)

	// Member tries to update role -> 403
	req2 := httptest.NewRequest(http.MethodPatch, "/api/v1/organizations/org-1/members/user-2", bytes.NewBufferString(`{"role":"admin"}`))
	req2.AddCookie(authCookieFor(t, jwtMgr, "member-1"))
	rec2 := httptest.NewRecorder()
	r.ServeHTTP(rec2, req2)
	assert.Equal(t, http.StatusForbidden, rec2.Code)
}

func TestOrganizationHandler_CreateInvitation_AndSeatLimit403(t *testing.T) {
	orgRepo := new(mockOrgRepoHTTP)
	userRepo := new(mockUserRepoHTTP)
	lic := &license.State{Valid: true, Status: license.StatusActive, Tier: license.TierPro, MaxSeats: 2}
	r, jwtMgr := newOrgTestRouter(orgRepo, userRepo, lic)

	orgRepo.On("GetMember", mock.Anything, "org-1", "owner-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "owner-1", Role: domain.RoleOwner,
	}, nil)
	userRepo.On("FindByEmail", mock.Anything, "dev@example.com").Return(nil, domain.ErrUserNotFound)
	orgRepo.On("CountDistinctMembers", mock.Anything).Return(2, nil)
	orgRepo.On("CountPendingInvitations", mock.Anything, "org-1").Return(0, nil)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/organizations/org-1/invitations", bytes.NewBufferString(`{"email":"dev@example.com","role":"member"}`))
	req.AddCookie(authCookieFor(t, jwtMgr, "owner-1"))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusForbidden, rec.Code)
	assert.Contains(t, rec.Body.String(), "SEAT_LIMIT_REACHED")
}

func TestOrganizationHandler_ListInvitations_DoesNotExposeTokenHash(t *testing.T) {
	orgRepo := new(mockOrgRepoHTTP)
	userRepo := new(mockUserRepoHTTP)
	lic := &license.State{Valid: true, Status: license.StatusActive, Tier: license.TierAgency, MaxSeats: 0}
	r, jwtMgr := newOrgTestRouter(orgRepo, userRepo, lic)

	orgRepo.On("GetMember", mock.Anything, "org-1", "admin-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "admin-1", Role: domain.RoleAdmin,
	}, nil)
	orgRepo.On("ListPendingInvitations", mock.Anything, "org-1").Return([]*domain.OrganizationInvitation{
		{
			ID:             "inv-1",
			OrganizationID: "org-1",
			Email:          "dev@example.com",
			Role:           domain.RoleMember,
			TokenHash:      "super-secret-sha256-hash",
			ExpiresAt:      time.Now().UTC().Add(time.Hour),
			CreatedAt:      time.Now().UTC(),
		},
	}, nil)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/organizations/org-1/invitations", nil)
	req.AddCookie(authCookieFor(t, jwtMgr, "admin-1"))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.NotContains(t, rec.Body.String(), "super-secret-sha256-hash")
	assert.Contains(t, rec.Body.String(), "dev@example.com")
}

func TestOrganizationHandler_AcceptInvitation_AuthenticatedEmptyBody(t *testing.T) {
	orgRepo := new(mockOrgRepoHTTP)
	userRepo := new(mockUserRepoHTTP)
	lic := &license.State{Valid: true, Status: license.StatusActive, Tier: license.TierAgency, MaxSeats: 0}
	r, jwtMgr := newOrgTestRouter(orgRepo, userRepo, lic)

	orgRepo.On("FindInvitationByTokenHash", mock.Anything, mock.AnythingOfType("string")).Return(&domain.OrganizationInvitation{
		ID:             "inv-1",
		OrganizationID: "org-1",
		Email:          "dev@example.com",
		Role:           domain.RoleAdmin,
		ExpiresAt:      time.Now().UTC().Add(time.Hour),
	}, nil)
	userRepo.On("FindByID", mock.Anything, "user-42").Return(&domain.User{
		ID:    "user-42",
		Email: "dev@example.com",
	}, nil)
	orgRepo.On("IsMemberOfAnyOrganization", mock.Anything, "user-42").Return(true, nil)
	orgRepo.On("AcceptInvitation", mock.Anything, "inv-1", "user-42").Return(nil)

	req := httptest.NewRequest(http.MethodPost, "/api/v1/invitations/some-valid-token/accept", nil)
	req.AddCookie(authCookieFor(t, jwtMgr, "user-42"))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]string
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.Equal(t, "org-1", body["organization_id"])
	assert.Equal(t, "admin", body["role"])
}

func TestOrganizationHandler_UpdateMemberRole_LastOwnerConflict409(t *testing.T) {
	orgRepo := new(mockOrgRepoHTTP)
	userRepo := new(mockUserRepoHTTP)
	lic := &license.State{Valid: true, Status: license.StatusActive, Tier: license.TierPro, MaxSeats: 10}
	r, jwtMgr := newOrgTestRouter(orgRepo, userRepo, lic)

	orgRepo.On("GetMember", mock.Anything, "org-1", "owner-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "owner-1", Role: domain.RoleOwner,
	}, nil)
	orgRepo.On("UpdateMemberRole", mock.Anything, "org-1", "owner-1", domain.RoleMember).Return(domain.ErrCannotDemoteLastOwner)

	req := httptest.NewRequest(http.MethodPatch, "/api/v1/organizations/org-1/members/owner-1", bytes.NewBufferString(`{"role":"member"}`))
	req.AddCookie(authCookieFor(t, jwtMgr, "owner-1"))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	assert.Equal(t, http.StatusConflict, rec.Code)
	assert.Contains(t, rec.Body.String(), "LAST_OWNER_PROTECTED")
}

type mockProjectRepoHTTP struct{ mock.Mock }

func (m *mockProjectRepoHTTP) GetByAPIKeyHash(ctx context.Context, hash string) (*domain.Project, error) {
	return nil, domain.ErrProjectNotFound
}
func (m *mockProjectRepoHTTP) Create(ctx context.Context, p *domain.Project) error {
	return m.Called(ctx, p).Error(0)
}
func (m *mockProjectRepoHTTP) GetByID(ctx context.Context, id string) (*domain.Project, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.Project), args.Error(1)
}
func (m *mockProjectRepoHTTP) ListByUserID(ctx context.Context, userID string) ([]*domain.Project, error) {
	return nil, nil
}
func (m *mockProjectRepoHTTP) ListByOrganizationID(ctx context.Context, orgID string) ([]*domain.Project, error) {
	return nil, nil
}
func (m *mockProjectRepoHTTP) UpdateAPIKey(ctx context.Context, id, apiKeyHash, apiKeyPrefix string) error {
	return m.Called(ctx, id, apiKeyHash, apiKeyPrefix).Error(0)
}
func (m *mockProjectRepoHTTP) Delete(ctx context.Context, id string) error {
	return m.Called(ctx, id).Error(0)
}

type noopAuditLogRepoHTTP struct{}

func (n *noopAuditLogRepoHTTP) Create(ctx context.Context, log *domain.AuditLog) error { return nil }

func TestProjectHandler_Delete_RBAC_MemberForbidden_AdminAllowed(t *testing.T) {
	projectRepo := new(mockProjectRepoHTTP)
	orgRepo := new(mockOrgRepoHTTP)
	jwtMgr := jwt.NewManager("test-secret-key-32-chars-minimum", time.Hour)

	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID: "proj-1", OrganizationID: "org-1", Name: "Core API",
	}, nil)
	projectRepo.On("Delete", mock.Anything, "proj-1").Return(nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "admin-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "admin-1", Role: domain.RoleAdmin,
	}, nil)

	projectUC := usecase.NewProjectUsecase(projectRepo, orgRepo, &noopAuditLogRepoHTTP{}, nil, zerolog.Nop())
	projectHandler := deliveryhttp.NewProjectHandler(projectUC)

	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(deliveryhttp.AuthMiddleware(jwtMgr))
		r.Delete("/api/v1/projects/{id}", projectHandler.Delete)
	})

	// Member gets 403 Forbidden
	reqMember := httptest.NewRequest(http.MethodDelete, "/api/v1/projects/proj-1", nil)
	reqMember.AddCookie(authCookieFor(t, jwtMgr, "member-1"))
	recMember := httptest.NewRecorder()
	r.ServeHTTP(recMember, reqMember)
	assert.Equal(t, http.StatusForbidden, recMember.Code)
	projectRepo.AssertNotCalled(t, "Delete", mock.Anything, mock.Anything)

	// Admin gets 204 No Content
	reqAdmin := httptest.NewRequest(http.MethodDelete, "/api/v1/projects/proj-1", nil)
	reqAdmin.AddCookie(authCookieFor(t, jwtMgr, "admin-1"))
	recAdmin := httptest.NewRecorder()
	r.ServeHTTP(recAdmin, reqAdmin)
	assert.Equal(t, http.StatusNoContent, recAdmin.Code)
	projectRepo.AssertCalled(t, "Delete", mock.Anything, "proj-1")
}
