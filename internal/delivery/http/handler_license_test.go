package http

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/jwt"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/license"
)

type mockLicenseSeatCounter struct{ mock.Mock }

func (m *mockLicenseSeatCounter) Count(ctx context.Context) (int, error) {
	args := m.Called(ctx)
	return args.Int(0), args.Error(1)
}

func TestLicenseHandler_Get_Success(t *testing.T) {
	pub, priv, err := license.GenerateKeyPair()
	require.NoError(t, err)

	issued := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	updatesUntil := time.Date(2027, 12, 28, 0, 0, 0, 0, time.UTC)
	token, err := license.Sign(priv, license.Payload{
		LicenseID:       "lic_http_001",
		Customer:        "PT HTTP Test",
		Tier:            license.TierAgency,
		MaxSeats:        0,
		MaxDeployments:  10,
		WhiteLabel:      true,
		HideAttribution: true,
		IssuedAt:        issued,
		UpdatesUntil:    &updatesUntil,
	})
	require.NoError(t, err)

	verifier, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithBuildDate(issued),
		license.WithClock(func() time.Time { return issued }),
	)
	require.NoError(t, err)

	counter := new(mockLicenseSeatCounter)
	counter.On("Count", mock.Anything).Return(3, nil)

	uc := usecase.NewLicenseUsecase(verifier, token, counter)
	handler := NewLicenseHandler(uc)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/license", nil)
	req = req.WithContext(context.WithValue(req.Context(), userIDContextKey, "user-1"))
	rec := httptest.NewRecorder()

	handler.Get(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	// Ensure raw token is never leaked in HTTP response body.
	assert.NotContains(t, rec.Body.String(), token)

	var body usecase.LicenseStatusOutput
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &body))
	assert.True(t, body.Valid)
	assert.Equal(t, license.StatusActive, body.Status)
	assert.Equal(t, license.TierAgency, body.Tier)
	assert.Equal(t, "lic_http_001", body.LicenseID)
	assert.Equal(t, 3, body.SeatsUsed)
	assert.True(t, body.CanAddSeat)
	assert.True(t, body.Features.WhiteLabel)
	assert.True(t, body.Features.HideAttribution)
	assert.True(t, body.Features.CustomDomain)
}

func TestLicenseHandler_Get_UnauthorizedWithoutContextUser(t *testing.T) {
	verifier, err := license.NewVerifier()
	require.NoError(t, err)
	counter := new(mockLicenseSeatCounter)

	handler := NewLicenseHandler(usecase.NewLicenseUsecase(verifier, "", counter))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/license", nil)
	rec := httptest.NewRecorder()

	handler.Get(rec, req)

	assert.Equal(t, http.StatusUnauthorized, rec.Code)
	counter.AssertNotCalled(t, "Count", mock.Anything)
}

func TestLicenseHandler_Get_InternalErrorOnSeatCountFailure(t *testing.T) {
	verifier, err := license.NewVerifier()
	require.NoError(t, err)

	counter := new(mockLicenseSeatCounter)
	counter.On("Count", mock.Anything).Return(0, errors.New("connection lost"))

	handler := NewLicenseHandler(usecase.NewLicenseUsecase(verifier, "", counter))

	req := httptest.NewRequest(http.MethodGet, "/api/v1/license", nil)
	req = req.WithContext(context.WithValue(req.Context(), userIDContextKey, "user-1"))
	rec := httptest.NewRecorder()

	handler.Get(rec, req)

	assert.Equal(t, http.StatusInternalServerError, rec.Code)
}

func TestRouter_LicenseEndpointRequiresAuth(t *testing.T) {
	verifier, err := license.NewVerifier()
	require.NoError(t, err)
	counter := new(mockLicenseSeatCounter)
	counter.On("Count", mock.Anything).Return(2, nil)

	limiter := new(mockRateLimiter)
	limiter.On("Allow", mock.Anything, "user-42").Return(true, nil)

	jwtMgr := jwt.NewManager("test-secret-at-least-32-chars-long!", 15*time.Minute)
	router := NewRouter(
		nil, nil, nil, nil, nil, nil, nil,
		NewLicenseHandler(usecase.NewLicenseUsecase(verifier, "", counter)),
		nil,
		nil,
		jwtMgr,
		limiter,
		"http://localhost:3000",
	)

	// 1. Without access_token cookie -> 401 Unauthorized.
	reqUnauth := httptest.NewRequest(http.MethodGet, "/api/v1/license", nil)
	recUnauth := httptest.NewRecorder()
	router.ServeHTTP(recUnauth, reqUnauth)
	assert.Equal(t, http.StatusUnauthorized, recUnauth.Code)

	// 2. With valid access_token cookie -> 200 OK.
	accessToken, _, err := jwtMgr.Generate("user-42")
	require.NoError(t, err)
	reqAuth := httptest.NewRequest(http.MethodGet, "/api/v1/license", nil)
	reqAuth.AddCookie(&http.Cookie{Name: AccessTokenCookieName, Value: accessToken})
	recAuth := httptest.NewRecorder()
	router.ServeHTTP(recAuth, reqAuth)
	assert.Equal(t, http.StatusOK, recAuth.Code)

	var body usecase.LicenseStatusOutput
	require.NoError(t, json.Unmarshal(recAuth.Body.Bytes(), &body))
	assert.Equal(t, license.StatusMissing, body.Status)
	assert.Equal(t, 2, body.SeatsUsed)
}
