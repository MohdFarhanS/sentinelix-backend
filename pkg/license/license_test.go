package license_test

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MohdFarhanS/sentinelix-backend/pkg/license"
)

func mustTime(t *testing.T, raw string) time.Time {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, raw)
	require.NoError(t, err)
	return parsed
}

func timePtr(t time.Time) *time.Time {
	return &t
}

func newTestKeyPair(t *testing.T) (ed25519.PublicKey, ed25519.PrivateKey) {
	t.Helper()
	pub, priv, err := license.GenerateKeyPair()
	require.NoError(t, err)
	require.Len(t, pub, ed25519.PublicKeySize)
	require.Len(t, priv, ed25519.PrivateKeySize)
	return pub, priv
}

func TestKeyEncodingRoundTrip(t *testing.T) {
	pub, priv := newTestKeyPair(t)

	pubEnc := license.EncodePublicKey(pub)
	pubDec, err := license.DecodePublicKey(pubEnc)
	require.NoError(t, err)
	assert.Equal(t, pub, pubDec)

	privEnc := license.EncodePrivateKey(priv)
	privDec, err := license.DecodePrivateKey(privEnc)
	require.NoError(t, err)
	assert.Equal(t, priv, privDec)

	// 32-byte seed must also be accepted by DecodePrivateKey.
	seedEnc := base64.RawURLEncoding.EncodeToString(priv.Seed())
	fromSeed, err := license.DecodePrivateKey(seedEnc)
	require.NoError(t, err)
	assert.Equal(t, priv, fromSeed)

	_, err = license.DecodePublicKey("not-valid-base64!!!")
	assert.ErrorIs(t, err, license.ErrInvalidPublicKey)

	_, err = license.DecodePublicKey(base64.RawURLEncoding.EncodeToString([]byte("short")))
	assert.ErrorIs(t, err, license.ErrInvalidPublicKey)

	_, err = license.DecodePrivateKey(base64.RawURLEncoding.EncodeToString([]byte("short")))
	assert.ErrorIs(t, err, license.ErrInvalidPrivateKey)
}

func TestDefaultVerifierInitializesWithEmbeddedKey(t *testing.T) {
	v, err := license.NewVerifier()
	require.NoError(t, err)
	require.NotNil(t, v)

	state, err := v.Verify("")
	assert.ErrorIs(t, err, license.ErrMissingToken)
	require.NotNil(t, state)
	assert.False(t, state.Valid)
	assert.Equal(t, license.StatusMissing, state.Status)
	assert.Equal(t, license.TierNone, state.Tier)
}

func TestSignAndVerify_ProActive(t *testing.T) {
	pub, priv := newTestKeyPair(t)
	issued := mustTime(t, "2026-12-28T00:00:00Z")
	updatesUntil := mustTime(t, "2027-12-28T00:00:00Z")
	buildDate := mustTime(t, "2027-03-01T00:00:00Z")
	now := mustTime(t, "2027-06-01T00:00:00Z")

	payload := license.Payload{
		LicenseID:       "lic_pro_001",
		Customer:        "PT Karya Mandiri",
		Tier:            license.TierPro,
		MaxSeats:        10,
		MaxDeployments:  1,
		WhiteLabel:      true,
		HideAttribution: false,
		IssuedAt:        issued,
		UpdatesUntil:    timePtr(updatesUntil),
		TrialExpiresAt:  nil,
	}

	token, err := license.Sign(priv, payload)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(token, "SX1."))
	assert.Len(t, strings.Split(token, "."), 3)

	v, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithBuildDate(buildDate),
		license.WithClock(func() time.Time { return now }),
	)
	require.NoError(t, err)

	state, err := v.Verify(token)
	require.NoError(t, err)
	require.NotNil(t, state)

	assert.True(t, state.Valid)
	assert.True(t, state.IsValid())
	assert.False(t, state.IsSoftLocked())
	assert.Equal(t, license.StatusActive, state.Status)
	assert.Equal(t, license.TierPro, state.Tier)
	assert.Equal(t, "lic_pro_001", state.LicenseID)
	assert.Equal(t, "PT Karya Mandiri", state.Customer)
	assert.Equal(t, 10, state.MaxSeats)
	assert.Equal(t, 1, state.MaxDeployments)
	assert.True(t, state.CanAddSeat(0))
	assert.True(t, state.CanAddSeat(9))
	assert.False(t, state.CanAddSeat(10))
	assert.False(t, state.CanAddSeat(-1))
	assert.True(t, state.AllowWhiteLabel())
	assert.False(t, state.AllowHideAttribution())
	assert.False(t, state.AllowCustomDomain())
}

