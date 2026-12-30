// errors.go
// 错误分类模块
//
// 功能说明：
// 本模块实现了错误分类和包装机制，用于对系统中的错误进行分类处理。
// 错误分为三类：瞬态错误（可重试）、永久错误（不可恢复）、降级错误（系统降级运行）。
//
// 核心功能：
// 1. 错误分类：根据错误特征自动判断错误类型
// 2. 错误包装：将原始错误包装为分类错误，保留原始错误信息
// 3. 错误判断：提供便捷函数判断错误类型和是否可重试

package errors

import (
	"fmt"
	"net"
	"os"
	"strings"
)

// ErrorClass 错误类别枚举
type ErrorClass int

const (
	// Transient 瞬态错误：临时性错误，可以重试
	Transient ErrorClass = iota
	// Permanent 永久错误：不可恢复的错误，不应重试
	Permanent
	// Degraded 降级错误：系统降级运行，功能受限
	Degraded
)

// String 返回错误类别的字符串表示
func (c ErrorClass) String() string {
	switch c {
	case Transient:
		return "transient"
	case Permanent:
		return "permanent"
	case Degraded:
		return "degraded"
	default:
		return "unknown"
	}
}

// ClassifiedError 分类错误结构
// 包装原始错误并附加分类信息和组件来源
type ClassifiedError struct {
	Inner     error      // 原始错误
	Class     ErrorClass // 错误类别
	Component string     // 错误来源组件
	Retryable bool       // 是否可重试
}

// Error 实现error接口，返回格式化的错误信息
func (e *ClassifiedError) Error() string {
	return fmt.Sprintf("[%s:%s] %v", e.Class, e.Component, e.Inner)
}

// Unwrap 返回原始错误，支持errors.Is和errors.As
func (e *ClassifiedError) Unwrap() error {
	return e.Inner
}

// Classify 对错误进行分类
// 根据错误消息特征自动判断错误类型
// 参数:
//   - err: 原始错误
//   - component: 错误来源组件名称
//
// 返回:
//   - *ClassifiedError: 分类后的错误，如果err为nil则返回nil
func Classify(err error, component string) *ClassifiedError {
	if err == nil {
		return nil
	}

	// 如果已经是分类错误，直接返回
	if ce, ok := err.(*ClassifiedError); ok {
		return ce
	}

	// 检查是否为永久错误
	if isPermanent(err) {
		return &ClassifiedError{
			Inner:     err,
			Class:     Permanent,
			Component: component,
			Retryable: false,
		}
	}

	// 检查是否为降级错误
	if isDegraded(err) {
		return &ClassifiedError{
			Inner:     err,
			Class:     Degraded,
			Component: component,
			Retryable: false,
		}
	}

	// 默认为瞬态错误
	return &ClassifiedError{
		Inner:     err,
		Class:     Transient,
		Component: component,
		Retryable: true,
	}
}

// isPermanent 判断是否为永久错误
// 根据错误消息中的关键字判断，包括 RTSP 状态码和 FFmpeg 错误特征
func isPermanent(err error) bool {
	msg := err.Error()
	msgLower := strings.ToLower(msg)

	// RTSP 状态码：401 Unauthorized, 404 Not Found, 403 Forbidden
	rtspPermanentPatterns := []string{
		"401",       // RTSP 401 Unauthorized
		"403",       // RTSP 403 Forbidden
		"404",       // RTSP 404 Not Found
		"rtsp: 401", // FFmpeg RTSP 401
		"rtsp: 403", // FFmpeg RTSP 403
		"rtsp: 404", // FFmpeg RTSP 404
		"server returned 401",
		"server returned 403",
		"server returned 404",
	}
	for _, pattern := range rtspPermanentPatterns {
		if strings.Contains(msgLower, pattern) {
			return true
		}
	}

	// FFmpeg 永久错误特征
	ffmpegPermanentPatterns := []string{
		"no such file or directory", // 文件不存在
		"protocol not found",        // 协议不支持
		"invalid data found",        // 数据格式错误
		"could not find codec",      // 编解码器缺失
		"decoder not found",         // 解码器缺失
		"input/output error",        // I/O 错误
	}
	for _, pattern := range ffmpegPermanentPatterns {
		if strings.Contains(msgLower, pattern) {
			return true
		}
	}

	// 永久错误特征关键字
	permanentPatterns := []string{
		"authentication failed", // 认证失败
		"auth failed",           // 认证失败
		"unauthorized",          // 未授权
		"access denied",         // 访问被拒绝
		"permission denied",     // 权限被拒绝
		"forbidden",             // 禁止访问
		"not found",             // 未找到
		"no such host",          // 主机不存在
		"invalid argument",      // 无效参数
		"already running",       // 已在运行
		"already exists",        // 已存在
		"channel not found",     // 通道未找到
	}

	for _, pattern := range permanentPatterns {
		if strings.Contains(msgLower, pattern) {
			return true
		}
	}

	// 检查权限错误
	if os.IsPermission(err) {
		return true
	}

	return false
}

