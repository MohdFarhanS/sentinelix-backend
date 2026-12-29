package license

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// GenerateKeyPair creates a fresh Ed25519 keypair using crypto/rand.
func GenerateKeyPair() (ed25519.PublicKey, ed25519.PrivateKey, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("generate ed25519 keypair: %w", err)
	}
	return pub, priv, nil
}

// EncodePublicKey encodes a 32-byte Ed25519 public key as unpadded base64url.
func EncodePublicKey(pub ed25519.PublicKey) string {
	return base64.RawURLEncoding.EncodeToString(pub)
}

// DecodePublicKey strictly decodes an unpadded base64url Ed25519 public key.
func DecodePublicKey(encoded string) (ed25519.PublicKey, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimSpace(encoded))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return nil, ErrInvalidPublicKey
	}
	return ed25519.PublicKey(raw), nil
}

// EncodePrivateKey encodes a 64-byte Ed25519 private key as unpadded base64url.
func EncodePrivateKey(priv ed25519.PrivateKey) string {
	return base64.RawURLEncoding.EncodeToString(priv)
}

// DecodePrivateKey strictly decodes a base64url Ed25519 private key (64 bytes)
// or 32-byte seed.
func DecodePrivateKey(encoded string) (ed25519.PrivateKey, error) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimSpace(encoded))
	if err != nil {
		return nil, ErrInvalidPrivateKey
	}
	switch len(raw) {
	case ed25519.PrivateKeySize:
		return ed25519.PrivateKey(raw), nil
	case ed25519.SeedSize:
		return ed25519.NewKeyFromSeed(raw), nil
	default:
		return nil, ErrInvalidPrivateKey
	}
}

// GenerateLicenseID creates a random opaque license identifier ("lic_<32 hex chars>").
func GenerateLicenseID() (string, error) {
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("generate license id: %w", err)
	}
	return "lic_" + hex.EncodeToString(buf), nil
}

// Sign validates payload, encodes it as base64url JSON, and produces a signed
// token in the format: SX1.<base64url(json_payload)>.<base64url(ed25519_sig)>.
//
// The Ed25519 signature covers the ASCII string "SX1." + encodedPayload,
// binding the version prefix to the exact encoded bytes on the wire.
func Sign(priv ed25519.PrivateKey, payload Payload) (string, error) {
	if len(priv) != ed25519.PrivateKeySize {
		return "", ErrInvalidPrivateKey
	}
	if err := ValidatePayload(payload); err != nil {
		return "", err
	}

	jsonBytes, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("marshal license payload: %w", err)
	}

	encodedPayload := base64.RawURLEncoding.EncodeToString(jsonBytes)
	signingInput := TokenPrefix + "." + encodedPayload
	sig := ed25519.Sign(priv, []byte(signingInput))
	encodedSig := base64.RawURLEncoding.EncodeToString(sig)

	return signingInput + "." + encodedSig, nil
}
