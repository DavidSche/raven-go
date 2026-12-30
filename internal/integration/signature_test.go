package integration

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

// ==================== NewHMACVerifier 测试 ====================

func TestNewHMACVerifier(t *testing.T) {
	v, err := NewHMACVerifier("mysecret", SignatureFormatSHA256)
	if err != nil {
		t.Fatalf("NewHMACVerifier returned error: %v", err)
	}
	if v == nil {
		t.Fatal("NewHMACVerifier returned nil")
	}
	if string(v.secret) != "mysecret" {
		t.Errorf("secret = %q, want %q", string(v.secret), "mysecret")
	}
	if v.format != SignatureFormatSHA256 {
		t.Errorf("format = %d, want %d", v.format, SignatureFormatSHA256)
	}
}

func TestNewHMACVerifier_EmptySecret(t *testing.T) {
	v, err := NewHMACVerifier("", SignatureFormatSHA256)
	if err != ErrEmptySecret {
		t.Errorf("expected ErrEmptySecret, got %v", err)
	}
	if v != nil {
		t.Error("expected nil verifier on empty secret")
	}
}

func TestNewHMACVerifierRaw(t *testing.T) {
	v, err := NewHMACVerifierRaw("secret")
	if err != nil {
		t.Fatalf("NewHMACVerifierRaw: %v", err)
	}
	if v.format != SignatureFormatRaw {
		t.Errorf("format = %d, want %d", v.format, SignatureFormatRaw)
	}
}

func TestNewHMACVerifierSHA256(t *testing.T) {
	v, err := NewHMACVerifierSHA256("secret")
	if err != nil {
		t.Fatalf("NewHMACVerifierSHA256: %v", err)
	}
	if v.format != SignatureFormatSHA256 {
		t.Errorf("format = %d, want %d", v.format, SignatureFormatSHA256)
	}
}

// ==================== Verify — SHA256 Format 测试 ====================

func TestHMACVerifier_Verify_SHA256Format(t *testing.T) {
	secret := "test-secret-123"
	v, err := NewHMACVerifierSHA256(secret)
	if err != nil {
		t.Fatalf("NewHMACVerifierSHA256: %v", err)
	}

	body := []byte(`{"event":"test","data":"hello"}`)
	expected := computeHMACString(secret, body)
	header := "sha256=" + expected

	if err := v.Verify(body, header); err != nil {
		t.Errorf("Verify returned error: %v", err)
	}
}

func TestHMACVerifier_Verify_SHA256Format_Lowercase(t *testing.T) {
	secret := "secret"
	v, _ := NewHMACVerifierSHA256(secret)

	body := []byte(`{"key":"value"}`)
	expected := computeHMACString(secret, body)

	// "sha256=..." should be case-insensitive for the prefix
	header := "SHA256=" + expected
	if err := v.Verify(body, header); err != nil {
		t.Errorf("Verify with uppercase SHA256 prefix returned error: %v", err)
	}
}

func TestHMACVerifier_Verify_SHA256Format_WrongSignature(t *testing.T) {
	secret := "secret"
	v, _ := NewHMACVerifierSHA256(secret)

	body := []byte(`{"event":"test"}`)
	// Use a wrong signature
	header := "sha256=0000000000000000000000000000000000000000000000000000000000000000"

	if err := v.Verify(body, header); err != ErrInvalidSignature {
		t.Errorf("expected ErrInvalidSignature, got %v", err)
	}
}

func TestHMACVerifier_Verify_SHA256Format_InvalidPrefix(t *testing.T) {
	v, _ := NewHMACVerifierSHA256("secret")

	body := []byte(`test`)
	// No valid prefix — extractSignature returns ""
	header := "invalid_prefix_xxxx"
	if err := v.Verify(body, header); err != ErrInvalidSignature {
		t.Errorf("expected ErrInvalidSignature for bad prefix, got %v", err)
	}
}

// ==================== Verify — Raw Format 测试 ====================

func TestHMACVerifier_Verify_RawFormat(t *testing.T) {
	secret := "my-raw-secret"
	v, err := NewHMACVerifierRaw(secret)
	if err != nil {
		t.Fatalf("NewHMACVerifierRaw: %v", err)
	}

	body := []byte("raw body content")
	expected := computeHMACString(secret, body)

	if err := v.Verify(body, expected); err != nil {
		t.Errorf("Verify with raw format returned error: %v", err)
	}
}

func TestHMACVerifier_Verify_RawFormat_WrongSignature(t *testing.T) {
	secret := "my-raw-secret"
	v, _ := NewHMACVerifierRaw(secret)

	body := []byte("raw body")
	wrongSig := "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

	if err := v.Verify(body, wrongSig); err != ErrInvalidSignature {
		t.Errorf("expected ErrInvalidSignature, got %v", err)
	}
}

// ==================== Verify — Error paths 测试 ====================

func TestHMACVerifier_Verify_EmptySecretAfterConstruction(t *testing.T) {
	// Create verifier with non-empty secret, then zero it out to test defensive check
	v, _ := NewHMACVerifierRaw("valid-secret")
	v.secret = nil

	body := []byte("test")
	if err := v.Verify(body, "sig"); err != ErrEmptySecret {
		t.Errorf("expected ErrEmptySecret after secret cleared, got %v", err)
	}
}

func TestHMACVerifier_Verify_EmptyHeader(t *testing.T) {
	v, _ := NewHMACVerifierRaw("secret")
	body := []byte("test")

	if err := v.Verify(body, ""); err != ErrEmptySignature {
		t.Errorf("expected ErrEmptySignature, got %v", err)
	}
}

func TestHMACVerifier_Verify_EmptyHeader_SHA256Format(t *testing.T) {
	v, _ := NewHMACVerifierSHA256("secret")
	body := []byte("test")

	if err := v.Verify(body, ""); err != ErrEmptySignature {
		t.Errorf("expected ErrEmptySignature, got %v", err)
	}
}

// ==================== ComputeHMAC 测试 ====================

func TestHMACVerifier_ComputeHMAC(t *testing.T) {
	secret := "compute-test"
	v, _ := NewHMACVerifierRaw(secret)

	body := []byte("hello world")
	got := v.ComputeHMAC(body)

	expected := computeHMACString(secret, body)
	if got != expected {
		t.Errorf("ComputeHMAC = %q, want %q", got, expected)
	}
}

// ==================== Same body with different secrets 测试 ====================

func TestHMACVerifier_DifferentSecrets(t *testing.T) {
	body := []byte("same body")

	v1, _ := NewHMACVerifierRaw("secret1")
	v2, _ := NewHMACVerifierRaw("secret2")

	sig1 := v1.ComputeHMAC(body)
	sig2 := v2.ComputeHMAC(body)

	if sig1 == sig2 {
		t.Error("signatures with different secrets should differ")
	}
}

// ==================== 辅助函数 ====================

// computeHMACString computes the HMAC-SHA256 hex string for testing.
func computeHMACString(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}