func TestSignAndVerify_AgencyActiveUnlimitedSeats(t *testing.T) {
	pub, priv := newTestKeyPair(t)
	issued := mustTime(t, "2026-12-28T00:00:00Z")
	updatesUntil := mustTime(t, "2027-12-28T00:00:00Z")
	buildDate := mustTime(t, "2027-01-15T00:00:00Z")
	now := mustTime(t, "2027-02-01T00:00:00Z")

	payload := license.Payload{
		LicenseID:       "lic_agency_001",
		Customer:        "PT Nusantara Digital",
		Tier:            license.TierAgency,
		MaxSeats:        0, // unlimited
		MaxDeployments:  10,
		WhiteLabel:      true,
		HideAttribution: true,
		IssuedAt:        issued,
		UpdatesUntil:    timePtr(updatesUntil),
		TrialExpiresAt:  nil,
	}

	token, err := license.Sign(priv, payload)
	require.NoError(t, err)

	v, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithBuildDate(buildDate),
		license.WithClock(func() time.Time { return now }),
	)
	require.NoError(t, err)

	state, err := v.Verify(token)
	require.NoError(t, err)
	assert.True(t, state.Valid)
	assert.Equal(t, license.StatusActive, state.Status)
	assert.Equal(t, license.TierAgency, state.Tier)
	assert.True(t, state.CanAddSeat(0))
	assert.True(t, state.CanAddSeat(500))
	assert.True(t, state.AllowWhiteLabel())
	assert.True(t, state.AllowHideAttribution())
	assert.True(t, state.AllowCustomDomain())
}

func TestVerify_PerpetualFallbackValidForeverOnCoveredBuild(t *testing.T) {
	pub, priv := newTestKeyPair(t)
	issued := mustTime(t, "2026-12-28T00:00:00Z")
	updatesUntil := mustTime(t, "2027-12-28T00:00:00Z")
	// Binary built exactly on updates_until boundary; running 3 years later.
	buildDate := mustTime(t, "2027-12-28T00:00:00Z")
	now := mustTime(t, "2030-06-15T00:00:00Z")

	token, err := license.Sign(priv, license.Payload{
		LicenseID:       "lic_perp_001",
		Customer:        "PT Abadi Jaya",
		Tier:            license.TierAgency,
		MaxSeats:        0,
		MaxDeployments:  10,
		WhiteLabel:      true,
		HideAttribution: true,
		IssuedAt:        issued,
		UpdatesUntil:    timePtr(updatesUntil),
	})
	require.NoError(t, err)

	v, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithBuildDate(buildDate),
		license.WithClock(func() time.Time { return now }),
	)
	require.NoError(t, err)

	state, err := v.Verify(token)
	require.NoError(t, err)
	assert.True(t, state.Valid, "perpetual fallback must keep features unlocked on covered builds")
	assert.False(t, state.IsSoftLocked())
	assert.Equal(t, license.StatusPerpetualFallback, state.Status)
	assert.True(t, state.CanAddSeat(100))
	assert.True(t, state.AllowWhiteLabel())
	assert.True(t, state.AllowHideAttribution())
	assert.True(t, state.AllowCustomDomain())
	assert.NotEmpty(t, state.Message)
}

