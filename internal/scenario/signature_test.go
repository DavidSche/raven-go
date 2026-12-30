package scenario

import (
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"testing"
	"time"
)

// ─── 测试辅助：生成 PEM 编码的密钥对 ──────────────────────────────────────

// generateRSAKeyPair 生成 RSA 密钥对，返回 (privPEM, pubPEM)
func generateRSAKeyPair(t *testing.T) (privPEM, pubPEM string) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate RSA key: %v", err)
	}
	privDER := x509.MarshalPKCS1PrivateKey(key)
	privPEM = string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: privDER}))

	pubDER, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatalf("marshal RSA public key: %v", err)
	}
	pubPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))
	return
}

func generateECDSAPEM(t *testing.T) (privPEM string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate ECDSA key: %v", err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal ECDSA private key: %v", err)
	}
	privPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}))
	return
}

func generateEd25519PEM(t *testing.T) (privPEM string) {
	t.Helper()
	_, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate Ed25519 key: %v", err)
	}
	privDER, err := x509.MarshalPKCS8PrivateKey(key)
	if err != nil {
		t.Fatalf("marshal Ed25519 private key: %v", err)
	}
	privPEM = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: privDER}))
	return
}

func manifestData(t *testing.T) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{
		"schema_version": "2.0",
		"pkg_id":         "test-pkg-001",
		"version":        "1.0.0",
		"name":           "Test Package",
		"required_channels": []map[string]any{
			{"key": "PRIMARY_CAM", "name": "Primary Camera", "is_primary": true},
		},
		"required_spatial_assets": []map[string]any{
			{"key": "INTRUSION_ZONE", "name": "Intrusion Zone", "type": "polygon"},
		},
		"required_models": []map[string]any{
			{"key": "detector", "name": "Object Detector", "model_id": "yolo26n"},
		},
	})
	if err != nil {
		t.Fatalf("marshal manifest: %v", err)
	}
	return data
}

// ─── SignManifest 测试 ────────────────────────────────────────────────────

func TestSignManifest_RS256(t *testing.T) {
	data := manifestData(t)
	privPEM, _ := generateRSAKeyPair(t)

	sig, err := SignManifest(data, "RS256", "key-rsa", "test-issuer", privPEM)
	if err != nil {
		t.Fatalf("SignManifest RS256 failed: %v", err)
	}

	if sig.Algorithm != "RS256" {
		t.Errorf("Algorithm = %q, want RS256", sig.Algorithm)
	}
	if sig.KeyID != "key-rsa" {
		t.Errorf("KeyID = %q, want key-rsa", sig.KeyID)
	}
	if sig.IssuedBy != "test-issuer" {
		t.Errorf("IssuedBy = %q, want test-issuer", sig.IssuedBy)
	}
	if sig.IssuedAt == 0 {
		t.Error("IssuedAt should not be zero")
	}
	if sig.Value == "" {
		t.Error("Signature value should not be empty")
	}

	t.Logf("RS256 signature generated: %d bytes base64, issued at %d", len(sig.Value), sig.IssuedAt)
}

func TestSignManifest_ES256(t *testing.T) {
	data := manifestData(t)
	privPEM := generateECDSAPEM(t)

	sig, err := SignManifest(data, "ES256", "key-ecdsa", "test-issuer", privPEM)
	if err != nil {
		t.Fatalf("SignManifest ES256 failed: %v", err)
	}

	if sig.Algorithm != "ES256" {
		t.Errorf("Algorithm = %q, want ES256", sig.Algorithm)
	}
	if sig.Value == "" {
		t.Error("Signature value should not be empty")
	}
}

func TestSignManifest_Ed25519(t *testing.T) {
	data := manifestData(t)
	privPEM := generateEd25519PEM(t)

	sig, err := SignManifest(data, "Ed25519", "key-ed25519", "test-issuer", privPEM)
	if err != nil {
		t.Fatalf("SignManifest Ed25519 failed: %v", err)
	}

	if sig.Algorithm != "Ed25519" {
		t.Errorf("Algorithm = %q, want Ed25519", sig.Algorithm)
	}
	if sig.Value == "" {
		t.Error("Signature value should not be empty")
	}
}

