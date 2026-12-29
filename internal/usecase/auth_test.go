package usecase_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/MohdFarhanS/sentinelix-backend/internal/domain"
	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/jwt"
)

// mockUserReporsitory adalah implemenatasi palsu dari domain.UserRepository,
// datanya cuma disimpan di map (memory), bukan Postgres benaran.
type mockUserReporsitory struct {
	users   map[string]*domain.User // key = email
	counter int
}

func newMockUserRepository() *mockUserReporsitory {
	return &mockUserReporsitory{users: make(map[string]*domain.User)}
}

func (m *mockUserReporsitory) Create(ctx context.Context, user *domain.User) error {
	m.counter++
	if m.counter == 1 {
		user.ID = "mock-id-123"
	} else {
		user.ID = fmt.Sprintf("mock-id-%d", m.counter)
	}
	m.users[user.Email] = user
	return nil
}

func (m *mockUserReporsitory) FindByEmail(ctx context.Context, email string) (*domain.User, error) {
	user, ok := m.users[email]
	if !ok {
		return nil, domain.ErrUserNotFound
	}
	return user, nil
}

func (m *mockUserReporsitory) FindByID(ctx context.Context, id string) (*domain.User, error) {
	for _, user := range m.users {
		if user.ID == id {
			return user, nil
		}
	}
	return nil, domain.ErrUserNotFound
}

func (m *mockUserReporsitory) Count(ctx context.Context) (int, error) {
	return len(m.users), nil
}

// mockRateLimiter TIDAK dideklarasikan di file ini — sudah ada di
// ingest_event_test.go (package usecase_test yang sama, embed mock.Mock).

// mockRefreshTokenRepo — implementasi palsu domain.RefreshTokenRepository.
type mockRefreshTokenRepo struct{ mock.Mock }

func (m *mockRefreshTokenRepo) Create(ctx context.Context, token *domain.RefreshToken) error {
	args := m.Called(ctx, token)
	return args.Error(0)
}

func (m *mockRefreshTokenRepo) FindByTokenHash(ctx context.Context, tokenHash string) (*domain.RefreshToken, error) {
	args := m.Called(ctx, tokenHash)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.RefreshToken), args.Error(1)
}

func (m *mockRefreshTokenRepo) Revoke(ctx context.Context, id string) error {
	args := m.Called(ctx, id)
	return args.Error(0)
}

func (m *mockRefreshTokenRepo) RevokeAllByUserID(ctx context.Context, userID string) error {
	args := m.Called(ctx, userID)
	return args.Error(0)
}

type mockPasswordResetRepo struct{ mock.Mock }

func (m *mockPasswordResetRepo) Create(ctx context.Context, token *domain.PasswordResetToken) error {
	args := m.Called(ctx, token)
	token.ID = "prt-1"
	token.CreatedAt = time.Now().UTC()
	return args.Error(0)
}

func (m *mockPasswordResetRepo) FindByTokenHash(ctx context.Context, tokenHash string) (*domain.PasswordResetToken, error) {
	args := m.Called(ctx, tokenHash)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*domain.PasswordResetToken), args.Error(1)
}

func (m *mockPasswordResetRepo) ConsumeAndUpdatePassword(ctx context.Context, tokenID, userID, newPasswordHash string) error {
	args := m.Called(ctx, tokenID, userID, newPasswordHash)
	return args.Error(0)
}

type mockInviteAcceptor struct{ mock.Mock }

func (m *mockInviteAcceptor) AcceptInvitation(ctx context.Context, in usecase.AcceptInvitationInput) (*usecase.AcceptInvitationOutput, error) {
	args := m.Called(ctx, in)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}
	return args.Get(0).(*usecase.AcceptInvitationOutput), args.Error(1)
}

type mockEmailSender struct{ mock.Mock }