func TestVerify_ExpiredUpgradeSoftlockOnNewerBuild(t *testing.T) {
	pub, priv := newTestKeyPair(t)
	issued := mustTime(t, "2026-12-28T00:00:00Z")
	updatesUntil := mustTime(t, "2027-12-28T00:00:00Z")
	// Customer pulled a release built 1 second AFTER updates_until.
	buildDate := mustTime(t, "2027-12-28T00:00:01Z")
	now := mustTime(t, "2028-01-10T00:00:00Z")

	token, err := license.Sign(priv, license.Payload{
		LicenseID:       "lic_softlock_001",
		Customer:        "PT Upgrade Telat",
		Tier:            license.TierAgency,
		MaxSeats:        0,
		MaxDeployments:  10,
		WhiteLabel:      true,
		HideAttribution: true,
		IssuedAt:        issued,
		UpdatesUntil:    timePtr(updatesUntil),
	})
	require.NoError(t, err)

	v, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithBuildDate(buildDate),
		license.WithClock(func() time.Time { return now }),
	)
	require.NoError(t, err)

	state, err := v.Verify(token)
	require.NoError(t, err)
	assert.False(t, state.Valid)
	assert.True(t, state.IsSoftLocked())
	assert.Equal(t, license.StatusExpiredUpgradeSoftlock, state.Status)
	assert.Equal(t, "lic_softlock_001", state.LicenseID)
	assert.Equal(t, "PT Upgrade Telat", state.Customer)
	assert.False(t, state.CanAddSeat(0))
	assert.False(t, state.AllowWhiteLabel())
	assert.False(t, state.AllowHideAttribution())
	assert.False(t, state.AllowCustomDomain())
	assert.NotEmpty(t, state.Message)
}

func TestVerify_TrialActiveAndExpired(t *testing.T) {
	pub, priv := newTestKeyPair(t)
	issued := mustTime(t, "2026-12-28T00:00:00Z")
	trialExp := mustTime(t, "2027-01-11T00:00:00Z")

	token, err := license.Sign(priv, license.Payload{
		LicenseID:       "lic_trial_001",
		Customer:        "Eval User",
		Tier:            license.TierTrial,
		MaxSeats:        10,
		MaxDeployments:  1,
		WhiteLabel:      true,
		HideAttribution: false,
		IssuedAt:        issued,
		TrialExpiresAt:  timePtr(trialExp),
	})
	require.NoError(t, err)

	// Before expiry -> active.
	vActive, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithClock(func() time.Time { return mustTime(t, "2027-01-10T23:59:59Z") }),
	)
	require.NoError(t, err)
	state, err := vActive.Verify(token)
	require.NoError(t, err)
	assert.True(t, state.Valid)
	assert.Equal(t, license.StatusActive, state.Status)
	assert.True(t, state.CanAddSeat(5))
	assert.True(t, state.AllowWhiteLabel())
	assert.False(t, state.AllowHideAttribution())

	// After expiry -> trial_expired (even if BuildDate is earlier).
	vExpired, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithBuildDate(issued),
		license.WithClock(func() time.Time { return mustTime(t, "2027-01-11T00:00:01Z") }),
	)
	require.NoError(t, err)
	state, err = vExpired.Verify(token)
	require.NoError(t, err)
	assert.False(t, state.Valid)
	assert.True(t, state.IsSoftLocked())
	assert.Equal(t, license.StatusTrialExpired, state.Status)
	assert.False(t, state.CanAddSeat(0))
	assert.False(t, state.AllowWhiteLabel())
}

