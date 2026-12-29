package http_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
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
)

type mockPasswordResetRepoHTTP struct{ mock.Mock }

func (m *mockPasswordResetRepoHTTP) Create(ctx context.Context, token *domain.PasswordResetToken) error {
	args := m.Called(ctx, token)
	token.ID = "prt-1"
	return args.Error(0)
}
func (m *mockPasswordResetRepoHTTP) FindByTokenHash(ctx context.Context, tokenHash string) (*domain.PasswordResetToken, error) {
	args := m.Called(ctx, tokenHash)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.PasswordResetToken), args.Error(1)
}
func (m *mockPasswordResetRepoHTTP) ConsumeAndUpdatePassword(ctx context.Context, tokenID, userID, newPasswordHash string) error {
	return m.Called(ctx, tokenID, userID, newPasswordHash).Error(0)
}

type mockRefreshTokenRepoHTTP struct{ mock.Mock }

func (m *mockRefreshTokenRepoHTTP) Create(ctx context.Context, token *domain.RefreshToken) error {
	return m.Called(ctx, token).Error(0)
}
func (m *mockRefreshTokenRepoHTTP) FindByTokenHash(ctx context.Context, tokenHash string) (*domain.RefreshToken, error) {
	args := m.Called(ctx, tokenHash)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.RefreshToken), args.Error(1)
}
func (m *mockRefreshTokenRepoHTTP) Revoke(ctx context.Context, id string) error {
	return m.Called(ctx, id).Error(0)
}
func (m *mockRefreshTokenRepoHTTP) RevokeAllByUserID(ctx context.Context, userID string) error {
	return m.Called(ctx, userID).Error(0)
}

type mockIssueRepoHTTP struct{ mock.Mock }

func (m *mockIssueRepoHTTP) Upsert(ctx context.Context, projectID, fingerprint, title, level string, occurredAt time.Time) (*domain.Issue, bool, error) {
	return nil, false, nil
}
func (m *mockIssueRepoHTTP) List(ctx context.Context, filter domain.IssueFilter) (*domain.IssueListResult, error) {
	return nil, nil
}
func (m *mockIssueRepoHTTP) GetByID(ctx context.Context, id string) (*domain.Issue, error) {
	args := m.Called(ctx, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.Issue), args.Error(1)
}
func (m *mockIssueRepoHTTP) UpdateStatus(ctx context.Context, id, status string) (*domain.Issue, error) {
	args := m.Called(ctx, id, status)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.Issue), args.Error(1)
}

type mockBroadcasterHTTP struct{ mock.Mock }

func (m *mockBroadcasterHTTP) Publish(ctx context.Context, projectID, eventType string, data interface{}) error {
	return m.Called(ctx, projectID, eventType, data).Error(0)
}

type mockCacheInvalidatorHTTP struct{ mock.Mock }

func (m *mockCacheInvalidatorHTTP) InvalidateAPIKeyCache(ctx context.Context, apiKeyHash string) error {
	return m.Called(ctx, apiKeyHash).Error(0)
}

func TestAuthHandler_BootstrapStatus_AndAutoLock(t *testing.T) {
	userRepo := new(mockUserRepoHTTP)
	orgRepo := new(mockOrgRepoHTTP)
	jwtMgr := jwt.NewManager("test-secret-key-32-chars-minimum", time.Hour)

	authUC := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:          userRepo,
		OrgCreator:        orgRepo,
		JWTManager:        jwtMgr,
		AllowPublicSignup: false,
		Logger:            zerolog.Nop(),
	})
	handler := deliveryhttp.NewAuthHandler(authUC, false)

	r := chi.NewRouter()
	r.Get("/api/v1/auth/bootstrap-status", handler.BootstrapStatus)
	r.Post("/api/v1/auth/register", handler.Register)

	// 0 users -> needs_setup=true
	userRepo.On("Count", mock.Anything).Return(0, nil).Once()
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/auth/bootstrap-status", nil))
	require.Equal(t, http.StatusOK, rec.Code)
	var statusResp map[string]bool
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &statusResp))
	assert.True(t, statusResp["needs_setup"])
	assert.False(t, statusResp["allow_public_signup"])

	// First registration succeeds when count == 0
	userRepo.On("Count", mock.Anything).Return(0, nil).Once()
	userRepo.On("FindByEmail", mock.Anything, "owner@company.id").Return(nil, domain.ErrUserNotFound).Once()
	userRepo.On("Create", mock.Anything, mock.AnythingOfType("*domain.User")).Return(nil).Once()
	orgRepo.On("CreateWithOwner", mock.Anything, mock.AnythingOfType("*domain.Organization"), "user-new").Return(nil).Once()

	recReg1 := httptest.NewRecorder()
	r.ServeHTTP(recReg1, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register",
		bytes.NewBufferString(`{"email":"owner@company.id","password":"StrongPassword123!"}`)))
	require.Equal(t, http.StatusCreated, recReg1.Code)
	assert.Contains(t, recReg1.Body.String(), `"role":"owner"`)

	// Second uninvited registration -> 403 SIGNUP_DISABLED
	userRepo.On("Count", mock.Anything).Return(1, nil).Once()
	recReg2 := httptest.NewRecorder()
	r.ServeHTTP(recReg2, httptest.NewRequest(http.MethodPost, "/api/v1/auth/register",
		bytes.NewBufferString(`{"email":"stranger@company.id","password":"StrongPassword123!"}`)))
	assert.Equal(t, http.StatusForbidden, recReg2.Code)
	assert.Contains(t, recReg2.Body.String(), "SIGNUP_DISABLED")
}

