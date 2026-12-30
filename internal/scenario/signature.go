package scenario

import (
	"crypto"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"time"
)

// ──────────────────────────────────────────────────────────────────────────
// P1-2: 场景包签名验真与权限控制
// ──────────────────────────────────────────────────────────────────────────
//
// 签名机制设计：
//   - 签名对象：manifest.json 中除 signature 字段外的所有内容
//   - 算法：RS256（RSA-PKCS1v15-SHA256）/ ES256（ECDSA-SHA256）/ Ed25519
//   - 密钥：通过 PEM 编码的公钥/私钥
//   - 验真流程：导入场景包时，若 manifest 含 signature 字段，则验证签名
//
// 安全考虑：
//   - 签名是可选的：本地开发可跳过（manifest 无 signature 字段时不报错）
//   - 生产环境可通过配置强制要求签名（enforce_signature=true）
//   - 公钥通过配置文件或 API 注册到信任库

// SignManifest 对 manifest 数据签名
//
// 参数：
//   - manifestData: 原始 manifest JSON（含 signature 字段时会被剔除后再签名）
//   - algorithm: "RS256" / "ES256" / "Ed25519"
//   - keyID: 签名密钥 ID（用于验真时查找对应公钥）
//   - issuedBy: 签发者标识
//   - privateKeyPEM: PEM 编码的私钥
func SignManifest(manifestData []byte, algorithm, keyID, issuedBy, privateKeyPEM string) (*PackageSignature, error) {
	// 剔除 signature 字段后计算签名
	canonical, err := canonicalizeForSigning(manifestData)
	if err != nil {
		return nil, fmt.Errorf("canonicalize manifest: %w", err)
	}

	digest := sha256.Sum256(canonical)

	sig := &PackageSignature{
		Algorithm: algorithm,
		KeyID:     keyID,
		IssuedBy:  issuedBy,
		IssuedAt:  time.Now().Unix(),
	}

	switch algorithm {
	case "RS256":
		key, err := parseRSAPrivateKey(privateKeyPEM)
		if err != nil {
			return nil, fmt.Errorf("parse RSA private key: %w", err)
		}
		signature, err := rsa.SignPKCS1v15(rand.Reader, key, crypto.SHA256, digest[:])
		if err != nil {
			return nil, fmt.Errorf("RSA sign: %w", err)
		}
		sig.Value = base64.StdEncoding.EncodeToString(signature)

	case "ES256":
		key, err := parseECDSAPrivateKey(privateKeyPEM)
		if err != nil {
			return nil, fmt.Errorf("parse ECDSA private key: %w", err)
		}
		signature, err := ecdsa.SignASN1(rand.Reader, key, digest[:])
		if err != nil {
			return nil, fmt.Errorf("ECDSA sign: %w", err)
		}
		sig.Value = base64.StdEncoding.EncodeToString(signature)

	case "Ed25519":
		key, err := parseEd25519PrivateKey(privateKeyPEM)
		if err != nil {
			return nil, fmt.Errorf("parse Ed25519 private key: %w", err)
		}
		signature := ed25519.Sign(key, canonical)
		sig.Value = base64.StdEncoding.EncodeToString(signature)

	default:
		return nil, fmt.Errorf("unsupported signature algorithm: %s (supported: RS256, ES256, Ed25519)", algorithm)
	}

	return sig, nil
}

// VerifyPackageSignature 验证场景包签名
//
// 参数：
//   - manifestData: 原始 manifest JSON（含 signature 字段）
//   - publicKeyPEM: PEM 编码的公钥
//
// 返回：
//   - verified: 签名是否有效（manifest 无 signature 字段时返回 false, nil）
//   - err: 验证过程中的错误（如密钥解析失败）
func VerifyPackageSignature(manifestData []byte, publicKeyPEM string) (verified bool, err error) {
	// 解析 manifest 提取 signature
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(manifestData, &raw); err != nil {
		return false, fmt.Errorf("parse manifest for signature: %w", err)
	}

	sigRaw, hasSig := raw["signature"]
	if !hasSig || string(sigRaw) == "null" {
		// 无签名字段，不验真（签名可选）
		return false, nil
	}

	var sig PackageSignature
	if err := json.Unmarshal(sigRaw, &sig); err != nil {
		return false, fmt.Errorf("parse signature: %w", err)
	}

	if sig.Value == "" || sig.Algorithm == "" {
		return false, fmt.Errorf("signature field present but incomplete (missing algorithm or value)")
	}

	// 剔除 signature 字段后计算摘要
	canonical, err := canonicalizeForSigning(manifestData)
	if err != nil {
		return false, fmt.Errorf("canonicalize manifest: %w", err)
	}

	digest := sha256.Sum256(canonical)
	sigBytes, err := base64.StdEncoding.DecodeString(sig.Value)
	if err != nil {
		return false, fmt.Errorf("decode signature base64: %w", err)
	}

	switch sig.Algorithm {
	case "RS256":
		key, err := parseRSAPublicKey(publicKeyPEM)
		if err != nil {
			return false, fmt.Errorf("parse RSA public key: %w", err)
		}
		if err := rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], sigBytes); err != nil {
			return false, nil // 签名不匹配，非错误
		}
		return true, nil

	case "ES256":
		key, err := parseECDSAPublicKey(publicKeyPEM)
		if err != nil {
			return false, fmt.Errorf("parse ECDSA public key: %w", err)
		}
		if !ecdsa.VerifyASN1(key, digest[:], sigBytes) {
			return false, nil
		}
		return true, nil

	case "Ed25519":
		key, err := parseEd25519PublicKey(publicKeyPEM)
		if err != nil {
			return false, fmt.Errorf("parse Ed25519 public key: %w", err)
		}
		if !ed25519.Verify(key, canonical, sigBytes) {
			return false, nil
		}
		return true, nil

	default:
		return false, fmt.Errorf("unsupported signature algorithm: %s", sig.Algorithm)
	}
}

