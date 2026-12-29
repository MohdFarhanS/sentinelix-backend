package usecase

import (
	"context"
	"fmt"
	"time"

	"github.com/MohdFarhanS/sentinelix-backend/pkg/license"
)

// SeatCounter abstracts counting active seats. In Step 11.1 it counts users;
// in Step 11.2 it can be swapped to count organization members without changing
// the license status API contract.
type SeatCounter interface {
	Count(ctx context.Context) (int, error)
}

// LicenseStatusOutput is the API-safe representation returned by GET /api/v1/license.
// It intentionally never includes the raw license token string.
type LicenseStatusOutput struct {
	Valid          bool             `json:"valid"`
	Status         license.Status   `json:"status"`
	Tier           license.Tier     `json:"tier"`
	LicenseID      string           `json:"license_id,omitempty"`
	Customer       string           `json:"customer,omitempty"`
	SeatsUsed      int              `json:"seats_used"`
	MaxSeats       int              `json:"max_seats"`
	MaxDeployments int              `json:"max_deployments"`
	IssuedAt       *time.Time       `json:"issued_at,omitempty"`
	UpdatesUntil   *time.Time       `json:"updates_until,omitempty"`
	TrialExpiresAt *time.Time       `json:"trial_expires_at,omitempty"`
	BuildDate      *time.Time       `json:"build_date,omitempty"`
	Features       license.Features `json:"features"`
	CanAddSeat     bool             `json:"can_add_seat"`
	Message        string           `json:"message,omitempty"`
}

type LicenseUsecase struct {
	verifier    *license.Verifier
	licenseKey  string
	seatCounter SeatCounter
}

func NewLicenseUsecase(verifier *license.Verifier, licenseKey string, seatCounter SeatCounter) *LicenseUsecase {
	return &LicenseUsecase{
		verifier:    verifier,
		licenseKey:  licenseKey,
		seatCounter: seatCounter,
	}
}

// CurrentState evaluates the configured license token against the current clock
// and binary BuildDate. Always returns a non-nil *license.State.
func (u *LicenseUsecase) CurrentState() *license.State {
	state, _ := u.verifier.Verify(u.licenseKey)
	return state
}

// GetStatus returns the live evaluated license state combined with current seat usage.
func (u *LicenseUsecase) GetStatus(ctx context.Context) (*LicenseStatusOutput, error) {
	seatsUsed, err := u.seatCounter.Count(ctx)
	if err != nil {
		return nil, fmt.Errorf("count active seats: %w", err)
	}

	state := u.CurrentState()
	return &LicenseStatusOutput{
		Valid:          state.Valid,
		Status:         state.Status,
		Tier:           state.Tier,
		LicenseID:      state.LicenseID,
		Customer:       state.Customer,
		SeatsUsed:      seatsUsed,
		MaxSeats:       state.MaxSeats,
		MaxDeployments: state.MaxDeployments,
		IssuedAt:       state.IssuedAt,
		UpdatesUntil:   state.UpdatesUntil,
		TrialExpiresAt: state.TrialExpiresAt,
		BuildDate:      state.BuildDate,
		Features:       state.Features,
		CanAddSeat:     state.CanAddSeat(seatsUsed),
		Message:        state.Message,
	}, nil
}