func (m *mockEmailSender) SendEmail(ctx context.Context, to, subject, htmlBody string) error {
	args := m.Called(ctx, to, subject, htmlBody)
	return args.Error(0)
}

func setupAuthUsecase(ipAllow, emailAllow bool) (*usecase.AuthUsecase, *mockRateLimiter, *mockRateLimiter, *mockRefreshTokenRepo) {
	return setupAuthUsecaseWithSignup(ipAllow, emailAllow, true)
}

func setupAuthUsecaseWithSignup(ipAllow, emailAllow, allowPublicSignup bool) (*usecase.AuthUsecase, *mockRateLimiter, *mockRateLimiter, *mockRefreshTokenRepo) {
	repo := newMockUserRepository()
	jwtManager := jwt.NewManager("test-secret", time.Hour)

	ipLimiter := new(mockRateLimiter)
	ipLimiter.On("Allow", mock.Anything, mock.Anything).Return(ipAllow, nil)

	emailLimiter := new(mockRateLimiter)
	emailLimiter.On("Allow", mock.Anything, mock.Anything).Return(emailAllow, nil)

	refreshTokenRepo := new(mockRefreshTokenRepo)
	refreshTokenRepo.On("Create", mock.Anything, mock.Anything).Return(nil)

	orgRepo := new(mockOrganizationRepo)
	orgRepo.On("CreateWithOwner", mock.Anything, mock.AnythingOfType("*domain.Organization"), mock.Anything).Return(nil)

	uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:          repo,
		RefreshTokenRepo:  refreshTokenRepo,
		OrgCreator:        orgRepo,
		JWTManager:        jwtManager,
		IPLimiter:         ipLimiter,
		EmailLimiter:      emailLimiter,
		AllowPublicSignup: allowPublicSignup,
		FrontendURL:       "https://app.sentinelix.test",
		Logger:            zerolog.Nop(),
	})
	return uc, ipLimiter, emailLimiter, refreshTokenRepo
}

// validPassword: penuhi semua rule complexity klasik (min 8, upper, lower, digit, special).
const validPassword = "Secret123!"

func TestRegister_Success(t *testing.T) {
	uc, _, _, _ := setupAuthUsecase(true, true)

	out, err := uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "test@sentinelix.com",
		Password: validPassword,
	})

	require.NoError(t, err)
	assert.Equal(t, "test@sentinelix.com", out.Email)
	assert.NotEmpty(t, out.ID)
	assert.Equal(t, domain.RoleOwner, out.Role)
}

func TestRegister_EmailAlreadyExist(t *testing.T) {
	uc, _, _, _ := setupAuthUsecase(true, true)

	_, err := uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "test@sentinelix.com",
		Password: validPassword,
	})
	require.NoError(t, err)

	_, err = uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "test@sentinelix.com",
		Password: "Different456!",
	})

	assert.ErrorIs(t, err, domain.ErrEmailAlreadyExist)
}

func TestRegister_WeakPassword(t *testing.T) {
	uc, _, _, _ := setupAuthUsecase(true, true)

	_, err := uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "test@sentinelix.com",
		Password: "weak",
	})

	require.Error(t, err)
	var pwErr *domain.PasswordValidationError
	assert.ErrorAs(t, err, &pwErr)
}

func TestRegister_FirstAdminBootstrapAndAutoLock(t *testing.T) {
	uc, _, _, _ := setupAuthUsecaseWithSignup(true, true, false)

	// Before first user -> needs_setup=true
	status, err := uc.BootstrapStatus(context.Background())
	require.NoError(t, err)
	assert.True(t, status.NeedsSetup)
	assert.False(t, status.AllowPublicSignup)

	// First user succeeds even when ALLOW_PUBLIC_SIGNUP=false
	first, err := uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "owner@sentinelix.com",
		Password: validPassword,
	})
	require.NoError(t, err)
	assert.Equal(t, "owner@sentinelix.com", first.Email)
	assert.Equal(t, domain.RoleOwner, first.Role)

	// After first user -> needs_setup=false
	status, err = uc.BootstrapStatus(context.Background())
	require.NoError(t, err)
	assert.False(t, status.NeedsSetup)

	// Second uninvited signup is blocked with ErrPublicSignupDisabled (even for existing email)
	_, err = uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "stranger@sentinelix.com",
		Password: validPassword,
	})
	assert.ErrorIs(t, err, domain.ErrPublicSignupDisabled)

	_, err = uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "owner@sentinelix.com",
		Password: validPassword,
	})
	assert.ErrorIs(t, err, domain.ErrPublicSignupDisabled)
}

