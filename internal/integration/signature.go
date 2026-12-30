package integration

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

// ============================================================
// 横切关注点：SignatureVerifier
// 所有集成的 Webhook 签名验证统一接口。
//
// 设计原则：
//   - 每个集成只需实现 Verify(body, header) error
//   - Driver 不关心算法，只关心 Verify 结果
//   - Go 官方推荐：返回 error 而非 bool，便于日志区分错误原因
//   - 构造时初始化 secret，不在每个请求中重复传 string
// ============================================================

// SignatureVerifier 验证 Webhook HTTP 请求的签名。
type SignatureVerifier interface {
	// Verify 验证 body 与 header 中的签名是否匹配。
	// header 是 HTTP 请求头中的签名字符串（完整值，含可能的前缀）。
	// 返回 nil 表示验证通过。
	Verify(body []byte, header string) error
}

// 签名验证错误定义（粒度错误类型，便于日志/告警分类）
var (
	ErrEmptySignature    = errors.New("signature: empty signature header")
	ErrEmptySecret       = errors.New("signature: empty secret")
	ErrInvalidEncoding   = errors.New("signature: invalid hex encoding")
	ErrInvalidSignature  = errors.New("signature: signature mismatch")
	ErrInvalidLength     = errors.New("signature: invalid signature length")
	ErrUnsupportedScheme = errors.New("signature: unsupported signature scheme")
)

// ============================================================
// HMACVerifier — 通用 HMAC-SHA256 签名验证器
//
// 支持多种签名格式：
//   - "sha256=xxxxxxxx"  （GitHub 风格）
//   - "xxxxxxxx"          （GitLab 风格，裸 hex）
//   - "t=xxx,v1=xxxx"     （Stripe 风格，不在本实现范围内）
//
// 通过在 New 调用时传入 Secret 和 Options，由工厂方法确定行为。
// ============================================================

// HMACSignatureFormat 定义期望的签名格式
type HMACSignatureFormat int

const (
	// SignatureFormatRaw — 裸 hex 编码签名，"xxxx"
	SignatureFormatRaw HMACSignatureFormat = iota
	// SignatureFormatSHA256 — "sha256=xxxx"
	SignatureFormatSHA256
)

// HMACVerifier 实现通用 HMAC-SHA256 签名验证
type HMACVerifier struct {
	secret []byte
	format HMACSignatureFormat
}

// NewHMACVerifier 创建 HMAC 签名验证器。
// secret 为 HMAC 密钥，format 指定期望的签名头格式。
func NewHMACVerifier(secret string, format HMACSignatureFormat) (*HMACVerifier, error) {
	if secret == "" {
		return nil, ErrEmptySecret
	}
	return &HMACVerifier{
		secret: []byte(secret),
		format: format,
	}, nil
}

// NewHMACVerifierRaw 是 NewHMACVerifier(secret, SignatureFormatRaw) 的便捷方法。
func NewHMACVerifierRaw(secret string) (*HMACVerifier, error) {
	return NewHMACVerifier(secret, SignatureFormatRaw)
}

// NewHMACVerifierSHA256 是 NewHMACVerifier(secret, SignatureFormatSHA256) 的便捷方法。
func NewHMACVerifierSHA256(secret string) (*HMACVerifier, error) {
	return NewHMACVerifier(secret, SignatureFormatSHA256)
}

// Verify 验证 body 与 header 中的 HMAC-SHA256 签名是否匹配。
func (v *HMACVerifier) Verify(body []byte, header string) error {
	if len(v.secret) == 0 {
		return ErrEmptySecret
	}
	if header == "" {
		return ErrEmptySignature
	}

	sig := v.extractSignature(header)
	if sig == "" {
		return ErrInvalidSignature
	}

	expected := v.computeHMAC(body)
	if !hmac.Equal([]byte(sig), []byte(expected)) {
		return ErrInvalidSignature
	}
	return nil
}

// extractSignature 从 header 中提取 hex 签名值。
func (v *HMACVerifier) extractSignature(header string) string {
	switch v.format {
	case SignatureFormatSHA256:
		// 格式: "sha256=xxxx" 或 "sha256=XXXXXXXX"
		if len(header) > 7 && strings.EqualFold(header[:7], "sha256=") {
			return header[7:]
		}
		return ""
	case SignatureFormatRaw:
		// 裸 hex 编码签名
		return header
	default:
		return ""
	}
}

// computeHMAC 计算 body 的 HMAC-SHA256 hex 签名。
func (v *HMACVerifier) computeHMAC(body []byte) string {
	mac := hmac.New(sha256.New, v.secret)
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

// ComputeHMAC 公开计算 body 的 HMAC-SHA256 hex 签名（主要用于测试）。
func (v *HMACVerifier) ComputeHMAC(body []byte) string {
	return v.computeHMAC(body)
}
