package model

import (
	"strings"
	"testing"

	"github.com/grouter/grouter/config"
)

func withEncryptionKey(t *testing.T, key string) {
	t.Helper()
	prev := config.C.Security.EncryptionKey
	config.C.Security.EncryptionKey = key
	t.Cleanup(func() { config.C.Security.EncryptionKey = prev })
}

func TestEncryptSecretRoundTrip(t *testing.T) {
	withEncryptionKey(t, "test-secret")

	stored, err := encryptSecret("sk-plaintext-key")
	if err != nil {
		t.Fatalf("encryptSecret returned error: %v", err)
	}
	if !strings.HasPrefix(stored, secretPrefix) {
		t.Fatalf("stored value %q must carry the %q prefix", stored, secretPrefix)
	}
	if strings.Contains(stored, "sk-plaintext-key") {
		t.Fatal("stored value must not contain the plaintext")
	}

	plain, err := decryptSecret(stored)
	if err != nil {
		t.Fatalf("decryptSecret returned error: %v", err)
	}
	if plain != "sk-plaintext-key" {
		t.Fatalf("round trip mismatch: got %q", plain)
	}
}

func TestEncryptSecretIdempotent(t *testing.T) {
	withEncryptionKey(t, "test-secret")

	stored, err := encryptSecret("sk-abc")
	if err != nil {
		t.Fatal(err)
	}
	again, err := encryptSecret(stored)
	if err != nil {
		t.Fatal(err)
	}
	if again != stored {
		t.Fatal("encrypting an already-encrypted value must be a no-op")
	}
}

func TestEncryptSecretDisabled(t *testing.T) {
	withEncryptionKey(t, "")

	stored, err := encryptSecret("sk-abc")
	if err != nil {
		t.Fatal(err)
	}
	if stored != "sk-abc" {
		t.Fatalf("without an encryption key the value must pass through, got %q", stored)
	}
	plain, err := decryptSecret("sk-abc")
	if err != nil || plain != "sk-abc" {
		t.Fatalf("plaintext must pass through decryptSecret, got %q, %v", plain, err)
	}
}

func TestDecryptSecretMissingKey(t *testing.T) {
	withEncryptionKey(t, "test-secret")
	stored, err := encryptSecret("sk-abc")
	if err != nil {
		t.Fatal(err)
	}

	config.C.Security.EncryptionKey = ""
	if _, err := decryptSecret(stored); err == nil {
		t.Fatal("decrypting without the encryption key must fail")
	}

	config.C.Security.EncryptionKey = "wrong-secret"
	if _, err := decryptSecret(stored); err == nil {
		t.Fatal("decrypting with a different encryption key must fail")
	}
}

func TestHashApiKeyDeterministic(t *testing.T) {
	if HashApiKey("sk-abc") != HashApiKey("sk-abc") {
		t.Fatal("hash must be deterministic")
	}
	if HashApiKey("sk-abc") == HashApiKey("sk-abd") {
		t.Fatal("different keys must hash differently")
	}
	if len(HashApiKey("sk-abc")) != 64 {
		t.Fatal("hash must be a 64-char hex sha256")
	}
}