// HasSignature 检查 manifest 数据是否包含签名字段
func HasSignature(manifestData []byte) bool {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(manifestData, &raw); err != nil {
		return false
	}
	sigRaw, ok := raw["signature"]
	return ok && string(sigRaw) != "null"
}

// ─── 内部辅助函数 ────────────────────────────────────────────────────────

// canonicalizeForSigning 剔除 signature 字段并重新序列化 manifest
//
// 签名对象是 manifest.json 中除 "signature" 外的所有字段。
// 剔除后重新 JSON 序列化（key 按字典序排列），确保签名一致性。
func canonicalizeForSigning(manifestData []byte) ([]byte, error) {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(manifestData, &raw); err != nil {
		return nil, fmt.Errorf("unmarshal manifest: %w", err)
	}

	// 剔除 signature 字段
	delete(raw, "signature")

	// 重新序列化（key 按字典序排列，保证跨平台一致性）
	canonical, err := json.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("marshal canonical manifest: %w", err)
	}
	return canonical, nil
}

// ─── 密钥解析辅助函数 ────────────────────────────────────────────────────

func parseRSAPublicKey(pemStr string) (*rsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		// 尝试解析 PKCS1 公钥
		if rsaPub, err2 := x509.ParsePKCS1PublicKey(block.Bytes); err2 == nil {
			return rsaPub, nil
		}
		return nil, fmt.Errorf("parse PKIX public key: %w", err)
	}
	rsaPub, ok := pub.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("not an RSA public key")
	}
	return rsaPub, nil
}

func parseRSAPrivateKey(pemStr string) (*rsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		// 尝试 PKCS8
		pkcs8Key, err2 := x509.ParsePKCS8PrivateKey(block.Bytes)
		if err2 != nil {
			return nil, fmt.Errorf("parse RSA private key: %w (pkcs1: %v, pkcs8: %v)", err, err, err2)
		}
		rsaKey, ok := pkcs8Key.(*rsa.PrivateKey)
		if !ok {
			return nil, fmt.Errorf("PKCS8 key is not RSA")
		}
		return rsaKey, nil
	}
	return key, nil
}

func parseECDSAPublicKey(pemStr string) (*ecdsa.PublicKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse PKIX public key: %w", err)
	}
	ecdsaPub, ok := pub.(*ecdsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("not an ECDSA public key")
	}
	return ecdsaPub, nil
}

func parseECDSAPrivateKey(pemStr string) (*ecdsa.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}
	pkcs8Key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		// 尝试 SEC1
		if sec1Key, err2 := x509.ParseECPrivateKey(block.Bytes); err2 == nil {
			return sec1Key, nil
		}
		return nil, fmt.Errorf("parse ECDSA private key: %w", err)
	}
	ecdsaKey, ok := pkcs8Key.(*ecdsa.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("PKCS8 key is not ECDSA")
	}
	return ecdsaKey, nil
}

func parseEd25519PublicKey(pemStr string) (ed25519.PublicKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}
	pub, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse PKIX public key: %w", err)
	}
	edKey, ok := pub.(ed25519.PublicKey)
	if !ok {
		return nil, fmt.Errorf("not an Ed25519 public key")
	}
	return edKey, nil
}

func parseEd25519PrivateKey(pemStr string) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode([]byte(pemStr))
	if block == nil {
		return nil, fmt.Errorf("failed to decode PEM block")
	}
	pkcs8Key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("parse Ed25519 private key: %w", err)
	}
	edKey, ok := pkcs8Key.(ed25519.PrivateKey)
	if !ok {
		return nil, fmt.Errorf("PKCS8 key is not Ed25519")
	}
	return edKey, nil
}
