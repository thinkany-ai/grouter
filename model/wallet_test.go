package model

import (
	"regexp"
	"testing"
)

func TestRedemptionCodeHashIsNormalized(t *testing.T) {
	a := hashRedemptionCode("gr-abcdef-123456 ")
	b := hashRedemptionCode(" GR-ABCDEF-123456")
	if a != b {
		t.Fatal("equivalent redemption codes should produce the same hash")
	}
}

func TestGenerateRedemptionCode(t *testing.T) {
	code, err := generateRedemptionCode()
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^GR-[0-9A-F]{6}(?:-[0-9A-F]{6}){3}$`).MatchString(code) {
		t.Fatalf("unexpected redemption code format: %s", code)
	}
}

func TestRedemptionCodeEncryptionRoundTrip(t *testing.T) {
	ciphertext, err := encryptValue("GR-ABCDEF-123456-789ABC-DEF012", "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	if ciphertext == "GR-ABCDEF-123456-789ABC-DEF012" {
		t.Fatal("ciphertext must not contain the plaintext code")
	}
	plaintext, err := decryptValue(ciphertext, "test-secret")
	if err != nil {
		t.Fatal(err)
	}
	if plaintext != "GR-ABCDEF-123456-789ABC-DEF012" {
		t.Fatalf("unexpected plaintext %q", plaintext)
	}
	if _, err := decryptValue(ciphertext, "wrong-secret"); err == nil {
		t.Fatal("decrypting with a different secret should fail")
	}
}
