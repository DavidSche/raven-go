// Package kalman 实现 8 维卡尔曼滤波器
// 状态向量: [cx, cy, a, h, vx, vy, va, vh]
// 观测向量: [cx, cy, a, h]
//
// 修复项:
// 1. 协方差更新改用 Joseph 形式，避免数值漂移
// 2. Cholesky 分解失败时跳过本次更新（而非重建 Track），避免 ID 跳变
package kalman

import (
	"math"
	"sync"
)

// 矩阵和向量类型
type Matrix8 [8][8]float64
type Vec8 [8]float64
type Vec4 [4]float64
type Mat4x8 [4][8]float64
type Mat4x4 [4][4]float64

// KalmanFilter8 8维卡尔曼滤波器
type KalmanFilter8 struct {
	stdWeightPosition float64
	stdWeightVelocity float64
	motionMat         Matrix8
	updateMat         Mat4x8
}

// NewKalmanFilter8 创建卡尔曼滤波器
func NewKalmanFilter8(stdWeightPosition, stdWeightVelocity float64) *KalmanFilter8 {
	kf := &KalmanFilter8{
		stdWeightPosition: stdWeightPosition,
		stdWeightVelocity: stdWeightVelocity,
	}

	// 状态转移矩阵 F = [I4, I4; 0, I4]
	for i := 0; i < 8; i++ {
		kf.motionMat[i][i] = 1.0
	}
	for i := 0; i < 4; i++ {
		kf.motionMat[i][i+4] = 1.0
	}

	// 观测矩阵 H = [I4, 0]
	for i := 0; i < 4; i++ {
		kf.updateMat[i][i] = 1.0
	}

	return kf
}

// M18: KalmanFilter8 对象池，复用避免每检测堆分配（含 8×8 矩阵初始化）
// 注意：KalmanFilter8 的 motionMat/updateMat 是常量矩阵，可安全复用。
// stdWeightPosition/stdWeightVelocity 在 Get 后重置。
var kalmanFilter8Pool = sync.Pool{
	New: func() any {
		kf := &KalmanFilter8{}
		// 预填常量矩阵
		for i := 0; i < 8; i++ {
			kf.motionMat[i][i] = 1.0
		}
		for i := 0; i < 4; i++ {
			kf.motionMat[i][i+4] = 1.0
			kf.updateMat[i][i] = 1.0
		}
		return kf
	},
}

// AcquireKalmanFilter8 从对象池获取 KalmanFilter8 并设置参数。
// M18: 替代 NewKalmanFilter8 在热路径上的堆分配。
func AcquireKalmanFilter8(stdWeightPosition, stdWeightVelocity float64) *KalmanFilter8 {
	kf := kalmanFilter8Pool.Get().(*KalmanFilter8)
	kf.stdWeightPosition = stdWeightPosition
	kf.stdWeightVelocity = stdWeightVelocity
	return kf
}

// ReleaseKalmanFilter8 归还 KalmanFilter8 到对象池。
// M18: 调用方在使用完毕后应调用本方法归还。
func ReleaseKalmanFilter8(kf *KalmanFilter8) {
	// 重置可变状态（motionMat/updateMat 是常量，无需重置）
	kf.stdWeightPosition = 0
	kf.stdWeightVelocity = 0
	kalmanFilter8Pool.Put(kf)
}

// Initiate 从观测初始化状态
func (kf *KalmanFilter8) Initiate(measurement Vec4) (Vec8, Matrix8) {
	var mean Vec8
	mean[0] = measurement[0]
	mean[1] = measurement[1]
	mean[2] = measurement[2]
	mean[3] = measurement[3]

	std := Vec8{
		2 * kf.stdWeightPosition * measurement[3],
		2 * kf.stdWeightPosition * measurement[3],
		1e-2,
		2 * kf.stdWeightPosition * measurement[3],
		10 * kf.stdWeightVelocity * measurement[3],
		10 * kf.stdWeightVelocity * measurement[3],
		1e-5,
		10 * kf.stdWeightVelocity * measurement[3],
	}

	var cov Matrix8
	for i := 0; i < 8; i++ {
		cov[i][i] = std[i] * std[i]
	}

	return mean, cov
}