func TestRegister_WithInviteToken_BypassesPublicSignupLock(t *testing.T) {
	repo := newMockUserRepository()
	require.NoError(t, repo.Create(context.Background(), &domain.User{Email: "owner@sentinelix.com"}))

	inviteAcceptor := new(mockInviteAcceptor)
	inviteAcceptor.On("AcceptInvitation", mock.Anything, usecase.AcceptInvitationInput{
		Token:         "valid-invite-token",
		ExpectedEmail: "dev@sentinelix.com",
		Password:      validPassword,
		IP:            "203.0.113.10",
	}).Return(&usecase.AcceptInvitationOutput{
		OrganizationID: "org-1",
		UserID:         "user-2",
		Email:          "dev@sentinelix.com",
		Role:           domain.RoleMember,
	}, nil)

	uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:          repo,
		InviteAcceptor:    inviteAcceptor,
		AllowPublicSignup: false,
		Logger:            zerolog.Nop(),
	})

	out, err := uc.Register(context.Background(), usecase.RegisterInput{
		Email:       "dev@sentinelix.com",
		Password:    validPassword,
		InviteToken: "valid-invite-token",
		IP:          "203.0.113.10",
	})
	require.NoError(t, err)
	assert.Equal(t, "user-2", out.ID)
	assert.Equal(t, "org-1", out.OrganizationID)
	assert.Equal(t, domain.RoleMember, out.Role)
	inviteAcceptor.AssertExpectations(t)
}

func TestBootstrapInitialAdmin(t *testing.T) {
	t.Run("creates first admin when database is empty and skips on second run", func(t *testing.T) {
		uc, _, _, _ := setupAuthUsecaseWithSignup(true, true, false)

		created, err := uc.BootstrapInitialAdmin(context.Background(), "admin@sentinelix.com", validPassword)
		require.NoError(t, err)
		assert.True(t, created)

		createdAgain, err := uc.BootstrapInitialAdmin(context.Background(), "other@sentinelix.com", validPassword)
		require.NoError(t, err)
		assert.False(t, createdAgain)

		status, err := uc.BootstrapStatus(context.Background())
		require.NoError(t, err)
		assert.False(t, status.NeedsSetup)
	})

	t.Run("no-op when both env vars empty", func(t *testing.T) {
		uc, _, _, _ := setupAuthUsecaseWithSignup(true, true, false)

		created, err := uc.BootstrapInitialAdmin(context.Background(), "", "")
		require.NoError(t, err)
		assert.False(t, created)
	})

	t.Run("errors when only one env var set", func(t *testing.T) {
		uc, _, _, _ := setupAuthUsecaseWithSignup(true, true, false)

		created, err := uc.BootstrapInitialAdmin(context.Background(), "admin@sentinelix.com", "")
		require.Error(t, err)
		assert.False(t, created)
	})
}

