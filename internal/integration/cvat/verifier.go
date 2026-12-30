package cvat

import (
	"github.com/DavidSche/raven-go/internal/integration"
)

// CVATHMACVerifier 实现 CVAT Webhook 的 HMAC-SHA256 签名验证。
//
// CVAT 的签名头为 X-Signature-256，值为裸 hex 编码的 HMAC-SHA256 签名。
// 使用 integration.SignatureVerifier 接口实现，便于未来协议升级。
type CVATHMACVerifier struct {
	inner *integration.HMACVerifier
}

// NewCVATHMACVerifier 创建 CVAT Webhook HMAC 验证器。
// secret 为 CVAT Webhook 配置中设置的共享密钥。
func NewCVATHMACVerifier(secret string) (*CVATHMACVerifier, error) {
	inner, err := integration.NewHMACVerifierRaw(secret)
	if err != nil {
		return nil, err
	}
	return &CVATHMACVerifier{inner: inner}, nil
}

// Verify 验证 body 与 X-Signature-256 头中的签名。
func (v *CVATHMACVerifier) Verify(body []byte, header string) error {
	return v.inner.Verify(body, header)
}
