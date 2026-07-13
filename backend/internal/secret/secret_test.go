package secret

import (
	"strings"
	"testing"
)

func TestAESGCMSealerEncryptsAndDecryptsValue(t *testing.T) {
	t.Parallel()

	sealer, err := NewAESGCMSealerFromString("0123456789abcdef0123456789abcdef")
	if err != nil {
		t.Fatalf("NewAESGCMSealerFromString returned error: %v", err)
	}

	sealed, err := sealer.Seal("sk-test-secret")
	if err != nil {
		t.Fatalf("Seal returned error: %v", err)
	}
	if sealed == "" || strings.Contains(sealed, "sk-test-secret") {
		t.Fatalf("sealed value = %q, want non-empty encrypted value without plaintext", sealed)
	}

	opened, err := sealer.Open(sealed)
	if err != nil {
		t.Fatalf("Open returned error: %v", err)
	}
	if opened != "sk-test-secret" {
		t.Fatalf("opened = %q, want plaintext", opened)
	}
}

func TestAESGCMSealerRejectsMissingKey(t *testing.T) {
	t.Parallel()

	if _, err := NewAESGCMSealerFromString(""); err == nil {
		t.Fatal("NewAESGCMSealerFromString returned nil error, want missing key error")
	}
}

func TestKeyPrefixSuffixRedactsSecret(t *testing.T) {
	t.Parallel()

	prefix, suffix := PrefixSuffix("sk-abcdefghijklmnopqrstuvwxyz")
	if prefix != "sk-a" || suffix != "wxyz" {
		t.Fatalf("prefix=%q suffix=%q", prefix, suffix)
	}
}