func TestLogin_Success(t *testing.T) {
	uc, _, _, refreshTokenRepo := setupAuthUsecase(true, true)

	_, err := uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "test@sentinelix.com",
		Password: validPassword,
	})
	require.NoError(t, err)

	out, err := uc.Login(context.Background(), usecase.LoginInput{
		Email:    "test@sentinelix.com",
		Password: validPassword,
		IP:       "127.0.0.1",
	})

	require.NoError(t, err)
	assert.NotEmpty(t, out.AccessToken)
	assert.Equal(t, int64(3600), out.ExpiresIn)
	assert.NotEmpty(t, out.RefreshToken)
	assert.Equal(t, int64(usecase.RefreshTokenTTL.Seconds()), out.RefreshExpiresIn)
	refreshTokenRepo.AssertCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestLogin_WrongPassword(t *testing.T) {
	uc, _, _, _ := setupAuthUsecase(true, true)

	_, err := uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "test@sentinelix.com",
		Password: validPassword,
	})
	require.NoError(t, err)

	_, err = uc.Login(context.Background(), usecase.LoginInput{
		Email:    "test@sentinelix.com",
		Password: "wrongpassword",
		IP:       "127.0.0.1",
	})

	assert.ErrorIs(t, err, domain.ErrInvalidCredential)
}

func TestLogin_EmailNotFound(t *testing.T) {
	uc, _, _, _ := setupAuthUsecase(true, true)

	_, err := uc.Login(context.Background(), usecase.LoginInput{
		Email:    "notexist@sentinelix.com",
		Password: "secret123",
		IP:       "127.0.0.1",
	})

	assert.ErrorIs(t, err, domain.ErrInvalidCredential)
}

func TestLogin_RateLimitedByIP(t *testing.T) {
	uc, _, _, refreshTokenRepo := setupAuthUsecase(false, true)

	_, err := uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "test@sentinelix.com",
		Password: validPassword,
	})
	require.NoError(t, err)

	_, err = uc.Login(context.Background(), usecase.LoginInput{
		Email:    "test@sentinelix.com",
		Password: validPassword,
		IP:       "1.2.3.4",
	})

	assert.ErrorIs(t, err, usecase.ErrRateLimited)
	refreshTokenRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestLogin_RateLimitedByEmail(t *testing.T) {
	uc, _, _, refreshTokenRepo := setupAuthUsecase(true, false)

	_, err := uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "test@sentinelix.com",
		Password: validPassword,
	})
	require.NoError(t, err)

	_, err = uc.Login(context.Background(), usecase.LoginInput{
		Email:    "test@sentinelix.com",
		Password: validPassword,
		IP:       "1.2.3.4",
	})

	assert.ErrorIs(t, err, usecase.ErrRateLimited)
	refreshTokenRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestLogin_EmailNormalization(t *testing.T) {
	uc, _, emailLimiter, _ := setupAuthUsecase(true, true)

	_, err := uc.Register(context.Background(), usecase.RegisterInput{
		Email:    "test@sentinelix.com",
		Password: validPassword,
	})
	require.NoError(t, err)

	_, err = uc.Login(context.Background(), usecase.LoginInput{
		Email:    "  Test@SentinelIX.com  ",
		Password: validPassword,
		IP:       "1.2.3.4",
	})

	require.NoError(t, err)
	emailLimiter.AssertCalled(t, "Allow", mock.Anything, "test@sentinelix.com")
}