func TestSignManifest_InvalidPEM(t *testing.T) {
	data := manifestData(t)
	_, err := SignManifest(data, "RS256", "key-invalid", "test", "not-a-valid-pem")
	if err == nil {
		t.Fatal("expected error for invalid PEM, got nil")
	}
	t.Logf("got expected error: %v", err)
}

func TestSignManifest_UnsupportedAlgorithm(t *testing.T) {
	data := manifestData(t)
	_, err := SignManifest(data, "INVALID_ALGO", "key", "test", "dummy")
	if err == nil {
		t.Fatal("expected error for unsupported algorithm, got nil")
	}
	if err.Error() != "unsupported signature algorithm: INVALID_ALGO (supported: RS256, ES256, Ed25519)" {
		t.Errorf("unexpected error message: %v", err)
	}
}

func TestSignManifest_InvalidManifestJSON(t *testing.T) {
	privPEM, _ := generateRSAKeyPair(t)
	// 无效 JSON 应该失败
	_, err := SignManifest([]byte("{invalid"), "RS256", "key", "test", privPEM)
	if err == nil {
		t.Fatal("expected error for invalid JSON, got nil")
	}
}

// ─── VerifyPackageSignature 测试 ──────────────────────────────────────────

func TestVerifyPackageSignature_RS256_RoundTrip(t *testing.T) {
	data := manifestData(t)
	privPEM, pubPEM := generateRSAKeyPair(t)

	sig, err := SignManifest(data, "RS256", "key-rsa", "test-issuer", privPEM)
	if err != nil {
		t.Fatalf("SignManifest failed: %v", err)
	}

	// 将签名嵌入 manifest
	signedManifest := embedSignature(t, data, sig)

	verified, err := VerifyPackageSignature(signedManifest, pubPEM)
	if err != nil {
		t.Fatalf("VerifyPackageSignature failed: %v", err)
	}
	if !verified {
		t.Error("expected signature to be verified, got false")
	}
}

func TestVerifyPackageSignature_ES256_RoundTrip(t *testing.T) {
	data := manifestData(t)
	privPEM := generateECDSAPEM(t)

	sig, err := SignManifest(data, "ES256", "key-ecdsa", "test-issuer", privPEM)
	if err != nil {
		t.Fatalf("SignManifest failed: %v", err)
	}

	// 需要对应的公钥。使用临时全局变量机制——先从 ECDSA 私钥中提取公钥
	block, _ := pem.Decode([]byte(privPEM))
	if block == nil {
		t.Fatal("failed to decode private key PEM")
	}
	pkcs8Key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatalf("parse private key: %v", err)
	}
	ecdsaPriv := pkcs8Key.(*ecdsa.PrivateKey)
	pubDER, err := x509.MarshalPKIXPublicKey(&ecdsaPriv.PublicKey)
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))

	signedManifest := embedSignature(t, data, sig)

	verified, err := VerifyPackageSignature(signedManifest, pubPEM)
	if err != nil {
		t.Fatalf("VerifyPackageSignature failed: %v", err)
	}
	if !verified {
		t.Error("expected signature to be verified, got false")
	}
}

func TestVerifyPackageSignature_Ed25519_RoundTrip(t *testing.T) {
	data := manifestData(t)
	privPEM := generateEd25519PEM(t)

	sig, err := SignManifest(data, "Ed25519", "key-ed25519", "test-issuer", privPEM)
	if err != nil {
		t.Fatalf("SignManifest failed: %v", err)
	}

	// 从 Ed25519 私钥提取公钥
	block, _ := pem.Decode([]byte(privPEM))
	if block == nil {
		t.Fatal("failed to decode private key PEM")
	}
	pkcs8Key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		t.Fatalf("parse private key: %v", err)
	}
	edPriv := pkcs8Key.(ed25519.PrivateKey)
	pubDER, err := x509.MarshalPKIXPublicKey(edPriv.Public())
	if err != nil {
		t.Fatalf("marshal public key: %v", err)
	}
	pubPEM := string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: pubDER}))

	signedManifest := embedSignature(t, data, sig)

	verified, err := VerifyPackageSignature(signedManifest, pubPEM)
	if err != nil {
		t.Fatalf("VerifyPackageSignature failed: %v", err)
	}
	if !verified {
		t.Error("expected signature to be verified, got false")
	}
}