func TestAuthHandler_ForgotAndResetPassword(t *testing.T) {
	userRepo := new(mockUserRepoHTTP)
	resetRepo := new(mockPasswordResetRepoHTTP)
	refreshRepo := new(mockRefreshTokenRepoHTTP)
	jwtMgr := jwt.NewManager("test-secret-key-32-chars-minimum", time.Hour)

	authUC := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:          userRepo,
		PasswordResetRepo: resetRepo,
		RefreshTokenRepo:  refreshRepo,
		JWTManager:        jwtMgr,
		FrontendURL:       "https://app.sentinelix.id",
		Logger:            zerolog.Nop(),
	})
	handler := deliveryhttp.NewAuthHandler(authUC, false)

	r := chi.NewRouter()
	r.Post("/api/v1/auth/forgot-password", handler.ForgotPassword)
	r.Post("/api/v1/auth/reset-password", handler.ResetPassword)

	// Unknown email still returns generic 200 OK
	userRepo.On("FindByEmail", mock.Anything, "unknown@company.id").Return(nil, domain.ErrUserNotFound).Once()
	recForgot := httptest.NewRecorder()
	r.ServeHTTP(recForgot, httptest.NewRequest(http.MethodPost, "/api/v1/auth/forgot-password",
		bytes.NewBufferString(`{"email":"unknown@company.id"}`)))
	assert.Equal(t, http.StatusOK, recForgot.Code)
	assert.Contains(t, recForgot.Body.String(), "If an account with that email exists")

	// Valid reset password succeeds and clears cookies
	rawToken := strings.Repeat("a", 64)
	sum := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(sum[:])

	resetRepo.On("FindByTokenHash", mock.Anything, tokenHash).Return(&domain.PasswordResetToken{
		ID:        "prt-1",
		UserID:    "user-1",
		TokenHash: tokenHash,
		ExpiresAt: time.Now().UTC().Add(20 * time.Minute),
	}, nil).Once()
	resetRepo.On("ConsumeAndUpdatePassword", mock.Anything, "prt-1", "user-1", mock.AnythingOfType("string")).Return(nil).Once()
	refreshRepo.On("RevokeAllByUserID", mock.Anything, "user-1").Return(nil).Once()

	recReset := httptest.NewRecorder()
	r.ServeHTTP(recReset, httptest.NewRequest(http.MethodPost, "/api/v1/auth/reset-password",
		bytes.NewBufferString(`{"token":"`+rawToken+`","password":"NewStrongPassword123!"}`)))
	assert.Equal(t, http.StatusOK, recReset.Code)
	assert.NotEmpty(t, recReset.Result().Cookies(), "reset password should clear auth cookies")

	// Invalid token returns 400 INVALID_RESET_TOKEN
	badHash := sha256.Sum256([]byte("bad-token"))
	resetRepo.On("FindByTokenHash", mock.Anything, hex.EncodeToString(badHash[:])).Return(nil, domain.ErrPasswordResetTokenInvalid).Once()
	recBad := httptest.NewRecorder()
	r.ServeHTTP(recBad, httptest.NewRequest(http.MethodPost, "/api/v1/auth/reset-password",
		bytes.NewBufferString(`{"token":"bad-token","password":"NewStrongPassword123!"}`)))
	assert.Equal(t, http.StatusBadRequest, recBad.Code)
	assert.Contains(t, recBad.Body.String(), "INVALID_RESET_TOKEN")
}