func TestLogin_RateLimiterError(t *testing.T) {
	repo := newMockUserRepository()
	jwtManager := jwt.NewManager("test-secret", time.Hour)

	ipLimiter := new(mockRateLimiter)
	ipLimiter.On("Allow", mock.Anything, mock.Anything).Return(false, errors.New("redis connection refused"))
	emailLimiter := new(mockRateLimiter)
	emailLimiter.On("Allow", mock.Anything, mock.Anything).Return(true, nil)
	refreshTokenRepo := new(mockRefreshTokenRepo)

	uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:         repo,
		RefreshTokenRepo: refreshTokenRepo,
		JWTManager:       jwtManager,
		IPLimiter:        ipLimiter,
		EmailLimiter:     emailLimiter,
	})

	_, err := uc.Login(context.Background(), usecase.LoginInput{
		Email:    "test@sentinelix.com",
		Password: validPassword,
		IP:       "1.2.3.4",
	})

	require.Error(t, err)
	assert.NotErrorIs(t, err, domain.ErrInvalidCredential)
	assert.NotErrorIs(t, err, usecase.ErrRateLimited)
	emailLimiter.AssertNotCalled(t, "Allow", mock.Anything, mock.Anything)
	refreshTokenRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestRefresh_Success(t *testing.T) {
	repo := newMockUserRepository()
	jwtManager := jwt.NewManager("test-secret", time.Hour)
	refreshTokenRepo := new(mockRefreshTokenRepo)

	existing := &domain.RefreshToken{
		ID:        "rt-1",
		UserID:    "user-1",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
		RevokedAt: nil,
	}
	refreshTokenRepo.On("FindByTokenHash", mock.Anything, mock.Anything).Return(existing, nil)
	refreshTokenRepo.On("Revoke", mock.Anything, "rt-1").Return(nil)
	refreshTokenRepo.On("Create", mock.Anything, mock.Anything).Return(nil)

	uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:         repo,
		RefreshTokenRepo: refreshTokenRepo,
		JWTManager:       jwtManager,
	})

	out, err := uc.Refresh(context.Background(), "some-raw-refresh-token")

	require.NoError(t, err)
	assert.NotEmpty(t, out.AccessToken)
	assert.NotEmpty(t, out.RefreshToken)
	refreshTokenRepo.AssertCalled(t, "Revoke", mock.Anything, "rt-1")
	refreshTokenRepo.AssertCalled(t, "Create", mock.Anything, mock.Anything)
}

func TestRefresh_TokenNotFound(t *testing.T) {
	repo := newMockUserRepository()
	jwtManager := jwt.NewManager("test-secret", time.Hour)
	refreshTokenRepo := new(mockRefreshTokenRepo)

	refreshTokenRepo.On("FindByTokenHash", mock.Anything, mock.Anything).
		Return(nil, domain.ErrRefreshTokenNotFound)

	uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:         repo,
		RefreshTokenRepo: refreshTokenRepo,
		JWTManager:       jwtManager,
	})

	_, err := uc.Refresh(context.Background(), "nonexistent-token")

	assert.ErrorIs(t, err, domain.ErrRefreshTokenNotFound)
}

func TestRefresh_TokenExpired(t *testing.T) {
	repo := newMockUserRepository()
	jwtManager := jwt.NewManager("test-secret", time.Hour)
	refreshTokenRepo := new(mockRefreshTokenRepo)

	expired := &domain.RefreshToken{
		ID:        "rt-1",
		UserID:    "user-1",
		ExpiresAt: time.Now().UTC().Add(-time.Hour),
		RevokedAt: nil,
	}
	refreshTokenRepo.On("FindByTokenHash", mock.Anything, mock.Anything).Return(expired, nil)

	uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:         repo,
		RefreshTokenRepo: refreshTokenRepo,
		JWTManager:       jwtManager,
	})

	_, err := uc.Refresh(context.Background(), "expired-token")

	assert.ErrorIs(t, err, domain.ErrRefreshTokenExpired)
	refreshTokenRepo.AssertNotCalled(t, "Revoke", mock.Anything, mock.Anything)
}

func TestRefresh_ReuseDetection_RevokesAllSessions(t *testing.T) {
	repo := newMockUserRepository()
	jwtManager := jwt.NewManager("test-secret", time.Hour)
	refreshTokenRepo := new(mockRefreshTokenRepo)

	revokedAt := time.Now().UTC().Add(-time.Minute)
	alreadyRevoked := &domain.RefreshToken{
		ID:        "rt-1",
		UserID:    "user-1",
		ExpiresAt: time.Now().UTC().Add(time.Hour),
		RevokedAt: &revokedAt,
	}
	refreshTokenRepo.On("FindByTokenHash", mock.Anything, mock.Anything).Return(alreadyRevoked, nil)
	refreshTokenRepo.On("RevokeAllByUserID", mock.Anything, "user-1").Return(nil)

	uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:         repo,
		RefreshTokenRepo: refreshTokenRepo,
		JWTManager:       jwtManager,
	})

	_, err := uc.Refresh(context.Background(), "stolen-token")

	assert.ErrorIs(t, err, domain.ErrRefreshTokenRevoked)
	refreshTokenRepo.AssertCalled(t, "RevokeAllByUserID", mock.Anything, "user-1")
}

