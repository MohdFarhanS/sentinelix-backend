package main

import (
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/MohdFarhanS/sentinelix-backend/pkg/license"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "error: %v\n", err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		printUsage(stderr)
		return errors.New("subcommand is required (generate-keypair | sign | verify)")
	}

	switch args[0] {
	case "generate-keypair":
		return runGenerateKeypair(args[1:], stdout, stderr)
	case "sign":
		return runSign(args[1:], stdout, stderr)
	case "verify":
		return runVerify(args[1:], stdout, stderr)
	case "-h", "--help", "help":
		printUsage(stdout)
		return nil
	default:
		printUsage(stderr)
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func printUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `SentinelIX Offline Ed25519 License Keygen (Vendor-Only Tool)

Usage:
  keygen generate-keypair [-out <private-key-file>] [-force]
  keygen sign -customer <name> -tier <trial|pro|agency> [-key-file <path>] [options]
  keygen verify -token <SX1...> [-pub <base64url> | -pub-file <path>] [-build-date <RFC3339>]

Notes:
  - Keep the Ed25519 private key strictly offline and NEVER commit it to git.
  - For 'sign', pass -key-file or set SENTINELIX_SIGNING_KEY in the environment.`)
}

func runGenerateKeypair(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("generate-keypair", flag.ContinueOnError)
	fs.SetOutput(stderr)
	outPath := fs.String("out", "", "path to write base64url Ed25519 private key (mode 0600)")
	force := fs.Bool("force", false, "overwrite existing file at -out")

	if err := fs.Parse(args); err != nil {
		return err
	}

	pub, priv, err := license.GenerateKeyPair()
	if err != nil {
		return err
	}
	defer clear(priv)

	pubEnc := license.EncodePublicKey(pub)
	privEnc := license.EncodePrivateKey(priv)

	if *outPath != "" {
		if !*force {
			if _, statErr := os.Stat(*outPath); statErr == nil {
				return fmt.Errorf("file %q already exists (pass -force to overwrite)", *outPath)
			}
		}
		if err := os.WriteFile(*outPath, []byte(privEnc+"\n"), 0o600); err != nil {
			return fmt.Errorf("write private key: %w", err)
		}
		_, _ = fmt.Fprintf(stderr, "Private key written to %s (mode 0600). Keep it offline and never commit it.\n", *outPath)
		_, _ = fmt.Fprintf(stdout, "PUBLIC_KEY=%s\n", pubEnc)
		return nil
	}

	_, _ = fmt.Fprintln(stderr, "WARNING: Printing private key to stdout. Store it offline and NEVER commit it to git.")
	_, _ = fmt.Fprintf(stdout, "PRIVATE_KEY=%s\n", privEnc)
	_, _ = fmt.Fprintf(stdout, "PUBLIC_KEY=%s\n", pubEnc)
	return nil
}