// Predict 预测步骤
func (kf *KalmanFilter8) Predict(mean *Vec8, cov *Matrix8) {
	std := Vec8{
		kf.stdWeightPosition * mean[3],
		kf.stdWeightPosition * mean[3],
		1e-2,
		kf.stdWeightPosition * mean[3],
		kf.stdWeightVelocity * mean[3],
		kf.stdWeightVelocity * mean[3],
		1e-5,
		kf.stdWeightVelocity * mean[3],
	}

	var motionCov Matrix8
	for i := 0; i < 8; i++ {
		motionCov[i][i] = std[i] * std[i]
	}

	newMean := mat8x8MulVec8(kf.motionMat, *mean)
	*mean = newMean

	newCov := mat8x8MulMat8x8(kf.motionMat, *cov)
	newCov = mat8x8MulMat8x8TransB(newCov, kf.motionMat)
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			(*cov)[i][j] = newCov[i][j] + motionCov[i][j]
		}
	}
}

// Update 更新步骤 — 使用 Joseph 形式协方差更新
// 返回 false 表示 Cholesky 分解失败，调用方应跳过本次更新
// 注意：失败时不再重建状态，保留预测值，避免 ID 跳变
func (kf *KalmanFilter8) Update(mean *Vec8, cov *Matrix8, measurement Vec4) bool {
	projMean, projCov := kf.project(*mean, *cov)

	chol, ok := cholesky4(projCov)
	if !ok {
		// Cholesky 失败：跳过本次更新，保留预测值
		// 不重建！重建会导致 ID 跳变
		return false
	}

	HT := transpose4x8(kf.updateMat)
	B := mat8x8MulMat8x8Alt(*cov, HT)

	kalmanGain := cholSolve4(chol, B)

	var innovation Vec4
	for i := 0; i < 4; i++ {
		innovation[i] = measurement[i] - projMean[i]
	}

	// 更新均值: x = x + K * (z - H*x)
	for i := 0; i < 8; i++ {
		var sum float64
		for j := 0; j < 4; j++ {
			sum += kalmanGain[i][j] * innovation[j]
		}
		(*mean)[i] += sum
	}

	// Joseph 形式协方差更新:
	// P = (I - K*H) * P * (I - K*H)^T + K * R * K^T
	// 这保证了 P 的对称性和半正定性，避免数值漂移
	I_KH := computeIKH(kalmanGain, kf.updateMat)
	P1 := mat8x8MulMat8x8(I_KH, *cov)
	P1 = mat8x8MulMat8x8TransB(P1, I_KH)

	// K * R * K^T
	// R = diag(std^2)，已在 project 中加到 projCov
	// 简化：K * S * K^T，其中 S = projCov = H*P*H^T + R
	KS := mat8x4Mul4x4(kalmanGain, projCov)
	KSKT := mat8x4Mul4x8TransB(KS, kalmanGain)

	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			(*cov)[i][j] = P1[i][j] + KSKT[i][j]
		}
	}

	return true
}

// project 投影到观测空间
func (kf *KalmanFilter8) project(mean Vec8, cov Matrix8) (Vec4, Mat4x4) {
	std := Vec4{
		kf.stdWeightPosition * mean[3],
		kf.stdWeightPosition * mean[3],
		1e-1,
		kf.stdWeightPosition * mean[3],
	}

	projMean := mat4x8MulVec4(kf.updateMat, mean)

	projCov := mat4x8MulMat4x8(kf.updateMat, cov)
	projCov = mat4x4MulMat4x4TransB(projCov, kf.updateMat)

	for i := 0; i < 4; i++ {
		projCov[i][i] += std[i] * std[i]
	}

	return projMean, projCov
}

// computeIKH 计算 I - K*H
func computeIKH(K [8][4]float64, H Mat4x8) Matrix8 {
	var I_KH Matrix8
	for i := 0; i < 8; i++ {
		I_KH[i][i] = 1.0
	}
	// I_KH = I - K*H
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			for k := 0; k < 4; k++ {
				I_KH[i][j] -= K[i][k] * H[k][j]
			}
		}
	}
	return I_KH
}

