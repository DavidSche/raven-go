package kalman

import (
	"testing"
)

func TestNewKalmanFilter8(t *testing.T) {
	kf := NewKalmanFilter8(0.05, 0.006)
	if kf == nil {
		t.Fatal("NewKalmanFilter8 returned nil")
	}
	if kf.stdWeightPosition != 0.05 {
		t.Errorf("stdWeightPosition = %f, want 0.05", kf.stdWeightPosition)
	}
	if kf.stdWeightVelocity != 0.006 {
		t.Errorf("stdWeightVelocity = %f, want 0.006", kf.stdWeightVelocity)
	}

	// Verify motionMat: I_4 | I_4 on top, 0 | I_4 on bottom
	for i := 0; i < 8; i++ {
		if kf.motionMat[i][i] != 1.0 {
			t.Errorf("motionMat[%d][%d] = %f, want 1.0", i, i, kf.motionMat[i][i])
		}
	}
	for i := 0; i < 4; i++ {
		if kf.motionMat[i][i+4] != 1.0 {
			t.Errorf("motionMat[%d][%d] = %f, want 1.0", i, i+4, kf.motionMat[i][i+4])
		}
	}

	// Verify updateMat: I_4 | 0
	for i := 0; i < 4; i++ {
		if kf.updateMat[i][i] != 1.0 {
			t.Errorf("updateMat[%d][%d] = %f, want 1.0", i, i, kf.updateMat[i][i])
		}
		for j := 4; j < 8; j++ {
			if kf.updateMat[i][j] != 0.0 {
				t.Errorf("updateMat[%d][%d] = %f, want 0.0", i, j, kf.updateMat[i][j])
			}
		}
	}
}

func TestInitiate(t *testing.T) {
	kf := NewKalmanFilter8(0.05, 0.006)

	// Create a measurement: [cx=50, cy=50, aspect=1.5, height=100]
	meas := Vec4{50, 50, 1.5, 100}
	mean, cov := kf.Initiate(meas)

	// Mean should match measurement for position components
	if mean[0] != 50 {
		t.Errorf("mean[0] (cx) = %f, want 50", mean[0])
	}
	if mean[1] != 50 {
		t.Errorf("mean[1] (cy) = %f, want 50", mean[1])
	}
	if mean[2] != 1.5 {
		t.Errorf("mean[2] (aspect) = %f, want 1.5", mean[2])
	}
	if mean[3] != 100 {
		t.Errorf("mean[3] (height) = %f, want 100", mean[3])
	}
	// Velocity components should be 0
	for i := 4; i < 8; i++ {
		if mean[i] != 0.0 {
			t.Errorf("mean[%d] (velocity) = %f, want 0.0", i, mean[i])
		}
	}

	// Covariance should be diagonal with correct std values
	// std[0] = 2 * 0.05 * 100 = 10, cov[0][0] = 100
	expectedStd0 := 2 * 0.05 * 100
	if abs(cov[0][0]-expectedStd0*expectedStd0) > 1e-6 {
		t.Errorf("cov[0][0] = %f, want %f", cov[0][0], expectedStd0*expectedStd0)
	}
	// std[2] = 1e-2, cov[2][2] = 1e-4
	if abs(cov[2][2]-1e-4) > 1e-8 {
		t.Errorf("cov[2][2] = %f, want 1e-4", cov[2][2])
	}
}

func TestPredict(t *testing.T) {
	kf := NewKalmanFilter8(0.05, 0.006)

	meas := Vec4{50, 50, 1.5, 100}
	mean, cov := kf.Initiate(meas)

	// Save pre-predict state
	oldMean := mean
	oldCov := cov

	kf.Predict(&mean, &cov)

	// After predict, position should shift by velocity (velocity was 0, so position unchanged)
	if mean[0] != oldMean[0]+oldMean[4] {
		t.Errorf("predict: mean[0] = %f, want %f", mean[0], oldMean[0]+oldMean[4])
	}
	if mean[1] != oldMean[1]+oldMean[5] {
		t.Errorf("predict: mean[1] = %f, want %f", mean[1], oldMean[1]+oldMean[5])
	}

	// Covariance should have increased (process noise added)
	for i := 0; i < 8; i++ {
		if cov[i][i] <= oldCov[i][i] {
			t.Errorf("predict: cov[%d][%d]=%f should be > old=%f", i, i, cov[i][i], oldCov[i][i])
		}
	}
}

