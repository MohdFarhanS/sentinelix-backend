package usecase_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"github.com/MohdFarhanS/sentinelix-backend/internal/usecase"
	"github.com/MohdFarhanS/sentinelix-backend/pkg/license"
)

type mockSeatCounter struct{ mock.Mock }

func (m *mockSeatCounter) Count(ctx context.Context) (int, error) {
	args := m.Called(ctx)
	return args.Int(0), args.Error(1)
}

func TestLicenseUsecase_GetStatus_ActivePro(t *testing.T) {
	pub, priv, err := license.GenerateKeyPair()
	require.NoError(t, err)

	issued := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	updatesUntil := time.Date(2027, 12, 28, 0, 0, 0, 0, time.UTC)
	buildDate := time.Date(2027, 2, 1, 0, 0, 0, 0, time.UTC)

	token, err := license.Sign(priv, license.Payload{
		LicenseID:       "lic_uc_pro",
		Customer:        "PT Maju Bersama",
		Tier:            license.TierPro,
		MaxSeats:        10,
		MaxDeployments:  1,
		WhiteLabel:      true,
		HideAttribution: false,
		IssuedAt:        issued,
		UpdatesUntil:    &updatesUntil,
	})
	require.NoError(t, err)

	verifier, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithBuildDate(buildDate),
		license.WithClock(func() time.Time { return buildDate }),
	)
	require.NoError(t, err)

	counter := new(mockSeatCounter)
	counter.On("Count", mock.Anything).Return(4, nil)

	uc := usecase.NewLicenseUsecase(verifier, token, counter)
	out, err := uc.GetStatus(context.Background())
	require.NoError(t, err)

	assert.True(t, out.Valid)
	assert.Equal(t, license.StatusActive, out.Status)
	assert.Equal(t, license.TierPro, out.Tier)
	assert.Equal(t, "lic_uc_pro", out.LicenseID)
	assert.Equal(t, "PT Maju Bersama", out.Customer)
	assert.Equal(t, 4, out.SeatsUsed)
	assert.Equal(t, 10, out.MaxSeats)
	assert.True(t, out.CanAddSeat)
	assert.True(t, out.Features.WhiteLabel)
	assert.False(t, out.Features.HideAttribution)
	assert.False(t, out.Features.CustomDomain)
	counter.AssertExpectations(t)
}

func TestLicenseUsecase_GetStatus_SeatLimitReached(t *testing.T) {
	pub, priv, err := license.GenerateKeyPair()
	require.NoError(t, err)

	issued := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)
	updatesUntil := time.Date(2027, 12, 28, 0, 0, 0, 0, time.UTC)

	token, err := license.Sign(priv, license.Payload{
		LicenseID:      "lic_uc_full",
		Customer:       "Full Team Corp",
		Tier:           license.TierPro,
		MaxSeats:       10,
		MaxDeployments: 1,
		WhiteLabel:     true,
		IssuedAt:       issued,
		UpdatesUntil:   &updatesUntil,
	})
	require.NoError(t, err)

	verifier, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithBuildDate(issued),
		license.WithClock(func() time.Time { return issued }),
	)
	require.NoError(t, err)

	counter := new(mockSeatCounter)
	counter.On("Count", mock.Anything).Return(10, nil)

	uc := usecase.NewLicenseUsecase(verifier, token, counter)
	out, err := uc.GetStatus(context.Background())
	require.NoError(t, err)

	assert.True(t, out.Valid)
	assert.Equal(t, 10, out.SeatsUsed)
	assert.False(t, out.CanAddSeat)
}

func TestLicenseUsecase_GetStatus_MissingLicenseReturnsGracefulState(t *testing.T) {
	verifier, err := license.NewVerifier()
	require.NoError(t, err)

	counter := new(mockSeatCounter)
	counter.On("Count", mock.Anything).Return(1, nil)

	uc := usecase.NewLicenseUsecase(verifier, "", counter)
	out, err := uc.GetStatus(context.Background())
	require.NoError(t, err)

	assert.False(t, out.Valid)
	assert.Equal(t, license.StatusMissing, out.Status)
	assert.Equal(t, license.TierNone, out.Tier)
	assert.Equal(t, 1, out.SeatsUsed)
	assert.False(t, out.CanAddSeat)
	assert.False(t, out.Features.WhiteLabel)
}

func TestLicenseUsecase_GetStatus_SeatCounterError(t *testing.T) {
	verifier, err := license.NewVerifier()
	require.NoError(t, err)

	counter := new(mockSeatCounter)
	counter.On("Count", mock.Anything).Return(0, errors.New("db unavailable"))

	uc := usecase.NewLicenseUsecase(verifier, "", counter)
	out, err := uc.GetStatus(context.Background())
	assert.Nil(t, out)
	assert.Error(t, err)
}