func TestLogout_Success(t *testing.T) {
	repo := newMockUserRepository()
	jwtManager := jwt.NewManager("test-secret", time.Hour)
	refreshTokenRepo := new(mockRefreshTokenRepo)

	existing := &domain.RefreshToken{ID: "rt-1", UserID: "user-1"}
	refreshTokenRepo.On("FindByTokenHash", mock.Anything, mock.Anything).Return(existing, nil)
	refreshTokenRepo.On("Revoke", mock.Anything, "rt-1").Return(nil)

	uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:         repo,
		RefreshTokenRepo: refreshTokenRepo,
		JWTManager:       jwtManager,
	})

	err := uc.Logout(context.Background(), "some-token")

	require.NoError(t, err)
	refreshTokenRepo.AssertCalled(t, "Revoke", mock.Anything, "rt-1")
}

func TestLogout_TokenNotFound_StillSucceeds(t *testing.T) {
	repo := newMockUserRepository()
	jwtManager := jwt.NewManager("test-secret", time.Hour)
	refreshTokenRepo := new(mockRefreshTokenRepo)

	refreshTokenRepo.On("FindByTokenHash", mock.Anything, mock.Anything).
		Return(nil, domain.ErrRefreshTokenNotFound)

	uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:         repo,
		RefreshTokenRepo: refreshTokenRepo,
		JWTManager:       jwtManager,
	})

	err := uc.Logout(context.Background(), "already-gone-token")

	assert.NoError(t, err)
	refreshTokenRepo.AssertNotCalled(t, "Revoke", mock.Anything, mock.Anything)
}

func TestLogout_EmptyToken_NoRepoCall(t *testing.T) {
	repo := newMockUserRepository()
	jwtManager := jwt.NewManager("test-secret", time.Hour)
	refreshTokenRepo := new(mockRefreshTokenRepo)

	uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
		UserRepo:         repo,
		RefreshTokenRepo: refreshTokenRepo,
		JWTManager:       jwtManager,
	})

	err := uc.Logout(context.Background(), "")

	assert.NoError(t, err)
	refreshTokenRepo.AssertNotCalled(t, "FindByTokenHash", mock.Anything, mock.Anything)
}