func TestVerify_TamperingAndInvalidTokens(t *testing.T) {
	pub, priv := newTestKeyPair(t)
	_, otherPriv := newTestKeyPair(t)
	issued := mustTime(t, "2026-12-28T00:00:00Z")
	updatesUntil := mustTime(t, "2027-12-28T00:00:00Z")

	validPayload := license.Payload{
		LicenseID:      "lic_tamper_001",
		Customer:       "Tamper Test",
		Tier:           license.TierPro,
		MaxSeats:       10,
		MaxDeployments: 1,
		WhiteLabel:     true,
		IssuedAt:       issued,
		UpdatesUntil:   timePtr(updatesUntil),
	}
	validToken, err := license.Sign(priv, validPayload)
	require.NoError(t, err)
	parts := strings.Split(validToken, ".")
	require.Len(t, parts, 3)

	v, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithBuildDate(issued),
		license.WithClock(func() time.Time { return issued }),
	)
	require.NoError(t, err)

	// 1. Modify 1 byte in decoded payload JSON (upgrade tier pro -> agency without re-signing).
	tamperedPayload := validPayload
	tamperedPayload.Tier = license.TierAgency
	tamperedJSON, err := json.Marshal(tamperedPayload)
	require.NoError(t, err)
	tamperedPayloadToken := "SX1." + base64.RawURLEncoding.EncodeToString(tamperedJSON) + "." + parts[2]

	state, err := v.Verify(tamperedPayloadToken)
	assert.ErrorIs(t, err, license.ErrInvalidSignature)
	assert.False(t, state.Valid)
	assert.Equal(t, license.StatusInvalid, state.Status)

	// 2. Flip 1 bit in signature.
	sigBytes, err := base64.RawURLEncoding.DecodeString(parts[2])
	require.NoError(t, err)
	sigBytes[0] ^= 0x01
	tamperedSigToken := parts[0] + "." + parts[1] + "." + base64.RawURLEncoding.EncodeToString(sigBytes)

	state, err = v.Verify(tamperedSigToken)
	assert.ErrorIs(t, err, license.ErrInvalidSignature)
	assert.False(t, state.Valid)
	assert.Equal(t, license.StatusInvalid, state.Status)

	// 3. Signed by wrong private key.
	wrongKeyToken, err := license.Sign(otherPriv, validPayload)
	require.NoError(t, err)
	state, err = v.Verify(wrongKeyToken)
	assert.ErrorIs(t, err, license.ErrInvalidSignature)
	assert.False(t, state.Valid)

	// 4. Unsupported version prefix.
	state, err = v.Verify("SX2." + parts[1] + "." + parts[2])
	assert.ErrorIs(t, err, license.ErrUnsupportedVersion)
	assert.Equal(t, license.StatusInvalid, state.Status)

	// 5. Malformed segment count.
	state, err = v.Verify("SX1.onlytwoparts")
	assert.ErrorIs(t, err, license.ErrInvalidFormat)
	assert.Equal(t, license.StatusInvalid, state.Status)

	// 6. Oversized token (> 16 KB).
	hugeToken := "SX1." + strings.Repeat("A", 17*1024) + "." + parts[2]
	state, err = v.Verify(hugeToken)
	assert.ErrorIs(t, err, license.ErrTokenTooLarge)
	assert.Equal(t, license.StatusInvalid, state.Status)

	// 7. Leading/trailing whitespace around valid token still verifies cleanly.
	state, err = v.Verify("  " + validToken + "\n")
	require.NoError(t, err)
	assert.True(t, state.Valid)
}

func TestSign_RejectsInvalidPayload(t *testing.T) {
	_, priv := newTestKeyPair(t)
	now := mustTime(t, "2026-12-28T00:00:00Z")
	nextYear := mustTime(t, "2027-12-28T00:00:00Z")

	cases := []struct {
		name    string
		payload license.Payload
	}{
		{
			name: "missing license_id",
			payload: license.Payload{
				Customer:     "Acme",
				Tier:         license.TierPro,
				IssuedAt:     now,
				UpdatesUntil: timePtr(nextYear),
			},
		},
		{
			name: "missing customer",
			payload: license.Payload{
				LicenseID:    "lic_1",
				Tier:         license.TierPro,
				IssuedAt:     now,
				UpdatesUntil: timePtr(nextYear),
			},
		},
		{
			name: "unknown tier",
			payload: license.Payload{
				LicenseID:    "lic_1",
				Customer:     "Acme",
				Tier:         license.Tier("enterprise"),
				IssuedAt:     now,
				UpdatesUntil: timePtr(nextYear),
			},
		},
		{
			name: "negative max_seats",
			payload: license.Payload{
				LicenseID:    "lic_1",
				Customer:     "Acme",
				Tier:         license.TierPro,
				MaxSeats:     -1,
				IssuedAt:     now,
				UpdatesUntil: timePtr(nextYear),
			},
		},
		{
			name: "pro missing updates_until",
			payload: license.Payload{
				LicenseID: "lic_1",
				Customer:  "Acme",
				Tier:      license.TierPro,
				IssuedAt:  now,
			},
		},
		{
			name: "trial missing trial_expires_at",
			payload: license.Payload{
				LicenseID: "lic_1",
				Customer:  "Acme",
				Tier:      license.TierTrial,
				IssuedAt:  now,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := license.Sign(priv, tc.payload)
			assert.ErrorIs(t, err, license.ErrInvalidPayload)
		})
	}
}

