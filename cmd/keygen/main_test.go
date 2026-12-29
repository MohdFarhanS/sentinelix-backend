package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/MohdFarhanS/sentinelix-backend/pkg/license"
)

func TestCLI_GenerateSignAndVerifyRoundTrip(t *testing.T) {
	tmpDir := t.TempDir()
	privFile := filepath.Join(tmpDir, "vendor.key")

	// 1. Generate keypair writing private key to file.
	var genOut, genErr bytes.Buffer
	err := run([]string{"generate-keypair", "-out", privFile}, &genOut, &genErr)
	require.NoError(t, err)

	pubLine := strings.TrimSpace(genOut.String())
	require.True(t, strings.HasPrefix(pubLine, "PUBLIC_KEY="))
	pubKey := strings.TrimPrefix(pubLine, "PUBLIC_KEY=")

	// Refusing overwrite without -force.
	err = run([]string{"generate-keypair", "-out", privFile}, &bytes.Buffer{}, &bytes.Buffer{})
	require.Error(t, err)

	// 2. Sign an Agency license.
	var signOut, signErr bytes.Buffer
	err = run([]string{
		"sign",
		"-key-file", privFile,
		"-customer", "PT Nusantara Digital",
		"-tier", "agency",
		"-issued-at", "2026-12-28T00:00:00Z",
		"-days", "365",
	}, &signOut, &signErr)
	require.NoError(t, err)

	token := strings.TrimSpace(signOut.String())
	assert.True(t, strings.HasPrefix(token, "SX1."))

	// 3. Verify token with covered build date -> succeeds.
	var verifyOut, verifyErr bytes.Buffer
	err = run([]string{
		"verify",
		"-token", token,
		"-pub", pubKey,
		"-build-date", "2027-06-01T00:00:00Z",
	}, &verifyOut, &verifyErr)
	require.NoError(t, err)

	var state license.State
	require.NoError(t, json.Unmarshal(verifyOut.Bytes(), &state))
	assert.True(t, state.Valid)
	assert.Equal(t, license.TierAgency, state.Tier)
	assert.Equal(t, "PT Nusantara Digital", state.Customer)
	assert.Equal(t, 0, state.MaxSeats)
	assert.Equal(t, 10, state.MaxDeployments)
	assert.True(t, state.Features.WhiteLabel)
	assert.True(t, state.Features.HideAttribution)
	assert.True(t, state.Features.CustomDomain)

	// 4. Verify token with build date AFTER updates_until -> soft-lock error.
	var softOut, softErr bytes.Buffer
	err = run([]string{
		"verify",
		"-token", token,
		"-pub", pubKey,
		"-build-date", "2028-02-01T00:00:00Z",
	}, &softOut, &softErr)
	require.Error(t, err)

	var softState license.State
	require.NoError(t, json.Unmarshal(softOut.Bytes(), &softState))
	assert.False(t, softState.Valid)
	assert.Equal(t, license.StatusExpiredUpgradeSoftlock, softState.Status)
}

func TestCLI_SignFromEnvVarAndTrialDefaults(t *testing.T) {
	pub, priv, err := license.GenerateKeyPair()
	require.NoError(t, err)

	t.Setenv("SENTINELIX_SIGNING_KEY", license.EncodePrivateKey(priv))

	var signOut, signErr bytes.Buffer
	err = run([]string{
		"sign",
		"-customer", "Trial Corp",
		"-tier", "trial",
	}, &signOut, &signErr)
	require.NoError(t, err)

	token := strings.TrimSpace(signOut.String())
	v, err := license.NewVerifier(license.WithPublicKey(pub))
	require.NoError(t, err)

	state, err := v.Verify(token)
	require.NoError(t, err)
	assert.True(t, state.Valid)
	assert.Equal(t, license.TierTrial, state.Tier)
	assert.Equal(t, 10, state.MaxSeats)
	assert.Equal(t, 1, state.MaxDeployments)
	assert.True(t, state.AllowWhiteLabel())
	assert.False(t, state.AllowHideAttribution())
	assert.False(t, state.AllowCustomDomain())
	require.NotNil(t, state.TrialExpiresAt)
}

func TestCLI_ErrorCases(t *testing.T) {
	assert.Error(t, run(nil, &bytes.Buffer{}, &bytes.Buffer{}))
	assert.Error(t, run([]string{"unknown"}, &bytes.Buffer{}, &bytes.Buffer{}))
	assert.Error(t, run([]string{"sign", "-tier", "pro"}, &bytes.Buffer{}, &bytes.Buffer{}))
	assert.Error(t, run([]string{"sign", "-customer", "A", "-tier", "bogus"}, &bytes.Buffer{}, &bytes.Buffer{}))
	assert.Error(t, run([]string{"verify"}, &bytes.Buffer{}, &bytes.Buffer{}))
	assert.NoError(t, run([]string{"help"}, &bytes.Buffer{}, &bytes.Buffer{}))
}

func TestCLI_GenerateStdoutAndVerifyPubFileAndOverrides(t *testing.T) {
	tmpDir := t.TempDir()

	// Generate keypair to stdout (no -out flag).
	var genOut, genErr bytes.Buffer
	require.NoError(t, run([]string{"generate-keypair"}, &genOut, &genErr))
	lines := strings.Split(strings.TrimSpace(genOut.String()), "\n")
	require.Len(t, lines, 2)
	privKey := strings.TrimPrefix(strings.TrimSpace(lines[0]), "PRIVATE_KEY=")
	pubKey := strings.TrimPrefix(strings.TrimSpace(lines[1]), "PUBLIC_KEY=")

	privFile := filepath.Join(tmpDir, "priv.key")
	pubFile := filepath.Join(tmpDir, "pub.key")
	require.NoError(t, run([]string{"generate-keypair", "-out", privFile}, &bytes.Buffer{}, &bytes.Buffer{}))
	require.NoError(t, run([]string{"generate-keypair", "-out", privFile, "-force"}, &bytes.Buffer{}, &bytes.Buffer{}))

	// Write pubKey from stdout generation and sign using SENTINELIX_SIGNING_KEY + explicit overrides.
	t.Setenv("SENTINELIX_SIGNING_KEY", privKey)
	require.NoError(t, os.WriteFile(pubFile, []byte(pubKey+"\n"), 0o600))

	var signOut, signErr bytes.Buffer
	require.NoError(t, run([]string{
		"sign",
		"-customer", "Pro Override",
		"-tier", "pro",
		"-id", "lic_custom_001",
		"-seats", "25",
		"-deployments", "2",
		"-white-label", "false",
		"-hide-attribution", "true",
		"-days", "180",
	}, &signOut, &signErr))

	token := strings.TrimSpace(signOut.String())

	var verifyOut, verifyErr bytes.Buffer
	require.NoError(t, run([]string{
		"verify",
		"-token", token,
		"-pub-file", pubFile,
	}, &verifyOut, &verifyErr))

	var state license.State
	require.NoError(t, json.Unmarshal(verifyOut.Bytes(), &state))
	assert.True(t, state.Valid)
	assert.Equal(t, "lic_custom_001", state.LicenseID)
	assert.Equal(t, 25, state.MaxSeats)
	assert.Equal(t, 2, state.MaxDeployments)
	assert.False(t, state.Features.WhiteLabel)
	assert.True(t, state.Features.HideAttribution)
}