func runSign(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("sign", flag.ContinueOnError)
	fs.SetOutput(stderr)

	keyFile := fs.String("key-file", "", "path to base64url Ed25519 private key file (or set SENTINELIX_SIGNING_KEY)")
	customer := fs.String("customer", "", "customer or organization name (required)")
	tierStr := fs.String("tier", "", "license tier: trial | pro | agency (required)")
	licenseID := fs.String("id", "", "optional license ID (auto-generated if omitted)")
	seats := fs.Int("seats", -1, "max seats (0 = unlimited; -1 = tier default)")
	deployments := fs.Int("deployments", -1, "max deployments (-1 = tier default)")
	whiteLabel := fs.String("white-label", "auto", "enable white-label branding: auto | true | false")
	hideAttribution := fs.String("hide-attribution", "auto", "hide SentinelIX attribution: auto | true | false")
	days := fs.Int("days", 0, "validity / updates coverage in days (0 = tier default: 14 trial, 365 pro/agency)")
	issuedAtStr := fs.String("issued-at", "", "optional RFC3339 issue timestamp (defaults to now UTC)")

	if err := fs.Parse(args); err != nil {
		return err
	}

	if strings.TrimSpace(*customer) == "" {
		return errors.New("-customer is required")
	}

	tier := license.Tier(strings.ToLower(strings.TrimSpace(*tierStr)))
	if tier != license.TierTrial && tier != license.TierPro && tier != license.TierAgency {
		return fmt.Errorf("invalid -tier %q (must be trial, pro, or agency)", *tierStr)
	}

	priv, err := loadPrivateKey(*keyFile)
	if err != nil {
		return err
	}
	defer clear(priv)

	id := strings.TrimSpace(*licenseID)
	if id == "" {
		id, err = license.GenerateLicenseID()
		if err != nil {
			return err
		}
	}

	issuedAt := time.Now().UTC().Truncate(time.Second)
	if strings.TrimSpace(*issuedAtStr) != "" {
		parsed, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(*issuedAtStr))
		if parseErr != nil {
			return fmt.Errorf("invalid -issued-at: %w", parseErr)
		}
		issuedAt = parsed.UTC()
	}

	maxSeats := *seats
	if maxSeats == -1 {
		switch tier {
		case license.TierAgency:
			maxSeats = 0
		default:
			maxSeats = 10
		}
	}

	maxDeployments := *deployments
	if maxDeployments == -1 {
		switch tier {
		case license.TierAgency:
			maxDeployments = 10
		default:
			maxDeployments = 1
		}
	}

	wl, err := parseTriBool(*whiteLabel, true)
	if err != nil {
		return fmt.Errorf("invalid -white-label: %w", err)
	}

	ha, err := parseTriBool(*hideAttribution, tier == license.TierAgency)
	if err != nil {
		return fmt.Errorf("invalid -hide-attribution: %w", err)
	}

	durationDays := *days
	if durationDays < 0 {
		return errors.New("-days must be >= 0")
	}
	if durationDays == 0 {
		if tier == license.TierTrial {
			durationDays = 14
		} else {
			durationDays = 365
		}
	}

	payload := license.Payload{
		LicenseID:       id,
		Customer:        strings.TrimSpace(*customer),
		Tier:            tier,
		MaxSeats:        maxSeats,
		MaxDeployments:  maxDeployments,
		WhiteLabel:      wl,
		HideAttribution: ha,
		IssuedAt:        issuedAt,
	}

	expiry := issuedAt.AddDate(0, 0, durationDays)
	if tier == license.TierTrial {
		payload.TrialExpiresAt = &expiry
	} else {
		payload.UpdatesUntil = &expiry
	}

	token, err := license.Sign(priv, payload)
	if err != nil {
		return err
	}

	_, _ = fmt.Fprintf(stderr, "Signed %s license %s for %q (expires/updates_until: %s)\n",
		payload.Tier, payload.LicenseID, payload.Customer, expiry.Format(time.RFC3339))
	_, _ = fmt.Fprintln(stdout, token)
	return nil
}

func runVerify(args []string, stdout, stderr io.Writer) error {
	fs := flag.NewFlagSet("verify", flag.ContinueOnError)
	fs.SetOutput(stderr)

	token := fs.String("token", "", "signed SX1 license token (required)")
	pubStr := fs.String("pub", "", "optional base64url Ed25519 public key (defaults to embedded key)")
	pubFile := fs.String("pub-file", "", "optional path to base64url Ed25519 public key file")
	buildDateStr := fs.String("build-date", "", "optional RFC3339 binary build date for perpetual fallback check")

	if err := fs.Parse(args); err != nil {
		return err
	}

	if strings.TrimSpace(*token) == "" {
		return errors.New("-token is required")
	}

	var opts []license.Option
	if *pubFile != "" {
		raw, err := os.ReadFile(*pubFile)
		if err != nil {
			return fmt.Errorf("read public key file: %w", err)
		}
		pub, err := license.DecodePublicKey(string(raw))
		if err != nil {
			return err
		}
		opts = append(opts, license.WithPublicKey(pub))
	} else if strings.TrimSpace(*pubStr) != "" {
		pub, err := license.DecodePublicKey(*pubStr)
		if err != nil {
			return err
		}
		opts = append(opts, license.WithPublicKey(pub))
	}

	if strings.TrimSpace(*buildDateStr) != "" {
		parsed, err := time.Parse(time.RFC3339, strings.TrimSpace(*buildDateStr))
		if err != nil {
			return fmt.Errorf("invalid -build-date: %w", err)
		}
		opts = append(opts, license.WithBuildDate(parsed))
	}

	verifier, err := license.NewVerifier(opts...)
	if err != nil {
		return err
	}

	state, verifyErr := verifier.Verify(*token)
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	_ = enc.Encode(state)

	if verifyErr != nil {
		return verifyErr
	}
	if !state.Valid {
		return fmt.Errorf("license is not active (status=%s)", state.Status)
	}
	return nil
}

func loadPrivateKey(keyFile string) (ed25519.PrivateKey, error) {
	if strings.TrimSpace(keyFile) != "" {
		raw, err := os.ReadFile(strings.TrimSpace(keyFile))
		if err != nil {
			return nil, fmt.Errorf("read private key file: %w", err)
		}
		defer clear(raw)
		return license.DecodePrivateKey(string(raw))
	}

	envKey := strings.TrimSpace(os.Getenv("SENTINELIX_SIGNING_KEY"))
	if envKey == "" {
		return nil, errors.New("signing key required: pass -key-file or set SENTINELIX_SIGNING_KEY")
	}
	return license.DecodePrivateKey(envKey)
}

func parseTriBool(raw string, defaultVal bool) (bool, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || trimmed == "auto" {
		return defaultVal, nil
	}
	return strconv.ParseBool(trimmed)
}