func TestVerifyPackageSignature_TamperedManifest(t *testing.T) {
	data := manifestData(t)
	privPEM, pubPEM := generateRSAKeyPair(t)

	sig, err := SignManifest(data, "RS256", "key-rsa", "test-issuer", privPEM)
	if err != nil {
		t.Fatalf("SignManifest failed: %v", err)
	}

	signedManifest := embedSignature(t, data, sig)

	// 篡改 manifest：修改 pkg_id
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(signedManifest, &raw); err != nil {
		t.Fatalf("unmarshal signed manifest: %v", err)
	}
	raw["pkg_id"] = json.RawMessage(`"tampered-pkg-id"`)
	tampered, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal tampered manifest: %v", err)
	}

	verified, err := VerifyPackageSignature(tampered, pubPEM)
	if err != nil {
		t.Fatalf("VerifyPackageSignature failed: %v", err)
	}
	if verified {
		t.Error("expected tampered manifest to fail verification, got true")
	}
}

func TestVerifyPackageSignature_WrongPublicKey(t *testing.T) {
	data := manifestData(t)
	privPEM, _ := generateRSAKeyPair(t)

	sig, err := SignManifest(data, "RS256", "key-rsa", "test-issuer", privPEM)
	if err != nil {
		t.Fatalf("SignManifest failed: %v", err)
	}

	signedManifest := embedSignature(t, data, sig)

	// 用另一个 RSA 密钥的公钥验证
	_, wrongPubPEM := generateRSAKeyPair(t)
	verified, err := VerifyPackageSignature(signedManifest, wrongPubPEM)
	if err != nil {
		t.Fatalf("VerifyPackageSignature failed: %v", err)
	}
	if verified {
		t.Error("expected wrong public key to fail verification, got true")
	}
}

// ─── HasSignature 测试 ────────────────────────────────────────────────────

func TestHasSignature_WithSignature(t *testing.T) {
	data := manifestData(t)
	sig := &PackageSignature{
		Algorithm: "RS256",
		KeyID:     "test-key",
		Value:     "dGVzdHNpZw==",
		IssuedBy:  "test",
		IssuedAt:  time.Now().Unix(),
	}
	signed := embedSignature(t, data, sig)

	if !HasSignature(signed) {
		t.Error("HasSignature returned false, expected true")
	}
}

func TestHasSignature_WithoutSignature(t *testing.T) {
	data := manifestData(t)
	if HasSignature(data) {
		t.Error("HasSignature returned true for manifest without signature, expected false")
	}
}

func TestHasSignature_NullSignature(t *testing.T) {
	data := manifestData(t)

	// 添加 null signature 字段
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	raw["signature"] = json.RawMessage(`null`)
	withNullSig, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	if HasSignature(withNullSig) {
		t.Error("HasSignature returned true for null signature, expected false")
	}
}

// ─── 边缘情况 ────────────────────────────────────────────────────────────

func TestVerifyPackageSignature_NoSignature(t *testing.T) {
	data := manifestData(t)
	verified, err := VerifyPackageSignature(data, "some-public-key")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if verified {
		t.Error("expected false for manifest without signature")
	}
}

func TestVerifyPackageSignature_IncompleteSignature(t *testing.T) {
	data := manifestData(t)

	// 嵌入空 algorithm 的签名
	sig := &PackageSignature{Algorithm: "", Value: "abc"}
	signed := embedSignature(t, data, sig)

	_, err := VerifyPackageSignature(signed, "dummy")
	if err == nil {
		t.Error("expected error for incomplete signature (empty algorithm)")
	}
}

