package license

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

const (
	// TokenPrefix identifies SentinelIX v1 signed offline license keys.
	TokenPrefix = "SX1"

	// MaxTokenLength bounds incoming license strings to prevent allocation DoS.
	MaxTokenLength = 16 * 1024
)

// Tier represents a SentinelIX commercial licensing tier.
type Tier string

const (
	TierNone   Tier = "none"
	TierTrial  Tier = "trial"
	TierPro    Tier = "pro"
	TierAgency Tier = "agency"
)

// Status represents the evaluated runtime state of a license token.
type Status string

const (
	StatusActive                 Status = "active"
	StatusPerpetualFallback      Status = "perpetual_fallback"
	StatusExpiredUpgradeSoftlock Status = "expired_upgrade_softlock"
	StatusTrialExpired           Status = "trial_expired"
	StatusMissing                Status = "missing"
	StatusInvalid                Status = "invalid"
)

var (
	ErrMissingToken       = errors.New("license token is missing")
	ErrTokenTooLarge      = errors.New("license token exceeds maximum length")
	ErrInvalidFormat      = errors.New("license token format is invalid")
	ErrUnsupportedVersion = errors.New("unsupported license token version")
	ErrInvalidSignature   = errors.New("invalid license signature")
	ErrInvalidPayload     = errors.New("invalid license payload")
	ErrInvalidPublicKey   = errors.New("invalid Ed25519 public key")
	ErrInvalidPrivateKey  = errors.New("invalid Ed25519 private key")
	ErrInvalidBuildDate   = errors.New("invalid build date format")
)

// Payload is the signed JSON body inside a SentinelIX license token.
// MaxSeats == 0 means unlimited seats.
type Payload struct {
	LicenseID       string     `json:"license_id"`
	Customer        string     `json:"customer"`
	Tier            Tier       `json:"tier"`
	MaxSeats        int        `json:"max_seats"`
	MaxDeployments  int        `json:"max_deployments"`
	WhiteLabel      bool       `json:"white_label"`
	HideAttribution bool       `json:"hide_attribution"`
	IssuedAt        time.Time  `json:"issued_at"`
	UpdatesUntil    *time.Time `json:"updates_until,omitempty"`
	TrialExpiresAt  *time.Time `json:"trial_expires_at"`
}

// Features summarizes which commercial capabilities are unlocked in the current State.
type Features struct {
	WhiteLabel      bool `json:"white_label"`
	HideAttribution bool `json:"hide_attribution"`
	CustomDomain    bool `json:"custom_domain"`
}

// State is the verified runtime evaluation of a license key against BuildDate and clock.
type State struct {
	Valid          bool       `json:"valid"`
	Status         Status     `json:"status"`
	Tier           Tier       `json:"tier"`
	LicenseID      string     `json:"license_id,omitempty"`
	Customer       string     `json:"customer,omitempty"`
	MaxSeats       int        `json:"max_seats"`
	MaxDeployments int        `json:"max_deployments"`
	IssuedAt       *time.Time `json:"issued_at,omitempty"`
	UpdatesUntil   *time.Time `json:"updates_until,omitempty"`
	TrialExpiresAt *time.Time `json:"trial_expires_at,omitempty"`
	BuildDate      *time.Time `json:"build_date,omitempty"`
	Features       Features   `json:"features"`
	Message        string     `json:"message,omitempty"`
}

// ValidatePayload enforces semantic invariants before signing and after signature verification.
func ValidatePayload(p Payload) error {
	if strings.TrimSpace(p.LicenseID) == "" {
		return fmt.Errorf("%w: license_id is required", ErrInvalidPayload)
	}
	if strings.TrimSpace(p.Customer) == "" {
		return fmt.Errorf("%w: customer is required", ErrInvalidPayload)
	}
	if p.MaxSeats < 0 {
		return fmt.Errorf("%w: max_seats must be >= 0", ErrInvalidPayload)
	}
	if p.MaxDeployments < 0 {
		return fmt.Errorf("%w: max_deployments must be >= 0", ErrInvalidPayload)
	}
	if p.IssuedAt.IsZero() {
		return fmt.Errorf("%w: issued_at is required", ErrInvalidPayload)
	}

	switch p.Tier {
	case TierTrial:
		if p.TrialExpiresAt == nil || p.TrialExpiresAt.IsZero() {
			return fmt.Errorf("%w: trial_expires_at is required for trial tier", ErrInvalidPayload)
		}
	case TierPro, TierAgency:
		if p.UpdatesUntil == nil || p.UpdatesUntil.IsZero() {
			return fmt.Errorf("%w: updates_until is required for %s tier", ErrInvalidPayload, p.Tier)
		}
	default:
		return fmt.Errorf("%w: unsupported tier %q", ErrInvalidPayload, p.Tier)
	}

	return nil
}

// IsValid reports whether commercial tier features are currently unlocked
// (both active subscription and perpetual fallback return true).
func (s *State) IsValid() bool {
	return s != nil && s.Valid
}

// IsSoftLocked reports whether a signed license is in soft-lock mode
// (upgrade beyond updates_until or expired trial). Ingestion and existing data
// remain unaffected in soft-lock mode.
func (s *State) IsSoftLocked() bool {
	if s == nil {
		return false
	}
	return s.Status == StatusExpiredUpgradeSoftlock || s.Status == StatusTrialExpired
}

// CanAddSeat reports whether adding one more member is allowed given currentSeats.
// MaxSeats == 0 denotes unlimited seats.
func (s *State) CanAddSeat(currentSeats int) bool {
	if !s.IsValid() || currentSeats < 0 {
		return false
	}
	if s.MaxSeats == 0 {
		return true
	}
	return currentSeats < s.MaxSeats
}

// AllowWhiteLabel reports whether workspace white-label branding is unlocked.
func (s *State) AllowWhiteLabel() bool {
	return s.IsValid() && s.Features.WhiteLabel
}

// AllowHideAttribution reports whether hiding "Powered by SentinelIX" attribution is unlocked.
func (s *State) AllowHideAttribution() bool {
	return s.IsValid() && s.Features.HideAttribution
}

// AllowCustomDomain reports whether custom status page domains are unlocked (Agency tier).
func (s *State) AllowCustomDomain() bool {
	return s.IsValid() && s.Features.CustomDomain
}