func TestStateNilSafety(t *testing.T) {
	var s *license.State
	assert.False(t, s.IsValid())
	assert.False(t, s.IsSoftLocked())
	assert.False(t, s.CanAddSeat(0))
	assert.False(t, s.AllowWhiteLabel())
	assert.False(t, s.AllowHideAttribution())
	assert.False(t, s.AllowCustomDomain())
}

func TestGenerateLicenseID(t *testing.T) {
	id1, err := license.GenerateLicenseID()
	require.NoError(t, err)
	id2, err := license.GenerateLicenseID()
	require.NoError(t, err)

	assert.True(t, strings.HasPrefix(id1, "lic_"))
	assert.Len(t, id1, 4+32) // "lic_" + 16 random bytes in hex
	assert.NotEqual(t, id1, id2)
}

func TestVerifier_BuildDateLdflagAndOptions(t *testing.T) {
	pub, priv := newTestKeyPair(t)
	origBuildDate := license.BuildDate
	t.Cleanup(func() { license.BuildDate = origBuildDate })

	// Invalid BuildDate ldflag must fail fast at startup.
	license.BuildDate = "not-a-date"
	_, err := license.NewVerifier(license.WithPublicKey(pub))
	assert.ErrorIs(t, err, license.ErrInvalidBuildDate)

	// Invalid public key option must fail.
	license.BuildDate = ""
	_, err = license.NewVerifier(license.WithPublicKey(ed25519.PublicKey([]byte("too-short"))))
	assert.ErrorIs(t, err, license.ErrInvalidPublicKey)

	// Valid BuildDate ldflag enables perpetual fallback even when now > updates_until.
	license.BuildDate = "2027-06-01T00:00:00Z"
	issued := mustTime(t, "2026-12-28T00:00:00Z")
	updatesUntil := mustTime(t, "2027-12-28T00:00:00Z")
	token, err := license.Sign(priv, license.Payload{
		LicenseID:      "lic_ldflag",
		Customer:       "LDFlag Corp",
		Tier:           license.TierPro,
		MaxSeats:       10,
		MaxDeployments: 1,
		WhiteLabel:     true,
		IssuedAt:       issued,
		UpdatesUntil:   timePtr(updatesUntil),
	})
	require.NoError(t, err)

	v, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithClock(func() time.Time { return mustTime(t, "2029-01-01T00:00:00Z") }),
	)
	require.NoError(t, err)
	state, err := v.Verify(token)
	require.NoError(t, err)
	assert.True(t, state.Valid)
	assert.Equal(t, license.StatusPerpetualFallback, state.Status)
	require.NotNil(t, state.BuildDate)
	assert.Equal(t, mustTime(t, "2027-06-01T00:00:00Z"), *state.BuildDate)

	// Without BuildDate (dev build), Verify falls back to clock time.
	license.BuildDate = ""
	vDev, err := license.NewVerifier(
		license.WithPublicKey(pub),
		license.WithClock(func() time.Time { return mustTime(t, "2029-01-01T00:00:00Z") }),
	)
	require.NoError(t, err)
	devState, err := vDev.Verify(token)
	require.NoError(t, err)
	assert.False(t, devState.Valid)
	assert.Equal(t, license.StatusExpiredUpgradeSoftlock, devState.Status)

	// Invalid private key length on Sign.
	_, err = license.Sign(ed25519.PrivateKey([]byte("bad")), license.Payload{
		LicenseID:    "lic_bad",
		Customer:     "Bad",
		Tier:         license.TierPro,
		IssuedAt:     issued,
		UpdatesUntil: timePtr(updatesUntil),
	})
	assert.ErrorIs(t, err, license.ErrInvalidPrivateKey)
}