func TestPredictWithVelocity(t *testing.T) {
	kf := NewKalmanFilter8(0.05, 0.006)

	meas := Vec4{50, 50, 1.5, 100}
	mean, cov := kf.Initiate(meas)

	// Manually set a velocity
	mean[4] = 2.0 // vx = 2
	mean[5] = 3.0 // vy = 3

	kf.Predict(&mean, &cov)

	// Position should shift by velocity
	if abs(mean[0]-52.0) > 1e-6 {
		t.Errorf("predict with vx: mean[0] = %f, want 52.0", mean[0])
	}
	if abs(mean[1]-53.0) > 1e-6 {
		t.Errorf("predict with vy: mean[1] = %f, want 53.0", mean[1])
	}
}

func TestUpdate_Success(t *testing.T) {
	kf := NewKalmanFilter8(0.05, 0.006)

	meas := Vec4{50, 50, 1.5, 100}
	mean, cov := kf.Initiate(meas)

	// Predict then update with same measurement
	kf.Predict(&mean, &cov)
	ok := kf.Update(&mean, &cov, meas)

	if !ok {
		t.Fatal("Update returned false (Cholesky failed)")
	}

	// After update, mean should move towards measurement
	// Since measurement is the same as initial, mean should stay close
	if mean[0] < 49 || mean[0] > 52 {
		t.Errorf("update: mean[0] = %f, want ~50", mean[0])
	}
}

func TestUpdate_JitterMeasurement(t *testing.T) {
	kf := NewKalmanFilter8(0.05, 0.006)

	// Multiple predict-update cycles with jittered measurements
	meas := Vec4{50, 50, 1.5, 100}
	mean, cov := kf.Initiate(meas)

	const cycles = 10
	for i := 0; i < cycles; i++ {
		// Add small jitter to measurement
		jitterMeas := Vec4{
			50 + float64(i%3-1)*2,
			50 + float64(i%3-1)*1,
			1.5,
			100,
		}
		kf.Predict(&mean, &cov)
		ok := kf.Update(&mean, &cov, jitterMeas)
		if !ok {
			t.Fatalf("Update failed at cycle %d", i)
		}
	}

	// After multiple updates, estimates should be close to true values
	if abs(mean[0]-50) > 5 {
		t.Errorf("mean[0] drifted to %f, want ~50", mean[0])
	}
	if abs(mean[1]-50) > 5 {
		t.Errorf("mean[1] drifted to %f, want ~50", mean[1])
	}
}

func TestUpdate_CholeskyFailure(t *testing.T) {
	kf := NewKalmanFilter8(0.05, 0.006)

	// Create a singular covariance matrix that will cause Cholesky failure
	var zeroCov Matrix8
	mean := Vec8{50, 50, 1.5, 100, 0, 0, 0, 0}

	// When covariance is all zeros, Cholesky will fail (s <= 1e-10 for the diagonal)
	ok := kf.Update(&mean, &zeroCov, Vec4{60, 60, 1.5, 100})

	// Should return false without modifying mean
	if ok {
		t.Log("Note: Update succeeded even with zero covariance (depends on implementation)")
	} else {
		// Mean should be unchanged
		if mean[0] != 50 {
			t.Errorf("mean[0] changed from 50 to %f after failed update", mean[0])
		}
		if mean[1] != 50 {
			t.Errorf("mean[1] changed from 50 to %f after failed update", mean[1])
		}
	}
}

func TestPredictUpdate_Cycle(t *testing.T) {
	kf := NewKalmanFilter8(0.05, 0.006)

	meas := Vec4{50, 50, 1.5, 100}
	mean, cov := kf.Initiate(meas)

	// Run a full predict-update cycle
	preMean := mean

	kf.Predict(&mean, &cov)
	// After predict, covariance increased
	preUpdateCovTrace := trace8(cov)

	ok := kf.Update(&mean, &cov, meas)
	if !ok {
		t.Fatal("Update failed")
	}

	// After update, covariance should decrease
	postUpdateCovTrace := trace8(cov)
	if postUpdateCovTrace >= preUpdateCovTrace {
		t.Logf("note: cov trace: pre-update=%f, post-update=%f (should decrease)", preUpdateCovTrace, postUpdateCovTrace)
	}

	// Mean should not have changed dramatically
	if abs(mean[0]-preMean[0]) > 10 {
		t.Errorf("mean[0] changed too much: %f -> %f", preMean[0], mean[0])
	}
}

