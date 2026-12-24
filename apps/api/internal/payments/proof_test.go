package payments

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"testing"
)

func TestVerifyHardwareProof(t *testing.T) {
	priv, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	der, err := x509.MarshalPKIXPublicKey(&priv.PublicKey)
	if err != nil {
		t.Fatalf("marshal pubkey: %v", err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der}))

	payload := ProofPayload("pay_123", "42", "biometric")
	digest := sha256.Sum256([]byte(payload))
	sig, err := ecdsa.SignASN1(rand.Reader, priv, digest[:])
	if err != nil {
		t.Fatalf("sign: %v", err)
	}
	sigB64 := base64.StdEncoding.EncodeToString(sig)

	if err := VerifyHardwareProof(pubPEM, "pay_123", "42", "biometric", sigB64); err != nil {
		t.Fatalf("expected valid proof, got error: %v", err)
	}
	if err := VerifyHardwareProof(pubPEM, "pay_123", "99", "biometric", sigB64); err == nil {
		t.Fatalf("expected error on tampered digits")
	}
	if err := VerifyHardwareProof(pubPEM, "pay_999", "42", "biometric", sigB64); err == nil {
		t.Fatalf("expected error on tampered paymentID")
	}
}