func TestProjectHandler_RotateKey_RBAC(t *testing.T) {
	projectRepo := new(mockProjectRepoHTTP)
	orgRepo := new(mockOrgRepoHTTP)
	cacheInv := new(mockCacheInvalidatorHTTP)
	jwtMgr := jwt.NewManager("test-secret-key-32-chars-minimum", time.Hour)

	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID:             "proj-1",
		OrganizationID: "org-1",
		Name:           "Payments API",
		Slug:           "payments-api-123456",
		APIKeyHash:     "old-hash-1",
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "admin-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "admin-1", Role: domain.RoleAdmin,
	}, nil)
	projectRepo.On("UpdateAPIKey", mock.Anything, "proj-1", mock.AnythingOfType("string"), mock.AnythingOfType("string")).Return(nil)
	cacheInv.On("InvalidateAPIKeyCache", mock.Anything, "old-hash-1").Return(nil)

	projectUC := usecase.NewProjectUsecase(projectRepo, orgRepo, &noopAuditLogRepoHTTP{}, cacheInv, zerolog.Nop())
	handler := deliveryhttp.NewProjectHandler(projectUC)

	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(deliveryhttp.AuthMiddleware(jwtMgr))
		r.Post("/api/v1/projects/{id}/rotate-key", handler.RotateKey)
	})

	// Member -> 403
	reqMember := httptest.NewRequest(http.MethodPost, "/api/v1/projects/proj-1/rotate-key", nil)
	reqMember.AddCookie(authCookieFor(t, jwtMgr, "member-1"))
	recMember := httptest.NewRecorder()
	r.ServeHTTP(recMember, reqMember)
	assert.Equal(t, http.StatusForbidden, recMember.Code)

	// Admin -> 200 with new API key
	reqAdmin := httptest.NewRequest(http.MethodPost, "/api/v1/projects/proj-1/rotate-key", nil)
	reqAdmin.AddCookie(authCookieFor(t, jwtMgr, "admin-1"))
	recAdmin := httptest.NewRecorder()
	r.ServeHTTP(recAdmin, reqAdmin)
	require.Equal(t, http.StatusOK, recAdmin.Code)
	var body map[string]string
	require.NoError(t, json.Unmarshal(recAdmin.Body.Bytes(), &body))
	assert.True(t, strings.HasPrefix(body["api_key"], usecase.APIKeyPrefix))
	assert.Equal(t, body["api_key"][:14], body["api_key_prefix"])
	cacheInv.AssertExpectations(t)
}

func TestIssueHandler_UpdateStatus_MemberAllowed_InvalidStatus400(t *testing.T) {
	issueRepo := new(mockIssueRepoHTTP)
	projectRepo := new(mockProjectRepoHTTP)
	orgRepo := new(mockOrgRepoHTTP)
	broadcaster := new(mockBroadcasterHTTP)
	jwtMgr := jwt.NewManager("test-secret-key-32-chars-minimum", time.Hour)

	now := time.Now().UTC()
	issueRepo.On("GetByID", mock.Anything, "issue-1").Return(&domain.Issue{
		ID: "issue-1", ProjectID: "proj-1", Title: "Nil pointer", Level: "error",
		Status: domain.IssueStatusUnresolved, Count: 3, FirstSeen: now, LastSeen: now,
	}, nil)
	projectRepo.On("GetByID", mock.Anything, "proj-1").Return(&domain.Project{
		ID: "proj-1", OrganizationID: "org-1",
	}, nil)
	orgRepo.On("GetMember", mock.Anything, "org-1", "member-1").Return(&domain.OrganizationMember{
		OrganizationID: "org-1", UserID: "member-1", Role: domain.RoleMember,
	}, nil)
	issueRepo.On("UpdateStatus", mock.Anything, "issue-1", domain.IssueStatusResolved).Return(&domain.Issue{
		ID: "issue-1", ProjectID: "proj-1", Title: "Nil pointer", Level: "error",
		Status: domain.IssueStatusResolved, Count: 3, FirstSeen: now, LastSeen: now,
	}, nil)
	broadcaster.On("Publish", mock.Anything, "proj-1", "issue.updated", mock.Anything).Return(nil)

	issueUC := usecase.NewIssueUsecase(issueRepo, projectRepo, nil, orgRepo, &noopAuditLogRepoHTTP{}, broadcaster, zerolog.Nop())
	handler := deliveryhttp.NewIssueHandler(issueUC)

	r := chi.NewRouter()
	r.Group(func(r chi.Router) {
		r.Use(deliveryhttp.AuthMiddleware(jwtMgr))
		r.Patch("/api/v1/issues/{id}", handler.UpdateStatus)
	})

	// Valid status transition -> 200
	reqOK := httptest.NewRequest(http.MethodPatch, "/api/v1/issues/issue-1", bytes.NewBufferString(`{"status":"resolved"}`))
	reqOK.AddCookie(authCookieFor(t, jwtMgr, "member-1"))
	recOK := httptest.NewRecorder()
	r.ServeHTTP(recOK, reqOK)
	require.Equal(t, http.StatusOK, recOK.Code)
	assert.Contains(t, recOK.Body.String(), `"status":"resolved"`)
	broadcaster.AssertExpectations(t)

	// Invalid status -> 400
	reqBad := httptest.NewRequest(http.MethodPatch, "/api/v1/issues/issue-1", bytes.NewBufferString(`{"status":"archived"}`))
	reqBad.AddCookie(authCookieFor(t, jwtMgr, "member-1"))
	recBad := httptest.NewRecorder()
	r.ServeHTTP(recBad, reqBad)
	assert.Equal(t, http.StatusBadRequest, recBad.Code)
	assert.Contains(t, recBad.Body.String(), "INVALID_STATUS")
}