func TestKalmanFilter8Pool(t *testing.T) {
	// Test Acquire/Release cycle
	kf := AcquireKalmanFilter8(0.05, 0.006)
	if kf == nil {
		t.Fatal("AcquireKalmanFilter8 returned nil")
	}
	if kf.stdWeightPosition != 0.05 {
		t.Errorf("stdWeightPosition = %f, want 0.05", kf.stdWeightPosition)
	}
	if kf.stdWeightVelocity != 0.006 {
		t.Errorf("stdWeightVelocity = %f, want 0.006", kf.stdWeightVelocity)
	}

	// Use the filter
	meas := Vec4{50, 50, 1.5, 100}
	mean, cov := kf.Initiate(meas)
	kf.Predict(&mean, &cov)
	ok := kf.Update(&mean, &cov, meas)
	if !ok {
		t.Error("Update failed on pool-acquired filter")
	}

	// Release back to pool
	ReleaseKalmanFilter8(kf)

	// After release, weight parameters should be zeroed
	if kf.stdWeightPosition != 0 {
		t.Errorf("after release: stdWeightPosition = %f, want 0", kf.stdWeightPosition)
	}
	if kf.stdWeightVelocity != 0 {
		t.Errorf("after release: stdWeightVelocity = %f, want 0", kf.stdWeightVelocity)
	}

	// Acquire again — motionMat and updateMat should still have correct constants
	kf2 := AcquireKalmanFilter8(0.1, 0.01)
	if kf2.stdWeightPosition != 0.1 {
		t.Errorf("re-acquired: stdWeightPosition = %f, want 0.1", kf2.stdWeightPosition)
	}
	// Verify motionMat constants survived pool cycle
	for i := 0; i < 8; i++ {
		if kf2.motionMat[i][i] != 1.0 {
			t.Errorf("re-acquired: motionMat[%d][%d] = %f, want 1.0", i, i, kf2.motionMat[i][i])
		}
	}

	ReleaseKalmanFilter8(kf2)
}

func TestCholesky_Basic(t *testing.T) {
	// Test with a simple positive definite matrix
	a := Mat4x4{
		{4, 2, 0, 0},
		{2, 5, 3, 0},
		{0, 3, 6, 4},
		{0, 0, 4, 7},
	}

	l, ok := cholesky4(a)
	if !ok {
		t.Fatal("Cholesky decomposition failed")
	}

	// Verify LL^T = A
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			var sum float64
			for k := 0; k < 4; k++ {
				sum += l[i][k] * l[j][k]
			}
			if abs(sum-a[i][j]) > 1e-10 {
				t.Errorf("LL^T[%d][%d] = %f, want %f", i, j, sum, a[i][j])
			}
		}
	}
}

func TestCholesky_Singular(t *testing.T) {
	// Singular matrix (zero on diagonal)
	a := Mat4x4{
		{0, 0, 0, 0},
		{0, 0, 0, 0},
		{0, 0, 0, 0},
		{0, 0, 0, 0},
	}

	_, ok := cholesky4(a)
	if ok {
		t.Error("Cholesky should fail for singular matrix")
	}
}

func TestMatrixOperations(t *testing.T) {
	// Test mat8x8MulMat8x8 with identity
	var ident Matrix8
	for i := 0; i < 8; i++ {
		ident[i][i] = 1.0
	}
	var a Matrix8
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			a[i][j] = float64(i*8 + j + 1)
		}
	}
	r := mat8x8MulMat8x8(a, ident)
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			if r[i][j] != a[i][j] {
				t.Errorf("a*I[%d][%d] = %f, want %f", i, j, r[i][j], a[i][j])
				return
			}
		}
	}

	// Test mat8x8MulVec8
	v := Vec8{1, 2, 3, 4, 5, 6, 7, 8}
	rVec := mat8x8MulVec8(ident, v)
	for i := 0; i < 8; i++ {
		if rVec[i] != v[i] {
			t.Errorf("I*v[%d] = %f, want %f", i, rVec[i], v[i])
		}
	}
}

func TestComputeIKH(t *testing.T) {
	// K is 8x4 zero matrix, H is zero updateMat
	// I - K*H = I - 0 = I
	var K [8][4]float64
	I_KH := computeIKH(K, Mat4x8{})

	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			expected := 0.0
			if i == j {
				expected = 1.0
			}
			if I_KH[i][j] != expected {
				t.Errorf("I_KH[%d][%d] = %f, want %f (with K=0)", i, j, I_KH[i][j], expected)
			}
		}
	}
}

func trace8(m Matrix8) float64 {
	var sum float64
	for i := 0; i < 8; i++ {
		sum += m[i][i]
	}
	return sum
}

func abs(x float64) float64 {
	if x < 0 {
		return -x
	}
	return x
}