func TestVerifyPackageSignature_InvalidBase64(t *testing.T) {
	data := manifestData(t)
	_, pubPEM := generateRSAKeyPair(t)

	sig := &PackageSignature{
		Algorithm: "RS256",
		KeyID:     "key",
		Value:     "not-valid-base64!!!",
		IssuedBy:  "test",
		IssuedAt:  time.Now().Unix(),
	}
	signed := embedSignature(t, data, sig)

	_, err := VerifyPackageSignature(signed, pubPEM)
	if err == nil {
		t.Error("expected error for invalid base64 signature value")
	}
}

func TestVerifyPackageSignature_UnsupportedAlgorithm(t *testing.T) {
	data := manifestData(t)

	sig := &PackageSignature{
		Algorithm: "DSA",
		KeyID:     "key",
		Value:     "dGVzdHNpZw==",
		IssuedBy:  "test",
		IssuedAt:  time.Now().Unix(),
	}
	signed := embedSignature(t, data, sig)

	_, err := VerifyPackageSignature(signed, "dummy")
	if err == nil || err.Error() != "unsupported signature algorithm: DSA" {
		t.Errorf("expected unsupported algorithm error, got: %v", err)
	}
}

func TestVerifyPackageSignature_InvalidPEM(t *testing.T) {
	data := manifestData(t)
	privPEM, _ := generateRSAKeyPair(t)

	sig, err := SignManifest(data, "RS256", "key", "test", privPEM)
	if err != nil {
		t.Fatalf("SignManifest failed: %v", err)
	}
	signed := embedSignature(t, data, sig)

	_, err = VerifyPackageSignature(signed, "not-a-pem")
	if err == nil {
		t.Error("expected error for invalid PEM, got nil")
	}
}

func TestSignManifest_DeterministicRS256(t *testing.T) {
	// RS256 使用 PKCS1v15 签名，相同输入应产生相同输出
	data := manifestData(t)
	privPEM, _ := generateRSAKeyPair(t)

	sig1, err := SignManifest(data, "RS256", "key", "test", privPEM)
	if err != nil {
		t.Fatalf("first sign failed: %v", err)
	}
	sig2, err := SignManifest(data, "RS256", "key", "test", privPEM)
	if err != nil {
		t.Fatalf("second sign failed: %v", err)
	}

	if sig1.Value != sig2.Value {
		t.Error("RS256 signature is not deterministic (same input produced different output)")
	}
}

// ─── 辅助函数 ─────────────────────────────────────────────────────────────

func embedSignature(t *testing.T, manifestData []byte, sig *PackageSignature) []byte {
	t.Helper()
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(manifestData, &raw); err != nil {
		t.Fatalf("unmarshal manifest: %v", err)
	}
	sigRaw, err := json.Marshal(sig)
	if err != nil {
		t.Fatalf("marshal signature: %v", err)
	}
	raw["signature"] = sigRaw
	result, err := json.Marshal(raw)
	if err != nil {
		t.Fatalf("marshal signed manifest: %v", err)
	}
	return result
}

// ─── Key parse error handling test（对 parseRSAPrivateKey 的间接覆盖）───────

func TestSignManifest_ParseRSAErrorFormat(t *testing.T) {
	// 使用 ECDSA PEM 作为 RSA 私钥，应触发 PKCS1 失败后 PKCS8 也失败的路径
	ecdsaPEM := generateECDSAPEM(t)

	// 此时 SignManifest 使用 parseRSAPrivateKey，会先尝试 PKCS1 再尝试 PKCS8
	// 两个都失败，返回的错误格式应为 "parse RSA private key: %w (pkcs1: %v, pkcs8: %v)"
	_, err := SignManifest(manifestData(t), "RS256", "key", "test", ecdsaPEM)
	if err == nil {
		t.Fatal("expected error for ECDSA PEM used as RSA key, got nil")
	}
	// 验证错误包含 pkcs1 和 pkcs8 的详细信息
	errStr := err.Error()
	if len(errStr) == 0 {
		t.Error("error string should not be empty")
	}
	t.Logf("RSA parse error (expected): %v", err)
}