func TestForgotPassword_SuccessAndAntiEnumeration(t *testing.T) {
	t.Run("known user creates 30m hashed token and sends reset link", func(t *testing.T) {
		repo := newMockUserRepository()
		require.NoError(t, repo.Create(context.Background(), &domain.User{
			Email:        "owner@sentinelix.com",
			PasswordHash: "hashed",
		}))

		resetRepo := new(mockPasswordResetRepo)
		var storedHash string
		resetRepo.On("Create", mock.Anything, mock.MatchedBy(func(tok *domain.PasswordResetToken) bool {
			storedHash = tok.TokenHash
			ttl := time.Until(tok.ExpiresAt)
			return tok.UserID == "mock-id-123" && len(tok.TokenHash) == 64 && ttl > 29*time.Minute && ttl <= 31*time.Minute
		})).Return(nil)

		auditRepo := new(mockAuditLogRepo)
		auditRepo.On("Create", mock.Anything, mock.MatchedBy(func(log *domain.AuditLog) bool {
			if log.Action != domain.ActionPasswordResetRequested {
				return false
			}
			for _, v := range log.Metadata {
				if s, ok := v.(string); ok && s == storedHash {
					return false
				}
			}
			return true
		})).Return(nil)

		emailSender := new(mockEmailSender)
		emailSender.On("SendEmail", mock.Anything, "owner@sentinelix.com", "[SentinelIX] Reset your password", mock.MatchedBy(func(body string) bool {
			return strings.Contains(body, "https://app.sentinelix.test/reset-password?token=")
		})).Return(nil)

		ipLimiter := new(mockRateLimiter)
		ipLimiter.On("Allow", mock.Anything, "198.51.100.1").Return(true, nil)
		emailLimiter := new(mockRateLimiter)
		emailLimiter.On("Allow", mock.Anything, "owner@sentinelix.com").Return(true, nil)

		uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
			UserRepo:           repo,
			PasswordResetRepo:  resetRepo,
			AuditLogRepo:       auditRepo,
			EmailSender:        emailSender,
			ForgotIPLimiter:    ipLimiter,
			ForgotEmailLimiter: emailLimiter,
			FrontendURL:        "https://app.sentinelix.test",
			Logger:             zerolog.Nop(),
		})

		err := uc.ForgotPassword(context.Background(), usecase.ForgotPasswordInput{
			Email: "  OWNER@sentinelix.com ",
			IP:    "198.51.100.1",
		})
		require.NoError(t, err)
		resetRepo.AssertExpectations(t)
		auditRepo.AssertExpectations(t)
		emailSender.AssertExpectations(t)
	})

	t.Run("unknown email returns nil silently without creating token or sending email", func(t *testing.T) {
		repo := newMockUserRepository()
		resetRepo := new(mockPasswordResetRepo)
		emailSender := new(mockEmailSender)
		ipLimiter := new(mockRateLimiter)
		ipLimiter.On("Allow", mock.Anything, "198.51.100.2").Return(true, nil)
		emailLimiter := new(mockRateLimiter)
		emailLimiter.On("Allow", mock.Anything, "nobody@sentinelix.com").Return(true, nil)

		uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
			UserRepo:           repo,
			PasswordResetRepo:  resetRepo,
			EmailSender:        emailSender,
			ForgotIPLimiter:    ipLimiter,
			ForgotEmailLimiter: emailLimiter,
			Logger:             zerolog.Nop(),
		})

		err := uc.ForgotPassword(context.Background(), usecase.ForgotPasswordInput{
			Email: "nobody@sentinelix.com",
			IP:    "198.51.100.2",
		})
		require.NoError(t, err)
		resetRepo.AssertNotCalled(t, "Create", mock.Anything, mock.Anything)
		emailSender.AssertNotCalled(t, "SendEmail", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("rate limited by IP returns ErrRateLimited", func(t *testing.T) {
		ipLimiter := new(mockRateLimiter)
		ipLimiter.On("Allow", mock.Anything, "198.51.100.9").Return(false, nil)

		uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
			ForgotIPLimiter: ipLimiter,
		})

		err := uc.ForgotPassword(context.Background(), usecase.ForgotPasswordInput{
			Email: "owner@sentinelix.com",
			IP:    "198.51.100.9",
		})
		assert.ErrorIs(t, err, usecase.ErrRateLimited)
	})
}