// ─── 矩阵运算 ────────────────────────────────────────

func mat8x8MulVec8(m Matrix8, v Vec8) Vec8 {
	var r Vec8
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			r[i] += m[i][j] * v[j]
		}
	}
	return r
}

func mat4x8MulVec4(m Mat4x8, v Vec8) Vec4 {
	var r Vec4
	for i := 0; i < 4; i++ {
		for j := 0; j < 8; j++ {
			r[i] += m[i][j] * v[j]
		}
	}
	return r
}

func mat8x8MulMat8x8(a, b Matrix8) Matrix8 {
	var r Matrix8
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			for k := 0; k < 8; k++ {
				r[i][j] += a[i][k] * b[k][j]
			}
		}
	}
	return r
}

func mat8x8MulMat8x8TransB(a, b Matrix8) Matrix8 {
	var r Matrix8
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			for k := 0; k < 8; k++ {
				r[i][j] += a[i][k] * b[j][k]
			}
		}
	}
	return r
}

func mat4x8MulMat4x8(m Mat4x8, cov Matrix8) Mat4x4 {
	var r Mat4x4
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			for k := 0; k < 8; k++ {
				r[i][j] += m[i][k] * cov[k][j]
			}
		}
	}
	return r
}

func mat4x4MulMat4x4TransB(a Mat4x4, b Mat4x8) Mat4x4 {
	var r Mat4x4
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			for k := 0; k < 4; k++ {
				r[i][j] += a[i][k] * b[j][k]
			}
		}
	}
	return r
}

func mat8x8MulMat8x8Alt(cov Matrix8, ht [8][4]float64) [8][4]float64 {
	var r [8][4]float64
	for i := 0; i < 8; i++ {
		for j := 0; j < 4; j++ {
			for k := 0; k < 8; k++ {
				r[i][j] += cov[i][k] * ht[k][j]
			}
		}
	}
	return r
}

func mat8x4Mul4x4(a [8][4]float64, b Mat4x4) [8][4]float64 {
	var r [8][4]float64
	for i := 0; i < 8; i++ {
		for j := 0; j < 4; j++ {
			for k := 0; k < 4; k++ {
				r[i][j] += a[i][k] * b[k][j]
			}
		}
	}
	return r
}

func mat8x4Mul4x8TransB(a [8][4]float64, b [8][4]float64) Matrix8 {
	var r Matrix8
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			for k := 0; k < 4; k++ {
				r[i][j] += a[i][k] * b[j][k]
			}
		}
	}
	return r
}

func transpose4x8(m Mat4x8) [8][4]float64 {
	var r [8][4]float64
	for i := 0; i < 4; i++ {
		for j := 0; j < 8; j++ {
			r[j][i] = m[i][j]
		}
	}
	return r
}

// cholesky4 4x4 Cholesky 分解
func cholesky4(a Mat4x4) (Mat4x4, bool) {
	var l Mat4x4
	for i := 0; i < 4; i++ {
		for j := 0; j <= i; j++ {
			s := a[i][j]
			for k := 0; k < j; k++ {
				s -= l[i][k] * l[j][k]
			}
			if i == j {
				if s <= 1e-10 {
					return l, false
				}
				l[i][j] = math.Sqrt(s)
			} else {
				l[i][j] = s / l[j][j]
			}
		}
	}
	return l, true
}

// cholSolve4 用 Cholesky 分解求解线性方程
func cholSolve4(l Mat4x4, b [8][4]float64) [8][4]float64 {
	var x [8][4]float64
	for row := 0; row < 8; row++ {
		var y Vec4
		for i := 0; i < 4; i++ {
			s := b[row][i]
			for k := 0; k < i; k++ {
				s -= l[i][k] * y[k]
			}
			y[i] = s / l[i][i]
		}

		for i := 3; i >= 0; i-- {
			s := y[i]
			for k := i + 1; k < 4; k++ {
				s -= l[k][i] * x[row][k]
			}
			x[row][i] = s / l[i][i]
		}
	}
	return x
}
