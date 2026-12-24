package payments

import (
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"strings"
)

var ErrInvalidProof = errors.New("invalid hardware signature proof")

// ProofPayload formats the exact string signed by Android Keystore / iOS Secure Enclave.
func ProofPayload(paymentID, digits, authMethod string) string {
	return fmt.Sprintf("%s|%s|%s", strings.TrimSpace(paymentID), strings.TrimSpace(digits), normalizeAuthMethod(authMethod))
}

// ValidatePublicKeyPEM verifies that publicKeyPEM contains a valid PKIX ECDSA public key.
func ValidatePublicKeyPEM(publicKeyPEM string) error {
	_, err := parseECDSAPublicKeyPEM(publicKeyPEM)
	return err
}

func parseECDSAPublicKeyPEM(publicKeyPEM string) (*ecdsa.PublicKey, error) {
	publicKeyPEM = strings.TrimSpace(publicKeyPEM)
	if publicKeyPEM == "" {
		return nil, ErrInvalidProof
	}
	block, _ := pem.Decode([]byte(publicKeyPEM))
	if block == nil {
		return nil, fmt.Errorf("%w: invalid PEM block", ErrInvalidProof)
	}
	parsed, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("%w: parse public key: %v", ErrInvalidProof, err)
	}
	pub, ok := parsed.(*ecdsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("%w: expected ECDSA public key", ErrInvalidProof)
	}
	return pub, nil
}

// VerifyHardwareProof verifies a Base64-encoded ECDSA SHA-256 ASN.1 signature against a PEM public key.
func VerifyHardwareProof(publicKeyPEM, paymentID, digits, authMethod, signatureBase64 string) error {
	signatureBase64 = strings.TrimSpace(signatureBase64)
	if signatureBase64 == "" {
		return ErrInvalidProof
	}
	pub, err := parseECDSAPublicKeyPEM(publicKeyPEM)
	if err != nil {
		return err
	}

	sigBytes, err := base64.StdEncoding.DecodeString(signatureBase64)
	if err != nil {
		return fmt.Errorf("%w: invalid base64 signature", ErrInvalidProof)
	}
	digest := sha256.Sum256([]byte(ProofPayload(paymentID, digits, authMethod)))
	if !ecdsa.VerifyASN1(pub, digest[:], sigBytes) {
		return ErrInvalidProof
	}
	return nil
}