func TestResetPassword(t *testing.T) {
	rawToken := "abcdef0123456789abcdef0123456789abcdef0123456789abcdef0123456789"
	sum := sha256.Sum256([]byte(rawToken))
	tokenHash := hex.EncodeToString(sum[:])

	t.Run("success updates password, revokes all refresh tokens, and writes audit log", func(t *testing.T) {
		resetRepo := new(mockPasswordResetRepo)
		refreshRepo := new(mockRefreshTokenRepo)
		auditRepo := new(mockAuditLogRepo)
		ipLimiter := new(mockRateLimiter)
		ipLimiter.On("Allow", mock.Anything, "198.51.100.5").Return(true, nil)

		resetRepo.On("FindByTokenHash", mock.Anything, tokenHash).Return(&domain.PasswordResetToken{
			ID:        "prt-1",
			UserID:    "user-1",
			TokenHash: tokenHash,
			ExpiresAt: time.Now().UTC().Add(15 * time.Minute),
		}, nil)
		resetRepo.On("ConsumeAndUpdatePassword", mock.Anything, "prt-1", "user-1", mock.MatchedBy(func(h string) bool {
			return strings.HasPrefix(h, "$2") && h != "NewStrongPass123!"
		})).Return(nil)
		refreshRepo.On("RevokeAllByUserID", mock.Anything, "user-1").Return(nil)
		auditRepo.On("Create", mock.Anything, mock.MatchedBy(func(log *domain.AuditLog) bool {
			return log.Action == domain.ActionPasswordResetCompleted && log.ResourceID == "user-1"
		})).Return(nil)

		uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
			PasswordResetRepo: resetRepo,
			RefreshTokenRepo:  refreshRepo,
			AuditLogRepo:      auditRepo,
			ResetIPLimiter:    ipLimiter,
			Logger:            zerolog.Nop(),
		})

		err := uc.ResetPassword(context.Background(), usecase.ResetPasswordInput{
			Token:    rawToken,
			Password: "NewStrongPass123!",
			IP:       "198.51.100.5",
		})
		require.NoError(t, err)
		resetRepo.AssertExpectations(t)
		refreshRepo.AssertExpectations(t)
		auditRepo.AssertExpectations(t)
	})

	t.Run("weak password rejected before consuming token", func(t *testing.T) {
		resetRepo := new(mockPasswordResetRepo)
		uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
			PasswordResetRepo: resetRepo,
		})

		err := uc.ResetPassword(context.Background(), usecase.ResetPasswordInput{
			Token:    rawToken,
			Password: "weak",
		})
		var pwErr *domain.PasswordValidationError
		assert.ErrorAs(t, err, &pwErr)
		resetRepo.AssertNotCalled(t, "FindByTokenHash", mock.Anything, mock.Anything)
		resetRepo.AssertNotCalled(t, "ConsumeAndUpdatePassword", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("expired token rejected", func(t *testing.T) {
		resetRepo := new(mockPasswordResetRepo)
		resetRepo.On("FindByTokenHash", mock.Anything, tokenHash).Return(&domain.PasswordResetToken{
			ID:        "prt-1",
			UserID:    "user-1",
			TokenHash: tokenHash,
			ExpiresAt: time.Now().UTC().Add(-time.Minute),
		}, nil)

		uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
			PasswordResetRepo: resetRepo,
		})

		err := uc.ResetPassword(context.Background(), usecase.ResetPasswordInput{
			Token:    rawToken,
			Password: "NewStrongPass123!",
		})
		assert.ErrorIs(t, err, domain.ErrPasswordResetTokenExpired)
	})

	t.Run("already used token rejected", func(t *testing.T) {
		resetRepo := new(mockPasswordResetRepo)
		usedAt := time.Now().UTC().Add(-2 * time.Minute)
		resetRepo.On("FindByTokenHash", mock.Anything, tokenHash).Return(&domain.PasswordResetToken{
			ID:        "prt-1",
			UserID:    "user-1",
			TokenHash: tokenHash,
			ExpiresAt: time.Now().UTC().Add(15 * time.Minute),
			UsedAt:    &usedAt,
		}, nil)

		uc := usecase.NewAuthUsecase(usecase.AuthUsecaseConfig{
			PasswordResetRepo: resetRepo,
		})

		err := uc.ResetPassword(context.Background(), usecase.ResetPasswordInput{
			Token:    rawToken,
			Password: "NewStrongPass123!",
		})
		assert.ErrorIs(t, err, domain.ErrPasswordResetTokenUsed)
	})
}
