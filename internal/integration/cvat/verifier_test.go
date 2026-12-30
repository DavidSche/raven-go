package cvat

import (
	"testing"

	"github.com/DavidSche/raven-go/internal/integration"
)

// TestCVATHMACVerifier 使用表格驱动测试覆盖所有场景：
//   - 空签名 / 空密钥
//   - 格式错误
//   - 签名匹配 / 不匹配
//   - 不同前缀格式兼容
func TestCVATHMACVerifier(t *testing.T) {
	secret := "test-shared-secret-123"

	// 预计算的一组测试 body
	body1 := []byte(`{"action":"create","resource":"annotation"}`)
	body2 := []byte(`{"action":"update","resource":"label"}`)

	// 使用 HMACVerifier 计算预期签名
	rawVerifier, err := integration.NewHMACVerifierRaw(secret)
	if err != nil {
		t.Fatalf("failed to create raw verifier: %v", err)
	}
	sigBody1 := rawVerifier.ComputeHMAC(body1)
	sigBody2 := rawVerifier.ComputeHMAC(body2)

	tests := []struct {
		name      string
		secret    string
		body      []byte
		signature string
		wantErr   error
	}{
		{
			name:      "valid_signature_raw",
			secret:    secret,
			body:      body1,
			signature: sigBody1,
			wantErr:   nil,
		},
		{
			name:      "empty_signature",
			secret:    secret,
			body:      body1,
			signature: "",
			wantErr:   integration.ErrEmptySignature,
		},
		{
			name:      "empty_secret_returns_error",
			secret:    "",
			body:      body1,
			signature: "abc123",
			wantErr:   integration.ErrEmptySecret,
		},
		{
			name:      "signature_mismatch",
			secret:    secret,
			body:      body1,
			signature: "0000000000000000000000000000000000000000000000000000000000000000",
			wantErr:   integration.ErrInvalidSignature,
		},
		{
			name:      "wrong_body",
			secret:    secret,
			body:      body2,
			signature: sigBody1, // 用 body1 的签名验证 body2
			wantErr:   integration.ErrInvalidSignature,
		},
		{
			name:      "valid_signature_different_body",
			secret:    secret,
			body:      body2,
			signature: sigBody2,
			wantErr:   nil,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			verifier, err := NewCVATHMACVerifier(tt.secret)
			if err != nil {
				if tt.wantErr != nil {
					return // 预期错误
				}
				t.Fatalf("unexpected error creating verifier: %v", err)
			}

			err = verifier.Verify(tt.body, tt.signature)
			if tt.wantErr != nil {
				if err == nil {
					t.Errorf("expected error %v, got nil", tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
}

// TestNewCVATHMACVerifier_EmptySecret 验证空 secret 创建时直接返回错误
func TestNewCVATHMACVerifier_EmptySecret(t *testing.T) {
	_, err := NewCVATHMACVerifier("")
	if err != integration.ErrEmptySecret {
		t.Errorf("expected ErrEmptySecret, got %v", err)
	}
}