// isDegraded 判断是否为降级错误
// 根据错误消息中的关键字判断，包括 FFmpeg 降级特征
func isDegraded(err error) bool {
	msg := err.Error()
	msgLower := strings.ToLower(msg)

	// FFmpeg 降级错误特征
	ffmpegDegradedPatterns := []string{
		"corrupt",           // 数据损坏
		"invalid packet",    // 无效数据包
		"concealing errors", // 隐藏错误（解码降级）
		"error concealing",  // 错误隐藏
		"missing reference", // 缺少参考帧
		"partial frame",     // 不完整帧
	}
	for _, pattern := range ffmpegDegradedPatterns {
		if strings.Contains(msgLower, pattern) {
			return true
		}
	}

	// 降级错误特征关键字
	degradedPatterns := []string{
		"queue full",          // 队列满
		"frame queue is full", // 帧队列满
		"result queue full",   // 结果队列满
		"dropping frame",      // 丢弃帧
		"deadline exceeded",   // 超时
		"context canceled",    // 上下文取消
		"sample dropped",      // 采样丢弃
	}

	for _, pattern := range degradedPatterns {
		if strings.Contains(msgLower, pattern) {
			return true
		}
	}

	return false
}

// IsTransient 判断是否为瞬态错误
func IsTransient(err error) bool {
	if ce, ok := err.(*ClassifiedError); ok {
		return ce.Class == Transient
	}
	return false
}

// IsPermanent 判断是否为永久错误
func IsPermanent(err error) bool {
	if ce, ok := err.(*ClassifiedError); ok {
		return ce.Class == Permanent
	}
	return false
}

// IsDegraded 判断是否为降级错误
func IsDegraded(err error) bool {
	if ce, ok := err.(*ClassifiedError); ok {
		return ce.Class == Degraded
	}
	return false
}

// IsRetryable 判断错误是否可重试
// 瞬态错误通常可重试，永久错误和降级错误不可重试
func IsRetryable(err error) bool {
	if ce, ok := err.(*ClassifiedError); ok {
		return ce.Retryable
	}

	// 永久错误不可重试
	if isPermanent(err) {
		return false
	}

	// 网络超时错误可重试
	if netErr, ok := err.(net.Error); ok && netErr.Timeout() {
		return true
	}

	return true
}

// WrapTransient 将错误包装为瞬态错误
// 参数:
//   - err: 原始错误
//   - component: 组件名称
//
// 返回:
//   - *ClassifiedError: 包装后的瞬态错误
func WrapTransient(err error, component string) *ClassifiedError {
	return &ClassifiedError{
		Inner:     err,
		Class:     Transient,
		Component: component,
		Retryable: true,
	}
}

// WrapPermanent 将错误包装为永久错误
// 参数:
//   - err: 原始错误
//   - component: 组件名称
//
// 返回:
//   - *ClassifiedError: 包装后的永久错误
func WrapPermanent(err error, component string) *ClassifiedError {
	return &ClassifiedError{
		Inner:     err,
		Class:     Permanent,
		Component: component,
		Retryable: false,
	}
}

// WrapDegraded 将错误包装为降级错误
// 参数:
//   - err: 原始错误
//   - component: 组件名称
//
// 返回:
//   - *ClassifiedError: 包装后的降级错误
func WrapDegraded(err error, component string) *ClassifiedError {
	return &ClassifiedError{
		Inner:     err,
		Class:     Degraded,
		Component: component,
		Retryable: false,
	}
}
